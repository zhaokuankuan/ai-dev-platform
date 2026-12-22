package workflow

import (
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
	svc     *Service
	termHub *term.Hub
	audit   *auth.AuditLogger
}

func NewHandler(db *gorm.DB, svc *Service, termHub *term.Hub, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, svc: svc, termHub: termHub, audit: audit}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	// Workflows CRUD & Revisions
	api.GET("/workflows", h.listWorkflows)
	api.POST("/workflows", auth.RequireGlobalPerm(auth.PermWorkflowManage), h.createWorkflow)
	api.PUT("/workflows/:id", auth.RequireGlobalPerm(auth.PermWorkflowManage), h.updateWorkflow)
	api.DELETE("/workflows/:id", auth.RequireGlobalPerm(auth.PermWorkflowManage), h.deleteWorkflow)
	api.GET("/workflows/:id/revisions", h.listRevisions)
	api.POST("/workflows/:id/revisions/:revId/restore", auth.RequireGlobalPerm(auth.PermWorkflowManage), h.restoreRevision)

	// Global Dev Kill-Switch & System Maintenance (Retention / Backup)
	api.GET("/workflow/dev-control", h.getDevControl)
	api.PUT("/workflow/dev-control", auth.RequireGlobalPerm(auth.PermWorkflowManage), h.setDevControl)
	api.GET("/system/maintenance/status", auth.RequireGlobalPerm(auth.PermSystemSettings), h.getMaintenanceStatus)
	api.POST("/system/maintenance/run", auth.RequireGlobalPerm(auth.PermSystemSettings), h.runMaintenanceNow)

	// Workflow Runs
	api.GET("/workflow-runs", h.listRuns)
	api.GET("/requirements/:id/workflow-runs", h.listReqRuns)
	api.POST("/requirements/:id/workflow-start", h.startReqWorkflow)
	api.POST("/workflow-runs/:id/reset", h.resetRun)
	api.POST("/workflow-runs/:id/force-start", h.forceStartRun)
	api.POST("/workflow-runs/:id/block", h.reportBlock)
	api.POST("/workflow-runs/:id/complete", h.completeRun)

	// Requirement Takeover & Bypass Session
	api.GET("/requirements/:id/takeovers", h.listTakeovers)
	api.POST("/requirements/:id/takeover", h.startTakeover)
	api.POST("/requirements/:id/takeover/release", h.releaseTakeover)
	api.POST("/requirements/:id/takeover/escalate", h.escalateTakeover)

	// Bypass Auth Expansion Requests
	api.GET("/bypass-auth-requests", h.listBypassRequests)
	api.POST("/bypass-auth-requests", h.createBypassRequest)
	api.POST("/bypass-auth-requests/:id/decide", h.decideBypassRequest)

	// M5: Git Diff/Commit, Test Reports, Multi-Env Deploy, Templates
	h.registerDeliveryRoutes(api)
}

func (h *Handler) listWorkflows(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.Workflow
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("is_default DESC, id ASC").Find(&items).Error
	for i := range items {
		if items[i].CLITool == "" {
			items[i].CLITool = DetectCLITool(items[i].LaunchCmd)
		}
	}
	httpx.OK(c, gin.H{
		"items":        items,
		"allowed_vars": allowedVarsList(),
		"cli_presets": map[string]string{
			"agy":    DefaultLaunchCmdForTool("agy"),
			"codex":  DefaultLaunchCmdForTool("codex"),
			"claude": DefaultLaunchCmdForTool("claude"),
		},
	})
}

func allowedVarsList() []string {
	out := make([]string, 0, len(allowedTemplateVars))
	for k := range allowedTemplateVars {
		out = append(out, k)
	}
	return out
}

func (h *Handler) createWorkflow(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req model.Workflow
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "工作流名称必填")
		return
	}
	if bad := ValidateTemplateVars(req.PromptTemplate); len(bad) > 0 {
		httpx.BadRequest(c, "提示词模板包含未支持的占位符: "+strings.Join(bad, ", "))
		return
	}
	req.ID = 0
	req.TenantID = p.User.TenantID
	if req.Kind == "" {
		req.Kind = "general"
	}
	if req.CLITool == "" {
		req.CLITool = DetectCLITool(req.LaunchCmd)
	}
	if strings.TrimSpace(req.LaunchCmd) == "" && (req.CLITool == "agy" || req.CLITool == "codex" || req.CLITool == "claude") {
		req.LaunchCmd = DefaultLaunchCmdForTool(req.CLITool)
	}
	if req.BatchSize <= 0 {
		req.BatchSize = 1
	}
	if req.IsDefault {
		req.Enabled = true
	}
	req.Version = 1
	if err := h.db.Create(&req).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	if req.IsDefault {
		_ = h.db.Model(&model.Workflow{}).
			Where("tenant_id = ? AND kind = ? AND id != ?", p.User.TenantID, req.Kind, req.ID).
			Update("is_default", false).Error
	}
	_ = h.db.Create(&model.WorkflowRevision{
		TenantID:       p.User.TenantID,
		WorkflowID:     req.ID,
		Version:        1,
		PromptTemplate: req.PromptTemplate,
		ChangedByName:  p.User.Nickname,
		Note:           "创建初始版本",
	}).Error
	h.audit.Record(c, "workflow", "create", "创建工作流 "+req.Name, "")
	httpx.OK(c, req)
}

func (h *Handler) updateWorkflow(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var wf model.Workflow
	if err := h.db.First(&wf, id).Error; err != nil {
		httpx.NotFound(c, "工作流不存在")
		return
	}
	var req struct {
		Name           *string `json:"name"`
		Kind           *string `json:"kind"`
		Description    *string `json:"description"`
		TriggerStatus  *int    `json:"trigger_status"`
		RepeatTrigger  *bool   `json:"repeat_trigger"`
		BatchSize      *int    `json:"batch_size"`
		LaunchCmd      *string `json:"launch_cmd"`
		ReadyPattern   *string `json:"ready_pattern"`
		PromptTemplate *string `json:"prompt_template"`
		CLITool        *string `json:"cli_tool"`
		ChannelID      *uint64 `json:"channel_id"`
		ModelName      *string `json:"model_name"`
		Effort         *string `json:"effort"`
		DestroyOnDone       *bool   `json:"destroy_on_done"`
		RequirePlanApproval *bool   `json:"require_plan_approval"`
		Enabled             *bool   `json:"enabled"`
		IsDefault      *bool   `json:"is_default"`
		Note           string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	promptChanged := false
	if req.PromptTemplate != nil && *req.PromptTemplate != wf.PromptTemplate {
		if bad := ValidateTemplateVars(*req.PromptTemplate); len(bad) > 0 {
			httpx.BadRequest(c, "未知占位符: "+strings.Join(bad, ", "))
			return
		}
		wf.PromptTemplate = *req.PromptTemplate
		promptChanged = true
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		wf.Name = strings.TrimSpace(*req.Name)
	}
	if req.Kind != nil && *req.Kind != "" {
		wf.Kind = *req.Kind
	}
	if req.Description != nil {
		wf.Description = *req.Description
	}
	if req.TriggerStatus != nil {
		wf.TriggerStatus = *req.TriggerStatus
	}
	if req.RepeatTrigger != nil {
		wf.RepeatTrigger = *req.RepeatTrigger
	}
	if req.BatchSize != nil && *req.BatchSize > 0 {
		wf.BatchSize = *req.BatchSize
	}
	if req.LaunchCmd != nil {
		wf.LaunchCmd = *req.LaunchCmd
	}
	if req.ReadyPattern != nil {
		wf.ReadyPattern = *req.ReadyPattern
	}
	if req.CLITool != nil && strings.TrimSpace(*req.CLITool) != "" {
		wf.CLITool = strings.TrimSpace(*req.CLITool)
	}
	if req.ChannelID != nil {
		wf.ChannelID = *req.ChannelID
	}
	if req.ModelName != nil {
		wf.ModelName = strings.TrimSpace(*req.ModelName)
	}
	if req.Effort != nil {
		wf.Effort = strings.TrimSpace(*req.Effort)
	}
	if req.DestroyOnDone != nil {
		wf.DestroyOnDone = *req.DestroyOnDone
	}
	if req.RequirePlanApproval != nil {
		wf.RequirePlanApproval = *req.RequirePlanApproval
	}
	if req.Enabled != nil {
		wf.Enabled = *req.Enabled
	}
	if req.IsDefault != nil {
		wf.IsDefault = *req.IsDefault
		if wf.IsDefault {
			wf.Enabled = true
		}
	}
	if promptChanged {
		wf.Version++
	}
	_ = h.db.Save(&wf).Error
	if wf.IsDefault {
		_ = h.db.Model(&model.Workflow{}).
			Where("tenant_id = ? AND kind = ? AND id != ?", wf.TenantID, wf.Kind, wf.ID).
			Update("is_default", false).Error
	}
	if req.IsDefault != nil && *req.IsDefault {
		h.audit.Record(c, "workflow", "set_default", fmt.Sprintf("设置 %s 类别默认工作流：%s (#%d)", wf.Kind, wf.Name, wf.ID), "")
	}
	if promptChanged {
		_ = h.db.Create(&model.WorkflowRevision{
			TenantID:       p.User.TenantID,
			WorkflowID:     wf.ID,
			Version:        wf.Version,
			PromptTemplate: wf.PromptTemplate,
			ChangedByName:  p.User.Nickname,
			Note:           fallbackStr(req.Note, "更新提示词模板"),
		}).Error
	}
	httpx.OK(c, wf)
}

func (h *Handler) deleteWorkflow(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.Workflow{}, id).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) listRevisions(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var revs []model.WorkflowRevision
	_ = h.db.Where("workflow_id = ?", id).Order("version DESC").Find(&revs).Error
	httpx.OK(c, gin.H{"items": revs})
}

func (h *Handler) restoreRevision(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	revID, _ := strconv.ParseUint(c.Param("revId"), 10, 64)
	var wf model.Workflow
	var rev model.WorkflowRevision
	if err := h.db.First(&wf, id).Error; err != nil {
		httpx.NotFound(c, "工作流不存在")
		return
	}
	if err := h.db.First(&rev, revID).Error; err != nil || rev.WorkflowID != wf.ID {
		httpx.NotFound(c, "修订版本不存在")
		return
	}
	wf.PromptTemplate = rev.PromptTemplate
	wf.Version++
	_ = h.db.Save(&wf).Error
	_ = h.db.Create(&model.WorkflowRevision{
		TenantID:       p.User.TenantID,
		WorkflowID:     wf.ID,
		Version:        wf.Version,
		PromptTemplate: wf.PromptTemplate,
		ChangedByName:  p.User.Nickname,
		Note:           fmt.Sprintf("回滚至 v%d", rev.Version),
	}).Error
	httpx.OK(c, wf)
}

// ==================== Global Dev Control ====================

func (h *Handler) getDevControl(c *gin.Context) {
	p := auth.MustPrincipal(c)
	httpx.OK(c, h.svc.GetDevControl(p.User.TenantID))
}

func (h *Handler) setDevControl(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Mode   string `json:"mode" binding:"required"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请提供模式 enabled/draining/forced_off")
		return
	}
	st, err := h.svc.SetDevControl(p.User.TenantID, p.User.ID, p.User.Nickname, req.Mode, req.Reason)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "workflow", "dev_control", fmt.Sprintf("切换全局开发总闸为 %s (%s)", st.Mode, st.Reason), auth.SensitiveConfig)
	httpx.OK(c, st)
}

// ==================== Workflow Runs ====================

func (h *Handler) enrichRuns(runs []model.WorkflowRun) {
	if len(runs) == 0 {
		return
	}
	wfIDs, projIDs, reqIDs := make([]uint64, 0), make([]uint64, 0), make([]uint64, 0)
	wfSet, projSet, reqSet := map[uint64]bool{}, map[uint64]bool{}, map[uint64]bool{}
	for _, r := range runs {
		if r.WorkflowID > 0 && !wfSet[r.WorkflowID] {
			wfSet[r.WorkflowID] = true
			wfIDs = append(wfIDs, r.WorkflowID)
		}
		if r.ProjectID > 0 && !projSet[r.ProjectID] {
			projSet[r.ProjectID] = true
			projIDs = append(projIDs, r.ProjectID)
		}
		if r.RequirementID > 0 && !reqSet[r.RequirementID] {
			reqSet[r.RequirementID] = true
			reqIDs = append(reqIDs, r.RequirementID)
		}
	}
	wfNames := map[uint64]string{}
	if len(wfIDs) > 0 {
		var wfs []model.Workflow
		_ = h.db.Select("id, name").Where("id IN ?", wfIDs).Find(&wfs).Error
		for _, w := range wfs {
			wfNames[w.ID] = w.Name
		}
	}
	projNames := map[uint64]string{}
	if len(projIDs) > 0 {
		var projs []model.Project
		_ = h.db.Select("id, name").Where("id IN ?", projIDs).Find(&projs).Error
		for _, p := range projs {
			projNames[p.ID] = p.Name
		}
	}
	reqTitles := map[uint64]string{}
	if len(reqIDs) > 0 {
		var reqs []model.Requirement
		_ = h.db.Select("id, title").Where("id IN ?", reqIDs).Find(&reqs).Error
		for _, rq := range reqs {
			reqTitles[rq.ID] = rq.Title
		}
	}
	for i := range runs {
		runs[i].WorkflowName = wfNames[runs[i].WorkflowID]
		runs[i].ProjectName = projNames[runs[i].ProjectID]
		runs[i].RequirementTitle = reqTitles[runs[i].RequirementID]
	}
}

func (h *Handler) listRuns(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var runs []model.WorkflowRun
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("id DESC").Limit(100).Find(&runs).Error
	h.enrichRuns(runs)
	httpx.OK(c, gin.H{"items": runs})
}

func (h *Handler) listReqRuns(c *gin.Context) {
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var runs []model.WorkflowRun
	_ = h.db.Where("requirement_id = ?", reqID).Order("id DESC").Find(&runs).Error
	h.enrichRuns(runs)
	httpx.OK(c, gin.H{"items": runs})
}

func (h *Handler) startReqWorkflow(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req struct {
		WorkflowID uint64 `json:"workflow_id"`
		AgentID    string `json:"agent_id"`
		LaneNo     int    `json:"lane_no"`
	}
	_ = c.ShouldBindJSON(&req)
	run, prompt, err := h.svc.StartRun(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, req.WorkflowID, req.AgentID, req.LaneNo)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "workflow", "run_start", fmt.Sprintf("启动需求 #%d 工作流 Run #%d", reqID, run.ID), "")
	httpx.OK(c, gin.H{"run": run, "rendered_prompt": prompt})
}

func (h *Handler) forceStartRun(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	run, prompt, err := h.svc.ForceStartQueuedRun(p.User.TenantID, p.User.ID, p.User.Nickname, id)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "workflow", "run_force_start", fmt.Sprintf("强制跳过排队启动工作流 Run #%d -> 新 Run #%d", id, run.ID), "")
	httpx.OK(c, gin.H{"run": run, "rendered_prompt": prompt})
}

func (h *Handler) resetRun(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var run model.WorkflowRun
	if err := h.db.First(&run, id).Error; err != nil {
		httpx.NotFound(c, "运行记录不存在")
		return
	}
	now := time.Now()
	run.Status = model.WfRunReset
	run.EndedAt = &now
	_ = h.db.Save(&run).Error
	_ = h.db.Model(&model.Requirement{}).Where("id = ?", run.RequirementID).Update("ai_locked", false).Error
	if run.TempMCPKeyID > 0 {
		_ = h.db.Model(&model.MCPKey{}).Where("id = ?", run.TempMCPKeyID).Update("enabled", false).Error
	}
	if run.AgentID != "" && run.SessionName != "" && h.termHub != nil {
		h.termHub.CloseSession(run.AgentID, run.SessionName, fmt.Sprintf("工作流 Run #%d 已重置，关闭终端会话", run.ID))
	}
	if h.svc != nil {
		go h.svc.DispatchNextQueued(run.TenantID, run.ProjectID)
	}
	httpx.OK(c, run)
}

func (h *Handler) reportBlock(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var run model.WorkflowRun
	if err := h.db.First(&run, id).Error; err != nil {
		httpx.NotFound(c, "运行记录不存在")
		return
	}
	var req struct {
		BlockKind int    `json:"block_kind"` // 1 auth, 2 env, 3 defect
		Reason    string `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请说明阻塞原因")
		return
	}
	run.Status = model.WfRunAttention
	run.BlockKind = req.BlockKind
	run.BlockReason = req.Reason
	_ = h.db.Save(&run).Error
	_ = h.db.Model(&model.Requirement{}).Where("id = ?", run.RequirementID).Update("ai_locked", false).Error
	if h.svc != nil {
		go h.svc.DispatchNextQueued(run.TenantID, run.ProjectID)
	}
	httpx.OK(c, run)
}

func (h *Handler) completeRun(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var run model.WorkflowRun
	if err := h.db.First(&run, id).Error; err != nil {
		httpx.NotFound(c, "运行记录不存在")
		return
	}
	now := time.Now()
	run.Status = model.WfRunCompleted
	run.EndedAt = &now
	_ = h.db.Save(&run).Error
	if run.TempMCPKeyID > 0 {
		_ = h.db.Model(&model.MCPKey{}).Where("id = ?", run.TempMCPKeyID).Update("enabled", false).Error
	}

	var req model.Requirement
	if err := h.db.First(&req, run.RequirementID).Error; err == nil {
		fromStatus := req.Status
		req.AILocked = false
		if req.Status == model.ReqStatusInDev {
			var proj model.Project
			_ = h.db.First(&proj, req.ProjectID).Error
			req.Progress = 100
			if proj.EnableReleaseStage {
				req.Status = model.ReqStatusPendingRelease
			} else {
				req.Status = model.ReqStatusTesting
			}
			req.StatusChangedAt = now
			req.DevDoneAt = &now
			_ = h.db.Save(&req).Error
			_ = h.db.Create(&model.RequirementLog{
				TenantID:      run.TenantID,
				RequirementID: req.ID,
				ProjectID:     req.ProjectID,
				Action:        "workflow_complete",
				FromStatus:    fromStatus,
				ToStatus:      req.Status,
				Note:          fmt.Sprintf("人工完结工作流 Run #%d，进度置为 100%% 并自动流转", run.ID),
				CreatedBy:     p.User.ID,
				CreatedByName: p.User.Nickname,
				CreatedAt:     now,
			}).Error
			if req.Status == model.ReqStatusTesting && h.svc != nil {
				_, _ = h.svc.AutoDeployTestEnvIfEnabled(run.TenantID, p.User.ID, p.User.Nickname, req.ID, fmt.Sprintf("工作流 Run #%d 完结进入待测试", run.ID))
			}
			if model.IsPrereqSatisfiedStatus(req.Status) && h.svc != nil {
				go h.svc.WakeDownstreamRequirements(run.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
			}
		} else {
			_ = h.db.Model(&model.Requirement{}).Where("id = ?", req.ID).Update("ai_locked", false).Error
		}
	}
	if h.svc != nil {
		h.svc.CloseRunSessionIfDestroyOnDone(&run, 0)
		go h.svc.DispatchNextQueued(run.TenantID, run.ProjectID)
	}
	httpx.OK(c, run)
}

// ==================== Takeover & Bypass ====================

func (h *Handler) listTakeovers(c *gin.Context) {
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.RequirementTakeover
	_ = h.db.Where("requirement_id = ?", reqID).Order("id DESC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) startTakeover(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var reqObj model.Requirement
	if err := h.db.First(&reqObj, reqID).Error; err != nil {
		httpx.NotFound(c, "需求不存在")
		return
	}
	var body struct {
		Kind    string `json:"kind"` // human | bypass
		Reason  string `json:"reason"`
		AgentID string `json:"agent_id"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.Kind != "bypass" {
		body.Kind = "human"
	}

	// Close any existing active takeover
	now := time.Now()
	_ = h.db.Model(&model.RequirementTakeover{}).Where("requirement_id = ? AND active = ?", reqID, true).Updates(map[string]any{
		"active": false, "ended_at": &now, "released_mode": "superseded",
	}).Error

	// Pause active workflow runs
	_ = h.db.Model(&model.WorkflowRun{}).
		Where("requirement_id = ? AND status IN ?", reqID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
		Updates(map[string]any{"status": model.WfRunAttention, "block_reason": "已由人工/旁路接管暂停"}).Error

	_ = h.db.Model(&reqObj).Update("ai_locked", false).Error

	sessName := ""
	agentID := strings.TrimSpace(body.AgentID)
	var bypassKeyPlain string
	if body.Kind == "bypass" {
		if agentID != "" && !p.IsSystemAdmin && !h.svc.IsAgentOwnedBy(p.User.TenantID, p.User.ID, agentID) {
			httpx.Forbidden(c, "只能选择自己名下的执行节点开启旁路会话")
			return
		}
		var proj model.Project
		_ = h.db.First(&proj, reqObj.ProjectID).Error
		bypassWorkdir := proj.LocalWorkdir
		sessName = fmt.Sprintf("bypass-r%d-%d", reqID, now.Unix()%10000)
		if agentID == "" {
			if target, _, err := h.svc.ResolveOnlineTargetForUser(p.User.TenantID, p.User.ID, &proj, &reqObj, "", ""); err == nil && target.AgentID != "" {
				agentID = target.AgentID
				if strings.TrimSpace(target.Workdir) != "" {
					bypassWorkdir = target.Workdir
				}
			}
		} else {
			t := h.svc.ResolveWorkspaceForUser(p.User.TenantID, p.User.ID, &proj, &reqObj, agentID)
			if strings.TrimSpace(t.Workdir) != "" {
				bypassWorkdir = t.Workdir
			}
		}
		_, plain, _ := h.svc.IssueTempMCPKey(p.User.TenantID, p.User.ID, reqID, reqObj.ProjectID, "bypass_temp", sessName, 6*time.Hour)
		bypassKeyPlain = plain
		if agentID != "" && h.termHub != nil {
			_, _ = h.termHub.EnsureSession(p.User.TenantID, p.User.ID, reqObj.ProjectID, reqID, agentID, sessName, bypassWorkdir, "", map[string]string{
				"AIDEV_MCP_KEY": plain,
				"AIDEV_BYPASS":  "1",
			})
		}
	}

	tk := &model.RequirementTakeover{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		Kind:          body.Kind,
		OwnerID:       p.User.ID,
		OwnerName:     p.User.Nickname,
		Reason:        body.Reason,
		AgentID:       agentID,
		SessionName:   sessName,
		Active:        true,
		StartedAt:     now,
	}
	_ = h.db.Create(tk).Error

	_ = h.db.Create(&model.RequirementLog{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		ProjectID:     reqObj.ProjectID,
		Action:        "takeover_" + body.Kind,
		FromStatus:    reqObj.Status,
		ToStatus:      reqObj.Status,
		Note:          fmt.Sprintf("%s 发起%s接管：%s", p.User.Nickname, map[string]string{"human": "人工", "bypass": "旁路会话"}[body.Kind], body.Reason),
		CreatedBy:     p.User.ID,
		CreatedByName: p.User.Nickname,
		CreatedAt:     now,
	}).Error

	h.audit.Record(c, "workflow", "takeover", fmt.Sprintf("需求 #%d 开启 %s 接管", reqID, body.Kind), "")
	httpx.OK(c, gin.H{"takeover": tk, "bypass_mcp_key": bypassKeyPlain})
}

func (h *Handler) releaseTakeover(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Mode string `json:"mode"` // resume | restart | keep_paused
	}
	_ = c.ShouldBindJSON(&body)
	if body.Mode == "" {
		body.Mode = "resume"
	}
	var tk model.RequirementTakeover
	if err := h.db.Where("requirement_id = ? AND active = ?", reqID, true).Order("id DESC").First(&tk).Error; err != nil {
		httpx.NotFound(c, "当前需求没有生效中的接管")
		return
	}
	now := time.Now()
	tk.Active = false
	tk.ReleasedMode = body.Mode
	tk.EndedAt = &now
	_ = h.db.Save(&tk).Error

	// Revoke temporary bypass MCP keys for this requirement
	_ = h.db.Model(&model.MCPKey{}).Where("bound_req_id = ? AND key_type = ?", reqID, "bypass_temp").Update("enabled", false).Error
	if tk.AgentID != "" && tk.SessionName != "" && h.termHub != nil {
		_ = h.termHub.SendFireAndForget(tk.AgentID, "session_close", tk.SessionName, nil)
	}

	var restartedRun *model.WorkflowRun
	switch body.Mode {
	case "resume":
		_ = h.db.Model(&model.WorkflowRun{}).Where("requirement_id = ? AND status = ?", reqID, model.WfRunAttention).Update("status", model.WfRunRunning).Error
		_ = h.db.Model(&model.Requirement{}).Where("id = ?", reqID).Update("ai_locked", true).Error
	case "restart":
		restartedRun, _, _ = h.svc.StartRun(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, 0, "", 1)
	}
	httpx.OK(c, gin.H{"takeover": tk, "restarted_run": restartedRun})
}

func (h *Handler) escalateTakeover(c *gin.Context) {
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Note string `json:"note" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "请填写升级交接说明")
		return
	}
	var tk model.RequirementTakeover
	if err := h.db.Where("requirement_id = ? AND active = ?", reqID, true).Order("id DESC").First(&tk).Error; err != nil {
		httpx.NotFound(c, "当前没有生效中的接管")
		return
	}
	tk.Escalated = true
	tk.EscalateNote = body.Note
	_ = h.db.Save(&tk).Error
	httpx.OK(c, tk)
}

// ==================== Bypass Auth Expansion Requests ====================

func (h *Handler) listBypassRequests(c *gin.Context) {
	p := auth.MustPrincipal(c)
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	if st := c.Query("status"); st != "" {
		q = q.Where("status = ?", st)
	}
	var items []model.BypassAuthRequest
	_ = q.Order("id DESC").Limit(100).Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createBypassRequest(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		RequirementID uint64 `json:"requirement_id" binding:"required"`
		TakeoverID    uint64 `json:"takeover_id"`
		SessionName   string `json:"session_name"`
		Items         []struct {
			Key    string `json:"key"`
			Label  string `json:"label"`
			Reason string `json:"reason"`
		} `json:"items" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Items) == 0 {
		httpx.BadRequest(c, "请提供待申请的扩展权限项")
		return
	}
	var r model.Requirement
	_ = h.db.First(&r, req.RequirementID).Error
	b, _ := json.Marshal(req.Items)
	item := &model.BypassAuthRequest{
		TenantID:         p.User.TenantID,
		RequirementID:    req.RequirementID,
		ProjectID:        r.ProjectID,
		TakeoverID:       req.TakeoverID,
		SessionName:      req.SessionName,
		ItemsJSON:        string(b),
		Status:           "pending",
		ApprovedKeysJSON: "[]",
	}
	_ = h.db.Create(item).Error
	httpx.OK(c, item)
}

func (h *Handler) decideBypassRequest(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var item model.BypassAuthRequest
	if err := h.db.First(&item, id).Error; err != nil {
		httpx.NotFound(c, "授权申请不存在")
		return
	}
	var body struct {
		Decision     string   `json:"decision" binding:"required"` // approved | partial | rejected
		ApprovedKeys []string `json:"approved_keys"`
		Note         string   `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	now := time.Now()
	item.Status = body.Decision
	ak, _ := json.Marshal(body.ApprovedKeys)
	item.ApprovedKeysJSON = string(ak)
	item.DecisionNote = body.Note
	item.DecidedBy = p.User.ID
	item.DecidedAt = &now
	_ = h.db.Save(&item).Error

	// Push decision directly to active bypass PTY session if online
	if item.SessionName != "" && h.termHub != nil {
		var tk model.RequirementTakeover
		if err := h.db.Where("requirement_id = ? AND session_name = ?", item.RequirementID, item.SessionName).First(&tk).Error; err == nil && tk.AgentID != "" {
			msg := fmt.Sprintf("\n[旁路扩展授权结果] 状态=%s 已批准项=%v 备注=%s\r", item.Status, body.ApprovedKeys, body.Note)
			_ = h.termHub.SendPTYInput(item.TenantID, tk.AgentID, tk.SessionName, msg)
		}
	}

	// Auto-resume blocked workflow run upon approval
	var resumedRunID uint64
	if (item.Status == "approved" || item.Status == "partial") && item.RequirementID > 0 {
		var blockedRun model.WorkflowRun
		if err := h.db.Where("tenant_id = ? AND requirement_id = ? AND status = ?", item.TenantID, item.RequirementID, model.WfRunAttention).
			Order("id DESC").First(&blockedRun).Error; err == nil {
			blockedRun.Status = model.WfRunRunning
			blockedRun.BlockKind = 0
			blockedRun.BlockReason = ""
			_ = h.db.Save(&blockedRun).Error
			resumedRunID = blockedRun.ID
			_ = h.db.Create(&model.RequirementLog{
				TenantID:      item.TenantID,
				RequirementID: item.RequirementID,
				ProjectID:     item.ProjectID,
				Action:        "bypass_auth_resumed",
				Note:          fmt.Sprintf("%s 批准高危扩展授权 #%d，工作流运行 #%d 已自动解除挂起并继续执行", p.User.Nickname, item.ID, blockedRun.ID),
				CreatedBy:     p.User.ID,
				CreatedByName: p.User.Nickname,
				CreatedAt:     now,
			}).Error
		}
	}

	h.audit.Record(c, "workflow", "bypass_auth_decide", fmt.Sprintf("审批旁路授权 #%d -> %s", item.ID, item.Status), auth.SensitiveConfig)
	httpx.OK(c, gin.H{"request": item, "resumed_run_id": resumedRunID})
}

func (h *Handler) getMaintenanceStatus(c *gin.Context) {
	status := h.svc.GetMaintenanceStatus(h.svc.DBDriver, h.svc.DBDSN)
	httpx.OK(c, status)
}

func (h *Handler) runMaintenanceNow(c *gin.Context) {
	res := h.svc.RunRetentionAndBackup(time.Now(), h.svc.DBDriver, h.svc.DBDSN, true)
	h.audit.Record(c, "系统运维", "执行数据维护与备份", fmt.Sprintf("清理日志=%v 清理指标=%v 备份=%v", res["deleted_logs"], res["deleted_metrics"], res["backup_file"]), auth.SensitiveConfig)
	httpx.OK(c, res)
}
