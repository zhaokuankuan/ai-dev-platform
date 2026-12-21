package term

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
	db          *gorm.DB
	hub         *Hub
	authSvc     *auth.Service
	audit       *auth.AuditLogger
	telemetry   store.TelemetryStore
	agentBinDir string
	webDistDir  string
}

func NewHandler(db *gorm.DB, hub *Hub, authSvc *auth.Service, audit *auth.AuditLogger, telemetry store.TelemetryStore) *Handler {
	return &Handler{db: db, hub: hub, authSvc: authSvc, audit: audit, telemetry: telemetry}
}

func (h *Handler) SetAgentBinDir(dir, webDistDir string) {
	h.agentBinDir = strings.TrimSpace(dir)
	h.webDistDir = strings.TrimSpace(webDistDir)
}

func (h *Handler) RegisterPublicRoutes(api *gin.RouterGroup) {
	api.POST("/term/enroll", h.enrollAgent)
	api.GET("/term/agent-ws", h.agentWS)
	api.GET("/term/ws/:agentId/:name", h.browserWS)
	api.GET("/term/agent-downloads", h.listAgentDownloads)
	api.GET("/term/agent-downloads/:target", h.downloadAgentBinary)
}

func (h *Handler) RegisterProtectedRoutes(api *gin.RouterGroup) {
	// Enrollment Codes & Node Administration (all logged-in users can manage their own codes/nodes; node:manage can manage all tenant nodes/codes)
	api.GET("/term/access-codes", h.listAccessCodes)
	api.POST("/term/access-codes", h.createAccessCode)
	api.DELETE("/term/access-codes/:id", h.deleteAccessCode)

	// Agent Nodes (GET list allowed for all logged-in users; edit/delete allowed for node owner or node:manage)
	api.GET("/term/agents", h.listAgents)
	api.PUT("/term/agents/:agentId", h.updateAgent)
	api.DELETE("/term/agents/:agentId", h.deleteAgent)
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

func canManageAllNodes(p *auth.Principal) bool {
	return p != nil && p.IsSystemAdmin
}

func (h *Handler) loadUserMap(tenantID uint64) map[uint64]model.User {
	var users []model.User
	_ = h.db.Select("id, username, nickname").Where("tenant_id = ?", tenantID).Find(&users).Error
	m := make(map[uint64]model.User, len(users))
	for _, u := range users {
		m[u.ID] = u
	}
	return m
}

func (h *Handler) ownedAgentIDs(p *auth.Principal) []string {
	var ids []string
	_ = h.db.Model(&model.AgentNode{}).
		Where("tenant_id = ? AND owner_id = ?", p.User.TenantID, p.User.ID).
		Pluck("agent_id", &ids).Error
	return ids
}

func (h *Handler) canAccessAgent(p *auth.Principal, agentID string) bool {
	if canManageAllNodes(p) {
		return true
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return false
	}
	var cnt int64
	_ = h.db.Model(&model.AgentNode{}).
		Where("tenant_id = ? AND agent_id = ? AND owner_id = ?", p.User.TenantID, agentID, p.User.ID).
		Count(&cnt).Error
	return cnt > 0
}

func (h *Handler) listAccessCodes(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var codes []model.EnrollmentCode
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	if !canManageAllNodes(p) {
		q = q.Where("created_by = ?", p.User.ID)
	}
	_ = q.Order("id DESC").Find(&codes).Error
	userMap := h.loadUserMap(p.User.TenantID)
	type codeRow struct {
		model.EnrollmentCode
		CreatorUsername string `json:"creator_username"`
		CreatorNickname string `json:"creator_nickname"`
	}
	out := make([]codeRow, 0, len(codes))
	for _, ec := range codes {
		u := userMap[ec.CreatedBy]
		out = append(out, codeRow{
			EnrollmentCode:  ec,
			CreatorUsername: u.Username,
			CreatorNickname: u.Nickname,
		})
	}
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	httpx.OK(c, gin.H{"items": out, "server_url": serverURL})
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
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ec model.EnrollmentCode
	if err := h.db.Where("id = ? AND tenant_id = ?", id, p.User.TenantID).First(&ec).Error; err != nil {
		httpx.NotFound(c, "对接码不存在")
		return
	}
	if !canManageAllNodes(p) && ec.CreatedBy != p.User.ID {
		httpx.Forbidden(c, "无权删除他人的对接码")
		return
	}
	_ = h.db.Delete(&model.EnrollmentCode{}, ec.ID).Error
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
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权连接他人名下的终端节点")
		return
	}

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
	sessClosed := false
	if err := h.db.Where("agent_id = ? AND name = ?", agentID, sessName).First(&sess).Error; err == nil {
		if sess.Status == "closed" {
			sessClosed = true
			_ = bc.sendJSON(map[string]any{
				"type": "pty_out",
				"data": "\r\n\x1b[90m─── 会话已关闭（以上为历史执行日志只读回看；如需继续操作可点击右上角「重新打开」）───\x1b[0m\r\n",
			})
		}
		if sess.CLIState != "" {
			_ = bc.sendJSON(map[string]any{"type": "cli_state", "state": sess.CLIState})
		}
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
			if sessClosed {
				var cur model.TermSession
				if err := h.db.Select("status").Where("agent_id = ? AND name = ?", agentID, sessName).First(&cur).Error; err == nil && cur.Status != "closed" {
					sessClosed = false
				} else {
					continue
				}
			}
			_ = h.hub.SendPTYInput(p.User.TenantID, agentID, sessName, msg.Data)
		case "pty_resize":
			if !sessClosed {
				_ = h.hub.ResizePTY(agentID, sessName, msg.Cols, msg.Rows)
			}
		case "ping":
			_ = bc.sendJSON(map[string]any{"type": "pong"})
		}
	}
}

// ==================== Nodes ====================

func (h *Handler) listAgents(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var nodes []model.AgentNode
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	includeShared := c.Query("include_shared") == "1" || strings.EqualFold(c.Query("include_shared"), "true")
	if !canManageAllNodes(p) {
		if includeShared {
			q = q.Where("owner_id = ? OR is_shared = ?", p.User.ID, true)
		} else {
			q = q.Where("owner_id = ?", p.User.ID)
		}
	} else if oidStr := strings.TrimSpace(c.Query("owner_id")); oidStr != "" {
		if oid, err := strconv.ParseUint(oidStr, 10, 64); err == nil && oid > 0 {
			q = q.Where("owner_id = ?", oid)
		}
	}
	_ = q.Order("is_shared DESC, online DESC, id DESC").Find(&nodes).Error
	userMap := h.loadUserMap(p.User.TenantID)
	type agentRow struct {
		model.AgentNode
		OwnerUsername string `json:"owner_username"`
		OwnerNickname string `json:"owner_nickname"`
		IsMine        bool   `json:"is_mine"`
	}
	out := make([]agentRow, 0, len(nodes))
	for i := range nodes {
		nodes[i].Online = h.hub.IsAgentOnline(nodes[i].AgentID)
		u := userMap[nodes[i].OwnerID]
		out = append(out, agentRow{
			AgentNode:     nodes[i],
			OwnerUsername: u.Username,
			OwnerNickname: u.Nickname,
			IsMine:        nodes[i].OwnerID == p.User.ID,
		})
	}
	httpx.OK(c, gin.H{"items": out})
}

func (h *Handler) updateAgent(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	var node model.AgentNode
	if err := h.db.Where("agent_id = ? AND tenant_id = ?", agentID, p.User.TenantID).First(&node).Error; err != nil {
		httpx.NotFound(c, "节点不存在")
		return
	}
	if !canManageAllNodes(p) && node.OwnerID != p.User.ID {
		httpx.Forbidden(c, "仅节点所有者或管理员可修改该节点")
		return
	}
	var req struct {
		Name              *string  `json:"name"`
		GroupName         *string  `json:"group_name"`
		OwnerID           *uint64  `json:"owner_id"`
		Enabled           *bool    `json:"enabled"`
		RemoteOnly        *bool    `json:"remote_only"`
		IsShared          *bool    `json:"is_shared"`
		PublicHost        *string  `json:"public_host"`
		MaxConcurrency    *int     `json:"max_concurrency"`
		MinFreeMemGB      *float64 `json:"min_free_mem_gb"`
		QuotaThresholdPct *int     `json:"quota_threshold_pct"`
		APIAccessEnabled  *bool    `json:"api_access_enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if req.OwnerID != nil && *req.OwnerID != node.OwnerID {
		if !canManageAllNodes(p) {
			httpx.Forbidden(c, "仅系统管理员可调整节点归属用户")
			return
		}
		var targetUser model.User
		if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, *req.OwnerID).First(&targetUser).Error; err != nil {
			httpx.BadRequest(c, "目标归属用户不存在")
			return
		}
		node.OwnerID = targetUser.ID
		h.audit.Record(c, "term", "agent_reassign_owner", fmt.Sprintf("将节点 %s (%s) 归属用户调整为 %s (%s)", node.Name, node.AgentID, targetUser.Nickname, targetUser.Username), auth.SensitiveConfig)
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
	if req.IsShared != nil {
		if !canManageAllNodes(p) {
			httpx.Forbidden(c, "仅系统管理员可设置团队公共共享测试机")
			return
		}
		node.IsShared = *req.IsShared
		// 设为共享测试机时，若未显式指定 remote_only，自动开启 remote_only 防止被 AI 编码工作流误占
		if *req.IsShared && req.RemoteOnly == nil {
			node.RemoteOnly = true
		}
	}
	if req.PublicHost != nil {
		if !canManageAllNodes(p) {
			httpx.Forbidden(c, "仅系统管理员可配置节点对外访问地址")
			return
		}
		node.PublicHost = strings.TrimSpace(*req.PublicHost)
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
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	var node model.AgentNode
	if err := h.db.Where("agent_id = ? AND tenant_id = ?", agentID, p.User.TenantID).First(&node).Error; err != nil {
		httpx.NotFound(c, "节点不存在")
		return
	}
	if !canManageAllNodes(p) && node.OwnerID != p.User.ID {
		httpx.Forbidden(c, "仅节点所有者或管理员可移除该节点")
		return
	}
	_ = h.db.Where("agent_id = ? AND tenant_id = ?", agentID, p.User.TenantID).Delete(&model.AgentNode{}).Error
	_ = h.db.Where("agent_id = ? AND tenant_id = ?", agentID, p.User.TenantID).Delete(&model.TermSession{}).Error
	httpx.OK(c, gin.H{"deleted": agentID})
}

func (h *Handler) agentMetrics(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权查看他人名下的执行节点监控")
		return
	}
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "6"))
	if hours <= 0 || hours > 168 {
		hours = 6
	}
	items, _ := h.telemetry.QueryAgentMetrics(c.Request.Context(), p.User.TenantID, agentID, time.Now().Add(-time.Duration(hours)*time.Hour))
	httpx.OK(c, gin.H{"items": items})
}

// ==================== Remote File Browser ====================

func (h *Handler) fsList(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权访问他人名下的执行节点文件系统")
		return
	}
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
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权访问他人名下的执行节点文件系统")
		return
	}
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
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权修改他人名下的执行节点文件系统")
		return
	}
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
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权操作他人名下的执行节点文件系统")
		return
	}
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
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	statusFilter := strings.ToLower(strings.TrimSpace(c.Query("status")))
	includeClosed := strings.ToLower(strings.TrimSpace(c.Query("include_closed")))
	if statusFilter == "active" || includeClosed == "false" || includeClosed == "0" {
		q = q.Where("status != ?", "closed")
	} else if statusFilter == "closed" {
		q = q.Where("status = ?", "closed")
	}
	if !canManageAllNodes(p) {
		myAgents := h.ownedAgentIDs(p)
		if len(myAgents) == 0 {
			httpx.OK(c, gin.H{"items": []model.TermSession{}})
			return
		}
		q = q.Where("agent_id IN ?", myAgents)
	}
	if aid := strings.TrimSpace(c.Query("agent_id")); aid != "" {
		if !h.canAccessAgent(p, aid) {
			httpx.OK(c, gin.H{"items": []model.TermSession{}})
			return
		}
		q = q.Where("agent_id = ?", aid)
	}
	var items []model.TermSession
	_ = q.Order("CASE WHEN status = 'closed' THEN 1 ELSE 0 END ASC, updated_at DESC").Limit(100).Find(&items).Error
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
	if !h.canAccessAgent(p, req.AgentID) {
		httpx.Forbidden(c, "只能在自己名下的执行节点上创建终端会话")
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
	p := auth.MustPrincipal(c)
	if !h.canAccessAgent(p, c.Param("agentId")) {
		httpx.Forbidden(c, "无权操作他人名下的终端会话")
		return
	}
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
	p := auth.MustPrincipal(c)
	agentID, name := c.Param("agentId"), c.Param("name")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权操作他人名下的终端会话")
		return
	}
	var sess model.TermSession
	err := h.db.Where("tenant_id = ? AND agent_id = ? AND name = ?", p.User.TenantID, agentID, name).First(&sess).Error
	// Guard: workflow sessions (wf-*) embed a one-time temporary MCP/gateway key in their init_script.
	// Once the workflow run ends or its temp key is revoked, replaying the old init_script would hit
	// 401 Unauthorized (disabled key) or run stale commands.
	staleWorkflowSession := false
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "wf-") || (err == nil && sess.RequirementID > 0) {
		var latestRun model.WorkflowRun
		if h.db.Where("tenant_id = ? AND agent_id = ? AND session_name = ?", p.User.TenantID, agentID, name).
			Order("id DESC").First(&latestRun).Error == nil {
			isRunActive := latestRun.Status == model.WfRunStarting || latestRun.Status == model.WfRunRunning
			keyDisabled := false
			if latestRun.TempMCPKeyID > 0 {
				var k model.MCPKey
				if h.db.Select("enabled").First(&k, latestRun.TempMCPKeyID).Error == nil && !k.Enabled {
					keyDisabled = true
				}
			}
			if !isRunActive || keyDisabled {
				staleWorkflowSession = true
			}
		}
	}
	h.hub.SetActivePreset(agentID, name, 0)
	if err == nil && sess.Status == "closed" {
		// Reopen a previously closed session by recreating its PTY while keeping existing metadata.
		// For ended workflow sessions, strip the stale init_script so we never replay a revoked temp key.
		now := time.Now()
		reopenInit := sess.InitScript
		banner := "\r\n\x1b[36m[AI自动化开发平台] 会话已重新打开\x1b[0m\r\n"
		if staleWorkflowSession {
			reopenInit = ""
			banner = "\r\n\x1b[33m[AI自动化开发平台] 关联工作流已结束（临时凭证已失效），已以普通交互终端打开工作目录；如需重新执行 AI，请前往需求详情点击「启动工作流」\x1b[0m\r\n"
		}
		_, _ = h.hub.EnsureSession(p.User.TenantID, p.User.ID, sess.ProjectID, sess.RequirementID, agentID, name, sess.Workdir, reopenInit, nil)
		_ = h.db.Model(&model.TermSession{}).
			Where("agent_id = ? AND name = ?", agentID, name).
			Updates(map[string]any{"status": "active", "cli_state": "idle", "cli_state_since": now, "init_script": reopenInit}).Error
		h.hub.AppendOutput(p.User.TenantID, agentID, name, banner)
		httpx.OK(c, gin.H{"restarted": true, "reopened": true, "plain_shell": staleWorkflowSession})
		return
	}
	if staleWorkflowSession {
		httpx.BadRequest(c, "该工作流会话关联的运行已结束或临时网关凭证已失效，禁止直接重启旧 AI 进程；请前往对应需求详情页重新点击「启动工作流」以签发新凭证")
		return
	}
	h.hub.ClearScreen(agentID, name)
	_ = h.hub.SendFireAndForget(agentID, "session_restart", name, nil)
	httpx.OK(c, gin.H{"restarted": true})
}

func (h *Handler) clearSession(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID, name := c.Param("agentId"), c.Param("name")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权操作他人名下的终端会话")
		return
	}
	h.hub.ClearScreen(agentID, name)
	_ = h.hub.SendPTYInput(p.User.TenantID, agentID, name, "\x0c")
	httpx.OK(c, gin.H{"cleared": true})
}

func (h *Handler) closeSession(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID, name := c.Param("agentId"), c.Param("name")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权操作他人名下的终端会话")
		return
	}
	h.hub.CloseSession(agentID, name, "用户手动关闭终端会话")
	httpx.OK(c, gin.H{"closed": true})
}

func (h *Handler) sendSessionInput(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权操作他人名下的终端会话")
		return
	}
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
	err := h.hub.SendPTYInput(p.User.TenantID, agentID, c.Param("name"), data)
	httpx.OK(c, gin.H{"sent": err == nil, "note": errStr(err)})
}

func (h *Handler) readSessionScreen(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	if !h.canAccessAgent(p, agentID) {
		httpx.Forbidden(c, "无权查看他人名下的终端屏幕")
		return
	}
	lines, _ := strconv.Atoi(c.DefaultQuery("lines", "120"))
	txt := h.hub.ReadScreen(agentID, c.Param("name"), lines)
	httpx.OK(c, gin.H{"screen": txt})
}

func (h *Handler) searchSessions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	kw := strings.TrimSpace(c.Query("q"))
	reqAgent := strings.TrimSpace(c.Query("agent_id"))
	if reqAgent != "" && !h.canAccessAgent(p, reqAgent) {
		httpx.OK(c, gin.H{"items": []any{}})
		return
	}
	items, _ := h.telemetry.SearchTermLogs(c.Request.Context(), p.User.TenantID, reqAgent, c.Query("session_name"), kw, 100)
	if !canManageAllNodes(p) {
		allowed := map[string]bool{}
		for _, id := range h.ownedAgentIDs(p) {
			allowed[id] = true
		}
		filtered := items[:0]
		for _, it := range items {
			if allowed[it.AgentID] {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) pipeline(c *gin.Context) {
	p := auth.MustPrincipal(c)
	q := h.db.Where("tenant_id = ? AND status = ?", p.User.TenantID, "active")
	if !canManageAllNodes(p) {
		myAgents := h.ownedAgentIDs(p)
		if len(myAgents) == 0 {
			httpx.OK(c, gin.H{"items": []model.TermSession{}})
			return
		}
		q = q.Where("agent_id IN ?", myAgents)
	}
	var sessions []model.TermSession
	_ = q.Order("cli_state_since ASC").Find(&sessions).Error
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
	if !h.canAccessAgent(p, req.AgentID) {
		httpx.Forbidden(c, "无权向他人名下的终端会话发送预设脚本")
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
	if !h.canAccessAgent(p, req.AgentID) {
		httpx.Forbidden(c, "无权向他人名下的终端节点创建定时输入")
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

// ==================== Agent Binary Downloads ====================

type AgentDownloadSpec struct {
	Target   string `json:"target"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Label    string `json:"label"`
	FileName string `json:"file_name"`
}

type AgentDownloadItem struct {
	AgentDownloadSpec
	Available   bool   `json:"available"`
	SizeBytes   int64  `json:"size_bytes"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	DownloadURL string `json:"download_url"`
}

var agentDownloadCatalog = []AgentDownloadSpec{
	{Target: "windows-amd64", OS: "windows", Arch: "amd64", Label: "Windows (64位)", FileName: "aidev-agent.exe"},
	{Target: "darwin-arm64", OS: "darwin", Arch: "arm64", Label: "macOS (M系列)", FileName: "aidev-agent-darwin-arm64"},
	{Target: "darwin-amd64", OS: "darwin", Arch: "amd64", Label: "macOS (Intel)", FileName: "aidev-agent-darwin-amd64"},
	{Target: "linux-amd64", OS: "linux", Arch: "amd64", Label: "Linux (64位)", FileName: "aidev-agent-linux-amd64"},
}

func lookupAgentDownloadSpec(rawTarget string) (AgentDownloadSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(rawTarget))
	switch key {
	case "windows", "win", "win64", "windows-amd64", "aidev-agent.exe":
		key = "windows-amd64"
	case "darwin-arm64", "macos-arm64", "macos", "darwin", "mac", "ios", "aidev-agent-darwin-arm64":
		key = "darwin-arm64"
	case "darwin-amd64", "macos-amd64", "macos-intel", "mac-intel", "aidev-agent-darwin-amd64":
		key = "darwin-amd64"
	case "linux", "linux-amd64", "aidev-agent-linux-amd64":
		key = "linux-amd64"
	}
	for _, spec := range agentDownloadCatalog {
		if spec.Target == key {
			return spec, true
		}
	}
	return AgentDownloadSpec{}, false
}

func (h *Handler) candidateAgentDirs() []string {
	var raw []string
	if h.agentBinDir != "" {
		raw = append(raw, h.agentBinDir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		raw = append(raw, filepath.Join(exeDir, "agents"), filepath.Join(exeDir, "..", "agent"))
	}
	raw = append(raw, "./agents", "../agent")
	if h.webDistDir != "" {
		raw = append(raw, filepath.Join(h.webDistDir, "agents"))
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean := filepath.Clean(d)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func (h *Handler) resolveAgentBinary(fileName string) (string, os.FileInfo, bool) {
	safeName := filepath.Base(strings.TrimSpace(fileName))
	if safeName == "" || safeName == "." || safeName == ".." {
		return "", nil, false
	}
	for _, dir := range h.candidateAgentDirs() {
		full := filepath.Join(dir, safeName)
		if info, err := os.Stat(full); err == nil && !info.IsDir() && info.Size() > 0 {
			return full, info, true
		}
	}
	return "", nil, false
}

func (h *Handler) listAgentDownloads(c *gin.Context) {
	items := make([]AgentDownloadItem, 0, len(agentDownloadCatalog))
	for _, spec := range agentDownloadCatalog {
		item := AgentDownloadItem{
			AgentDownloadSpec: spec,
			DownloadURL:       "/api/v1/term/agent-downloads/" + spec.Target,
		}
		if _, info, ok := h.resolveAgentBinary(spec.FileName); ok {
			item.Available = true
			item.SizeBytes = info.Size()
			item.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
		items = append(items, item)
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) downloadAgentBinary(c *gin.Context) {
	spec, ok := lookupAgentDownloadSpec(c.Param("target"))
	if !ok {
		httpx.NotFound(c, "不支持的 Agent 平台类型")
		return
	}
	fullPath, _, found := h.resolveAgentBinary(spec.FileName)
	if !found {
		httpx.NotFound(c, fmt.Sprintf("服务端尚未部署 %s 安装包（%s）", spec.Label, spec.FileName))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", spec.FileName))
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "no-cache")
	c.File(fullPath)
}
