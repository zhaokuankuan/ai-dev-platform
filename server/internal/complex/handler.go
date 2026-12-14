package complex

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/term"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db      *gorm.DB
	termHub *term.Hub
	audit   *auth.AuditLogger
}

func NewHandler(db *gorm.DB, termHub *term.Hub, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, termHub: termHub, audit: audit}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	api.GET("/requirements/:id/complex-progress", h.getProgress)
	api.PUT("/requirements/:id/complex-config", h.updateConfig)
	api.POST("/requirements/:id/complex-plan", h.submitPlan)
	api.POST("/requirements/:id/complex-module-available", h.markModuleAvailable)
	api.POST("/requirements/:id/complex-handoff", h.submitHandoff)
	api.POST("/requirements/:id/complex-supplement-route", h.routeSupplement)
	api.POST("/requirements/:id/complex-start-closing", h.startClosing)
}

func (h *Handler) ensureConfig(tenantID, reqID uint64) *model.ComplexConfig {
	var cfg model.ComplexConfig
	if err := h.db.Where("requirement_id = ?", reqID).First(&cfg).Error; err != nil {
		cfg = model.ComplexConfig{
			TenantID:           tenantID,
			RequirementID:      reqID,
			ContextLimitPct:    80,
			MaxParallelLanes:   3,
			MaxSubagents:       5,
			MaxSegments:        10,
			BranchStrategy:     0,
			CloseSessionOnDone: true,
			PhaseStatus:        "none",
		}
		_ = h.db.Create(&cfg).Error
	}
	return &cfg
}

func (h *Handler) getProgress(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cfg := h.ensureConfig(p.User.TenantID, reqID)

	var mods []model.RequirementModule
	_ = h.db.Where("requirement_id = ?", reqID).Order("sort ASC, id ASC").Find(&mods).Error
	readyMap := map[uint64]bool{}
	for i := range mods {
		mods[i].DependsOn = auth.DecodeUint64Slice(mods[i].DependsOnJSON)
		if mods[i].DownstreamReady || mods[i].Progress >= 100 {
			readyMap[mods[i].ID] = true
		}
	}

	type modView struct {
		model.RequirementModule
		BlockedBy []uint64 `json:"blocked_by"`
		Runnable  bool     `json:"runnable"`
	}
	views := make([]modView, 0, len(mods))
	for _, m := range mods {
		var blocked []uint64
		for _, dep := range m.DependsOn {
			if !readyMap[dep] {
				blocked = append(blocked, dep)
			}
		}
		views = append(views, modView{
			RequirementModule: m,
			BlockedBy:         blocked,
			Runnable:          len(blocked) == 0 && m.Progress < 100,
		})
	}

	var handoffs []model.ComplexHandoff
	_ = h.db.Where("requirement_id = ?", reqID).Order("id DESC").Find(&handoffs).Error
	type handoffView struct {
		model.ComplexHandoff
		Completed []string `json:"completed"`
		Todo      []string `json:"todo"`
	}
	hfViews := make([]handoffView, 0, len(handoffs))
	for _, hf := range handoffs {
		var comp, todo []string
		_ = json.Unmarshal([]byte(hf.CompletedJSON), &comp)
		_ = json.Unmarshal([]byte(hf.TodoJSON), &todo)
		if comp == nil {
			comp = []string{}
		}
		if todo == nil {
			todo = []string{}
		}
		hfViews = append(hfViews, handoffView{ComplexHandoff: hf, Completed: comp, Todo: todo})
	}

	var runs []model.WorkflowRun
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, reqID).Order("id DESC").Limit(20).Find(&runs).Error
	var bypassReqs []model.BypassAuthRequest
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, reqID).Order("id DESC").Limit(10).Find(&bypassReqs).Error

	httpx.OK(c, gin.H{
		"config":          cfg,
		"modules":         views,
		"handoffs":        hfViews,
		"runs":            runs,
		"bypass_requests": bypassReqs,
	})
}

func (h *Handler) updateConfig(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cfg := h.ensureConfig(p.User.TenantID, reqID)
	var req struct {
		ContextLimitPct    *int    `json:"context_limit_pct"`
		MaxParallelLanes   *int    `json:"max_parallel_lanes"`
		MaxSubagents       *int    `json:"max_subagents"`
		MaxSegments        *int    `json:"max_segments"`
		BranchStrategy     *int    `json:"branch_strategy"`
		CloseSessionOnDone *bool   `json:"close_session_on_done"`
		PhaseStatus        *string `json:"phase_status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if req.ContextLimitPct != nil && *req.ContextLimitPct > 0 {
		cfg.ContextLimitPct = *req.ContextLimitPct
	}
	if req.MaxParallelLanes != nil && *req.MaxParallelLanes > 0 {
		cfg.MaxParallelLanes = *req.MaxParallelLanes
	}
	if req.MaxSubagents != nil && *req.MaxSubagents > 0 {
		cfg.MaxSubagents = *req.MaxSubagents
	}
	if req.MaxSegments != nil && *req.MaxSegments > 0 {
		cfg.MaxSegments = *req.MaxSegments
	}
	if req.BranchStrategy != nil {
		cfg.BranchStrategy = *req.BranchStrategy
	}
	if req.CloseSessionOnDone != nil {
		cfg.CloseSessionOnDone = *req.CloseSessionOnDone
	}
	if req.PhaseStatus != nil && *req.PhaseStatus != "" {
		cfg.PhaseStatus = *req.PhaseStatus
	}
	_ = h.db.Save(cfg).Error
	httpx.OK(c, cfg)
}

func (h *Handler) submitPlan(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var r model.Requirement
	if err := h.db.First(&r, reqID).Error; err != nil {
		httpx.NotFound(c, "需求不存在")
		return
	}
	var body struct {
		AgentID string `json:"agent_id"`
		Modules []struct {
			Name          string   `json:"name"`
			Description   string   `json:"description"`
			DependsOnIdx  []int    `json:"depends_on_idx"` // 0-based indices into Modules
			DependsOnIDs  []uint64 `json:"depends_on"`
			LaneNo        int      `json:"lane_no"`
			BillingPoints float64  `json:"billing_points"`
			EstimatedDays float64  `json:"estimated_days"`
		} `json:"modules" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Modules) == 0 {
		httpx.BadRequest(c, "请提供至少 1 个并行子模块")
		return
	}

	// Replace existing modules cleanly
	_ = h.db.Where("requirement_id = ?", reqID).Delete(&model.RequirementModule{}).Error
	created := make([]model.RequirementModule, len(body.Modules))
	for i, m := range body.Modules {
		lane := m.LaneNo
		if lane <= 0 {
			lane = i + 1
		}
		wtPath := fmt.Sprintf(".worktrees/req-%d-lane-%d", reqID, lane)
		rec := model.RequirementModule{
			TenantID:      p.User.TenantID,
			RequirementID: reqID,
			Name:          strings.TrimSpace(m.Name),
			Description:   m.Description,
			Sort:          i + 1,
			BillingPoints: m.BillingPoints,
			EstimatedDays: m.EstimatedDays,
			DependsOnJSON: "[]",
			LaneNo:        lane,
			WorktreePath:  wtPath,
		}
		_ = h.db.Create(&rec).Error
		created[i] = rec
	}
	// Resolve index-based dependencies to real DB IDs & check no self-cycle
	for i, m := range body.Modules {
		deps := append([]uint64{}, m.DependsOnIDs...)
		for _, idx := range m.DependsOnIdx {
			if idx >= 0 && idx < len(created) && idx != i {
				deps = append(deps, created[idx].ID)
			}
		}
		created[i].DependsOn = deps
		created[i].DependsOnJSON = auth.EncodeUint64Slice(deps)
		_ = h.db.Model(&created[i]).Update("depends_on_json", created[i].DependsOnJSON).Error
	}

	// Dispatch git worktree creation to online agent if provided
	worktreeNote := ""
	if body.AgentID != "" && h.termHub != nil && h.termHub.IsAgentOnline(body.AgentID) {
		var proj model.Project
		_ = h.db.First(&proj, r.ProjectID).Error
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		for _, mod := range created {
			_, _ = h.termHub.CallAgentRPC(ctx, body.AgentID, "worktree_create", "", map[string]any{
				"repo_dir":      proj.LocalWorkdir,
				"worktree_path": mod.WorktreePath,
				"branch":        fmt.Sprintf("feat/req-%d-lane-%d", reqID, mod.LaneNo),
			})
		}
		worktreeNote = "已通知节点创建并行 git worktree"
	}

	cfg := h.ensureConfig(p.User.TenantID, reqID)
	cfg.PhaseStatus = "running"
	_ = h.db.Save(cfg).Error
	_ = h.db.Model(&r).Update("exec_mode", model.ExecModeParallel).Error

	httpx.OK(c, gin.H{"config": cfg, "modules": created, "worktree_note": worktreeNote})
}

func (h *Handler) markModuleAvailable(c *gin.Context) {
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		ModuleID        uint64 `json:"module_id" binding:"required"`
		DownstreamReady bool   `json:"downstream_ready"`
		Progress        *int   `json:"progress"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	var mod model.RequirementModule
	if err := h.db.Where("id = ? AND requirement_id = ?", body.ModuleID, reqID).First(&mod).Error; err != nil {
		httpx.NotFound(c, "模块不存在")
		return
	}
	mod.DownstreamReady = body.DownstreamReady
	if body.Progress != nil {
		mod.Progress = *body.Progress
	}
	_ = h.db.Save(&mod).Error
	httpx.OK(c, mod)
}

func (h *Handler) submitHandoff(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		LaneNo     int      `json:"lane_no"`
		SegmentNo  int      `json:"segment_no"`
		Reason     string   `json:"reason"`
		Summary    string   `json:"summary" binding:"required"`
		Completed  []string `json:"completed"`
		Todo       []string `json:"todo"`
		NextStep   string   `json:"next_step"`
		BranchName string   `json:"branch_name"`
		CommitSHA  string   `json:"commit_sha"`
		ContextPct int      `json:"context_pct"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "请填写本段交接总结")
		return
	}
	if body.LaneNo <= 0 {
		body.LaneNo = 1
	}
	if body.SegmentNo <= 0 {
		var cnt int64
		h.db.Model(&model.ComplexHandoff{}).Where("requirement_id = ? AND lane_no = ?", reqID, body.LaneNo).Count(&cnt)
		body.SegmentNo = int(cnt) + 1
	}
	if body.Reason == "" {
		body.Reason = "context_limit"
	}
	compB, _ := json.Marshal(body.Completed)
	todoB, _ := json.Marshal(body.Todo)
	hf := &model.ComplexHandoff{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		LaneNo:        body.LaneNo,
		SegmentNo:     body.SegmentNo,
		Reason:        body.Reason,
		Summary:       body.Summary,
		CompletedJSON: string(compB),
		TodoJSON:      string(todoB),
		NextStep:      body.NextStep,
		BranchName:    body.BranchName,
		CommitSHA:     body.CommitSHA,
		ContextPct:    body.ContextPct,
		CreatedByName: p.User.Nickname,
	}
	_ = h.db.Create(hf).Error
	httpx.OK(c, hf)
}

func (h *Handler) routeSupplement(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		LaneNo      int    `json:"lane_no" binding:"required"`
		Instruction string `json:"instruction" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "请指定目标泳道与定向指令")
		return
	}
	sp := &model.RequirementSupplement{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		ContentMD:     fmt.Sprintf("【定向路由 -> 泳道 #%d】%s", body.LaneNo, body.Instruction),
		CreatedBy:     p.User.ID,
		CreatedByName: p.User.Nickname,
		CreatedAt:     time.Now(),
	}
	_ = h.db.Create(sp).Error
	httpx.OK(c, sp)
}

func (h *Handler) startClosing(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cfg := h.ensureConfig(p.User.TenantID, reqID)
	cfg.PhaseStatus = "landing"
	_ = h.db.Save(cfg).Error

	var req model.Requirement
	_ = h.db.First(&req, reqID).Error
	var maxLane int
	h.db.Model(&model.WorkflowRun{}).Where("requirement_id = ?", reqID).Select("COALESCE(MAX(lane_no), 0)").Scan(&maxLane)
	closingLane := maxLane + 1
	now := time.Now()
	closingRun := &model.WorkflowRun{
		TenantID:      p.User.TenantID,
		WorkflowID:    0,
		RequirementID: reqID,
		ProjectID:     req.ProjectID,
		SessionName:   fmt.Sprintf("closing-r%d-l%d", reqID, closingLane),
		Status:        model.WfRunRunning,
		LaneNo:        closingLane,
		SegmentNo:     1,
		IsClosingLane: true,
		StartedAt:     &now,
	}
	_ = h.db.Create(closingRun).Error
	_ = h.db.Create(&model.RequirementLog{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		ProjectID:     req.ProjectID,
		Action:        "complex_closing",
		FromStatus:    req.Status,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("启动专属收口线（第 %d 线）：汇总各并行线成果、全量验证并合入主线", closingLane),
		CreatedBy:     p.User.ID,
		CreatedByName: p.User.Nickname,
		CreatedAt:     now,
	}).Error
	httpx.OK(c, gin.H{"config": cfg, "closing_run": closingRun, "message": fmt.Sprintf("已启动专属收口线（第 %d 线），进入合入收尾阶段", closingLane)})
}
