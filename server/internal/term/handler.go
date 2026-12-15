package term

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db        *gorm.DB
	hub       *Hub
	authSvc   *auth.Service
	audit     *auth.AuditLogger
	telemetry store.TelemetryStore
}

func NewHandler(db *gorm.DB, hub *Hub, authSvc *auth.Service, audit *auth.AuditLogger, telemetry store.TelemetryStore) *Handler {
	return &Handler{db: db, hub: hub, authSvc: authSvc, audit: audit, telemetry: telemetry}
}

func (h *Handler) RegisterPublicRoutes(api *gin.RouterGroup) {
	api.POST("/term/enroll", h.enrollAgent)
	api.GET("/term/agent-ws", h.agentWS)
	api.GET("/term/ws/:agentId/:name", h.browserWS)
}

func (h *Handler) RegisterProtectedRoutes(api *gin.RouterGroup) {
	// Enrollment Codes & Node Administration
	api.GET("/term/access-codes", auth.RequireGlobalPerm(auth.PermNodeManage), h.listAccessCodes)
	api.POST("/term/access-codes", auth.RequireGlobalPerm(auth.PermNodeManage), h.createAccessCode)
	api.DELETE("/term/access-codes/:id", auth.RequireGlobalPerm(auth.PermNodeManage), h.deleteAccessCode)

	// Agent Nodes (GET list allowed for SmartChat/Term users; edit/delete requires node:manage)
	api.GET("/term/agents", h.listAgents)
	api.PUT("/term/agents/:agentId", auth.RequireGlobalPerm(auth.PermNodeManage), h.updateAgent)
	api.DELETE("/term/agents/:agentId", auth.RequireGlobalPerm(auth.PermNodeManage), h.deleteAgent)
	api.GET("/term/agents/:agentId/metrics", auth.RequireGlobalPerm(auth.PermTermList), h.agentMetrics)

	// Remote File Browser
	api.GET("/term/agents/:agentId/fs/list", auth.RequireGlobalPerm(auth.PermTermConnect), h.fsList)
	api.GET("/term/agents/:agentId/fs/read", auth.RequireGlobalPerm(auth.PermTermConnect), h.fsRead)
	api.POST("/term/agents/:agentId/fs/write", auth.RequireGlobalPerm(auth.PermTermConnect), h.fsWrite)
	api.POST("/term/agents/:agentId/fs/mkdir", auth.RequireGlobalPerm(auth.PermTermConnect), h.fsMkdir)

	// Sessions & Pipeline
	api.GET("/term/sessions", auth.RequireGlobalPerm(auth.PermTermList), h.listSessions)
	api.POST("/term/sessions", auth.RequireGlobalPerm(auth.PermTermConnect), h.createSession)
	api.PUT("/term/sessions/:agentId/:name/note", auth.RequireGlobalPerm(auth.PermTermConnect), h.updateSessionNote)
	api.POST("/term/sessions/:agentId/:name/restart", auth.RequireGlobalPerm(auth.PermTermConnect), h.restartSession)
	api.POST("/term/sessions/:agentId/:name/clear", auth.RequireGlobalPerm(auth.PermTermConnect), h.clearSession)
	api.DELETE("/term/sessions/:agentId/:name", auth.RequireGlobalPerm(auth.PermTermConnect), h.closeSession)
	api.POST("/term/sessions/:agentId/:name/input", auth.RequireGlobalPerm(auth.PermTermConnect), h.sendSessionInput)
	api.GET("/term/sessions/:agentId/:name/screen", auth.RequireGlobalPerm(auth.PermTermList), h.readSessionScreen)
	api.GET("/term/sessions/search", auth.RequireGlobalPerm(auth.PermTermList), h.searchSessions)
	api.GET("/term/pipeline", auth.RequireGlobalPerm(auth.PermTermList), h.pipeline)

	// Session Groups
	api.GET("/term/session-groups", auth.RequireGlobalPerm(auth.PermTermList), h.listSessionGroups)
	api.POST("/term/session-groups", auth.RequireGlobalPerm(auth.PermTermConnect), h.createSessionGroup)
	api.DELETE("/term/session-groups/:id", auth.RequireGlobalPerm(auth.PermTermConnect), h.deleteSessionGroup)

	// Presets (Scripts & Secret-Safe Snippets)
	api.GET("/term/presets", auth.RequireGlobalPerm(auth.PermTermList), h.listPresets)
	api.POST("/term/presets", auth.RequireGlobalPerm(auth.PermTermConnect), h.createPreset)
	api.PUT("/term/presets/:id", auth.RequireGlobalPerm(auth.PermTermConnect), h.updatePreset)
	api.DELETE("/term/presets/:id", auth.RequireGlobalPerm(auth.PermTermConnect), h.deletePreset)
	api.POST("/term/presets/:id/send", auth.RequireGlobalPerm(auth.PermTermConnect), h.sendPresetToSession)

	// Timed Inputs
	api.GET("/term/timed-inputs", auth.RequireGlobalPerm(auth.PermTermList), h.listTimedInputs)
	api.POST("/term/timed-inputs", auth.RequireGlobalPerm(auth.PermTermConnect), h.createTimedInput)
	api.DELETE("/term/timed-inputs/:id", auth.RequireGlobalPerm(auth.PermTermConnect), h.cancelTimedInput)
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// ==================== Enrollment & Agent WS ====================

func (h *Handler) listAccessCodes(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var codes []model.EnrollmentCode
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("id DESC").Find(&codes).Error
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	httpx.OK(c, gin.H{"items": codes, "server_url": serverURL})
}

func (h *Handler) createAccessCode(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Remark     string `json:"remark"`
		MaxBind    int    `json:"max_bind"`
		ExpireDays int    `json:"expire_days"`
	}
	_ = c.ShouldBindJSON(&req)
	var exp *time.Time
	if req.ExpireDays > 0 {
		t := time.Now().AddDate(0, 0, req.ExpireDays)
		exp = &t
	}
	code := &model.EnrollmentCode{
		TenantID:  p.User.TenantID,
		Code:      "EC-" + strings.ToUpper(randomHex(8)),
		Remark:    strings.TrimSpace(req.Remark),
		MaxBind:   req.MaxBind,
		ExpiresAt: exp,
		CreatedBy: p.User.ID,
	}
	if err := h.db.Create(code).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	h.audit.Record(c, "term", "access_code_create", "生成节点对接码 "+code.Code, auth.SensitiveConfig)
	httpx.OK(c, code)
}

func (h *Handler) deleteAccessCode(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.EnrollmentCode{}, id).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) enrollAgent(c *gin.Context) {
	var req struct {
		Code     string `json:"code" binding:"required"`
		Name     string `json:"name"`
		Hostname string `json:"hostname"`
		OS       string `json:"os"`
		Arch     string `json:"arch"`
		Version  string `json:"version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请提供有效的对接码")
		return
	}
	var ec model.EnrollmentCode
	if err := h.db.Where("code = ?", strings.TrimSpace(req.Code)).First(&ec).Error; err != nil {
		httpx.Unauthorized(c, "对接码不存在")
		return
	}
	if ec.ExpiresAt != nil && ec.ExpiresAt.Before(time.Now()) {
		httpx.Unauthorized(c, "对接码已过期")
		return
	}
	if ec.MaxBind > 0 && ec.BoundCount >= ec.MaxBind {
		httpx.Forbidden(c, "对接码已达最大绑定台数")
		return
	}

	agentID := "ag-" + randomHex(6)
	deviceToken := "agt_" + randomHex(24)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(req.Hostname)
	}
	if name == "" {
		name = agentID
	}
	now := time.Now()
	node := &model.AgentNode{
		TenantID:          ec.TenantID,
		AgentID:           agentID,
		Name:              name,
		OwnerID:           ec.CreatedBy,
		TokenHash:         hashToken(deviceToken),
		Hostname:          req.Hostname,
		OS:                req.OS,
		Arch:              req.Arch,
		AgentVersion:      req.Version,
		RemoteIP:          c.ClientIP(),
		GroupName:         "默认节点组",
		Enabled:           true,
		MaxConcurrency:    3,
		MinFreeMemGB:      2,
		QuotaThresholdPct: 90,
		LastSeenAt:        &now,
	}
	if err := h.db.Create(node).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	_ = h.db.Model(&ec).Updates(map[string]any{
		"bound_count":  ec.BoundCount + 1,
		"last_used_at": now,
	}).Error

	// Initialize default governance states
	_ = h.db.Create(&model.AgentRuleState{TenantID: ec.TenantID, AgentID: agentID, SyncStatus: "unjoined"}).Error
	_ = h.db.Create(&model.AgentEnvState{TenantID: ec.TenantID, AgentID: agentID, SyncStatus: "pending"}).Error

	httpx.OK(c, gin.H{
		"agent_id":     agentID,
		"device_token": deviceToken,
		"node":         node,
	})
}

func (h *Handler) agentWS(c *gin.Context) {
	agentID := strings.TrimSpace(c.Query("agent_id"))
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		if authz := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			token = strings.TrimSpace(authz[7:])
		}
	}
	if agentID == "" || token == "" {
		httpx.Unauthorized(c, "缺少 agent_id 或 device_token")
		return
	}
	var node model.AgentNode
	if err := h.db.Where("agent_id = ?", agentID).First(&node).Error; err != nil {
		httpx.Unauthorized(c, "节点未注册")
		return
	}
	if node.TokenHash != hashToken(token) {
		httpx.Unauthorized(c, "设备凭据校验失败")
		return
	}

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	_ = h.db.Model(&node).Update("remote_ip", c.ClientIP()).Error
	ac := h.hub.registerAgent(agentID, node.TenantID, conn)
	defer func() {
		h.hub.unregisterAgent(ac)
		_ = conn.Close()
	}()

	for {
		var frame AgentFrame
		if err := conn.ReadJSON(&frame); err != nil {
			break
		}
		h.hub.handleAgentFrame(ac, frame)
	}
}

func (h *Handler) browserWS(c *gin.Context) {
	// Auth via JWT query/header/cookie
	token := c.Query("token")
	if token == "" {
		if authz := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			token = strings.TrimSpace(authz[7:])
		}
	}
	if token == "" {
		if ck, err := c.Cookie(auth.CookieName); err == nil {
			token = ck
		}
	}
	claims, err := h.authSvc.ParseToken(token)
	if err != nil {
		httpx.Unauthorized(c, "未登录或 Token 无效")
		return
	}
	p, err := h.authSvc.LoadPrincipal(claims.UserID)
	if err != nil {
		httpx.Unauthorized(c, "用户状态异常")
		return
	}

	agentID := c.Param("agentId")
	sessName := c.Param("name")

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	bc := &browserClient{conn: conn}
	h.hub.subscribeBrowser(agentID, sessName, bc)
	defer func() {
		h.hub.unsubscribeBrowser(agentID, sessName, bc)
		_ = conn.Close()
	}()

	// Replay recent screen buffer (falls back to DB term_log_records after server restart)
	if snap := h.hub.ReadScreen(agentID, sessName, 0); snap != "" {
		_ = bc.sendJSON(map[string]any{"type": "pty_out", "data": snap})
	} else if !h.hub.IsAgentOnline(agentID) {
		_ = bc.sendJSON(map[string]any{"type": "pty_out", "data": fmt.Sprintf("\r\n\x1b[33m[提示] 节点 %s 当前离线。请在该机器运行 aidev-agent 完成上线，上线后即可实时交互。\x1b[0m\r\n", agentID)})
	}
	// Sync current session CLI state and active running preset to browser
	var sess model.TermSession
	if err := h.db.Where("agent_id = ? AND name = ?", agentID, sessName).First(&sess).Error; err == nil && sess.CLIState != "" {
		_ = bc.sendJSON(map[string]any{"type": "cli_state", "state": sess.CLIState})
	}
	if pid := h.hub.GetActivePreset(agentID, sessName); pid > 0 {
		_ = bc.sendJSON(map[string]any{"type": "preset_state", "preset_id": pid, "running": true})
	}

	for {
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		switch msg.Type {
		case "pty_in":
			_ = h.hub.SendPTYInput(p.User.TenantID, agentID, sessName, msg.Data)
		case "pty_resize":
			_ = h.hub.ResizePTY(agentID, sessName, msg.Cols, msg.Rows)
		case "ping":
			_ = bc.sendJSON(map[string]any{"type": "pong"})
		}
	}
}

// ==================== Nodes ====================

func (h *Handler) listAgents(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var nodes []model.AgentNode
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("online DESC, id DESC").Find(&nodes).Error
	for i := range nodes {
		nodes[i].Online = h.hub.IsAgentOnline(nodes[i].AgentID)
	}
	httpx.OK(c, gin.H{"items": nodes})
}

func (h *Handler) updateAgent(c *gin.Context) {
	agentID := c.Param("agentId")
	var node model.AgentNode
	if err := h.db.Where("agent_id = ?", agentID).First(&node).Error; err != nil {
		httpx.NotFound(c, "节点不存在")
		return
	}
	var req struct {
		Name              *string  `json:"name"`
		GroupName         *string  `json:"group_name"`
		Enabled           *bool    `json:"enabled"`
		RemoteOnly        *bool    `json:"remote_only"`
		MaxConcurrency    *int     `json:"max_concurrency"`
		MinFreeMemGB      *float64 `json:"min_free_mem_gb"`
		QuotaThresholdPct *int     `json:"quota_threshold_pct"`
		APIAccessEnabled  *bool    `json:"api_access_enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		node.Name = strings.TrimSpace(*req.Name)
	}
	if req.GroupName != nil {
		node.GroupName = strings.TrimSpace(*req.GroupName)
	}
	if req.Enabled != nil {
		node.Enabled = *req.Enabled
	}
	if req.RemoteOnly != nil {
		node.RemoteOnly = *req.RemoteOnly
	}
	if req.MaxConcurrency != nil && *req.MaxConcurrency > 0 {
		node.MaxConcurrency = *req.MaxConcurrency
	}
	if req.MinFreeMemGB != nil && *req.MinFreeMemGB >= 0 {
		node.MinFreeMemGB = *req.MinFreeMemGB
	}
	if req.QuotaThresholdPct != nil && *req.QuotaThresholdPct > 0 {
		node.QuotaThresholdPct = *req.QuotaThresholdPct
	}
	if req.APIAccessEnabled != nil {
		node.APIAccessEnabled = *req.APIAccessEnabled
	}
	_ = h.db.Save(&node).Error
	httpx.OK(c, node)
}

func (h *Handler) deleteAgent(c *gin.Context) {
	agentID := c.Param("agentId")
	_ = h.db.Where("agent_id = ?", agentID).Delete(&model.AgentNode{}).Error
	_ = h.db.Where("agent_id = ?", agentID).Delete(&model.TermSession{}).Error
	httpx.OK(c, gin.H{"deleted": agentID})
}

func (h *Handler) agentMetrics(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "6"))
	if hours <= 0 || hours > 168 {
		hours = 6
	}
	items, _ := h.telemetry.QueryAgentMetrics(c.Request.Context(), p.User.TenantID, agentID, time.Now().Add(-time.Duration(hours)*time.Hour))
	httpx.OK(c, gin.H{"items": items})
}

// ==================== Remote File Browser ====================

func (h *Handler) fsList(c *gin.Context) {
	agentID := c.Param("agentId")
	dir := c.DefaultQuery("path", ".")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	raw, err := h.hub.CallAgentRPC(ctx, agentID, "fs_list", "", map[string]any{"path": dir})
	if err != nil {
		httpx.Fail(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	httpx.OK(c, out)
}

func (h *Handler) fsRead(c *gin.Context) {
	agentID := c.Param("agentId")
	path := c.Query("path")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	raw, err := h.hub.CallAgentRPC(ctx, agentID, "fs_read", "", map[string]any{"path": path})
	if err != nil {
		httpx.Fail(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	httpx.OK(c, out)
}

func (h *Handler) fsWrite(c *gin.Context) {
	agentID := c.Param("agentId")
	var req struct {
		Path    string `json:"path" binding:"required"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	raw, err := h.hub.CallAgentRPC(ctx, agentID, "fs_write", "", req)
	if err != nil {
		httpx.Fail(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	httpx.OK(c, out)
}

func (h *Handler) fsMkdir(c *gin.Context) {
	agentID := c.Param("agentId")
	var req struct {
		Path string `json:"path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	raw, err := h.hub.CallAgentRPC(ctx, agentID, "fs_mkdir", "", req)
	if err != nil {
		httpx.Fail(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	httpx.OK(c, out)
}

// ==================== Sessions & Pipeline ====================

func (h *Handler) enrichSessions(items []model.TermSession) {
	if len(items) == 0 {
		return
	}
	projIDs := make([]uint64, 0, len(items))
	reqIDs := make([]uint64, 0, len(items))
	sessNames := make([]string, 0, len(items))
	projSet := map[uint64]bool{}
	reqSet := map[uint64]bool{}
	nameSet := map[string]bool{}
	for _, s := range items {
		if s.ProjectID > 0 && !projSet[s.ProjectID] {
			projSet[s.ProjectID] = true
			projIDs = append(projIDs, s.ProjectID)
		}
		if s.RequirementID > 0 && !reqSet[s.RequirementID] {
			reqSet[s.RequirementID] = true
			reqIDs = append(reqIDs, s.RequirementID)
		}
		if s.Name != "" && !nameSet[s.Name] {
			nameSet[s.Name] = true
			sessNames = append(sessNames, s.Name)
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
		for _, r := range reqs {
			reqTitles[r.ID] = r.Title
		}
	}

	// Latest workflow run per session_name
	latestRunBySess := map[string]model.WorkflowRun{}
	wfIDs := make([]uint64, 0)
	wfSet := map[uint64]bool{}
	if len(sessNames) > 0 {
		var runs []model.WorkflowRun
		_ = h.db.Where("session_name IN ?", sessNames).Order("id DESC").Find(&runs).Error
		for _, rn := range runs {
			if _, exists := latestRunBySess[rn.SessionName]; !exists {
				latestRunBySess[rn.SessionName] = rn
				if rn.WorkflowID > 0 && !wfSet[rn.WorkflowID] {
					wfSet[rn.WorkflowID] = true
					wfIDs = append(wfIDs, rn.WorkflowID)
				}
			}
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

	for i := range items {
		s := &items[i]
		if pn := projNames[s.ProjectID]; pn != "" {
			s.ProjectName = pn
		}
		if rt := reqTitles[s.RequirementID]; rt != "" {
			s.RequirementTitle = rt
		}
		if rn, ok := latestRunBySess[s.Name]; ok {
			if wn := wfNames[rn.WorkflowID]; wn != "" {
				s.WorkflowName = wn
			}
			if rn.Status == model.WfRunPending || rn.Status == model.WfRunStarting || rn.Status == model.WfRunRunning {
				s.ActiveRunID = rn.ID
			}
		}
		switch {
		case s.RequirementID > 0 && s.RequirementTitle != "":
			s.DisplayName = fmt.Sprintf("#%d %s", s.RequirementID, s.RequirementTitle)
		case strings.TrimSpace(s.Note) != "":
			s.DisplayName = strings.TrimSpace(s.Note)
		case s.ProjectName != "":
			s.DisplayName = fmt.Sprintf("%s · %s", s.ProjectName, s.Name)
		default:
			s.DisplayName = s.Name
		}
	}
}

func (h *Handler) listSessions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	q := h.db.Where("tenant_id = ? AND status != ?", p.User.TenantID, "closed")
	if aid := strings.TrimSpace(c.Query("agent_id")); aid != "" {
		q = q.Where("agent_id = ?", aid)
	}
	var items []model.TermSession
	_ = q.Order("updated_at DESC").Find(&items).Error
	h.enrichSessions(items)
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createSession(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		AgentID       string `json:"agent_id" binding:"required"`
		Name          string `json:"name"`
		ProjectID     uint64 `json:"project_id"`
		RequirementID uint64 `json:"requirement_id"`
		GroupID       uint64 `json:"group_id"`
		Workdir       string `json:"workdir"`
		InitScript    string `json:"init_script"`
		Note          string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请选择节点")
		return
	}
	sess, err := h.hub.EnsureSession(p.User.TenantID, p.User.ID, req.ProjectID, req.RequirementID, req.AgentID, req.Name, req.Workdir, req.InitScript, nil)
	if err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	if req.GroupID > 0 || req.Note != "" {
		sess.GroupID = req.GroupID
		sess.Note = req.Note
		_ = h.db.Save(sess).Error
	}
	httpx.OK(c, sess)
}

func (h *Handler) updateSessionNote(c *gin.Context) {
	var req struct {
		Note    string `json:"note"`
		GroupID uint64 `json:"group_id"`
	}
	_ = c.ShouldBindJSON(&req)
	updates := map[string]any{"note": req.Note}
	if req.GroupID > 0 {
		updates["group_id"] = req.GroupID
	}
	_ = h.db.Model(&model.TermSession{}).Where("agent_id = ? AND name = ?", c.Param("agentId"), c.Param("name")).Updates(updates).Error
	httpx.OK(c, gin.H{"updated": true})
}

func (h *Handler) restartSession(c *gin.Context) {
	agentID, name := c.Param("agentId"), c.Param("name")
	h.hub.ClearScreen(agentID, name)
	h.hub.SetActivePreset(agentID, name, 0)
	_ = h.hub.SendFireAndForget(agentID, "session_restart", name, nil)
	httpx.OK(c, gin.H{"restarted": true})
}

func (h *Handler) clearSession(c *gin.Context) {
	agentID, name := c.Param("agentId"), c.Param("name")
	h.hub.ClearScreen(agentID, name)
	_ = h.hub.SendPTYInput(auth.MustPrincipal(c).User.TenantID, agentID, name, "\x0c")
	httpx.OK(c, gin.H{"cleared": true})
}

func (h *Handler) closeSession(c *gin.Context) {
	agentID, name := c.Param("agentId"), c.Param("name")
	h.hub.CloseSession(agentID, name, "用户手动关闭终端会话")
	httpx.OK(c, gin.H{"closed": true})
}

func (h *Handler) sendSessionInput(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Text      string `json:"text"`
		SendEnter bool   `json:"send_enter"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	data := req.Text
	if req.SendEnter && !strings.HasSuffix(data, "\n") && !strings.HasSuffix(data, "\r") {
		data += "\r"
	}
	err := h.hub.SendPTYInput(p.User.TenantID, c.Param("agentId"), c.Param("name"), data)
	httpx.OK(c, gin.H{"sent": err == nil, "note": errStr(err)})
}

func (h *Handler) readSessionScreen(c *gin.Context) {
	lines, _ := strconv.Atoi(c.DefaultQuery("lines", "120"))
	txt := h.hub.ReadScreen(c.Param("agentId"), c.Param("name"), lines)
	httpx.OK(c, gin.H{"screen": txt})
}

func (h *Handler) searchSessions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	kw := strings.TrimSpace(c.Query("q"))
	items, _ := h.telemetry.SearchTermLogs(c.Request.Context(), p.User.TenantID, c.Query("agent_id"), c.Query("session_name"), kw, 100)
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) pipeline(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var sessions []model.TermSession
	_ = h.db.Where("tenant_id = ? AND status = ?", p.User.TenantID, "active").Order("cli_state_since ASC").Find(&sessions).Error
	// Priority order: asking -> waiting -> error -> working -> idle -> done
	priority := map[string]int{"asking": 1, "waiting": 2, "error": 3, "working": 4, "idle": 5, "done": 6}
	for i := 0; i < len(sessions); i++ {
		for j := i + 1; j < len(sessions); j++ {
			pi, pj := priority[sessions[i].CLIState], priority[sessions[j].CLIState]
			if pi == 0 {
				pi = 9
			}
			if pj == 0 {
				pj = 9
			}
			if pj < pi {
				sessions[i], sessions[j] = sessions[j], sessions[i]
			}
		}
	}
	h.enrichSessions(sessions)
	httpx.OK(c, gin.H{"items": sessions})
}

// ==================== Session Groups ====================

func (h *Handler) listSessionGroups(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.SessionGroup
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("id ASC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createSessionGroup(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name            string `json:"name" binding:"required"`
		ProjectID       uint64 `json:"project_id"`
		TileLayout      string `json:"tile_layout"`
		NotifyChannelID uint64 `json:"notify_channel_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请输入分组名称")
		return
	}
	g := &model.SessionGroup{
		TenantID:        p.User.TenantID,
		OwnerID:         p.User.ID,
		Name:            strings.TrimSpace(req.Name),
		ProjectID:       req.ProjectID,
		TileLayout:      req.TileLayout,
		NotifyChannelID: req.NotifyChannelID,
	}
	_ = h.db.Create(g).Error
	httpx.OK(c, g)
}

func (h *Handler) deleteSessionGroup(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.SessionGroup{}, id).Error
	httpx.OK(c, gin.H{"deleted": id})
}

// ==================== Presets (Scripts & Snippets) ====================

func (h *Handler) listPresets(c *gin.Context) {
	p := auth.MustPrincipal(c)
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	if kind := c.Query("kind"); kind != "" {
		q = q.Where("kind = ?", kind)
	}
	if pidStr := strings.TrimSpace(c.Query("project_id")); pidStr != "" {
		if pid, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pid > 0 {
			q = q.Where("project_id = 0 OR project_id = ?", pid)
		}
	}
	var items []model.PresetItem
	_ = q.Order("project_id DESC, group_name ASC, id DESC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createPreset(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		ProjectID   uint64 `json:"project_id"`
		Kind        string `json:"kind"`
		GroupName   string `json:"group_name"`
		Name        string `json:"name" binding:"required"`
		TriggerWord string `json:"trigger_word"`
		Content     string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "名称与内容必填")
		return
	}
	if req.Kind != "script" && req.Kind != "snippet" {
		req.Kind = "snippet"
	}
	if strings.TrimSpace(req.GroupName) == "" {
		req.GroupName = "默认"
	}
	item := &model.PresetItem{
		TenantID:    p.User.TenantID,
		OwnerID:     p.User.ID,
		ProjectID:   req.ProjectID,
		Kind:        req.Kind,
		GroupName:   strings.TrimSpace(req.GroupName),
		Name:        strings.TrimSpace(req.Name),
		TriggerWord: strings.TrimSpace(req.TriggerWord),
		Content:     req.Content,
		Version:     1,
	}
	_ = h.db.Create(item).Error
	httpx.OK(c, item)
}

func (h *Handler) updatePreset(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var item model.PresetItem
	if err := h.db.First(&item, id).Error; err != nil {
		httpx.NotFound(c, "预设不存在")
		return
	}
	var req struct {
		ProjectID   *uint64 `json:"project_id"`
		GroupName   string  `json:"group_name"`
		Name        string  `json:"name"`
		TriggerWord string  `json:"trigger_word"`
		Content     string  `json:"content"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.ProjectID != nil {
		item.ProjectID = *req.ProjectID
	}
	if req.GroupName != "" {
		item.GroupName = req.GroupName
	}
	if req.Name != "" {
		item.Name = req.Name
	}
	item.TriggerWord = req.TriggerWord
	if req.Content != "" {
		item.Content = req.Content
	}
	item.Version++
	_ = h.db.Save(&item).Error
	httpx.OK(c, item)
}

func (h *Handler) deletePreset(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.PresetItem{}, id).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) sendPresetToSession(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var item model.PresetItem
	if err := h.db.First(&item, id).Error; err != nil {
		httpx.NotFound(c, "预设不存在")
		return
	}
	var req struct {
		AgentID     string `json:"agent_id" binding:"required"`
		SessionName string `json:"session_name" binding:"required"`
		SendEnter   bool   `json:"send_enter"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请指定目标会话")
		return
	}
	data := item.Content
	// Substitute dynamic project/session placeholders ({{workdir}}, {{project_name}}, {{test_env_url}})
	var sess model.TermSession
	if h.db.Where("agent_id = ? AND name = ?", req.AgentID, req.SessionName).First(&sess).Error == nil {
		workdir := strings.TrimSpace(sess.Workdir)
		projName := ""
		testEnvURL := ""
		if sess.ProjectID > 0 {
			var proj model.Project
			if h.db.First(&proj, sess.ProjectID).Error == nil {
				projName = proj.Name
				testEnvURL = proj.TestEnvURL
				if workdir == "" {
					workdir = strings.TrimSpace(proj.LocalWorkdir)
				}
			}
		}
		if workdir != "" {
			data = strings.ReplaceAll(data, "{{workdir}}", workdir)
		}
		if projName != "" {
			data = strings.ReplaceAll(data, "{{project_name}}", projName)
		}
		if testEnvURL != "" {
			data = strings.ReplaceAll(data, "{{test_env_url}}", testEnvURL)
		}
	}
	if req.SendEnter && !strings.HasSuffix(data, "\n") && !strings.HasSuffix(data, "\r") {
		data += "\r"
	}
	err := h.hub.SendPTYInput(p.User.TenantID, req.AgentID, req.SessionName, data)
	if err == nil {
		h.hub.SetActivePreset(req.AgentID, req.SessionName, item.ID)
	}
	httpx.OK(c, gin.H{"sent": err == nil, "preset": item.Name, "preset_id": item.ID, "note": errStr(err)})
}

// ==================== Timed Inputs ====================

func (h *Handler) listTimedInputs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.TimedInput
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("execute_at DESC").Limit(100).Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createTimedInput(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		AgentID      string `json:"agent_id" binding:"required"`
		SessionName  string `json:"session_name" binding:"required"`
		Content      string `json:"content" binding:"required"`
		SendEnter    bool   `json:"send_enter"`
		DelaySeconds int    `json:"delay_seconds"`
		ExecuteAt    string `json:"execute_at"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	execAt := time.Now().Add(time.Duration(req.DelaySeconds) * time.Second)
	if req.ExecuteAt != "" {
		if t, err := time.Parse(time.RFC3339, req.ExecuteAt); err == nil {
			execAt = t
		}
	}
	ti := &model.TimedInput{
		TenantID:    p.User.TenantID,
		AgentID:     req.AgentID,
		SessionName: req.SessionName,
		Content:     req.Content,
		SendEnter:   req.SendEnter,
		ExecuteAt:   execAt,
		Status:      "pending",
		CreatedBy:   p.User.ID,
	}
	_ = h.db.Create(ti).Error
	httpx.OK(c, ti)
}

func (h *Handler) cancelTimedInput(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Model(&model.TimedInput{}).Where("id = ? AND status = ?", id, "pending").Update("status", "cancelled").Error
	httpx.OK(c, gin.H{"cancelled": id})
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
