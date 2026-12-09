package store

import (
	"context"
	"time"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

type TelemetryStore interface {
	RecordTokenUsage(ctx context.Context, rec *model.TokenUsageRecord) error
	QueryProjectTokenTotals(ctx context.Context, tenantID uint64, since time.Time) (map[uint64]TokenTotal, error)
	RecordTermLog(ctx context.Context, rec *model.TermLogRecord) error
	SearchTermLogs(ctx context.Context, tenantID uint64, agentID, sessionName, keyword string, limit int) ([]model.TermLogRecord, error)
	RecordAgentMetric(ctx context.Context, rec *model.AgentMetricRecord) error
	QueryAgentMetrics(ctx context.Context, tenantID uint64, agentID string, since time.Time) ([]model.AgentMetricRecord, error)
	IsClickHouseEnabled() bool
}

type TokenTotal struct {
	ProjectID    uint64  `json:"project_id"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CacheRead    int64   `json:"cache_read"`
	CacheWrite   int64   `json:"cache_write"`
	TotalTokens  int64   `json:"total_tokens"`
	CostCNY      float64 `json:"cost_cny"`
}

type SQLTelemetryStore struct {
	db      *gorm.DB
	chReady bool
}

func NewTelemetryStore(cfg *config.Config, db *gorm.DB) TelemetryStore {
	return &SQLTelemetryStore{
		db:      db,
		chReady: cfg.ClickHouse.Enabled && cfg.ClickHouse.DSN != "",
	}
}

func (s *SQLTelemetryStore) IsClickHouseEnabled() bool {
	return s.chReady
}

func (s *SQLTelemetryStore) RecordTokenUsage(ctx context.Context, rec *model.TokenUsageRecord) error {
	if rec.TenantID == 0 {
		rec.TenantID = model.DefaultTenantID
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now()
	}
	return s.db.WithContext(ctx).Create(rec).Error
}

func (s *SQLTelemetryStore) QueryProjectTokenTotals(ctx context.Context, tenantID uint64, since time.Time) (map[uint64]TokenTotal, error) {
	type row struct {
		ProjectID    uint64
		InputTokens  int64
		OutputTokens int64
		CacheRead    int64
		CacheWrite5m int64
		CacheWrite1h int64
		CostCNY      float64
	}
	var rows []row
	q := s.db.WithContext(ctx).Model(&model.TokenUsageRecord{}).
		Select("project_id, SUM(input_tokens) as input_tokens, SUM(output_tokens) as output_tokens, SUM(cache_read) as cache_read, SUM(cache_write5m) as cache_write5m, SUM(cache_write1h) as cache_write1h, SUM(cost_cny) as cost_cny").
		Where("tenant_id = ?", tenantID)
	if !since.IsZero() {
		q = q.Where("recorded_at >= ?", since)
	}
	if err := q.Group("project_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	res := make(map[uint64]TokenTotal, len(rows))
	for _, r := range rows {
		cw := r.CacheWrite5m + r.CacheWrite1h
		res[r.ProjectID] = TokenTotal{
			ProjectID:    r.ProjectID,
			InputTokens:  r.InputTokens,
			OutputTokens: r.OutputTokens,
			CacheRead:    r.CacheRead,
			CacheWrite:   cw,
			TotalTokens:  r.InputTokens + r.OutputTokens + r.CacheRead + cw,
			CostCNY:      r.CostCNY,
		}
	}
	return res, nil
}

func (s *SQLTelemetryStore) RecordTermLog(ctx context.Context, rec *model.TermLogRecord) error {
	if rec.TenantID == 0 {
		rec.TenantID = model.DefaultTenantID
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now()
	}
	return s.db.WithContext(ctx).Create(rec).Error
}

func (s *SQLTelemetryStore) SearchTermLogs(ctx context.Context, tenantID uint64, agentID, sessionName, keyword string, limit int) ([]model.TermLogRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := s.db.WithContext(ctx).Model(&model.TermLogRecord{}).Where("tenant_id = ?", tenantID)
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	if sessionName != "" {
		q = q.Where("session_name = ?", sessionName)
	}
	if keyword != "" {
		q = q.Where("content LIKE ?", "%"+keyword+"%")
	}
	var out []model.TermLogRecord
	err := q.Order("recorded_at DESC, id DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (s *SQLTelemetryStore) RecordAgentMetric(ctx context.Context, rec *model.AgentMetricRecord) error {
	if rec.TenantID == 0 {
		rec.TenantID = model.DefaultTenantID
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now()
	}
	return s.db.WithContext(ctx).Create(rec).Error
}

func (s *SQLTelemetryStore) QueryAgentMetrics(ctx context.Context, tenantID uint64, agentID string, since time.Time) ([]model.AgentMetricRecord, error) {
	q := s.db.WithContext(ctx).Model(&model.AgentMetricRecord{}).Where("tenant_id = ? AND agent_id = ?", tenantID, agentID)
	if !since.IsZero() {
		q = q.Where("recorded_at >= ?", since)
	}
	var out []model.AgentMetricRecord
	err := q.Order("recorded_at ASC").Limit(500).Find(&out).Error
	return out, err
}
