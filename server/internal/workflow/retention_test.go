package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-dev-platform/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestRunRetentionAndBackupPreservesActiveLogsAndCreatesGzipBackup(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "platform.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(&model.TermSession{}, &model.TermLogRecord{}, &model.AgentMetricRecord{}, &model.SystemSetting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := NewService(db, nil)
	now := time.Now()
	oldTime := now.AddDate(0, 0, -20)

	// Active session vs closed session
	_ = db.Create(&model.TermSession{TenantID: 1, AgentID: "ag-1", Name: "active-s", Status: "active"}).Error
	_ = db.Create(&model.TermSession{TenantID: 1, AgentID: "ag-1", Name: "closed-s", Status: "closed"}).Error
	_ = db.Create(&model.TermLogRecord{TenantID: 1, AgentID: "ag-1", SessionName: "active-s", Direction: "out", Content: "keep-active", RecordedAt: oldTime}).Error
	_ = db.Create(&model.TermLogRecord{TenantID: 1, AgentID: "ag-1", SessionName: "closed-s", Direction: "out", Content: "delete-closed-old", RecordedAt: oldTime}).Error
	_ = db.Create(&model.TermLogRecord{TenantID: 1, AgentID: "ag-1", SessionName: "closed-s", Direction: "out", Content: "keep-recent", RecordedAt: now.Add(-1 * time.Hour)}).Error

	_ = db.Create(&model.AgentMetricRecord{TenantID: 1, AgentID: "ag-1", CPUPercent: 10, RecordedAt: oldTime}).Error
	_ = db.Create(&model.AgentMetricRecord{TenantID: 1, AgentID: "ag-1", CPUPercent: 20, RecordedAt: now.Add(-1 * time.Hour)}).Error

	res := svc.RunRetentionAndBackup(now, "sqlite", dbPath, true)
	if ran, _ := res["ran"].(bool); !ran {
		t.Fatalf("expected ran=true, got %+v", res)
	}
	if delLogs, _ := res["deleted_logs"].(int64); delLogs != 1 {
		t.Fatalf("expected 1 old closed-session log deleted, got %v", res["deleted_logs"])
	}
	if delMetrics, _ := res["deleted_metrics"].(int64); delMetrics != 1 {
		t.Fatalf("expected 1 old metric deleted, got %v", res["deleted_metrics"])
	}
	bfile, _ := res["backup_file"].(string)
	if !strings.HasSuffix(bfile, ".db.gz") {
		t.Fatalf("expected .db.gz backup file, got %q", bfile)
	}
	fullBackup := filepath.Join(tmpDir, "backups", bfile)
	st, err := os.Stat(fullBackup)
	if err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty backup file %s: err=%v", fullBackup, err)
	}

	// Verify active-session old log is preserved
	var activeCnt int64
	db.Model(&model.TermLogRecord{}).Where("session_name = ?", "active-s").Count(&activeCnt)
	if activeCnt != 1 {
		t.Fatalf("expected active-session log preserved, got count=%d", activeCnt)
	}

	// Verify throttle prevents duplicate run within 24h when force=false
	res2 := svc.RunRetentionAndBackup(now.Add(1*time.Hour), "sqlite", dbPath, false)
	if ran, _ := res2["ran"].(bool); ran {
		t.Fatalf("expected throttled skip within 24h when force=false")
	}

	// Verify GetMaintenanceStatus
	status := svc.GetMaintenanceStatus("sqlite", dbPath)
	if sz, _ := status["db_size_bytes"].(int64); sz <= 0 {
		t.Fatalf("expected positive db_size_bytes, got %+v", status)
	}
}
