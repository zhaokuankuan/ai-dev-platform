package asyncjob

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"

	KindAIDecompose    = "ai_decompose"
	KindAIBootstrapPRD = "ai_bootstrap_prd"
	KindPRDSync        = "prd_sync"
	KindQAAIGen        = "qa_ai_gen"
	KindQARun             = "qa_run"
	KindQACalibrate       = "qa_calibrate"
	KindReleaseNotePolish = "release_note_polish"
	KindPRDSmartMerge     = "prd_smart_merge"
	KindPRDImportDoc      = "prd_import_doc"
)

type StartSpec struct {
	TenantID      uint64
	ProjectID     uint64
	Kind          string
	Title         string
	InitialMsg    string
	TargetPath    string
	CreatedBy     uint64
	CreatedByName string
}

type Manager struct {
	db *gorm.DB
}

func NewManager(db *gorm.DB) *Manager {
	now := time.Now()
	// Recover any jobs left running before a server restart
	_ = db.Model(&model.AsyncJob{}).
		Where("status = ?", StatusRunning).
		Updates(map[string]any{
			"status":      StatusFailed,
			"error_msg":   "服务重启导致后台任务中断，请重新发起",
			"finished_at": &now,
		}).Error
	return &Manager{db: db}
}

// Start persists a new running job and executes fn asynchronously in a background goroutine.
// fn receives a report(msg) callback to publish live progress updates.
func (m *Manager) Start(spec StartSpec, fn func(report func(msg string)) (any, error)) (*model.AsyncJob, error) {
	now := time.Now()
	initMsg := strings.TrimSpace(spec.InitialMsg)
	if initMsg == "" {
		initMsg = "后台任务已启动，正在准备执行..."
	}
	job := &model.AsyncJob{
		TenantID:      spec.TenantID,
		ProjectID:     spec.ProjectID,
		Kind:          spec.Kind,
		Title:         spec.Title,
		Status:        StatusRunning,
		ProgressMsg:   initMsg,
		TargetPath:    spec.TargetPath,
		CreatedBy:     spec.CreatedBy,
		CreatedByName: spec.CreatedByName,
		StartedAt:     now,
	}
	if err := m.db.Create(job).Error; err != nil {
		return nil, err
	}

	jobID := job.ID
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[asyncjob] panic in job #%d (%s): %v", jobID, spec.Kind, r)
				m.fail(jobID, fmt.Sprintf("后台任务内部异常: %v", r))
			}
		}()

		report := func(msg string) {
			msg = strings.TrimSpace(msg)
			if msg == "" {
				return
			}
			_ = m.db.Model(&model.AsyncJob{}).Where("id = ?", jobID).Update("progress_msg", msg).Error
		}

		res, err := fn(report)
		if err != nil {
			m.fail(jobID, err.Error())
			return
		}
		m.succeed(jobID, res)
	}()

	return job, nil
}

func (m *Manager) succeed(jobID uint64, result any) {
	now := time.Now()
	var raw string
	if result != nil {
		if b, err := json.Marshal(result); err == nil {
			raw = string(b)
		}
	}
	_ = m.db.Model(&model.AsyncJob{}).Where("id = ?", jobID).Updates(map[string]any{
		"status":       StatusSucceeded,
		"progress_msg": "执行完成",
		"result_json":  raw,
		"error_msg":    "",
		"finished_at":  &now,
	}).Error
}

func (m *Manager) fail(jobID uint64, errMsg string) {
	now := time.Now()
	_ = m.db.Model(&model.AsyncJob{}).Where("id = ?", jobID).Updates(map[string]any{
		"status":       StatusFailed,
		"progress_msg": "执行失败",
		"error_msg":    strings.TrimSpace(errMsg),
		"finished_at":  &now,
	}).Error
}

func DecodeResult(job *model.AsyncJob) {
	if job == nil || strings.TrimSpace(job.ResultJSON) == "" {
		return
	}
	var parsed any
	if err := json.Unmarshal([]byte(job.ResultJSON), &parsed); err == nil {
		job.Result = parsed
	}
}
