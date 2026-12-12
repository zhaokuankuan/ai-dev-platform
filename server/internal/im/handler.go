package im

import (
	"fmt"
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db    *gorm.DB
	svc   *Service
	audit *auth.AuditLogger
}

func NewHandler(db *gorm.DB, svc *Service, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, svc: svc, audit: audit}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	imGrp := api.Group("", auth.RequireGlobalPerm(auth.PermIMManage))
	imGrp.GET("/im-channels", h.listChannels)
	imGrp.POST("/im-channels", h.createChannel)
	imGrp.PUT("/im-channels/:id", h.updateChannel)
	imGrp.DELETE("/im-channels/:id", h.deleteChannel)
	imGrp.POST("/im-channels/:id/test", h.testChannel)
	imGrp.POST("/im-channels/:id/inbound", h.inboundMessage)
}

func (h *Handler) listChannels(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.IMChannel
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("id DESC").Find(&items).Error
	for i := range items {
		items[i].ProjectIDs = auth.DecodeUint64Slice(items[i].ProjectIDsJSON)
		items[i].Events = auth.DecodeStringSlice(items[i].EventsJSON)
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name                 string   `json:"name" binding:"required"`
		Platform             string   `json:"platform" binding:"required"` // feishu | dingtalk
		Mode                 string   `json:"mode"`                        // webhook | bot_ws
		WebhookURL           string   `json:"webhook_url"`
		WebhookSecret        string   `json:"webhook_secret"`
		Keyword              string   `json:"keyword"`
		AppID                string   `json:"app_id"`
		AppSecret            string   `json:"app_secret"`
		Enabled              *bool    `json:"enabled"`
		ProjectIDs           []uint64 `json:"project_ids"`
		Events               []string `json:"events"`
		DefaultChatProjectID uint64   `json:"default_chat_project_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "通道名称与平台必填")
		return
	}
	if req.Platform != "feishu" && req.Platform != "dingtalk" {
		httpx.BadRequest(c, "平台仅支持 feishu 或 dingtalk")
		return
	}
	if req.Mode != "bot_ws" {
		req.Mode = "webhook"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if len(req.Events) == 0 {
		req.Events = []string{"req_created", "req_status_changed", "workflow_blocked", "daily_summary"}
	}
	ch := &model.IMChannel{
		TenantID:             p.User.TenantID,
		Name:                 strings.TrimSpace(req.Name),
		Platform:             req.Platform,
		Mode:                 req.Mode,
		WebhookURL:           strings.TrimSpace(req.WebhookURL),
		WebhookSecret:        strings.TrimSpace(req.WebhookSecret),
		Keyword:              strings.TrimSpace(req.Keyword),
		AppID:                strings.TrimSpace(req.AppID),
		AppSecret:            strings.TrimSpace(req.AppSecret),
		Enabled:              enabled,
		ProjectIDsJSON:       auth.EncodeUint64Slice(req.ProjectIDs),
		EventsJSON:           auth.EncodeStringSlice(req.Events),
		DefaultChatProjectID: req.DefaultChatProjectID,
		LastStatus:           "ready",
		CreatedBy:            p.User.ID,
	}
	if err := h.db.Create(ch).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	ch.ProjectIDs = req.ProjectIDs
	ch.Events = req.Events
	h.audit.Record(c, "im", "channel_create", fmt.Sprintf("新增 %s 通道 %s (%s)", ch.Platform, ch.Name, ch.Mode), auth.SensitiveConfig)
	httpx.OK(c, ch)
}

func (h *Handler) updateChannel(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.IMChannel
	if err := h.db.First(&ch, id).Error; err != nil {
		httpx.NotFound(c, "IM 通道不存在")
		return
	}
	var req struct {
		Name                 *string  `json:"name"`
		Mode                 *string  `json:"mode"`
		WebhookURL           *string  `json:"webhook_url"`
		WebhookSecret        *string  `json:"webhook_secret"`
		Keyword              *string  `json:"keyword"`
		AppID                *string  `json:"app_id"`
		AppSecret            *string  `json:"app_secret"`
		Enabled              *bool    `json:"enabled"`
		ProjectIDs           []uint64 `json:"project_ids"`
		Events               []string `json:"events"`
		DefaultChatProjectID *uint64  `json:"default_chat_project_id"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		ch.Name = strings.TrimSpace(*req.Name)
	}
	if req.Mode != nil && *req.Mode != "" {
		ch.Mode = *req.Mode
	}
	if req.WebhookURL != nil {
		ch.WebhookURL = strings.TrimSpace(*req.WebhookURL)
	}
	if req.WebhookSecret != nil && *req.WebhookSecret != "" {
		ch.WebhookSecret = strings.TrimSpace(*req.WebhookSecret)
	}
	if req.Keyword != nil {
		ch.Keyword = strings.TrimSpace(*req.Keyword)
	}
	if req.AppID != nil {
		ch.AppID = strings.TrimSpace(*req.AppID)
	}
	if req.AppSecret != nil && *req.AppSecret != "" {
		ch.AppSecret = strings.TrimSpace(*req.AppSecret)
	}
	if req.Enabled != nil {
		ch.Enabled = *req.Enabled
	}
	if req.ProjectIDs != nil {
		ch.ProjectIDsJSON = auth.EncodeUint64Slice(req.ProjectIDs)
	}
	if req.Events != nil {
		ch.EventsJSON = auth.EncodeStringSlice(req.Events)
	}
	if req.DefaultChatProjectID != nil {
		ch.DefaultChatProjectID = *req.DefaultChatProjectID
	}
	_ = h.db.Save(&ch).Error
	ch.ProjectIDs = auth.DecodeUint64Slice(ch.ProjectIDsJSON)
	ch.Events = auth.DecodeStringSlice(ch.EventsJSON)
	httpx.OK(c, ch)
}

func (h *Handler) deleteChannel(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.IMChannel{}, id).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) testChannel(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.IMChannel
	if err := h.db.First(&ch, id).Error; err != nil {
		httpx.NotFound(c, "IM 通道不存在")
		return
	}
	if ch.WebhookURL == "" {
		httpx.OK(c, gin.H{"ok": true, "mode": ch.Mode, "message": "双向 Bot 长连接通道配置有效，可通过「模拟 @Bot 入站」直接测试路由至智能会话"})
		return
	}
	err := h.svc.SendWebhook(c.Request.Context(), &ch, "AI自动化开发平台 通知连通性测试", "收到此消息说明 **Webhook 加签与推送通道** 已配置成功。")
	if err != nil {
		httpx.OK(c, gin.H{"ok": false, "error": err.Error()})
		return
	}
	httpx.OK(c, gin.H{"ok": true, "message": "Webhook 测试消息发送成功"})
}

func (h *Handler) inboundMessage(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.IMChannel
	if err := h.db.First(&ch, id).Error; err != nil {
		httpx.NotFound(c, "IM 通道不存在")
		return
	}
	var req struct {
		SenderName string `json:"sender_name"`
		Content    string `json:"content" binding:"required"`
		ChatID     uint64 `json:"chat_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请输入消息内容")
		return
	}
	chat, msg, err := h.svc.RouteInboundBotMessage(&ch, req.SenderName, req.Content, req.ChatID)
	if err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	httpx.OK(c, gin.H{"chat": chat, "message": msg})
}
