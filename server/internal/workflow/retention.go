package workflow

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
)

const (
	DefaultTermLogRetentionDays = 14
	DefaultMetricRetentionDays  = 7
	DefaultBackupKeepDays       = 14
	maintenanceLastRunKey       = "maintenance_last_run_at"
)

// RunRetentionAndBackup executes daily closed-session terminal log retention, metric rolling cleanup,
// SQLite WAL truncation, and consistent compressed backup (.db.gz) when due (or when force=true).
func (s *Service) RunRetentionAndBackup(now time.Time, dbDriver, dbDSN string, force bool) map[string]any {
	res := map[string]any{
		"ran":             false,
		"deleted_logs":    int64(0),
		"deleted_metrics": int64(0),
		"backup_file":     "",
		"pruned_backups":  0,
	}
	if s == nil || s.db == nil {
		return res
	}
	if !force {
		var setting model.SystemSetting
		if s.db.Where("tenant_id = ? AND key = ?", 1, maintenanceLastRunKey).First(&setting).Error == nil {
			var meta struct {
				At string `json:"at"`
			}
			if json.Unmarshal([]byte(setting.ValueJSON), &meta) == nil {
				if last, err := time.Parse(time.RFC3339, meta.At); err == nil && now.Sub(last) < 24*time.Hour {
					return res
				}
			}
		}
	}

	res["ran"] = true
	logCutoff := now.AddDate(0, 0, -DefaultTermLogRetentionDays)
	metricCutoff := now.AddDate(0, 0, -DefaultMetricRetentionDays)

	// 1. Delete old term_log_records belonging to sessions that are NOT currently active
	var activeSessNames []string
	_ = s.db.Model(&model.TermSession{}).Where("status = ?", "active").Pluck("name", &activeSessNames).Error
	logDelQ := s.db.Where("recorded_at < ?", logCutoff)
	if len(activeSessNames) > 0 {
		logDelQ = logDelQ.Where("session_name NOT IN ?", activeSessNames)
	}
	if tx := logDelQ.Delete(&model.TermLogRecord{}); tx.Error == nil {
		res["deleted_logs"] = tx.RowsAffected
	}

	// 2. Delete old agent_metric_records beyond 7-day rolling window
	if tx := s.db.Where("recorded_at < ?", metricCutoff).Delete(&model.AgentMetricRecord{}); tx.Error == nil {
		res["deleted_metrics"] = tx.RowsAffected
	}

	// 3. SQLite WAL checkpoint + consistent compressed backup
	drv := strings.ToLower(strings.TrimSpace(dbDriver))
	if (drv == "" || drv == "sqlite") && dbDSN != "" && dbDSN != ":memory:" && !strings.HasPrefix(dbDSN, "file::memory:") {
		_ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error
		backupDir := filepath.Join(filepath.Dir(dbDSN), "backups")
		if err := os.MkdirAll(backupDir, 0o755); err == nil {
			stamp := now.Format("20060102-150405")
			tmpDB := filepath.Join(backupDir, fmt.Sprintf("platform-%s.db", stamp))
			gzPath := tmpDB + ".gz"
			escTmp := strings.ReplaceAll(tmpDB, "'", "''")
			if err := s.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", escTmp)).Error; err == nil {
				if compressFileGzip(tmpDB, gzPath) == nil {
					res["backup_file"] = filepath.Base(gzPath)
				}
				_ = os.Remove(tmpDB)
			}
			// Prune backups older than DefaultBackupKeepDays
			pruned := pruneOldBackups(backupDir, now.AddDate(0, 0, -DefaultBackupKeepDays))
			res["pruned_backups"] = pruned
		}
	}

	valBytes, _ := json.Marshal(map[string]any{
		"at":              now.Format(time.RFC3339),
		"deleted_logs":    res["deleted_logs"],
		"deleted_metrics": res["deleted_metrics"],
		"backup_file":     res["backup_file"],
	})
	_ = s.db.Save(&model.SystemSetting{
		TenantID:  1,
		Key:       maintenanceLastRunKey,
		ValueJSON: string(valBytes),
		UpdatedAt: now,
	}).Error
	return res
}

// GetMaintenanceStatus returns DB file size, table counts, retention policy, and recent backup files.
func (s *Service) GetMaintenanceStatus(dbDriver, dbDSN string) map[string]any {
	var logCnt, metricCnt, sessCnt int64
	if s != nil && s.db != nil {
		s.db.Model(&model.TermLogRecord{}).Count(&logCnt)
		s.db.Model(&model.AgentMetricRecord{}).Count(&metricCnt)
		s.db.Model(&model.TermSession{}).Count(&sessCnt)
	}
	var dbSizeBytes int64
	type backupItem struct {
		Name      string `json:"name"`
		SizeBytes int64  `json:"size_bytes"`
		ModTime   string `json:"mod_time"`
	}
	backups := make([]backupItem, 0)
	drv := strings.ToLower(strings.TrimSpace(dbDriver))
	if (drv == "" || drv == "sqlite") && dbDSN != "" && dbDSN != ":memory:" {
		if st, err := os.Stat(dbDSN); err == nil {
			dbSizeBytes = st.Size()
		}
		backupDir := filepath.Join(filepath.Dir(dbDSN), "backups")
		if entries, err := os.ReadDir(backupDir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".db.gz") {
					continue
				}
				if info, err := e.Info(); err == nil {
					backups = append(backups, backupItem{
						Name:      e.Name(),
						SizeBytes: info.Size(),
						ModTime:   info.ModTime().Format(time.RFC3339),
					})
				}
			}
			sort.Slice(backups, func(i, j int) bool { return backups[i].Name > backups[j].Name })
		}
	}
	var lastRun map[string]any
	if s != nil && s.db != nil {
		var setting model.SystemSetting
		if s.db.Where("tenant_id = ? AND key = ?", 1, maintenanceLastRunKey).First(&setting).Error == nil {
			_ = json.Unmarshal([]byte(setting.ValueJSON), &lastRun)
		}
	}
	return map[string]any{
		"db_driver":               drv,
		"db_size_bytes":           dbSizeBytes,
		"term_log_count":          logCnt,
		"metric_count":            metricCnt,
		"term_session_count":      sessCnt,
		"term_log_retention_days": DefaultTermLogRetentionDays,
		"metric_retention_days":   DefaultMetricRetentionDays,
		"backup_keep_days":        DefaultBackupKeepDays,
		"last_run":                lastRun,
		"backups":                 backups,
	}
}

func compressFileGzip(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer out.Close()
	gz := gzip.NewWriter(out)
	if _, err := io.Copy(gz, in); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

func pruneOldBackups(dir string, cutoff time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	pruned := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db.gz") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(dir, e.Name())) == nil {
				pruned++
			}
		}
	}
	return pruned
}
