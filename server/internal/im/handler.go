package im

import (
	"encoding/json"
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

type IMEventMeta struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Group string `json:"group"`
}

func AllIMEvents() []IMEventMeta {
	return []IMEventMeta{
		{Key: "req_created", Label: "新需求录入", Group: "需求流转"},
		{Key: "req_review_passed", Label: "需求审核通过", Group: "需求流转"},
		{Key: "req_rejected", Label: "需求被打回/驳回", Group: "需求流转"},
		{Key: "req_dev_started", Label: "需求进入开发", Group: "需求流转"},
		{Key: "req_progress_updated", Label: "开发进度更新", Group: "需求流转"},
		{Key: "req_dev_done", Label: "开发完成待上线", Group: "需求流转"},
		{Key: "req_released", Label: "需求发布至测试环境", Group: "需求流转"},
		{Key: "req_testing_ready", Label: "进入待测试验收", Group: "需求流转"},
		{Key: "req_completed", Label: "验收通过已完成", Group: "需求流转"},
		{Key: "req_reworked", Label: "测试退回返工", Group: "需求流转"},
		{Key: "workflow_started", Label: "AI 工作流启动", Group: "AI 工作流"},
		{Key: "workflow_blocked", Label: "AI 阻塞 / 需人工介入", Group: "AI 工作流"},
		{Key: "workflow_completed", Label: "AI 工作流完成", Group: "AI 工作流"},
		{Key: "bypass_auth_pending", Label: "高危扩展授权待审批", Group: "质量与审批"},
		{Key: "qa_gate_failed", Label: "自动化回归/闸门告警", Group: "质量与审批"},
		{Key: "daily_summary", Label: "每日项目进展汇总", Group: "汇总通知"},
	}
}

func decodeMentionRules(raw string) []model.IMMentionRule {
	var out []model.IMMentionRule
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = []model.IMMentionRule{}
	}
	return out
}

func encodeMentionRules(rules []model.IMMentionRule) string {
	if len(rules) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(rules)
	return string(b)
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	// Event catalog & personal private push channels (available to all authenticated users)
	api.GET("/im-channels/events", h.listEventCatalog)
	api.GET("/my/im-channels", h.listMyChannels)
	api.POST("/my/im-channels", h.createMyChannel)
	api.PUT("/my/im-channels/:id", h.updateMyChannel)
	api.DELETE("/my/im-channels/:id", h.deleteMyChannel)
	api.POST("/my/im-channels/:id/test", h.testMyChannel)

	imGrp := api.Group("", auth.RequireGlobalPerm(auth.PermIMManage))
	imGrp.GET("/im-channels", h.listChannels)
	imGrp.POST("/im-channels", h.createChannel)
	imGrp.PUT("/im-channels/:id", h.updateChannel)
	imGrp.DELETE("/im-channels/:id", h.deleteChannel)
	imGrp.POST("/im-channels/:id/test", h.testChannel)
	imGrp.POST("/im-channels/:id/inbound", h.inboundMessage)
}

func (h *Handler) listEventCatalog(c *gin.Context) {
	httpx.OK(c, gin.H{"events": AllIMEvents()})
}

func (h *Handler) listChannels(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.IMChannel
	_ = h.db.Where("tenant_id = ? AND owner_user_id = 0", p.User.TenantID).Order("id DESC").Find(&items).Error
	for i := range items {
		items[i].ProjectIDs = auth.DecodeUint64Slice(items[i].ProjectIDsJSON)
		items[i].Events = auth.DecodeStringSlice(items[i].EventsJSON)
		items[i].MentionRules = decodeMentionRules(items[i].MentionRulesJSON)
	}
	httpx.OK(c, gin.H{"items": items, "event_catalog": AllIMEvents()})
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
		ProjectIDs           []uint64              `json:"project_ids"`
		Events               []string              `json:"events"`
		MentionRules         []model.IMMentionRule `json:"mention_rules"`
		DefaultChatProjectID uint64                `json:"default_chat_project_id"`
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
		MentionRulesJSON:     encodeMentionRules(req.MentionRules),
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
	ch.MentionRules = decodeMentionRules(ch.MentionRulesJSON)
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
		ProjectIDs           []uint64              `json:"project_ids"`
		Events               []string              `json:"events"`
		MentionRules         []model.IMMentionRule `json:"mention_rules"`
		DefaultChatProjectID *uint64               `json:"default_chat_project_id"`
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
	if req.MentionRules != nil {
		ch.MentionRulesJSON = encodeMentionRules(req.MentionRules)
	}
	if req.DefaultChatProjectID != nil {
		ch.DefaultChatProjectID = *req.DefaultChatProjectID
	}
	_ = h.db.Save(&ch).Error
	ch.ProjectIDs = auth.DecodeUint64Slice(ch.ProjectIDsJSON)
	ch.Events = auth.DecodeStringSlice(ch.EventsJSON)
	ch.MentionRules = decodeMentionRules(ch.MentionRulesJSON)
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

// ==================== Personal Private Push Channels (max 5 per user) ====================

func (h *Handler) listMyChannels(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.IMChannel
	_ = h.db.Where("tenant_id = ? AND owner_user_id = ?", p.User.TenantID, p.User.ID).Order("id DESC").Find(&items).Error
	for i := range items {
		items[i].ProjectIDs = auth.DecodeUint64Slice(items[i].ProjectIDsJSON)
		items[i].Events = auth.DecodeStringSlice(items[i].EventsJSON)
		items[i].MentionRules = decodeMentionRules(items[i].MentionRulesJSON)
	}
	httpx.OK(c, gin.H{"items": items, "max_channels": 5, "event_catalog": AllIMEvents()})
}

func (h *Handler) createMyChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var cnt int64
	h.db.Model(&model.IMChannel{}).Where("tenant_id = ? AND owner_user_id = ?", p.User.TenantID, p.User.ID).Count(&cnt)
	if cnt >= 5 {
		httpx.BadRequest(c, "个人私有推送通道最多配置 5 条，请删除旧通道后再添加")
		return
	}
	var req struct {
		Name          string                `json:"name" binding:"required"`
		Platform      string                `json:"platform" binding:"required"`
		WebhookURL    string                `json:"webhook_url" binding:"required"`
		WebhookSecret string                `json:"webhook_secret"`
		Keyword       string                `json:"keyword"`
		ProjectIDs    []uint64              `json:"project_ids"`
		Events        []string              `json:"events"`
		MentionRules  []model.IMMentionRule `json:"mention_rules"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "通道名称、平台与 Webhook 地址必填")
		return
	}
	if req.Platform != "feishu" && req.Platform != "dingtalk" {
		httpx.BadRequest(c, "平台仅支持 feishu 或 dingtalk")
		return
	}
	if len(req.Events) == 0 {
		req.Events = []string{"req_testing_ready", "workflow_blocked", "bypass_auth_pending", "qa_gate_failed"}
	}
	ch := &model.IMChannel{
		TenantID:         p.User.TenantID,
		OwnerUserID:      p.User.ID,
		Name:             strings.TrimSpace(req.Name),
		Platform:         req.Platform,
		Mode:             "webhook",
		WebhookURL:       strings.TrimSpace(req.WebhookURL),
		WebhookSecret:    strings.TrimSpace(req.WebhookSecret),
		Keyword:          strings.TrimSpace(req.Keyword),
		Enabled:          true,
		ProjectIDsJSON:   auth.EncodeUint64Slice(req.ProjectIDs),
		EventsJSON:       auth.EncodeStringSlice(req.Events),
		MentionRulesJSON: encodeMentionRules(req.MentionRules),
		LastStatus:       "ready",
		CreatedBy:        p.User.ID,
	}
	if err := h.db.Create(ch).Error; err != nil {
		httpx.InternalError(c, err.Error())
		return
	}
	ch.ProjectIDs = req.ProjectIDs
	ch.Events = req.Events
	ch.MentionRules = decodeMentionRules(ch.MentionRulesJSON)
	httpx.OK(c, ch)
}

func (h *Handler) updateMyChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.IMChannel
	if err := h.db.Where("tenant_id = ? AND id = ? AND owner_user_id = ?", p.User.TenantID, id, p.User.ID).First(&ch).Error; err != nil {
		httpx.NotFound(c, "个人推送通道不存在")
		return
	}
	var req struct {
		Name          *string               `json:"name"`
		WebhookURL    *string               `json:"webhook_url"`
		WebhookSecret *string               `json:"webhook_secret"`
		Keyword       *string               `json:"keyword"`
		Enabled       *bool                 `json:"enabled"`
		ProjectIDs    []uint64              `json:"project_ids"`
		Events        []string              `json:"events"`
		MentionRules  []model.IMMentionRule `json:"mention_rules"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		ch.Name = strings.TrimSpace(*req.Name)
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
	if req.Enabled != nil {
		ch.Enabled = *req.Enabled
	}
	if req.ProjectIDs != nil {
		ch.ProjectIDsJSON = auth.EncodeUint64Slice(req.ProjectIDs)
	}
	if req.Events != nil {
		ch.EventsJSON = auth.EncodeStringSlice(req.Events)
	}
	if req.MentionRules != nil {
		ch.MentionRulesJSON = encodeMentionRules(req.MentionRules)
	}
	_ = h.db.Save(&ch).Error
	ch.ProjectIDs = auth.DecodeUint64Slice(ch.ProjectIDsJSON)
	ch.Events = auth.DecodeStringSlice(ch.EventsJSON)
	ch.MentionRules = decodeMentionRules(ch.MentionRulesJSON)
	httpx.OK(c, ch)
}

func (h *Handler) deleteMyChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ? AND owner_user_id = ?", p.User.TenantID, id, p.User.ID).Delete(&model.IMChannel{}).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) testMyChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.IMChannel
	if err := h.db.Where("tenant_id = ? AND id = ? AND owner_user_id = ?", p.User.TenantID, id, p.User.ID).First(&ch).Error; err != nil {
		httpx.NotFound(c, "个人推送通道不存在")
		return
	}
	err := h.svc.SendWebhook(c.Request.Context(), &ch, "个人私有推送通道连通性测试", fmt.Sprintf("你好 **%s**，您的个人私有通知通道已就绪。", p.User.Nickname))
	if err != nil {
		httpx.OK(c, gin.H{"ok": false, "error": err.Error()})
		return
	}
	httpx.OK(c, gin.H{"ok": true, "message": "个人推送测试消息发送成功"})
}
