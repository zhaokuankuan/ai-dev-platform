package smartchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

var AllCoChatPerms = []string{
	"send", "draft_edit", "draft_entry", "draft_abandon", "req_edit", "query", "stop_retry",
}

type ToolModeDef struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // multi | single
	Desc           string `json:"desc"`
	ProjectRule    string `json:"project_rule"` // any | require_project | free_only | single_project
	SystemGuidance string `json:"-"`
}

func ToolModes() []ToolModeDef {
	return []ToolModeDef{
		{Key: "interview", Name: "业务需求访谈", Kind: "multi", Desc: "逐轮问清业务场景与边界，问完一键整理需求说明与草稿", ProjectRule: "any", SystemGuidance: "你正在进行「业务需求访谈」：每次只问一个最关键的业务问题，不谈技术细节，直到需求清晰。"},
		{Key: "inception", Name: "立项分析", Kind: "multi", Desc: "梳理立项目标、一期范围与核心模块，逐步沉淀需求草稿", ProjectRule: "any", SystemGuidance: "你正在进行「立项分析」：帮助梳理一期最小闭环范围、角色与核心数据模型，并拆出可执行的需求草稿。"},
		{Key: "minutes", Name: "会议纪要转需求", Kind: "single", Desc: "从粘贴的会议纪要/聊天记录自动拆解出结构化需求草稿", ProjectRule: "any", SystemGuidance: "你正在执行「会议纪要转需求」：把用户贴入的纪要/讨论拆解为清晰、可验收的需求要点与草稿。"},
		{Key: "overview", Name: "项目现状速览", Kind: "single", Desc: "梳理关联项目的技术栈、模块划分、需求现状与交付进度", ProjectRule: "require_project", SystemGuidance: "你正在执行「项目现状速览」：结合项目需求与结构信息，讲清现状、关键模块与风险。"},
		{Key: "progress_report", Name: "进展报告", Kind: "single", Desc: "拉取实时需求数据生成日报/周报/月报进展报告", ProjectRule: "any", SystemGuidance: "你正在生成「进展报告」：严格依据提供的【实时进展数据】写出清晰、可汇报的进展报告。"},
		{Key: "log_analysis", Name: "线上日志分析", Kind: "single", Desc: "分析异常日志与报错堆栈，按严重程度归类并产出 Bug 修复草稿", ProjectRule: "require_project", SystemGuidance: "你正在执行「线上日志分析」：对异常日志归因分级，并整理可执行的 Bug 修复草稿。"},
		{Key: "arch_design", Name: "新项目架构设计", Kind: "single", Desc: "针对全新系统输出分层架构、数据模型与里程碑规划（仅未关联项目）", ProjectRule: "free_only", SystemGuidance: "你正在执行「新项目架构设计」：输出简洁、可落地的架构设计、模块划分与分阶段交付路线。"},
	}
}

type Service struct {
	db      *gorm.DB
	authSvc *auth.Service
	llmSvc  *llm.Service
	hub     *Hub

	cancelMu sync.Mutex
	cancels  map[uint64]context.CancelFunc

	// Optional hook wired by M3 when chat.Mode == "cli"
	OnCLIDispatch func(chat *model.SmartChat, msg *model.SmartChatMessage) error
}

func NewService(db *gorm.DB, authSvc *auth.Service, llmSvc *llm.Service) *Service {
	return &Service{
		db:      db,
		authSvc: authSvc,
		llmSvc:  llmSvc,
		hub:     NewHub(),
		cancels: make(map[uint64]context.CancelFunc),
	}
}

func (s *Service) Hub() *Hub { return s.hub }

func (s *Service) CanAccessChat(p *auth.Principal, chat *model.SmartChat) (bool, bool, []string) {
	if p.IsSystemAdmin || chat.CreatorID == p.User.ID {
		return true, true, AllCoChatPerms
	}
	var mem model.SmartChatMember
	if err := s.db.Where("chat_id = ? AND user_id = ?", chat.ID, p.User.ID).First(&mem).Error; err == nil {
		return true, false, auth.DecodeStringSlice(mem.PermsJSON)
	}
	return false, false, nil
}

func (s *Service) HasChatPerm(p *auth.Principal, chat *model.SmartChat, perm string) bool {
	ok, isOwner, perms := s.CanAccessChat(p, chat)
	if !ok {
		return false
	}
	if isOwner {
		return true
	}
	for _, k := range perms {
		if k == perm {
			return true
		}
	}
	return false
}

func (s *Service) StopGeneration(chatID uint64) bool {
	s.cancelMu.Lock()
	cancel, ok := s.cancels[chatID]
	delete(s.cancels, chatID)
	s.cancelMu.Unlock()
	if ok && cancel != nil {
		cancel()
		_ = s.db.Model(&model.SmartChat{}).Where("id = ?", chatID).Update("state", model.SmartChatStateIdle).Error
		s.hub.PublishChat(chatID, Event{Type: "stopped", Data: map[string]any{"chat_id": chatID}})
		s.hub.PublishList(Event{Type: "chat_state", Data: map[string]any{"chat_id": chatID, "state": model.SmartChatStateIdle}})
		return true
	}
	return false
}

// SendUserMessage appends a user message and asynchronously runs the Dual-Mode AI engine (API or CLI).
func (s *Service) SendUserMessage(
	tenantID uint64,
	chat *model.SmartChat,
	authorID uint64,
	authorName string,
	content string,
	via string,
	toolMode string,
) (*model.SmartChatMessage, error) {
	if via == "" {
		via = "web"
	}
	if toolMode != "" {
		chat.ToolMode = toolMode
	}
	var maxSeq int
	s.db.Model(&model.SmartChatMessage{}).Where("chat_id = ?", chat.ID).Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq)
	now := time.Now()
	msg := &model.SmartChatMessage{
		TenantID:   tenantID,
		ChatID:     chat.ID,
		Seq:        maxSeq + 1,
		Role:       model.SmartChatMsgUser,
		Via:        via,
		AuthorID:   authorID,
		AuthorName: authorName,
		ContentMD:  strings.TrimSpace(content),
		ToolMode:   chat.ToolMode,
		CreatedAt:  now,
	}
	if err := s.db.Create(msg).Error; err != nil {
		return nil, err
	}
	if chat.Title == "" || chat.Title == "新智能会话" {
		first := strings.TrimSpace(strings.Split(msg.ContentMD, "\n")[0])
		if r := []rune(first); len(r) > 28 {
			first = string(r[:28])
		}
		if first != "" {
			chat.Title = first
		}
	}
	chat.State = model.SmartChatStateAnswering
	chat.LastMessageAt = now
	_ = s.db.Save(chat).Error

	s.hub.PublishChat(chat.ID, Event{Type: "user_message", Data: msg})
	s.hub.PublishList(Event{Type: "chat_state", Data: map[string]any{"chat_id": chat.ID, "state": chat.State, "title": chat.Title}})

	// Dual-mode dispatch: CLI node mode vs Built-in API mode
	if chat.Mode == "cli" && chat.AgentID != "" && s.OnCLIDispatch != nil {
		if err := s.OnCLIDispatch(chat, msg); err == nil {
			s.hub.PublishChat(chat.ID, Event{Type: "step", Data: map[string]any{"stage": "sending", "text": fmt.Sprintf("已派发至节点 %s 会话，等待 AI CLI 经 MCP 回传回答", chat.AgentID)}})
			return msg, nil
		}
	}

	go s.runAPIGeneration(chat.ID, authorID, msg.ID)
	return msg, nil
}

func (s *Service) runAPIGeneration(chatID, userID, triggerMsgID uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	s.cancelMu.Lock()
	if prev, ok := s.cancels[chatID]; ok && prev != nil {
		prev()
	}
	s.cancels[chatID] = cancel
	s.cancelMu.Unlock()
	defer func() {
		s.cancelMu.Lock()
		delete(s.cancels, chatID)
		s.cancelMu.Unlock()
		cancel()
	}()

	var chat model.SmartChat
	if err := s.db.First(&chat, chatID).Error; err != nil {
		return
	}

	steps := []map[string]any{}
	emitStep := func(stage, text string) {
		st := map[string]any{"stage": stage, "text": text, "at": time.Now().Format("15:04:05")}
		steps = append(steps, st)
		s.hub.PublishChat(chatID, Event{Type: "step", Data: st})
	}

	emitStep("starting", "正在初始化对话上下文与模型渠道")
	ch, err := s.llmSvc.ResolveChannel(chat.TenantID, chat.ChannelID)
	if err != nil {
		s.failGeneration(&chat, err.Error())
		return
	}

	// Build context from bound projects & existing requirements
	var projLinks []model.SmartChatProject
	_ = s.db.Where("chat_id = ?", chatID).Find(&projLinks).Error
	projIDs := make([]uint64, 0, len(projLinks))
	for _, pl := range projLinks {
		projIDs = append(projIDs, pl.ProjectID)
	}
	var primaryProjID uint64
	if len(projIDs) > 0 {
		primaryProjID = projIDs[0]
	}

	emitStep("reading", "正在读取关联项目上下文与在跑需求")
	sysPrompt := s.buildSystemPrompt(&chat, projIDs)

	var history []model.SmartChatMessage
	_ = s.db.Where("chat_id = ?", chatID).Order("seq ASC").Find(&history).Error

	llmMsgs := []llm.ChatMessage{{Role: "system", Content: sysPrompt}}
	for _, m := range history {
		role := "user"
		if m.Role == model.SmartChatMsgAI {
			role = "assistant"
		}
		llmMsgs = append(llmMsgs, llm.ChatMessage{Role: role, Content: m.ContentMD})
	}

	modelName := chat.ModelName
	if modelName == "" && len(ch.Models) > 0 {
		modelName = ch.Models[0]
	}
	emitStep("thinking", fmt.Sprintf("调用 %s（%s）生成回答...", ch.Name, modelName))

	res, err := s.llmSvc.StreamChat(ctx, ch, modelName, llmMsgs, func(delta string) {
		s.hub.PublishChat(chatID, Event{Type: "delta", Data: map[string]any{"delta": delta}})
	})
	if err != nil {
		if ctx.Err() == context.Canceled {
			return
		}
		s.failGeneration(&chat, err.Error())
		return
	}

	emitStep("drafting", "正在整理结构化需求草稿并计入用量")
	cost := s.llmSvc.RecordUsage(context.Background(), chat.TenantID, primaryProjID, 0, userID, "api_engine", res.ModelName, res.Usage)
	totalToks := res.Usage.InputTokens + res.Usage.OutputTokens + res.Usage.CacheRead + res.Usage.CacheWrite5m + res.Usage.CacheWrite1h

	// Strip any accidental ```draft_json blocks from the visible AI chat reply
	cleanReply := stripDraftJSONBlock(res.Content)

	// Save AI message
	var maxSeq int
	s.db.Model(&model.SmartChatMessage{}).Where("chat_id = ?", chatID).Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq)
	stepsBytes, _ := json.Marshal(steps)
	aiMsg := &model.SmartChatMessage{
		TenantID:   chat.TenantID,
		ChatID:     chatID,
		Seq:        maxSeq + 1,
		Role:       model.SmartChatMsgAI,
		Via:        "web",
		AuthorName: res.ModelName,
		ContentMD:  cleanReply,
		StepsJSON:  string(stepsBytes),
		ToolMode:   chat.ToolMode,
		TokensUsed: totalToks,
		CostCNY:    cost,
		CreatedAt:  time.Now(),
	}
	_ = s.db.Create(aiMsg).Error

	// Update chat stats & current-turn context window occupancy (using 200k baseline, not cumulative all-turns sum)
	ctxPct := int(math.Min(99, math.Round(float64(totalToks)/2000.0)))
	if ctxPct < 1 {
		ctxPct = 1
	}
	chat.TotalTokens += totalToks
	chat.TotalCostCNY = math.Round((chat.TotalCostCNY+cost)*10000) / 10000
	chat.ContextPercent = ctxPct
	chat.State = model.SmartChatStateIdle
	chat.LastMessageAt = time.Now()
	_ = s.db.Save(&chat).Error

	// Real-time structured requirement distillation:
	// - Builtin demo/mock runs synchronously so offline tests see the structured draft immediately.
	// - Real LLM channels run asynchronously in background so chat reply finishes immediately while right panel live-updates via SSE.
	if ch.Provider == "builtin_demo" || strings.TrimSpace(ch.APIKey) == "" {
		s.maybeExtractDraftDemo(&chat, primaryProjID, history, res.Content)
	} else if chat.ToolMode != "progress_report" && chat.ToolMode != "overview" {
		go func(cid, uid, pid uint64) {
			_, _ = s.SyncStructuredDrafts(cid, uid, pid)
		}(chat.ID, userID, primaryProjID)
	}

	s.hub.PublishChat(chatID, Event{Type: "ai_message", Data: aiMsg})
	s.hub.PublishChat(chatID, Event{Type: "done", Data: map[string]any{
		"chat_id":         chatID,
		"context_percent": chat.ContextPercent,
		"total_tokens":    chat.TotalTokens,
		"total_cost_cny":  chat.TotalCostCNY,
		"trigger_msg_id":  triggerMsgID,
	}})
	s.hub.PublishList(Event{Type: "chat_state", Data: map[string]any{"chat_id": chatID, "state": chat.State}})
}

func (s *Service) failGeneration(chat *model.SmartChat, reason string) {
	chat.State = model.SmartChatStateIdle
	_ = s.db.Save(chat).Error
	var maxSeq int
	s.db.Model(&model.SmartChatMessage{}).Where("chat_id = ?", chat.ID).Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq)
	sysMsg := &model.SmartChatMessage{
		TenantID:   chat.TenantID,
		ChatID:     chat.ID,
		Seq:        maxSeq + 1,
		Role:       model.SmartChatMsgSystem,
		AuthorName: "系统",
		ContentMD:  "AI 回答失败：" + reason,
		CreatedAt:  time.Now(),
	}
	_ = s.db.Create(sysMsg).Error
	s.hub.PublishChat(chat.ID, Event{Type: "error", Data: map[string]any{"message": reason, "sys_msg": sysMsg}})
	s.hub.PublishList(Event{Type: "chat_state", Data: map[string]any{"chat_id": chat.ID, "state": chat.State}})
}

func (s *Service) buildSystemPrompt(chat *model.SmartChat, projIDs []uint64) string {
	var sb strings.Builder
	sb.WriteString("你是「AI自动化开发平台」的智能研发助手（SmartChat）。回答请使用清晰简洁的中文 Markdown。\n")
	for _, tm := range ToolModes() {
		if tm.Key == chat.ToolMode {
			sb.WriteString("当前工具模式：")
			sb.WriteString(tm.SystemGuidance)
			sb.WriteString("\n")
		}
	}
	if len(projIDs) > 0 {
		var projs []model.Project
		_ = s.db.Where("id IN ?", projIDs).Find(&projs).Error
		sb.WriteString("\n【关联项目】\n")
		for _, pr := range projs {
			sb.WriteString(fmt.Sprintf("- #%d %s（分支：%s）：%s\n", pr.ID, pr.Name, pr.DefaultBranch, pr.Description))
		}
		// Inject Pinned Project Panorama PRD & Active Epics so SmartChat always has global business context
		var prdDocs []model.ProjectDoc
		_ = s.db.Where("project_id IN ? AND pinned_to_ai = ?", projIDs, true).Order("sort ASC, id ASC").Limit(8).Find(&prdDocs).Error
		if len(prdDocs) > 0 {
			sb.WriteString("\n【项目全景需求文档 (PRD 蓝图)】\n")
			var prdBuf strings.Builder
			for _, d := range prdDocs {
				prdBuf.WriteString(fmt.Sprintf("#### %s (v%d)\n%s\n", d.Title, d.Version, strings.TrimSpace(d.ContentMD)))
			}
			prdRunes := []rune(prdBuf.String())
			if len(prdRunes) > 3500 {
				sb.WriteString(string(prdRunes[:3500]) + "...\n")
			} else {
				sb.WriteString(prdBuf.String())
			}
		}
		var epics []model.ProjectEpic
		_ = s.db.Where("project_id IN ? AND status != ?", projIDs, "archived").Order("sort ASC, id ASC").Limit(10).Find(&epics).Error
		if len(epics) > 0 {
			sb.WriteString("\n【项目史诗 / 版本里程碑 (Epic)】\n")
			for _, ep := range epics {
				sb.WriteString(fmt.Sprintf("- Epic #%d [%s | %s] %s：%s\n", ep.ID, ep.VersionTag, ep.Status, ep.Title, ep.GoalMD))
			}
		}
		var reqs []model.Requirement
		_ = s.db.Where("project_id IN ? AND status != ?", projIDs, model.ReqStatusDeleted).Order("id DESC").Limit(15).Find(&reqs).Error
		if len(reqs) > 0 {
			sb.WriteString("\n【近期项目需求】\n")
			for _, r := range reqs {
				sb.WriteString(fmt.Sprintf("- #%d [状态:%d 进度:%d%%] %s\n", r.ID, r.Status, r.Progress, r.Title))
			}
		}
	}
	if chat.ToolMode == "progress_report" {
		sb.WriteString("\n【实时进展数据】\n")
		sb.WriteString(s.BuildProgressReportText(chat.TenantID, projIDs, "week"))
	}
	sb.WriteString("\n请专注进行高质量的需求澄清、方案设计与技术拆解；无需在对话正文中输出 JSON 代码块（系统会自动在右侧实时沉淀规范化的可开发需求）。\n")
	return sb.String()
}

func (s *Service) BuildProgressReportText(tenantID uint64, projIDs []uint64, period string) string {
	days := 7
	switch period {
	case "day":
		days = 1
	case "month":
		days = 30
	case "year":
		days = 365
	}
	since := time.Now().AddDate(0, 0, -days)
	q := s.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status != ?", tenantID, model.ReqStatusDeleted)
	if len(projIDs) > 0 {
		q = q.Where("project_id IN ?", projIDs)
	}
	var reqs []model.Requirement
	_ = q.Find(&reqs).Error
	var createdNew, completedNew, inDev, testing, rework int
	for _, r := range reqs {
		if r.CreatedAt.After(since) {
			createdNew++
		}
		if r.TestedAt != nil && r.TestedAt.After(since) {
			completedNew++
		}
		if r.Status == model.ReqStatusInDev {
			inDev++
		}
		if r.Status == model.ReqStatusTesting || r.Status == model.ReqStatusPendingRelease {
			testing++
		}
		if r.BackCount > 0 {
			rework++
		}
	}
	return fmt.Sprintf("- 统计周期：近 %d 天\n- 新录入需求：%d 条\n- 本期验收完成：%d 条\n- 当前开发中：%d 条\n- 待上线/待测试：%d 条\n- 累计含返工需求：%d 条\n",
		days, createdNew, completedNew, inDev, testing, rework)
}

func stripDraftJSONBlock(content string) string {
	start := strings.Index(content, "```draft_json")
	if start == -1 {
		return strings.TrimSpace(content)
	}
	rest := content[start+len("```draft_json"):]
	end := strings.Index(rest, "```")
	if end == -1 {
		return strings.TrimSpace(content[:start])
	}
	cleaned := strings.TrimSpace(content[:start]) + "\n" + strings.TrimSpace(rest[end+3:])
	return strings.TrimSpace(cleaned)
}

func extractJSONFromText(s string, openCh, closeCh byte) string {
	s = strings.TrimSpace(s)
	st := strings.IndexByte(s, openCh)
	ed := strings.LastIndexByte(s, closeCh)
	if st >= 0 && ed > st {
		return s[st : ed+1]
	}
	return s
}

func truncateSmartRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return string(r)
}

// maybeExtractDraftDemo produces a cleanly formatted 5-section requirement draft only for offline builtin_demo mode.
func (s *Service) maybeExtractDraftDemo(chat *model.SmartChat, primaryProjID uint64, history []model.SmartChatMessage, aiContent string) {
	if start := strings.Index(aiContent, "```draft_json"); start != -1 {
		rest := aiContent[start+len("```draft_json"):]
		if end := strings.Index(rest, "```"); end != -1 {
			var parsed struct {
				Title         string  `json:"title"`
				Category      int     `json:"category"`
				ExecMode      int     `json:"exec_mode"`
				BodyMD        string  `json:"body_md"`
				BillingPoints float64 `json:"billing_points"`
				EstimatedDays float64 `json:"estimated_days"`
			}
			if json.Unmarshal([]byte(strings.TrimSpace(rest[:end])), &parsed) == nil && parsed.Title != "" {
				s.upsertDraft(chat, primaryProjID, parsed.Title, parsed.Category, parsed.ExecMode, parsed.BodyMD, parsed.BillingPoints, parsed.EstimatedDays)
				return
			}
		}
	}
	if chat.ToolMode == "progress_report" || chat.ToolMode == "overview" {
		return
	}
	var pendingCnt int64
	s.db.Model(&model.SmartChatDraft{}).Where("chat_id = ? AND status = ?", chat.ID, model.DraftStatusPending).Count(&pendingCnt)
	if pendingCnt == 0 && len(history) > 0 {
		lastUser := strings.TrimSpace(history[len(history)-1].ContentMD)
		if len([]rune(lastUser)) >= 6 {
			title := strings.TrimSpace(strings.Split(lastUser, "\n")[0])
			if r := []rune(title); len(r) > 40 {
				title = string(r[:40])
			}
			cat := model.ReqCatFeature
			if strings.Contains(strings.ToLower(lastUser), "bug") || strings.Contains(lastUser, "修复") || chat.ToolMode == "log_analysis" {
				cat = model.ReqCatBugfix
			}
			spec := fmt.Sprintf("## 1. 需求背景与业务目标\n%s\n\n## 2. 功能范围与交互逻辑\n- 实现核心业务流程与对应页面交互\n\n## 3. 数据模型与接口约定\n- 补充对应数据表字段及前后端接口定义\n\n## 4. 边界条件与异常处理\n- 校验入参合法性、权限边界及异常提示\n\n## 5. 验收标准（DoD）\n- [ ] 核心功能链路可正常跑通并通过自测\n", lastUser)
			s.upsertDraft(chat, primaryProjID, title, cat, model.ExecModeAuto, spec, 3, 1)
		}
	}
}

// SyncStructuredDrafts analyzes the FULL conversation history with the LLM and distills ONLY
// concrete, dev-ready requirements formatted as standard 5-section development specifications.
// It updates existing pending drafts in-place when refined, creates new ones for distinct requirements,
// and never dumps raw Q&A prose into the right panel.
func (s *Service) SyncStructuredDrafts(chatID, userID, fallbackProjID uint64) ([]model.SmartChatDraft, error) {
	var chat model.SmartChat
	if err := s.db.First(&chat, chatID).Error; err != nil {
		return nil, errors.New("会话不存在")
	}

	s.hub.PublishChat(chatID, Event{Type: "drafts_syncing", Data: map[string]any{"syncing": true}})
	defer func() {
		s.hub.PublishChat(chatID, Event{Type: "drafts_syncing", Data: map[string]any{"syncing": false}})
	}()

	var projLinks []model.SmartChatProject
	_ = s.db.Where("chat_id = ?", chatID).Find(&projLinks).Error
	projID := fallbackProjID
	if projID == 0 && len(projLinks) > 0 {
		projID = projLinks[0].ProjectID
	}

	var msgs []model.SmartChatMessage
	_ = s.db.Where("chat_id = ? AND role IN ?", chatID, []int{model.SmartChatMsgUser, model.SmartChatMsgAI}).
		Order("seq ASC, id ASC").Find(&msgs).Error
	if len(msgs) == 0 {
		return []model.SmartChatDraft{}, nil
	}

	ch, err := s.llmSvc.ResolveChannel(chat.TenantID, chat.ChannelID)
	if err != nil {
		return nil, err
	}
	if ch.Provider == "builtin_demo" || strings.TrimSpace(ch.APIKey) == "" {
		s.maybeExtractDraftDemo(&chat, projID, msgs, msgs[len(msgs)-1].ContentMD)
		var out []model.SmartChatDraft
		_ = s.db.Where("chat_id = ?", chatID).Order("draft_no ASC").Find(&out).Error
		s.hub.PublishChat(chatID, Event{Type: "drafts_synced", Data: map[string]any{"count": len(out)}})
		return out, nil
	}

	var existing []model.SmartChatDraft
	_ = s.db.Where("chat_id = ?", chatID).Order("draft_no ASC").Find(&existing).Error
	pendingByNo := map[int]model.SmartChatDraft{}
	var existSb strings.Builder
	for _, d := range existing {
		stLabel := "待录入"
		if d.Status == model.DraftStatusEntered {
			stLabel = fmt.Sprintf("已正式入库(需求#%d，请勿重复生成)", d.EnteredReqID)
		} else if d.Status == model.DraftStatusAbandoned {
			stLabel = "已放弃(请勿重新生成)"
		} else {
			pendingByNo[d.DraftNo] = d
		}
		existSb.WriteString(fmt.Sprintf("- draft_no=%d [%s] 标题：%s\n", d.DraftNo, stLabel, d.Title))
	}

	var convSb strings.Builder
	turn := 0
	for _, m := range msgs {
		txt := strings.TrimSpace(m.ContentMD)
		if txt == "" {
			continue
		}
		if m.Role == model.SmartChatMsgUser {
			turn++
			convSb.WriteString(fmt.Sprintf("[第%d轮·用户] %s\n\n", turn, truncateSmartRunes(txt, 1400)))
		} else {
			convSb.WriteString(fmt.Sprintf("[第%d轮·AI] %s\n\n", turn, truncateSmartRunes(txt, 2000)))
		}
	}
	transcript := convSb.String()
	if r := []rune(transcript); len(r) > 14000 {
		transcript = string(r[:3500]) + "\n...(中间对话略)...\n" + string(r[len(r)-10000:])
	}

	prompt := fmt.Sprintf(`你是资深研发产品经理，负责从左侧的完整多轮技术/业务对话中，**实时提炼出已经明确、可以直接进入开发阶段的结构化开发需求**。

【严格原则】
1. **宁缺毋滥，绝不把对话或回答原文直接当需求**：
   - 如果目前只是寒暄、宽泛概念探讨、或需求边界尚不明确，**必须返回空的 {"drafts": []}**，不要强行凑草稿！
   - 仅当对话中已经形成**具体可落地、边界清晰、可直接交给研发/AI 编码实现**的功能点或 Bug 修复时，才提炼为结构化需求（可同时提炼 1 条或多条相互独立的原子需求）。
2. **原地演进更新，避免重复**：
   - 对比下面「右侧已有草稿清单」：若某条「待录入」草稿（draft_no=X）在最新对话中补充了更详细的规则/字段/验收标准，请填 "draft_no": X 对其**原地更新完善**；
   - 若是新浮现的独立可开发需求，请填 "draft_no": 0 新建；
   - 已正式入库或已放弃的需求不要重复输出。
3. **严格的规范需求文档格式（严禁对话口吻）**：
   - 严禁出现「你提到」「好的」「根据以上对话」「我建议」等聊天措辞！
   - 每条需求的 body_md 必须严格包含以下 5 个标准章节：
     ## 1. 需求背景与业务目标
     ## 2. 功能范围与交互逻辑
     ## 3. 数据模型与接口约定
     ## 4. 边界条件与异常处理
     ## 5. 验收标准（DoD）
     （第 5 节使用 Markdown 勾选清单 - [ ] ... 列出可验证的验收条目）
4. category 取值：1=功能开发, 2=Bug修复, 4=自动化测试。
5. 严格只输出合法 JSON 对象，不要任何多余解释：
{
  "drafts": [
    {
      "draft_no": 0,
      "title": "简明准确的需求标题（10~30字）",
      "category": 1,
      "billing_points": 3,
      "estimated_days": 1,
      "body_md": "## 1. 需求背景与业务目标\n...\n\n## 2. 功能范围与交互逻辑\n...\n\n## 3. 数据模型与接口约定\n...\n\n## 4. 边界条件与异常处理\n...\n\n## 5. 验收标准（DoD）\n- [ ] ..."
    }
  ]
}

【右侧已有草稿清单】
%s

【左侧完整会话记录】
%s`, func() string {
		if existSb.Len() == 0 {
			return "（暂无）"
		}
		return existSb.String()
	}(), transcript)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	modelName := chat.ModelName
	if modelName == "" && len(ch.Models) > 0 {
		modelName = ch.Models[0]
	}
	res, err := s.llmSvc.StreamChat(ctx, ch, modelName, []llm.ChatMessage{
		{Role: "system", Content: "你是严谨的研发需求分析师，只从对话中沉淀可直接进入开发阶段的规范需求规格。严格只输出合法 JSON 对象。"},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(context.Background(), chat.TenantID, projID, 0, userID, "smartchat_draft_extract", res.ModelName, res.Usage)

	rawObj := extractJSONFromText(res.Content, '{', '}')
	var parsed struct {
		Drafts []struct {
			DraftNo       int     `json:"draft_no"`
			Title         string  `json:"title"`
			Category      int     `json:"category"`
			BillingPoints float64 `json:"billing_points"`
			EstimatedDays float64 `json:"estimated_days"`
			BodyMD        string  `json:"body_md"`
		} `json:"drafts"`
	}
	if err := json.Unmarshal([]byte(rawObj), &parsed); err != nil {
		return nil, fmt.Errorf("结构化需求提炼 JSON 解析失败")
	}

	for _, item := range parsed.Drafts {
		title := strings.TrimSpace(item.Title)
		body := strings.TrimSpace(item.BodyMD)
		if title == "" || body == "" {
			continue
		}
		cat := item.Category
		if cat == 0 {
			cat = model.ReqCatFeature
		}
		pts := item.BillingPoints
		if pts <= 0 {
			pts = 2
		}
		days := item.EstimatedDays
		if days <= 0 {
			days = 1
		}
		if item.DraftNo > 0 {
			if prev, ok := pendingByNo[item.DraftNo]; ok {
				locked := map[string]bool{}
				var lk []string
				_ = json.Unmarshal([]byte(prev.LockedFieldsJSON), &lk)
				for _, f := range lk {
					locked[f] = true
				}
				if !locked["title"] {
					prev.Title = title
				}
				if !locked["body_md"] {
					prev.BodyMD = body
				}
				if !locked["category"] {
					prev.Category = cat
				}
				if !locked["billing_points"] {
					prev.BillingPoints = pts
				}
				if !locked["estimated_days"] {
					prev.EstimatedDays = days
				}
				prev.Rev++
				_ = s.db.Save(&prev).Error
				s.hub.PublishChat(chatID, Event{Type: "draft_updated", Data: &prev})
				continue
			}
		}
		// Avoid creating duplicate pending draft with the exact same title
		dup := false
		for _, pd := range pendingByNo {
			if strings.EqualFold(strings.TrimSpace(pd.Title), title) {
				pd.BodyMD = body
				pd.BillingPoints = pts
				pd.EstimatedDays = days
				pd.Rev++
				_ = s.db.Save(&pd).Error
				s.hub.PublishChat(chatID, Event{Type: "draft_updated", Data: &pd})
				dup = true
				break
			}
		}
		if !dup {
			d := s.upsertDraft(&chat, projID, title, cat, model.ExecModeAuto, body, pts, days)
			pendingByNo[d.DraftNo] = *d
		}
	}

	var out []model.SmartChatDraft
	_ = s.db.Where("chat_id = ?", chatID).Order("draft_no ASC").Find(&out).Error
	s.hub.PublishChat(chatID, Event{Type: "drafts_synced", Data: map[string]any{"count": len(out)}})
	return out, nil
}

func (s *Service) upsertDraft(chat *model.SmartChat, projID uint64, title string, cat, execMode int, bodyMD string, pts, days float64) *model.SmartChatDraft {
	if cat == 0 {
		cat = model.ReqCatFeature
	}
	if pts <= 0 {
		pts = 2
	}
	if days <= 0 {
		days = 1
	}
	var maxNo int
	s.db.Model(&model.SmartChatDraft{}).Where("chat_id = ?", chat.ID).Select("COALESCE(MAX(draft_no), 0)").Scan(&maxNo)
	d := &model.SmartChatDraft{
		TenantID:         chat.TenantID,
		ChatID:           chat.ID,
		DraftNo:          maxNo + 1,
		Status:           model.DraftStatusPending,
		ProjectID:        projID,
		Title:            title,
		Category:         cat,
		ExecMode:         execMode,
		BodyMD:           bodyMD,
		BillingPoints:    pts,
		EstimatedDays:    days,
		PrereqIDsJSON:    "[]",
		LockedFieldsJSON: "[]",
		Rev:              1,
	}
	_ = s.db.Create(d).Error
	s.hub.PublishChat(chat.ID, Event{Type: "draft_updated", Data: d})
	return d
}

// MCP helpers for CLI-backed SmartChat sessions
func (s *Service) MCPSubmitReply(chatID uint64, title, answer string) (*model.SmartChatMessage, error) {
	var chat model.SmartChat
	if err := s.db.First(&chat, chatID).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(title) != "" {
		chat.Title = strings.TrimSpace(title)
	}
	var maxSeq int
	s.db.Model(&model.SmartChatMessage{}).Where("chat_id = ?", chatID).Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq)
	aiMsg := &model.SmartChatMessage{
		TenantID:   chat.TenantID,
		ChatID:     chatID,
		Seq:        maxSeq + 1,
		Role:       model.SmartChatMsgAI,
		AuthorName: "AI CLI Agent",
		ContentMD:  answer,
		CreatedAt:  time.Now(),
	}
	if err := s.db.Create(aiMsg).Error; err != nil {
		return nil, err
	}
	chat.State = model.SmartChatStateIdle
	chat.LastMessageAt = time.Now()
	_ = s.db.Save(&chat).Error
	s.hub.PublishChat(chatID, Event{Type: "ai_message", Data: aiMsg})
	s.hub.PublishList(Event{Type: "chat_state", Data: map[string]any{"chat_id": chatID, "state": chat.State, "title": chat.Title}})
	return aiMsg, nil
}

func (s *Service) MCPSubmitDraft(chatID, projID uint64, title string, cat, execMode int, bodyMD string, pts, days float64) (*model.SmartChatDraft, error) {
	var chat model.SmartChat
	if err := s.db.First(&chat, chatID).Error; err != nil {
		return nil, err
	}
	return s.upsertDraft(&chat, projID, title, cat, execMode, bodyMD, pts, days), nil
}
