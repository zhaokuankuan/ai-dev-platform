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
	"ai-dev-platform/server/internal/project"
	"github.com/gin-gonic/gin"
)

func (h *Handler) registerDeliveryRoutes(api *gin.RouterGroup) {
	// Item 1: Git Diff & Commit/Merge/Push (+ AI Auto-Resolve Conflict + Code Review Gate)
	api.GET("/requirements/:id/git-diff", h.getReqGitDiff)
	api.POST("/requirements/:id/git-commit", h.commitReqGit)
	api.POST("/requirements/:id/git-auto-merge", h.autoResolveReqMerge)
	api.GET("/requirements/:id/code-reviews", h.listCodeReviews)
	api.POST("/requirements/:id/code-reviews", h.createCodeReview)
	api.POST("/code-reviews/:reviewId/approve", h.approveCodeReview)
	api.POST("/code-reviews/:reviewId/request-changes", h.requestChangesCodeReview)

	// Batch 3: Plan Approval Gate & Project AI Memory Sync
	api.POST("/requirements/:id/plan/approve", h.approveReqPlan)
	api.POST("/requirements/:id/plan/reject", h.rejectReqPlan)
	api.POST("/projects/:id/memory/sync", h.syncProjectMemory)

	// Item 2: Test Env Failure -> Auto-Fix by AI
	api.POST("/requirements/:id/fix-test-error", h.fixTestError)

	// Item 4: Requirement Test Reports
	api.GET("/requirements/:id/test-reports", h.listTestReports)
	api.POST("/requirements/:id/test-reports", h.createTestReport)

	// Item 6: Multi-Environment & Deployment Pipeline
	api.GET("/projects/:id/environments", h.listProjectEnvs)
	api.POST("/projects/:id/environments", h.createProjectEnv)
	api.PUT("/projects/:id/environments/:envId", h.updateProjectEnv)
	api.DELETE("/projects/:id/environments/:envId", h.deleteProjectEnv)
	api.POST("/projects/:id/environments/:envId/deploy", h.deployProjectEnv)
	api.POST("/projects/:id/environments/:envId/rollback", h.rollbackProjectEnv)
	api.POST("/projects/:id/environments/:envId/stop", h.stopProjectEnv)
	api.GET("/projects/:id/deployments", h.listProjectDeployments)

	// Item 7: Project Stack Templates & Repo Baseline (CLAUDE.md + Git History Diff)
	api.GET("/project-templates", h.listProjectTemplates)
	api.GET("/projects/:id/baseline", h.getProjectBaseline)
	api.GET("/projects/:id/baseline/diff", h.getProjectBaselineDiff)
}

func (h *Handler) getReqGitDiff(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	filterRepoID, _ := strconv.ParseUint(c.Query("repo_id"), 10, 64)
	res, err := h.svc.GetRequirementGitDiff(p.User.TenantID, p.User.ID, reqID, filterRepoID, 120*1024)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, res)
}

func (h *Handler) commitReqGit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Message        string   `json:"message"`
		Push           bool     `json:"push"`
		MergeToDefault bool     `json:"merge_to_default"`
		MergeTo        string   `json:"merge_to"`
		RepoIDs        []uint64 `json:"repo_ids"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.svc.CommitRequirementMultiRepo(
		p.User.TenantID, p.User.ID, p.User.Nickname,
		reqID, body.RepoIDs, body.Message, body.Push, body.MergeToDefault, body.MergeTo,
	)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "代码交付", "Git 提交", fmt.Sprintf("需求 #%d 提交代码（push=%v, merge_default=%v, repos=%d）", reqID, body.Push, body.MergeToDefault, len(body.RepoIDs)), "")
	httpx.OK(c, res)
}

func (h *Handler) autoResolveReqMerge(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Message string `json:"message"`
		Push    bool   `json:"push"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.svc.AutoResolveRequirementMerge(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, body.Message, body.Push)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "代码交付", "AI 自动解决冲突并合入", fmt.Sprintf("需求 #%d 自动解决冲突并合入主干：%v", reqID, res["message"]), "")
	httpx.OK(c, res)
}

func (h *Handler) fixTestError(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.svc.TriggerFixTestError(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, body.Note)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "工作流", "测试报错自动修复", fmt.Sprintf("需求 #%d 将测试环境启动报错回传 AI 修复", reqID), "")
	httpx.OK(c, res)
}

func decodeReportFields(r *model.RequirementTestReport) {
	if r.ChecksJSON != "" {
		_ = json.Unmarshal([]byte(r.ChecksJSON), &r.Checks)
	}
	if r.Checks == nil {
		r.Checks = []model.TestCheckItem{}
	}
	if r.ScreenshotsJSON != "" {
		_ = json.Unmarshal([]byte(r.ScreenshotsJSON), &r.Screenshots)
	}
	if r.Screenshots == nil {
		r.Screenshots = []string{}
	}
}

func (h *Handler) listTestReports(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.RequirementTestReport
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, reqID).Order("id DESC").Limit(20).Find(&items).Error
	for i := range items {
		decodeReportFields(&items[i])
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createTestReport(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req model.Requirement
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, reqID).First(&req).Error; err != nil {
		httpx.NotFound(c, "需求不存在")
		return
	}
	var body struct {
		WorkflowRunID uint64                `json:"workflow_run_id"`
		Status        string                `json:"status"`
		Summary       string                `json:"summary"`
		Command       string                `json:"command"`
		PassedCount   int                   `json:"passed_count"`
		FailedCount   int                   `json:"failed_count"`
		SkippedCount  int                   `json:"skipped_count"`
		DurationMs    int64                 `json:"duration_ms"`
		OutputLog     string                `json:"output_log"`
		Checks        []model.TestCheckItem `json:"checks"`
		Screenshots   []string              `json:"screenshots"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	st := strings.TrimSpace(body.Status)
	if st == "" {
		if body.FailedCount > 0 {
			st = "failed"
		} else {
			st = "passed"
		}
	}
	checksB, _ := json.Marshal(body.Checks)
	shotsB, _ := json.Marshal(body.Screenshots)
	rep := model.RequirementTestReport{
		TenantID:        p.User.TenantID,
		RequirementID:   req.ID,
		ProjectID:       req.ProjectID,
		WorkflowRunID:   body.WorkflowRunID,
		Status:          st,
		Summary:         strings.TrimSpace(body.Summary),
		Command:         strings.TrimSpace(body.Command),
		PassedCount:     body.PassedCount,
		FailedCount:     body.FailedCount,
		SkippedCount:    body.SkippedCount,
		DurationMs:      body.DurationMs,
		OutputLog:       body.OutputLog,
		ChecksJSON:      string(checksB),
		ScreenshotsJSON: string(shotsB),
		CreatedByName:   p.User.Nickname,
		CreatedAt:       time.Now(),
	}
	if err := h.db.Create(&rep).Error; err != nil {
		httpx.InternalError(c, "保存测试报告失败")
		return
	}
	decodeReportFields(&rep)
	_ = h.db.Create(&model.RequirementLog{
		TenantID:      p.User.TenantID,
		RequirementID: req.ID,
		ProjectID:     req.ProjectID,
		Action:        "test_report",
		Note:          fmt.Sprintf("提交验收测试报告（%s · 通过 %d / 失败 %d）：%s", rep.Status, rep.PassedCount, rep.FailedCount, rep.Summary),
		CreatedBy:     p.User.ID,
		CreatedByName: p.User.Nickname,
		CreatedAt:     time.Now(),
	}).Error
	httpx.OK(c, rep)
}

// ==================== Multi-Environment & Deployment Pipeline ====================

func (h *Handler) listProjectEnvs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.ProjectEnvironment
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("sort ASC, id ASC").Find(&items).Error
	for i := range items {
		items[i].SSHPasswordSet = items[i].SSHPassword != ""
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createProjectEnv(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Name               string `json:"name"`
		EnvType            string `json:"env_type"`
		DeployMode         string `json:"deploy_mode"`
		AgentID            string `json:"agent_id"`
		SessionName        string `json:"session_name"`
		DeployCmd          string `json:"deploy_cmd"`
		StopCmd            string `json:"stop_cmd"`
		RollbackCmd        string `json:"rollback_cmd"`
		HealthURL          string `json:"health_url"`
		AccessURL          string `json:"access_url"`
		SSHHost            string `json:"ssh_host"`
		SSHPort            int    `json:"ssh_port"`
		SSHUser            string `json:"ssh_user"`
		SSHPassword        string `json:"ssh_password"`
		WebhookURL         string `json:"webhook_url"`
		AutoDeployOnStatus int    `json:"auto_deploy_on_status"`
		Sort               int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "环境名称必填")
		return
	}
	if body.EnvType == "" {
		body.EnvType = "test"
	}
	if body.DeployMode == "" {
		body.DeployMode = "agent_cmd"
	}
	if body.SSHPort <= 0 {
		body.SSHPort = 22
	}
	env := model.ProjectEnvironment{
		TenantID:           p.User.TenantID,
		ProjectID:          pid,
		Name:               strings.TrimSpace(body.Name),
		EnvType:            body.EnvType,
		DeployMode:         body.DeployMode,
		AgentID:            strings.TrimSpace(body.AgentID),
		SessionName:        strings.TrimSpace(body.SessionName),
		DeployCmd:          strings.TrimSpace(body.DeployCmd),
		StopCmd:            strings.TrimSpace(body.StopCmd),
		RollbackCmd:        strings.TrimSpace(body.RollbackCmd),
		HealthURL:          strings.TrimSpace(body.HealthURL),
		AccessURL:          strings.TrimSpace(body.AccessURL),
		SSHHost:            strings.TrimSpace(body.SSHHost),
		SSHPort:            body.SSHPort,
		SSHUser:            strings.TrimSpace(body.SSHUser),
		SSHPassword:        body.SSHPassword,
		WebhookURL:         strings.TrimSpace(body.WebhookURL),
		AutoDeployOnStatus: body.AutoDeployOnStatus,
		LastStatus:         "unknown",
		Sort:               body.Sort,
	}
	if err := h.db.Create(&env).Error; err != nil {
		httpx.InternalError(c, "创建环境失败")
		return
	}
	env.SSHPasswordSet = env.SSHPassword != ""
	h.audit.Record(c, "环境发布", "新建环境", fmt.Sprintf("项目 #%d 新建环境「%s」(%s)", pid, env.Name, env.EnvType), "")
	httpx.OK(c, env)
}

func (h *Handler) updateProjectEnv(c *gin.Context) {
	p := auth.MustPrincipal(c)
	envID, _ := strconv.ParseUint(c.Param("envId"), 10, 64)
	var env model.ProjectEnvironment
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, envID).First(&env).Error; err != nil {
		httpx.NotFound(c, "环境不存在")
		return
	}
	var body struct {
		Name               *string `json:"name"`
		EnvType            *string `json:"env_type"`
		DeployMode         *string `json:"deploy_mode"`
		AgentID            *string `json:"agent_id"`
		SessionName        *string `json:"session_name"`
		DeployCmd          *string `json:"deploy_cmd"`
		StopCmd            *string `json:"stop_cmd"`
		RollbackCmd        *string `json:"rollback_cmd"`
		HealthURL          *string `json:"health_url"`
		AccessURL          *string `json:"access_url"`
		SSHHost            *string `json:"ssh_host"`
		SSHPort            *int    `json:"ssh_port"`
		SSHUser            *string `json:"ssh_user"`
		SSHPassword        *string `json:"ssh_password"`
		WebhookURL         *string `json:"webhook_url"`
		AutoDeployOnStatus *int    `json:"auto_deploy_on_status"`
		Sort               *int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		env.Name = strings.TrimSpace(*body.Name)
	}
	if body.EnvType != nil {
		env.EnvType = *body.EnvType
	}
	if body.DeployMode != nil {
		env.DeployMode = *body.DeployMode
	}
	if body.AgentID != nil {
		env.AgentID = strings.TrimSpace(*body.AgentID)
	}
	if body.SessionName != nil {
		env.SessionName = strings.TrimSpace(*body.SessionName)
	}
	if body.DeployCmd != nil {
		env.DeployCmd = strings.TrimSpace(*body.DeployCmd)
	}
	if body.StopCmd != nil {
		env.StopCmd = strings.TrimSpace(*body.StopCmd)
	}
	if body.RollbackCmd != nil {
		env.RollbackCmd = strings.TrimSpace(*body.RollbackCmd)
	}
	if body.HealthURL != nil {
		env.HealthURL = strings.TrimSpace(*body.HealthURL)
	}
	if body.AccessURL != nil {
		env.AccessURL = strings.TrimSpace(*body.AccessURL)
	}
	if body.SSHHost != nil {
		env.SSHHost = strings.TrimSpace(*body.SSHHost)
	}
	if body.SSHPort != nil && *body.SSHPort > 0 {
		env.SSHPort = *body.SSHPort
	}
	if body.SSHUser != nil {
		env.SSHUser = strings.TrimSpace(*body.SSHUser)
	}
	if body.SSHPassword != nil && *body.SSHPassword != "" {
		env.SSHPassword = *body.SSHPassword
	}
	if body.WebhookURL != nil {
		env.WebhookURL = strings.TrimSpace(*body.WebhookURL)
	}
	if body.AutoDeployOnStatus != nil {
		env.AutoDeployOnStatus = *body.AutoDeployOnStatus
	}
	if body.Sort != nil {
		env.Sort = *body.Sort
	}
	_ = h.db.Save(&env).Error
	env.SSHPasswordSet = env.SSHPassword != ""
	httpx.OK(c, env)
}

func (h *Handler) deleteProjectEnv(c *gin.Context) {
	p := auth.MustPrincipal(c)
	envID, _ := strconv.ParseUint(c.Param("envId"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, envID).Delete(&model.ProjectEnvironment{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) runEnvAction(c *gin.Context, action string) {
	p := auth.MustPrincipal(c)
	envID, _ := strconv.ParseUint(c.Param("envId"), 10, 64)
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
	}
	_ = c.ShouldBindJSON(&body)
	rec, err := h.svc.ExecuteEnvironmentAction(p.User.TenantID, p.User.ID, p.User.Nickname, envID, body.RequirementID, action)
	if err != nil {
		if rec != nil {
			httpx.OK(c, gin.H{"record": rec, "error": err.Error()})
			return
		}
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "环境发布", action, fmt.Sprintf("环境 #%d 执行 %s（status=%s）", envID, action, rec.Status), "")
	httpx.OK(c, gin.H{"record": rec})
}

func (h *Handler) deployProjectEnv(c *gin.Context)   { h.runEnvAction(c, "deploy") }
func (h *Handler) rollbackProjectEnv(c *gin.Context) { h.runEnvAction(c, "rollback") }
func (h *Handler) stopProjectEnv(c *gin.Context)     { h.runEnvAction(c, "stop") }

func (h *Handler) listProjectDeployments(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.DeploymentRecord
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("id DESC").Limit(50).Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) listProjectTemplates(c *gin.Context) {
	p := auth.MustPrincipal(c)
	usedPorts := project.CollectUsedTestPorts(h.db, p.User.TenantID)
	recPort := project.NextAvailableTestPort(h.db, p.User.TenantID, 9000)
	nodePort := project.NextAvailableTestPort(h.db, p.User.TenantID, 5173)
	httpx.OK(c, gin.H{
		"items":                 project.BuildStackTemplates(recPort, nodePort),
		"recommended_port":      recPort,
		"recommended_node_port": nodePort,
		"used_ports":            usedPorts,
		"default_template_key":  "auto",
	})
}
