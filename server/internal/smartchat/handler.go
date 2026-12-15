package smartchat

import (
	"crypto/rand"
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
	"ai-dev-platform/server/internal/requirement"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db                   *gorm.DB
	authSvc              *auth.Service
	reqSvc               *requirement.Service
	svc                  *Service
	audit                *auth.AuditLogger
	OnRequirementCreated func(tenantID, userID uint64, userName string, reqID uint64)
	OnStartWorkflow      func(tenantID, userID uint64, userName string, reqID uint64) error
}

func NewHandler(db *gorm.DB, authSvc *auth.Service, reqSvc *requirement.Service, svc *Service, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, authSvc: authSvc, reqSvc: reqSvc, svc: svc, audit: audit}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/smart-chats/tool-modes", h.ListToolModes)
	rg.GET("/smart-chats/list-events", h.ListEventsSSE)
	rg.GET("/smart-chats", h.ListChats)
	rg.POST("/smart-chats", h.CreateChat)
	rg.GET("/smart-chats/:id", h.GetChat)
	rg.GET("/smart-chats/:id/preview", h.PreviewChat)
	rg.DELETE("/smart-chats/:id", h.DeleteChat)
	rg.GET("/smart-chats/:id/events", h.ChatEventsSSE)
	rg.POST("/smart-chats/:id/messages", h.SendMessage)
	rg.POST("/smart-chats/:id/stop", h.Stop)
	rg.POST("/smart-chats/:id/retry", h.Retry)
	rg.PUT("/smart-chats/:id/title", h.UpdateTitle)
	rg.PUT("/smart-chats/:id/model", h.UpdateModel)
	rg.PUT("/smart-chats/:id/archive", h.ToggleArchive)
	rg.POST("/smart-chats/:id/end", h.EndChat)
	rg.POST("/smart-chats/:id/copy", h.CopyChat)
	rg.POST("/smart-chats/:id/tool-mode/end", h.EndToolMode)

	// Drafts
	rg.POST("/smart-chats/:id/drafts", h.CreateManualDraft)
	rg.POST("/smart-chats/:id/extract-drafts", h.ExtractDrafts)
	rg.PUT("/smart-chats/:id/drafts/:no", h.UpdateDraft)
	rg.POST("/smart-chats/:id/drafts/:no/abandon", h.AbandonDraft)
	rg.POST("/smart-chats/:id/drafts/:no/restore", h.RestoreDraft)
	rg.GET("/smart-chats/:id/drafts/:no/duplicates", h.CheckDuplicates)
	rg.POST("/smart-chats/:id/drafts/:no/enter", h.EnterDraft)

	// Req Edit Suggestion Cards
	rg.POST("/smart-chats/:id/req-edits", h.CreateReqEdit)
	rg.POST("/smart-chats/:id/req-edits/:no/apply", h.ApplyReqEdit)
	rg.POST("/smart-chats/:id/req-edits/:no/abandon", h.AbandonReqEdit)

	// Shares & Co-Chat Members
	rg.GET("/smart-chats/:id/shares", h.ListShares)
	rg.POST("/smart-chats/:id/shares", h.CreateShare)
	rg.DELETE("/smart-chats/:id/shares/:sid", h.RevokeShare)
	rg.PUT("/smart-chats/:id/members/perms", h.UpdateMemberPerms)
	rg.DELETE("/smart-chats/:id/members/:uid", h.RemoveMember)

	// Share Token Endpoints
	rg.GET("/smart-chat-shares/:token", h.InspectShare)
	rg.POST("/smart-chat-shares/:token/join", h.JoinShare)
	rg.POST("/smart-chat-shares/:token/copy", h.CopyFromShare)
}

func (h *Handler) ListToolModes(c *gin.Context) {
	httpx.OK(c, ToolModes())
}

func (h *Handler) ListEventsSSE(c *gin.Context) {
	ch, unsub := h.svc.Hub().SubscribeList()
	defer unsub()
	streamSSE(c, ch)
}

func (h *Handler) ChatEventsSSE(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	ch, unsub := h.svc.Hub().SubscribeChat(chat.ID)
	defer unsub()
	streamSSE(c, ch)
}

func streamSSE(c *gin.Context, ch <-chan Event) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return
	}
	_, _ = fmt.Fprint(c.Writer, "event: hello\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(c.Writer, "event: ping\ndata: {}\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			evName := strings.TrimSpace(ev.Type)
			if evName == "" {
				evName = "message"
			}
			_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", evName, MarshalEventData(ev))
			flusher.Flush()
		}
	}
}

func (h *Handler) ListChats(c *gin.Context) {
	p := auth.MustPrincipal(c)
	scope := c.DefaultQuery("scope", "mine") // mine | archived | all
	kw := strings.TrimSpace(c.Query("keyword"))
	state := strings.TrimSpace(c.Query("state"))

	// Determine chat IDs joined as co-chat member
	var joinedIDs []uint64
	h.db.Model(&model.SmartChatMember{}).Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Pluck("chat_id", &joinedIDs)

	q := h.db.Model(&model.SmartChat{}).Where("tenant_id = ?", p.User.TenantID)
	switch scope {
	case "archived":
		q = q.Where("creator_id = ? AND archived = ?", p.User.ID, true)
	case "all":
		if !p.IsSystemAdmin {
			if len(joinedIDs) > 0 {
				q = q.Where("creator_id = ? OR id IN ?", p.User.ID, joinedIDs)
			} else {
				q = q.Where("creator_id = ?", p.User.ID)
			}
		}
	default: // mine (owned + joined, not archived)
		if len(joinedIDs) > 0 {
			q = q.Where("(creator_id = ? OR id IN ?) AND archived = ?", p.User.ID, joinedIDs, false)
		} else {
			q = q.Where("creator_id = ? AND archived = ?", p.User.ID, false)
		}
	}
	if state != "" {
		q = q.Where("state = ?", state)
	}
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("title LIKE ?", like)
	}

	var chats []model.SmartChat
	_ = q.Order("last_message_at DESC, id DESC").Limit(150).Find(&chats).Error

	// Enrich with project IDs, creator name, pending drafts count
	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	uMap := map[uint64]string{}
	for _, u := range users {
		uMap[u.ID] = u.Nickname
	}
	var projs []model.Project
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&projs).Error
	pMap := map[uint64]string{}
	for _, pr := range projs {
		pMap[pr.ID] = pr.Name
	}

	type chatRow struct {
		model.SmartChat
		CreatorName   string   `json:"creator_name"`
		ProjectIDs    []uint64 `json:"project_ids"`
		ProjectNames  []string `json:"project_names"`
		PendingDrafts int64    `json:"pending_drafts"`
		PendingEdits  int64    `json:"pending_edits"`
		IsCoChat      bool     `json:"is_co_chat"`
	}
	out := make([]chatRow, 0, len(chats))
	for _, ch := range chats {
		var pLinks []model.SmartChatProject
		_ = h.db.Where("chat_id = ?", ch.ID).Find(&pLinks).Error
		pIDs := make([]uint64, 0, len(pLinks))
		pNames := make([]string, 0, len(pLinks))
		for _, pl := range pLinks {
			pIDs = append(pIDs, pl.ProjectID)
			if name := pMap[pl.ProjectID]; name != "" {
				pNames = append(pNames, name)
			}
		}
		var pd, pe int64
		h.db.Model(&model.SmartChatDraft{}).Where("chat_id = ? AND status = ?", ch.ID, model.DraftStatusPending).Count(&pd)
		h.db.Model(&model.SmartChatReqEdit{}).Where("chat_id = ? AND status = ?", ch.ID, model.ReqEditPending).Count(&pe)
		out = append(out, chatRow{
			SmartChat:     ch,
			CreatorName:   uMap[ch.CreatorID],
			ProjectIDs:    pIDs,
			ProjectNames:  pNames,
			PendingDrafts: pd,
			PendingEdits:  pe,
			IsCoChat:      ch.CreatorID != p.User.ID,
		})
	}
	httpx.OK(c, gin.H{"items": out, "total": len(out)})
}

func (h *Handler) CreateChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Title      string   `json:"title"`
		ProjectIDs []uint64 `json:"project_ids"`
		Mode       string   `json:"mode"` // api | cli
		ToolMode   string   `json:"tool_mode"`
		ChannelID  uint64   `json:"channel_id"`
		ModelName  string   `json:"model_name"`
		Effort     string   `json:"effort"`
		AgentID    string   `json:"agent_id"`
		InitPrompt string   `json:"init_prompt"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	mode := req.Mode
	if mode != "cli" {
		mode = "api"
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "新智能会话"
	}
	effort := req.Effort
	if effort == "" {
		effort = "medium"
	}
	agentID := strings.TrimSpace(req.AgentID)
	if agentID != "" && !p.IsSystemAdmin {
		var ownedCnt int64
		_ = h.db.Model(&model.AgentNode{}).
			Where("tenant_id = ? AND agent_id = ? AND owner_id = ?", p.User.TenantID, agentID, p.User.ID).
			Count(&ownedCnt).Error
		if ownedCnt == 0 {
			httpx.Forbidden(c, "只能选择自己名下的执行节点")
			return
		}
	}
	chat := model.SmartChat{
		TenantID:      p.User.TenantID,
		Title:         title,
		CreatorID:     p.User.ID,
		Mode:          mode,
		State:         model.SmartChatStateIdle,
		ToolMode:      strings.TrimSpace(req.ToolMode),
		ChannelID:     req.ChannelID,
		ModelName:     strings.TrimSpace(req.ModelName),
		Effort:        effort,
		ReloadLimit:   5,
		AgentID:       agentID,
		LastMessageAt: time.Now(),
	}
	if err := h.db.Create(&chat).Error; err != nil {
		httpx.InternalError(c, "创建智能会话失败")
		return
	}
	for _, pid := range req.ProjectIDs {
		if pid > 0 {
			_ = h.db.Create(&model.SmartChatProject{TenantID: p.User.TenantID, ChatID: chat.ID, ProjectID: pid}).Error
		}
	}
	if strings.TrimSpace(req.InitPrompt) != "" {
		_, _ = h.svc.SendUserMessage(p.User.TenantID, &chat, p.User.ID, p.User.Nickname, req.InitPrompt, "web", req.ToolMode)
	}
	httpx.OK(c, chat)
}

func (h *Handler) GetChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var pLinks []model.SmartChatProject
	_ = h.db.Where("chat_id = ?", chat.ID).Find(&pLinks).Error
	projIDs := make([]uint64, 0, len(pLinks))
	for _, pl := range pLinks {
		projIDs = append(projIDs, pl.ProjectID)
	}
	var projs []model.Project
	if len(projIDs) > 0 {
		_ = h.db.Where("id IN ?", projIDs).Find(&projs).Error
	}

	var msgs []model.SmartChatMessage
	_ = h.db.Where("chat_id = ?", chat.ID).Order("seq ASC, id ASC").Find(&msgs).Error

	var drafts []model.SmartChatDraft
	_ = h.db.Where("chat_id = ?", chat.ID).Order("draft_no ASC").Find(&drafts).Error
	for i := range drafts {
		drafts[i].PrereqIDs = auth.DecodeUint64Slice(drafts[i].PrereqIDsJSON)
		drafts[i].LockedFields = auth.DecodeStringSlice(drafts[i].LockedFieldsJSON)
	}

	var edits []model.SmartChatReqEdit
	_ = h.db.Where("chat_id = ?", chat.ID).Order("edit_no ASC").Find(&edits).Error

	var mems []model.SmartChatMember
	_ = h.db.Where("chat_id = ?", chat.ID).Find(&mems).Error
	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	uMap := map[uint64]string{}
	for _, u := range users {
		uMap[u.ID] = u.Nickname
	}
	type memView struct {
		UserID   uint64    `json:"user_id"`
		Nickname string    `json:"nickname"`
		Perms    []string  `json:"perms"`
		JoinedAt time.Time `json:"joined_at"`
	}
	memViews := make([]memView, 0, len(mems))
	for _, m := range mems {
		memViews = append(memViews, memView{
			UserID: m.UserID, Nickname: uMap[m.UserID], Perms: auth.DecodeStringSlice(m.PermsJSON), JoinedAt: m.JoinedAt,
		})
	}

	_, isOwner, myPerms := h.svc.CanAccessChat(p, chat)
	httpx.OK(c, gin.H{
		"chat":         chat,
		"creator_name": uMap[chat.CreatorID],
		"project_ids":  projIDs,
		"projects":     projs,
		"messages":     msgs,
		"drafts":       drafts,
		"req_edits":    edits,
		"members":      memViews,
		"is_owner":     isOwner,
		"my_perms":     myPerms,
	})
}

func (h *Handler) PreviewChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var chat model.SmartChat
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&chat).Error; err != nil {
		httpx.NotFound(c, "来源会话不存在或已被删除")
		return
	}
	var msgs []model.SmartChatMessage
	_ = h.db.Where("chat_id = ?", chat.ID).Order("seq ASC, id ASC").Limit(80).Find(&msgs).Error
	var drafts []model.SmartChatDraft
	_ = h.db.Where("chat_id = ?", chat.ID).Order("draft_no ASC").Find(&drafts).Error
	httpx.OK(c, gin.H{
		"chat":     chat,
		"messages": msgs,
		"drafts":   drafts,
	})
}

func (h *Handler) SendMessage(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "send") {
		httpx.Forbidden(c, "创建人已关闭您的「发消息与附件」权限")
		return
	}
	if chat.State == model.SmartChatStateEnded {
		// Reopen on follow-up message
		chat.State = model.SmartChatStateIdle
	}
	var req struct {
		Content  string `json:"content"`
		ToolMode string `json:"tool_mode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		httpx.BadRequest(c, "消息内容不能为空")
		return
	}
	var primaryProjID uint64
	var pLink model.SmartChatProject
	if h.db.Where("chat_id = ?", chat.ID).Order("id ASC").First(&pLink).Error == nil {
		primaryProjID = pLink.ProjectID
	}
	redactedContent, vaultedKeys := RedactAndVaultSecrets(h.db, p.User.TenantID, p.User.ID, primaryProjID, req.Content)
	msg, err := h.svc.SendUserMessage(p.User.TenantID, chat, p.User.ID, p.User.Nickname, redactedContent, "web", req.ToolMode)
	if err != nil {
		httpx.InternalError(c, "发送失败")
		return
	}
	if len(vaultedKeys) > 0 {
		h.audit.Record(c, "SmartChat", "敏感凭据自动脱敏入库", fmt.Sprintf("会话 #%d 自动剥离 %d 个凭据至环境变量：%s", chat.ID, len(vaultedKeys), strings.Join(vaultedKeys, ", ")), auth.SensitiveConfig)
	}
	httpx.OK(c, gin.H{
		"id":               msg.ID,
		"chat_id":          msg.ChatID,
		"seq":              msg.Seq,
		"role":             msg.Role,
		"content_md":       msg.ContentMD,
		"created_at":       msg.CreatedAt,
		"vaulted_env_keys": vaultedKeys,
	})
}

func (h *Handler) Stop(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "stop_retry") {
		httpx.Forbidden(c, "无权限停止回答")
		return
	}
	h.svc.StopGeneration(chat.ID)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) Retry(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "stop_retry") {
		httpx.Forbidden(c, "无权限重试")
		return
	}
	var lastUser model.SmartChatMessage
	if err := h.db.Where("chat_id = ? AND role = ?", chat.ID, model.SmartChatMsgUser).Order("seq DESC").First(&lastUser).Error; err != nil {
		httpx.BadRequest(c, "没有可重试的用户消息")
		return
	}
	chat.State = model.SmartChatStateAnswering
	_ = h.db.Save(chat).Error
	go h.svc.runAPIGeneration(chat.ID, p.User.ID, lastUser.ID)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateTitle(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		httpx.BadRequest(c, "标题不能为空")
		return
	}
	_ = h.db.Model(chat).Update("title", strings.TrimSpace(req.Title)).Error
	httpx.OK(c, gin.H{"title": strings.TrimSpace(req.Title)})
}

func (h *Handler) UpdateModel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var req struct {
		ChannelID *uint64 `json:"channel_id"`
		ModelName *string `json:"model_name"`
		Effort    *string `json:"effort"`
		Mode      *string `json:"mode"`
		AgentID   *string `json:"agent_id"`
		ToolMode  *string `json:"tool_mode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.ChannelID != nil {
		chat.ChannelID = *req.ChannelID
	}
	if req.ModelName != nil {
		chat.ModelName = strings.TrimSpace(*req.ModelName)
	}
	if req.Effort != nil && *req.Effort != "" {
		chat.Effort = *req.Effort
	}
	if req.Mode != nil && (*req.Mode == "api" || *req.Mode == "cli") {
		chat.Mode = *req.Mode
	}
	if req.AgentID != nil {
		aid := strings.TrimSpace(*req.AgentID)
		if aid != "" && !p.IsSystemAdmin {
			var ownedCnt int64
			_ = h.db.Model(&model.AgentNode{}).
				Where("tenant_id = ? AND agent_id = ? AND owner_id = ?", p.User.TenantID, aid, p.User.ID).
				Count(&ownedCnt).Error
			if ownedCnt == 0 {
				httpx.Forbidden(c, "只能选择自己名下的执行节点")
				return
			}
		}
		chat.AgentID = aid
	}
	if req.ToolMode != nil {
		chat.ToolMode = strings.TrimSpace(*req.ToolMode)
	}
	_ = h.db.Save(chat).Error
	httpx.OK(c, chat)
}

func (h *Handler) ToggleArchive(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var req struct {
		Archived bool `json:"archived"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	var at *time.Time
	if req.Archived {
		now := time.Now()
		at = &now
	}
	_ = h.db.Model(chat).Updates(map[string]any{"archived": req.Archived, "archived_at": at}).Error
	httpx.OK(c, gin.H{"archived": req.Archived})
}

func (h *Handler) DeleteChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !p.IsSystemAdmin && chat.CreatorID != p.User.ID {
		httpx.Forbidden(c, "仅会话创建人或系统管理员可删除该会话")
		return
	}
	h.svc.StopGeneration(chat.ID)
	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatMessage{}).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatProject{}).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatDraft{}).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatReqEdit{}).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatShare{}).Error; err != nil {
			return err
		}
		if err := tx.Where("chat_id = ?", chat.ID).Delete(&model.SmartChatMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.SmartChat{}, chat.ID).Error
	})
	if err != nil {
		httpx.InternalError(c, "删除智能会话失败")
		return
	}
	h.audit.Record(c, "SmartChat", "删除会话", fmt.Sprintf("删除智能会话「%s」(#%d)", chat.Title, chat.ID), "")
	httpx.OK(c, gin.H{"deleted": true, "id": chat.ID})
}

func (h *Handler) EndChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	h.svc.StopGeneration(chat.ID)
	_ = h.db.Model(chat).Update("state", model.SmartChatStateEnded).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) EndToolMode(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	_ = h.db.Model(chat).Update("tool_mode", "").Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) CopyChat(c *gin.Context) {
	p := auth.MustPrincipal(c)
	src, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var body struct {
		UpToMessageID uint64 `json:"up_to_message_id"`
		UpToSeq       int    `json:"up_to_seq"`
	}
	_ = c.ShouldBindJSON(&body)
	maxSeq := body.UpToSeq
	if body.UpToMessageID > 0 {
		var m model.SmartChatMessage
		if h.db.Where("chat_id = ? AND id = ?", src.ID, body.UpToMessageID).First(&m).Error == nil {
			maxSeq = m.Seq
		}
	}
	copied, err := h.cloneChatUpTo(p, src, maxSeq)
	if err != nil {
		httpx.InternalError(c, "复制会话失败")
		return
	}
	httpx.OK(c, copied)
}

func (h *Handler) cloneChat(p *auth.Principal, src *model.SmartChat) (*model.SmartChat, error) {
	return h.cloneChatUpTo(p, src, 0)
}

func (h *Handler) cloneChatUpTo(p *auth.Principal, src *model.SmartChat, upToSeq int) (*model.SmartChat, error) {
	suffix := "（副本）"
	if upToSeq > 0 {
		suffix = fmt.Sprintf("（从第 %d 条分叉）", upToSeq)
	}
	dst := &model.SmartChat{
		TenantID:      p.User.TenantID,
		Title:         src.Title + suffix,
		CreatorID:     p.User.ID,
		Mode:          src.Mode,
		State:         model.SmartChatStateIdle,
		ChannelID:     src.ChannelID,
		ModelName:     src.ModelName,
		Effort:        src.Effort,
		ReloadLimit:   src.ReloadLimit,
		LastMessageAt: time.Now(),
	}
	if err := h.db.Create(dst).Error; err != nil {
		return nil, err
	}
	var pLinks []model.SmartChatProject
	_ = h.db.Where("chat_id = ?", src.ID).Find(&pLinks).Error
	for _, pl := range pLinks {
		_ = h.db.Create(&model.SmartChatProject{TenantID: p.User.TenantID, ChatID: dst.ID, ProjectID: pl.ProjectID}).Error
	}
	q := h.db.Where("chat_id = ?", src.ID)
	if upToSeq > 0 {
		q = q.Where("seq <= ?", upToSeq)
	}
	var msgs []model.SmartChatMessage
	_ = q.Order("seq ASC").Find(&msgs).Error
	for _, m := range msgs {
		m.ID = 0
		m.ChatID = dst.ID
		_ = h.db.Create(&m).Error
	}
	return dst, nil
}

// ==================== Drafts ====================

func (h *Handler) CreateManualDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var req struct {
		ProjectID     uint64  `json:"project_id"`
		Title         string  `json:"title"`
		Category      int     `json:"category"`
		ExecMode      int     `json:"exec_mode"`
		BodyMD        string  `json:"body_md"`
		BillingPoints float64 `json:"billing_points"`
		EstimatedDays float64 `json:"estimated_days"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		httpx.BadRequest(c, "草稿标题不能为空")
		return
	}
	d := h.svc.upsertDraft(chat, req.ProjectID, strings.TrimSpace(req.Title), req.Category, req.ExecMode, req.BodyMD, req.BillingPoints, req.EstimatedDays)
	httpx.OK(c, d)
}

func (h *Handler) ExtractDrafts(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var projLink model.SmartChatProject
	var pid uint64
	if h.db.Where("chat_id = ?", chat.ID).First(&projLink).Error == nil {
		pid = projLink.ProjectID
	}
	// Run asynchronously so HTTP returns instantly and right-hand panel updates live via SSE
	go func(cid, uid, projID uint64) {
		_, _ = h.svc.SyncStructuredDrafts(cid, uid, projID)
	}(chat.ID, p.User.ID, pid)
	httpx.OK(c, gin.H{"triggered": true})
}

func (h *Handler) UpdateDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "draft_edit") {
		httpx.Forbidden(c, "无权修改草稿")
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	var d model.SmartChatDraft
	if err := h.db.Where("chat_id = ? AND draft_no = ?", chat.ID, no).First(&d).Error; err != nil {
		httpx.NotFound(c, "草稿不存在")
		return
	}
	var req struct {
		ProjectID     *uint64  `json:"project_id"`
		Title         *string  `json:"title"`
		Category      *int     `json:"category"`
		ExecMode      *int     `json:"exec_mode"`
		BodyMD        *string  `json:"body_md"`
		BillingPoints *float64 `json:"billing_points"`
		EstimatedDays *float64 `json:"estimated_days"`
		LockedFields  []string `json:"locked_fields"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.ProjectID != nil {
		d.ProjectID = *req.ProjectID
	}
	if req.Title != nil {
		d.Title = strings.TrimSpace(*req.Title)
	}
	if req.Category != nil {
		d.Category = *req.Category
	}
	if req.ExecMode != nil {
		d.ExecMode = *req.ExecMode
	}
	if req.BodyMD != nil {
		d.BodyMD = *req.BodyMD
	}
	if req.BillingPoints != nil {
		d.BillingPoints = *req.BillingPoints
	}
	if req.EstimatedDays != nil {
		d.EstimatedDays = *req.EstimatedDays
	}
	if req.LockedFields != nil {
		d.LockedFieldsJSON = auth.EncodeStringSlice(req.LockedFields)
		d.LockedFields = req.LockedFields
	}
	d.Rev++
	_ = h.db.Save(&d).Error
	httpx.OK(c, d)
}

func (h *Handler) AbandonDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "draft_abandon") {
		httpx.Forbidden(c, "无权放弃草稿")
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	_ = h.db.Model(&model.SmartChatDraft{}).Where("chat_id = ? AND draft_no = ?", chat.ID, no).Update("status", model.DraftStatusAbandoned).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) RestoreDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	_ = h.db.Model(&model.SmartChatDraft{}).Where("chat_id = ? AND draft_no = ?", chat.ID, no).Update("status", model.DraftStatusPending).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) CheckDuplicates(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	var d model.SmartChatDraft
	if err := h.db.Where("chat_id = ? AND draft_no = ?", chat.ID, no).First(&d).Error; err != nil {
		httpx.NotFound(c, "草稿不存在")
		return
	}
	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status != ?", p.User.TenantID, model.ReqStatusDeleted)
	if d.ProjectID > 0 {
		q = q.Where("project_id = ?", d.ProjectID)
	}
	var candidates []model.Requirement
	_ = q.Order("id DESC").Limit(100).Find(&candidates).Error

	// Token overlap similarity check on title
	draftRunes := runeBigrams(d.Title)
	type dup struct {
		ID         uint64  `json:"id"`
		Title      string  `json:"title"`
		Status     int     `json:"status"`
		Similarity float64 `json:"similarity"`
	}
	var hits []dup
	for _, r := range candidates {
		sim := jaccard(draftRunes, runeBigrams(r.Title))
		if sim >= 0.25 {
			hits = append(hits, dup{ID: r.ID, Title: r.Title, Status: r.Status, Similarity: sim})
		}
	}
	httpx.OK(c, gin.H{"duplicates": hits})
}

func runeBigrams(s string) map[string]bool {
	r := []rune(strings.ToLower(strings.TrimSpace(s)))
	m := map[string]bool{}
	if len(r) < 2 {
		if len(r) == 1 {
			m[string(r)] = true
		}
		return m
	}
	for i := 0; i < len(r)-1; i++ {
		m[string(r[i:i+2])] = true
	}
	return m
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func (h *Handler) EnterDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "draft_entry") {
		httpx.Forbidden(c, "无权确认录入草稿")
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	var d model.SmartChatDraft
	if err := h.db.Where("chat_id = ? AND draft_no = ?", chat.ID, no).First(&d).Error; err != nil {
		httpx.NotFound(c, "草稿不存在")
		return
	}
	if d.Status == model.DraftStatusEntered {
		httpx.BadRequest(c, "该草稿已录入需求")
		return
	}
	var body struct {
		ProjectID   uint64 `json:"project_id"`
		SaveAsDraft bool   `json:"save_as_draft"`
		StartDev    bool   `json:"start_dev"`
	}
	_ = c.ShouldBindJSON(&body)
	pid := body.ProjectID
	if pid == 0 {
		pid = d.ProjectID
	}
	if pid == 0 {
		httpx.BadRequest(c, "请先为该草稿指定目标项目")
		return
	}
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermReqCreate) {
		httpx.Forbidden(c, "您在目标项目缺少「需求管理-录入需求」权限")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	now := time.Now()
	st := requirement.InitialSubmittedStatus(&proj, d.Category)
	var subAt *time.Time
	var devStartAt *time.Time
	var devID uint64
	if body.StartDev {
		st = model.ReqStatusInDev
		subAt = &now
		devStartAt = &now
		devID = p.User.ID
	} else if body.SaveAsDraft {
		st = model.ReqStatusDraft
	} else {
		subAt = &now
	}
	req := model.Requirement{
		TenantID:        p.User.TenantID,
		ProjectID:       pid,
		Title:           d.Title,
		BodyMD:          d.BodyMD,
		Category:        d.Category,
		Status:          st,
		ExecMode:        d.ExecMode,
		SourceChatID:    chat.ID,
		BillingPoints:   d.BillingPoints,
		EstimatedDays:   d.EstimatedDays,
		CreatedBy:       p.User.ID,
		DeveloperID:     devID,
		StatusChangedAt: now,
		SubmittedAt:     subAt,
		DevStartedAt:    devStartAt,
	}
	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&req).Error; err != nil {
			return err
		}
		d.Status = model.DraftStatusEntered
		d.ProjectID = pid
		d.EnteredReqID = req.ID
		if err := tx.Save(&d).Error; err != nil {
			return err
		}
		return h.reqSvc.AppendLog(tx, &req, "smart_chat_entered", 0, st, fmt.Sprintf("来自智能会话 #%d 草稿 #%d", chat.ID, d.DraftNo), p)
	})
	if err != nil {
		httpx.InternalError(c, "录入需求失败")
		return
	}
	h.audit.Record(c, "智能会话", "草稿录入需求", fmt.Sprintf("将智能会话 #%d 草稿 #%d 录入为需求 #%d", chat.ID, d.DraftNo, req.ID), "")
	workflowWarning := ""
	if body.StartDev && h.OnStartWorkflow != nil {
		if wfErr := h.OnStartWorkflow(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID); wfErr != nil {
			workflowWarning = wfErr.Error()
		}
		_ = h.db.First(&req, req.ID).Error
	} else if req.Status == model.ReqStatusDevPending && h.OnRequirementCreated != nil {
		h.OnRequirementCreated(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID)
		_ = h.db.First(&req, req.ID).Error
	}
	httpx.OK(c, gin.H{"requirement_id": req.ID, "requirement": req, "draft": d, "workflow_warning": workflowWarning})
}

// ==================== Req Edit Suggestion Cards ====================

func (h *Handler) CreateReqEdit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
		Kind          string `json:"kind"` // supplement | prereqs
		Summary       string `json:"summary"`
		ContentMD     string `json:"content_md"`
		PrereqIDs     []uint64 `json:"prereq_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.RequirementID == 0 {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if body.Kind != "supplement" && body.Kind != "prereqs" {
		body.Kind = "supplement"
	}
	var maxNo int
	h.db.Model(&model.SmartChatReqEdit{}).Where("chat_id = ?", chat.ID).Select("COALESCE(MAX(edit_no), 0)").Scan(&maxNo)
	pb, _ := json.Marshal(map[string]any{"content_md": body.ContentMD, "prereq_ids": body.PrereqIDs})
	ed := model.SmartChatReqEdit{
		TenantID:      p.User.TenantID,
		ChatID:        chat.ID,
		EditNo:        maxNo + 1,
		RequirementID: body.RequirementID,
		Kind:          body.Kind,
		Summary:       body.Summary,
		PayloadJSON:   string(pb),
		Status:        model.ReqEditPending,
	}
	_ = h.db.Create(&ed).Error
	httpx.OK(c, ed)
}

func (h *Handler) ApplyReqEdit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if !h.svc.HasChatPerm(p, chat, "req_edit") {
		httpx.Forbidden(c, "无权执行修改建议")
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	var ed model.SmartChatReqEdit
	if err := h.db.Where("chat_id = ? AND edit_no = ?", chat.ID, no).First(&ed).Error; err != nil {
		httpx.NotFound(c, "修改建议不存在")
		return
	}
	if ed.Status != model.ReqEditPending {
		httpx.BadRequest(c, "该建议已处理")
		return
	}
	var req model.Requirement
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, ed.RequirementID).First(&req).Error; err != nil {
		httpx.NotFound(c, "目标需求不存在")
		return
	}
	var payload struct {
		ContentMD string   `json:"content_md"`
		PrereqIDs []uint64 `json:"prereq_ids"`
	}
	_ = json.Unmarshal([]byte(ed.PayloadJSON), &payload)

	switch ed.Kind {
	case "supplement":
		if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqSupplement) {
			httpx.Forbidden(c, "缺少追加补充信息权限")
			return
		}
		_ = h.db.Create(&model.RequirementSupplement{
			TenantID: req.TenantID, RequirementID: req.ID, ContentMD: payload.ContentMD,
			CreatedBy: p.User.ID, CreatedByName: p.User.Nickname,
		}).Error
		_ = h.reqSvc.AppendLog(h.db, &req, "smart_chat_req_edit", req.Status, req.Status, "经智能会话确认追加补充："+payload.ContentMD, p)
	case "prereqs":
		if err := h.reqSvc.SetPrereqs(req.TenantID, req.ProjectID, req.ID, payload.PrereqIDs); err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		_ = h.reqSvc.AppendLog(h.db, &req, "smart_chat_req_edit", req.Status, req.Status, "经智能会话确认更新前置需求", p)
	}
	ed.Status = model.ReqEditApplied
	ed.AppliedBy = p.User.ID
	_ = h.db.Save(&ed).Error
	httpx.OK(c, ed)
}

func (h *Handler) AbandonReqEdit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	no, _ := strconv.Atoi(c.Param("no"))
	_ = h.db.Model(&model.SmartChatReqEdit{}).Where("chat_id = ? AND edit_no = ?", chat.ID, no).Update("status", model.ReqEditAbandoned).Error
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Shares & Co-Chat ====================

func (h *Handler) ListShares(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	var list []model.SmartChatShare
	_ = h.db.Where("chat_id = ? AND enabled = ?", chat.ID, true).Order("id DESC").Find(&list).Error
	httpx.OK(c, list)
}

func (h *Handler) CreateShare(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if chat.CreatorID != p.User.ID && !p.IsSystemAdmin {
		httpx.Forbidden(c, "仅会话创建人可生成分享链接")
		return
	}
	var req struct {
		Mode        string `json:"mode"` // invite | copy
		Permanent   bool   `json:"permanent"`
		Hours       int    `json:"hours"`
		ExpireHours int    `json:"expire_hours"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.Mode != "copy" {
		req.Mode = "invite"
	}
	// Disable previous active share of same mode
	_ = h.db.Model(&model.SmartChatShare{}).Where("chat_id = ? AND mode = ?", chat.ID, req.Mode).Update("enabled", false).Error

	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	var exp *time.Time
	if !req.Permanent {
		hrs := req.Hours
		if hrs <= 0 {
			hrs = req.ExpireHours
		}
		if hrs <= 0 {
			hrs = 72
		}
		t := time.Now().Add(time.Duration(hrs) * time.Hour)
		exp = &t
	}
	sh := model.SmartChatShare{
		TenantID:  p.User.TenantID,
		ChatID:    chat.ID,
		Token:     hex.EncodeToString(buf),
		Mode:      req.Mode,
		Permanent: req.Permanent,
		ExpiresAt: exp,
		Enabled:   true,
		CreatedBy: p.User.ID,
	}
	_ = h.db.Create(&sh).Error
	httpx.OK(c, sh)
}

func (h *Handler) RevokeShare(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	sid, _ := strconv.ParseUint(c.Param("sid"), 10, 64)
	_ = h.db.Model(&model.SmartChatShare{}).Where("chat_id = ? AND id = ?", chat.ID, sid).Update("enabled", false).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateMemberPerms(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if chat.CreatorID != p.User.ID && !p.IsSystemAdmin {
		httpx.Forbidden(c, "仅创建人可调整共聊权限")
		return
	}
	var req struct {
		UserIDs []uint64 `json:"user_ids"`
		Perms   []string `json:"perms"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.UserIDs) == 0 {
		httpx.BadRequest(c, "参数错误")
		return
	}
	_ = h.db.Model(&model.SmartChatMember{}).
		Where("chat_id = ? AND user_id IN ?", chat.ID, req.UserIDs).
		Update("perms_json", auth.EncodeStringSlice(req.Perms)).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) RemoveMember(c *gin.Context) {
	p := auth.MustPrincipal(c)
	chat, ok := h.mustLoadChat(c, p)
	if !ok {
		return
	}
	if chat.CreatorID != p.User.ID && !p.IsSystemAdmin {
		httpx.Forbidden(c, "仅创建人可移出共聊人")
		return
	}
	uid, _ := strconv.ParseUint(c.Param("uid"), 10, 64)
	_ = h.db.Where("chat_id = ? AND user_id = ?", chat.ID, uid).Delete(&model.SmartChatMember{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) InspectShare(c *gin.Context) {
	token := c.Param("token")
	var sh model.SmartChatShare
	if err := h.db.Where("token = ? AND enabled = ?", token, true).First(&sh).Error; err != nil {
		httpx.NotFound(c, "分享链接无效或已停止")
		return
	}
	if sh.ExpiresAt != nil && time.Now().After(*sh.ExpiresAt) {
		httpx.BadRequest(c, "分享链接已过期")
		return
	}
	var chat model.SmartChat
	if err := h.db.First(&chat, sh.ChatID).Error; err != nil {
		httpx.NotFound(c, "原会话已不存在")
		return
	}
	var msgs []model.SmartChatMessage
	_ = h.db.Where("chat_id = ?", chat.ID).Order("seq ASC").Find(&msgs).Error
	var creator model.User
	_ = h.db.Select("nickname").First(&creator, chat.CreatorID).Error
	httpx.OK(c, gin.H{
		"share":         sh,
		"chat":          chat,
		"chat_title":    chat.Title,
		"creator_name":  creator.Nickname,
		"message_count": len(msgs),
		"messages":      msgs,
	})
}

func (h *Handler) JoinShare(c *gin.Context) {
	p := auth.MustPrincipal(c)
	token := c.Param("token")
	var sh model.SmartChatShare
	if err := h.db.Where("token = ? AND enabled = ? AND mode = ?", token, true, "invite").First(&sh).Error; err != nil {
		httpx.NotFound(c, "邀请链接无效")
		return
	}
	if sh.ExpiresAt != nil && time.Now().After(*sh.ExpiresAt) {
		httpx.BadRequest(c, "邀请链接已过期")
		return
	}
	var existing int64
	h.db.Model(&model.SmartChatMember{}).Where("chat_id = ? AND user_id = ?", sh.ChatID, p.User.ID).Count(&existing)
	if existing == 0 {
		_ = h.db.Create(&model.SmartChatMember{
			TenantID:  p.User.TenantID,
			ChatID:    sh.ChatID,
			UserID:    p.User.ID,
			PermsJSON: auth.EncodeStringSlice(AllCoChatPerms),
			JoinedAt:  time.Now(),
		}).Error
	}
	httpx.OK(c, gin.H{"chat_id": sh.ChatID})
}

func (h *Handler) CopyFromShare(c *gin.Context) {
	p := auth.MustPrincipal(c)
	token := c.Param("token")
	var sh model.SmartChatShare
	if err := h.db.Where("token = ? AND enabled = ?", token, true).First(&sh).Error; err != nil {
		httpx.NotFound(c, "分享链接无效")
		return
	}
	var src model.SmartChat
	if err := h.db.First(&src, sh.ChatID).Error; err != nil {
		httpx.NotFound(c, "原会话不存在")
		return
	}
	dst, err := h.cloneChat(p, &src)
	if err != nil {
		httpx.InternalError(c, "复制失败")
		return
	}
	httpx.OK(c, dst)
}

func (h *Handler) mustLoadChat(c *gin.Context, p *auth.Principal) (*model.SmartChat, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpx.BadRequest(c, "无效会话 ID")
		return nil, false
	}
	var chat model.SmartChat
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&chat).Error; err != nil {
		httpx.NotFound(c, "智能会话不存在")
		return nil, false
	}
	if ok, _, _ := h.svc.CanAccessChat(p, &chat); !ok {
		httpx.Forbidden(c, "无权访问此智能会话")
		return nil, false
	}
	return &chat, true
}
