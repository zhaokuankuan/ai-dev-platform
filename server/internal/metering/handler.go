package metering

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func normalizeTopSource(src string) string {
	switch src {
	case "llm_proxy":
		return "llm_proxy"
	case "cli_jsonl":
		return "cli_jsonl"
	default:
		// All platform-invoked AI calls (SmartChat, PRD merge/import/bootstrap/sync, Epic decompose, QA AI, etc.)
		// belong under api_engine so source cards always reconcile 100% with the grand total.
		return "api_engine"
	}
}

var sourceDetailLabels = map[string]string{
	"api_engine":              "智能会话对话 (API)",
	"smartchat_draft_extract": "会话需求提炼",
	"prd_smart_merge":         "全景 PRD 智能融合",
	"prd_import_doc":          "文档导入解析",
	"prd_bootstrap":           "PRD 反推生成",
	"prd_sync":                "需求验收反哺 PRD",
	"epic_decompose":          "史诗 AI 拆解",
	"release_note_polish":     "发布说明润色",
	"qa_ai_gen":               "QA AI 生成用例",
	"qa_calibrate":            "QA 用例自愈校准",
	"llm_proxy":               "LLM 反向代理网关",
	"cli_jsonl":               "节点 CLI 采集",
}

const SettingKeyAPIPrefer = "api_prefer_policy"

type APIPreferPolicy struct {
	Enabled         bool   `json:"enabled"`
	ForceAPI        bool   `json:"force_api"`
	EnterThreshold  int    `json:"enter_threshold_pct"` // e.g. 92%
	ExitThreshold   int    `json:"exit_threshold_pct"`  // e.g. 80%
	FallbackChannel uint64 `json:"fallback_channel_id"`
	ActiveNow       bool   `json:"active_now"`
	UpdatedAt       string `json:"updated_at"`
}

type Handler struct {
	db        *gorm.DB
	telemetry store.TelemetryStore
	audit     *auth.AuditLogger
}

func NewHandler(db *gorm.DB, telemetry store.TelemetryStore, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, telemetry: telemetry, audit: audit}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	api.GET("/usage/overview", auth.RequireGlobalPerm(auth.PermUsageView), h.overview)
	api.GET("/usage/series", auth.RequireGlobalPerm(auth.PermUsageView), h.series)
	api.GET("/usage/by-dimension", auth.RequireGlobalPerm(auth.PermUsageView), h.byDimension)
	api.GET("/usage/plan-limits", auth.RequireGlobalPerm(auth.PermUsageView), h.listPlanLimits)
	api.POST("/usage/plan-limits", auth.RequireGlobalPerm(auth.PermModelAccess), h.upsertPlanLimit)
	api.GET("/usage/api-prefer", auth.RequireGlobalPerm(auth.PermUsageView), h.getAPIPrefer)
	api.PUT("/usage/api-prefer", auth.RequireGlobalPerm(auth.PermModelAccess), h.setAPIPrefer)
}

func parseDays(c *gin.Context, def int) time.Time {
	days, _ := strconv.Atoi(c.DefaultQuery("days", strconv.Itoa(def)))
	if days <= 0 || days > 365 {
		days = def
	}
	return time.Now().AddDate(0, 0, -days)
}

func (h *Handler) overview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	since := parseDays(c, 30)
	var rows []model.TokenUsageRecord
	_ = h.db.Where("tenant_id = ? AND recorded_at >= ?", p.User.TenantID, since).Find(&rows).Error
	var prices []model.ModelPrice
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&prices).Error

	type bucket struct {
		Source        string  `json:"source"`
		InputTokens   int64   `json:"input_tokens"`
		OutputTokens  int64   `json:"output_tokens"`
		CacheRead     int64   `json:"cache_read"`
		CacheWrite    int64   `json:"cache_write"`
		TotalTokens   int64   `json:"total_tokens"`
		CostCNY       float64 `json:"cost_cny"`
		CacheSavedCNY float64 `json:"cache_saved_cny"`
		CacheHitPct   float64 `json:"cache_hit_pct"`
		Records       int     `json:"records"`
	}
	bySource := map[string]*bucket{
		"api_engine": {Source: "api_engine"},
		"llm_proxy":  {Source: "llm_proxy"},
		"cli_jsonl":  {Source: "cli_jsonl"},
	}
	total := bucket{Source: "all"}
	for _, r := range rows {
		cw := r.CacheWrite5m + r.CacheWrite1h
		tt := r.InputTokens + r.OutputTokens + r.CacheRead + cw
		var saved float64
		if r.CacheRead > 0 {
			if pr, ok := llm.MatchPriceInList(prices, r.ModelName); ok {
				saved = llm.ComputeCacheSavedFromPrice(pr, r.CacheRead)
			}
		}
		total.InputTokens += r.InputTokens
		total.OutputTokens += r.OutputTokens
		total.CacheRead += r.CacheRead
		total.CacheWrite += cw
		total.TotalTokens += tt
		total.CostCNY += r.CostCNY
		total.CacheSavedCNY += saved
		total.Records++

		topKey := normalizeTopSource(r.Source)
		b := bySource[topKey]
		b.InputTokens += r.InputTokens
		b.OutputTokens += r.OutputTokens
		b.CacheRead += r.CacheRead
		b.CacheWrite += cw
		b.TotalTokens += tt
		b.CostCNY += r.CostCNY
		b.CacheSavedCNY += saved
		b.Records++
	}
	finalize := func(b *bucket) {
		b.CostCNY = math.Round(b.CostCNY*10000) / 10000
		b.CacheSavedCNY = math.Round(b.CacheSavedCNY*10000) / 10000
		if denom := b.InputTokens + b.CacheRead; denom > 0 {
			b.CacheHitPct = math.Round(float64(b.CacheRead)*1000/float64(denom)) / 10
		}
	}
	finalize(&total)
	sources := make([]bucket, 0, len(bySource))
	for _, k := range []string{"api_engine", "llm_proxy", "cli_jsonl"} {
		b := bySource[k]
		finalize(b)
		sources = append(sources, *b)
	}

	httpx.OK(c, gin.H{
		"total":              total,
		"by_source":          sources,
		"clickhouse_enabled": h.telemetry != nil && h.telemetry.IsClickHouseEnabled(),
	})
}

func (h *Handler) series(c *gin.Context) {
	p := auth.MustPrincipal(c)
	days, _ := strconv.Atoi(c.DefaultQuery("days", "14"))
	if days <= 0 || days > 90 {
		days = 14
	}
	since := time.Now().AddDate(0, 0, -days+1)
	var rows []model.TokenUsageRecord
	_ = h.db.Where("tenant_id = ? AND recorded_at >= ?", p.User.TenantID, since).Find(&rows).Error

	type dayPoint struct {
		Date        string  `json:"date"`
		APIEngine   int64   `json:"api_engine"`
		LLMProxy    int64   `json:"llm_proxy"`
		CLIJsonl    int64   `json:"cli_jsonl"`
		TotalTokens int64   `json:"total_tokens"`
		CostCNY     float64 `json:"cost_cny"`
	}
	dayMap := map[string]*dayPoint{}
	ordered := make([]string, 0, days)
	for i := days - 1; i >= 0; i-- {
		d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		dayMap[d] = &dayPoint{Date: d}
		ordered = append(ordered, d)
	}
	for _, r := range rows {
		d := r.RecordedAt.Format("2006-01-02")
		pt, ok := dayMap[d]
		if !ok {
			continue
		}
		tt := r.InputTokens + r.OutputTokens + r.CacheRead + r.CacheWrite5m + r.CacheWrite1h
		pt.TotalTokens += tt
		pt.CostCNY += r.CostCNY
		switch normalizeTopSource(r.Source) {
		case "api_engine":
			pt.APIEngine += tt
		case "llm_proxy":
			pt.LLMProxy += tt
		case "cli_jsonl":
			pt.CLIJsonl += tt
		}
	}
	out := make([]dayPoint, 0, len(ordered))
	for _, d := range ordered {
		pt := dayMap[d]
		pt.CostCNY = math.Round(pt.CostCNY*10000) / 10000
		out = append(out, *pt)
	}
	httpx.OK(c, gin.H{"items": out})
}

func (h *Handler) byDimension(c *gin.Context) {
	p := auth.MustPrincipal(c)
	dim := c.DefaultQuery("dim", "model")
	since := parseDays(c, 30)
	var rows []model.TokenUsageRecord
	_ = h.db.Where("tenant_id = ? AND recorded_at >= ?", p.User.TenantID, since).Find(&rows).Error

	projNames := map[uint64]string{}
	if dim == "project" {
		var projs []model.Project
		_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&projs).Error
		for _, pr := range projs {
			projNames[pr.ID] = pr.Name
		}
	}
	userNames := map[uint64]string{}
	if dim == "user" {
		var users []model.User
		_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
		for _, u := range users {
			if u.Nickname != "" {
				userNames[u.ID] = u.Nickname + " (" + u.Username + ")"
			} else {
				userNames[u.ID] = u.Username
			}
		}
	}

	type dimItem struct {
		Key          string  `json:"key"`
		Label        string  `json:"label"`
		InputTokens  int64   `json:"input_tokens"`
		OutputTokens int64   `json:"output_tokens"`
		CacheRead    int64   `json:"cache_read"`
		CacheWrite   int64   `json:"cache_write"`
		TotalTokens  int64   `json:"total_tokens"`
		CostCNY      float64 `json:"cost_cny"`
		Records      int     `json:"records"`
		CacheHitPct  float64 `json:"cache_hit_pct"`
	}
	agg := map[string]*dimItem{}
	for _, r := range rows {
		var k, lbl string
		switch dim {
		case "project":
			k = strconv.FormatUint(r.ProjectID, 10)
			if r.ProjectID == 0 {
				lbl = "全局 / 未归属项目"
			} else if n, ok := projNames[r.ProjectID]; ok {
				lbl = n
			} else {
				lbl = "项目 #" + k
			}
		case "user":
			k = strconv.FormatUint(r.UserID, 10)
			if r.UserID == 0 {
				lbl = "系统 / 未归属用户"
			} else if n, ok := userNames[r.UserID]; ok {
				lbl = n
			} else {
				lbl = "用户 #" + k
			}
		case "agent":
			k = r.AgentID
			if k == "" {
				k = "server-builtin"
				lbl = "平台内置引擎"
			} else {
				lbl = k
			}
		case "source":
			k = r.Source
			lbl = sourceDetailLabels[k]
			if lbl == "" {
				lbl = k
			}
		case "requirement":
			k = strconv.FormatUint(r.RequirementID, 10)
			if r.RequirementID == 0 {
				lbl = "非单需求会话"
			} else {
				lbl = "需求 #" + k
			}
		default:
			k = r.ModelName
			lbl = r.ModelName
		}
		it, ok := agg[k]
		if !ok {
			it = &dimItem{Key: k, Label: lbl}
			agg[k] = it
		}
		cw := r.CacheWrite5m + r.CacheWrite1h
		it.InputTokens += r.InputTokens
		it.OutputTokens += r.OutputTokens
		it.CacheRead += r.CacheRead
		it.CacheWrite += cw
		it.TotalTokens += r.InputTokens + r.OutputTokens + r.CacheRead + cw
		it.CostCNY += r.CostCNY
		it.Records++
	}
	out := make([]dimItem, 0, len(agg))
	for _, v := range agg {
		v.CostCNY = math.Round(v.CostCNY*10000) / 10000
		if denom := v.InputTokens + v.CacheRead; denom > 0 {
			v.CacheHitPct = math.Round(float64(v.CacheRead)*1000/float64(denom)) / 10
		}
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CostCNY != out[j].CostCNY {
			return out[i].CostCNY > out[j].CostCNY
		}
		return out[i].TotalTokens > out[j].TotalTokens
	})
	httpx.OK(c, gin.H{"dim": dim, "items": out})
}

func (h *Handler) listPlanLimits(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.AgentPlanQuota
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("window5h_pct DESC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) upsertPlanLimit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req model.AgentPlanQuota
	if err := c.ShouldBindJSON(&req); err != nil || req.AgentID == "" {
		httpx.BadRequest(c, "agent_id 必填")
		return
	}
	if req.AccountEmail == "" {
		req.AccountEmail = req.AgentID + "@local"
	}
	var existing model.AgentPlanQuota
	if err := h.db.Where("agent_id = ? AND account_email = ?", req.AgentID, req.AccountEmail).First(&existing).Error; err != nil {
		existing = model.AgentPlanQuota{TenantID: p.User.TenantID, AgentID: req.AgentID, AccountEmail: req.AccountEmail}
	}
	if req.PlanTier != "" {
		existing.PlanTier = req.PlanTier
	}
	existing.Window5hPct = req.Window5hPct
	existing.Window7dPct = req.Window7dPct
	existing.ExtraUsageEnabled = req.ExtraUsageEnabled
	existing.LoginExpired = req.LoginExpired
	existing.UpdatedAt = time.Now()
	_ = h.db.Save(&existing).Error
	httpx.OK(c, existing)
}

func (h *Handler) getAPIPrefer(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pol := h.loadPolicy(p.User.TenantID)
	// Evaluate live hysteresis state against max 5h quota across nodes
	var maxPct float64
	h.db.Model(&model.AgentPlanQuota{}).Where("tenant_id = ?", p.User.TenantID).Select("COALESCE(MAX(window5h_pct), 0)").Scan(&maxPct)
	if pol.ForceAPI || (pol.Enabled && maxPct >= float64(pol.EnterThreshold)) {
		pol.ActiveNow = true
	} else if maxPct <= float64(pol.ExitThreshold) {
		pol.ActiveNow = false
	}
	httpx.OK(c, gin.H{"policy": pol, "max_5h_pct": maxPct})
}

func (h *Handler) setAPIPrefer(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var pol APIPreferPolicy
	if err := c.ShouldBindJSON(&pol); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if pol.EnterThreshold <= 0 {
		pol.EnterThreshold = 92
	}
	if pol.ExitThreshold <= 0 || pol.ExitThreshold >= pol.EnterThreshold {
		pol.ExitThreshold = pol.EnterThreshold - 12
	}
	pol.UpdatedAt = time.Now().Format(time.RFC3339)
	raw, _ := json.Marshal(pol)
	_ = h.db.Save(&model.SystemSetting{
		Key:       SettingKeyAPIPrefer,
		TenantID:  p.User.TenantID,
		ValueJSON: string(raw),
		UpdatedBy: p.User.ID,
		UpdatedAt: time.Now(),
	}).Error
	h.audit.Record(c, "metering", "api_prefer_update", "更新优先 API 模式与滞回阈值配置", auth.SensitiveConfig)
	httpx.OK(c, pol)
}

func (h *Handler) loadPolicy(tenantID uint64) APIPreferPolicy {
	var ss model.SystemSetting
	if err := h.db.Where("tenant_id = ? AND key = ?", tenantID, SettingKeyAPIPrefer).First(&ss).Error; err == nil {
		var pol APIPreferPolicy
		if json.Unmarshal([]byte(ss.ValueJSON), &pol) == nil {
			return pol
		}
	}
	return APIPreferPolicy{
		Enabled:        true,
		ForceAPI:       false,
		EnterThreshold: 92,
		ExitThreshold:  80,
	}
}
