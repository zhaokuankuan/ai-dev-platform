package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db    *gorm.DB
	srv   *Server
	audit *auth.AuditLogger
}

func NewHandler(db *gorm.DB, srv *Server, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, srv: srv, audit: audit}
}

func (h *Handler) RegisterPublicRoutes(root *gin.Engine, api *gin.RouterGroup) {
	// MCP Protocol Endpoints (Auth via MCP Key)
	root.POST("/mcp/v1", h.handleStreamableHTTP)
	root.GET("/mcp/v1/sse", h.handleSSE)
	root.POST("/mcp/v1/messages", h.handleSSEMessage)

	// Dynamic Live Manual (Public)
	api.GET("/mcp/manual/view", h.manualMarkdown)
	api.GET("/mcp/manual.json", h.manualJSON)
}

func (h *Handler) RegisterProtectedRoutes(api *gin.RouterGroup) {
	mcpGrp := api.Group("", auth.RequireGlobalPerm(auth.PermMCPUse))
	mcpGrp.GET("/my/mcp-keys", h.listKeys)
	mcpGrp.POST("/my/mcp-keys", h.createKey)
	mcpGrp.PUT("/my/mcp-keys/:id", h.updateKey)
	mcpGrp.DELETE("/my/mcp-keys/:id", h.deleteKey)
	mcpGrp.POST("/my/mcp-keys/:id/reveal", h.revealKey)
	mcpGrp.GET("/mcp/tools", h.listRegisteredTools)
}

func extractMCPKey(c *gin.Context) string {
	if authz := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	if k := c.GetHeader("X-API-Key"); k != "" {
		return strings.TrimSpace(k)
	}
	return strings.TrimSpace(c.Query("key"))
}

func (h *Handler) handleStreamableHTTP(c *gin.Context) {
	key, err := h.srv.AuthenticateKey(extractMCPKey(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: -32001, Message: err.Error()},
		})
		return
	}
	var req JSONRPCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: -32700, Message: "无效的 JSON-RPC 请求体"},
		})
		return
	}
	resp := h.srv.HandleJSONRPC(c.Request.Context(), key, req)
	c.Header("MCP-Protocol-Version", ProtocolVersion)
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) handleSSE(c *gin.Context) {
	if _, err := h.srv.AuthenticateKey(extractMCPKey(c)); err != nil {
		httpx.Unauthorized(c, err.Error())
		return
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	sid := hex.EncodeToString(b)
	ch := make(chan []byte, 32)
	h.srv.sseMu.Lock()
	h.srv.sseClients[sid] = ch
	h.srv.sseMu.Unlock()
	defer func() {
		h.srv.sseMu.Lock()
		delete(h.srv.sseClients, sid)
		h.srv.sseMu.Unlock()
	}()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return
	}
	_, _ = fmt.Fprintf(c.Writer, "event: endpoint\ndata: /mcp/v1/messages?session_id=%s\n\n", sid)
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case msg := <-ch:
			_, _ = fmt.Fprintf(c.Writer, "event: message\ndata: %s\n\n", string(msg))
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(c.Writer, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (h *Handler) handleSSEMessage(c *gin.Context) {
	key, err := h.srv.AuthenticateKey(extractMCPKey(c))
	if err != nil {
		httpx.Unauthorized(c, err.Error())
		return
	}
	var req JSONRPCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "无效 JSON-RPC")
		return
	}
	resp := h.srv.HandleJSONRPC(c.Request.Context(), key, req)
	sid := c.Query("session_id")
	if sid != "" {
		h.srv.sseMu.Lock()
		ch, ok := h.srv.sseClients[sid]
		h.srv.sseMu.Unlock()
		if ok {
			b, _ := json.Marshal(resp)
			select {
			case ch <- b:
			default:
			}
			c.Status(http.StatusAccepted)
			return
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) manualMarkdown(c *gin.Context) {
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(h.srv.RenderManualMarkdown(baseURL)))
}

func (h *Handler) manualJSON(c *gin.Context) {
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, c.Request.Host)
	httpx.OK(c, gin.H{
		"platform":         "AI自动化开发平台",
		"version":          config.BuildVersion,
		"protocol_version": ProtocolVersion,
		"endpoints": gin.H{
			"streamable_http": baseURL + "/mcp/v1",
			"sse":             baseURL + "/mcp/v1/sse",
			"manual_markdown": baseURL + "/api/v1/mcp/manual/view",
		},
		"tools": h.srv.Tools(),
	})
}

func (h *Handler) listRegisteredTools(c *gin.Context) {
	httpx.OK(c, gin.H{"protocol_version": ProtocolVersion, "tools": h.srv.Tools()})
}

// ==================== MCP Key Management ====================

func (h *Handler) listKeys(c *gin.Context) {
	p := auth.MustPrincipal(c)
	q := h.db.Where("tenant_id = ?", p.User.TenantID)
	if !p.IsSystemAdmin {
		q = q.Where("user_id = ?", p.User.ID)
	}
	if c.Query("include_temp") != "1" {
		q = q.Where("key_type IN ?", []string{"normal", "admin", "node"})
	}
	var items []model.MCPKey
	_ = q.Order("id DESC").Find(&items).Error
	for i := range items {
		items[i].ProjectIDs = decodeUint64s(items[i].ProjectIDsJSON)
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createKey(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name              string   `json:"name" binding:"required"`
		KeyType           string   `json:"key_type"`
		Writable          bool     `json:"writable"`
		RateLimitRPM      int      `json:"rate_limit_rpm"`
		ScopeType         string   `json:"scope_type"`
		ProjectIDs        []uint64 `json:"project_ids"`
		AllowWorkflowEdit bool     `json:"allow_workflow_edit"`
		AllowSkillEdit    bool     `json:"allow_skill_edit"`
		ExpireDays        int      `json:"expire_days"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请输入 Key 名称")
		return
	}
	if req.KeyType != "admin" && req.KeyType != "node" {
		req.KeyType = "normal"
	}
	if req.RateLimitRPM <= 0 {
		req.RateLimitRPM = 6000
	}
	if req.ScopeType == "" {
		req.ScopeType = "all"
	}
	rawBytes := make([]byte, 20)
	_, _ = rand.Read(rawBytes)
	plain := "mcp_" + hex.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(plain))
	var exp *time.Time
	if req.ExpireDays > 0 {
		t := time.Now().AddDate(0, 0, req.ExpireDays)
		exp = &t
	}
	projB, _ := json.Marshal(req.ProjectIDs)
	k := &model.MCPKey{
		TenantID:          p.User.TenantID,
		UserID:            p.User.ID,
		Name:              strings.TrimSpace(req.Name),
		KeyPrefix:         plain[:12] + "...",
		KeyPlaintext:      plain,
		KeyHash:           hex.EncodeToString(sum[:]),
		KeyType:           req.KeyType,
		Writable:          req.Writable,
		Enabled:           true,
		RateLimitRPM:      req.RateLimitRPM,
		ScopeType:         req.ScopeType,
		ProjectIDsJSON:    string(projB),
		ProjectIDs:        req.ProjectIDs,
		AllowWorkflowEdit: req.AllowWorkflowEdit,
		AllowSkillEdit:    req.AllowSkillEdit,
		ExpiresAt:         exp,
	}
	if err := h.db.Create(k).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	h.audit.Record(c, "mcp", "key_create", "签发 MCP Key: "+k.Name, auth.SensitiveAuth)
	httpx.OK(c, gin.H{"key": k, "plaintext": plain})
}

func (h *Handler) updateKey(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var k model.MCPKey
	if err := h.db.First(&k, id).Error; err != nil {
		httpx.NotFound(c, "MCP Key 不存在")
		return
	}
	var req struct {
		Name         *string  `json:"name"`
		Writable     *bool    `json:"writable"`
		Enabled      *bool    `json:"enabled"`
		RateLimitRPM *int     `json:"rate_limit_rpm"`
		ProjectIDs   []uint64 `json:"project_ids"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		k.Name = strings.TrimSpace(*req.Name)
	}
	if req.Writable != nil {
		k.Writable = *req.Writable
	}
	if req.Enabled != nil {
		k.Enabled = *req.Enabled
	}
	if req.RateLimitRPM != nil && *req.RateLimitRPM > 0 {
		k.RateLimitRPM = *req.RateLimitRPM
	}
	if req.ProjectIDs != nil {
		b, _ := json.Marshal(req.ProjectIDs)
		k.ProjectIDsJSON = string(b)
	}
	_ = h.db.Save(&k).Error
	k.ProjectIDs = decodeUint64s(k.ProjectIDsJSON)
	httpx.OK(c, k)
}

func (h *Handler) deleteKey(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.MCPKey{}, id).Error
	h.audit.Record(c, "mcp", "key_delete", fmt.Sprintf("删除 MCP Key #%d", id), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) revealKey(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var k model.MCPKey
	if err := h.db.First(&k, id).Error; err != nil {
		httpx.NotFound(c, "MCP Key 不存在")
		return
	}
	if !p.IsSystemAdmin && k.UserID != p.User.ID {
		httpx.Forbidden(c, "仅本人或管理员可查看明文")
		return
	}
	h.audit.Record(c, "mcp", "key_reveal", "查看 MCP Key 明文: "+k.Name, auth.SensitiveAuth)
	httpx.OK(c, gin.H{"id": k.ID, "plaintext": k.KeyPlaintext})
}
