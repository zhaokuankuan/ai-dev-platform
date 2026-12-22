package workflow

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/term"
	"gorm.io/gorm"
)

const SettingKeyDevControl = "dev_control"

type DevControlState struct {
	Mode          string    `json:"mode"` // enabled | draining | forced_off
	Reason        string    `json:"reason"`
	UpdatedByName string    `json:"updated_by_name"`
	UpdatedAt     time.Time `json:"updated_at"`
}

var allowedTemplateVars = map[string]bool{
	"project_name": true, "project_id": true, "req_id": true, "req_title": true,
	"req_body": true, "req_category": true, "lane_no": true, "segment_no": true,
	"workdir": true, "git_branch": true, "mcp_key": true, "mcp_url": true, "supplements": true,
	"modules": true, "handoff_summary": true, "mode": true,
	"rework_history": true, "recent_diff": true, "project_rules": true, "test_fixtures": true,
	"project_prd": true, "epic_context": true, "project_skills": true,
}

var varPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

func ValidateTemplateVars(tpl string) []string {
	matches := varPattern.FindAllStringSubmatch(tpl, -1)
	var unknown []string
	seen := map[string]bool{}
	for _, m := range matches {
		k := m[1]
		if !allowedTemplateVars[k] && !seen[k] {
			seen[k] = true
			unknown = append(unknown, k)
		}
	}
	return unknown
}

type Service struct {
	db                  *gorm.DB
	termHub             *term.Hub
	llmSvc              *llm.Service
	DBDriver            string
	DBDSN               string
	SecretKey           string
	OnTestEnvHealthy    func(tenantID, projectID, reqID uint64)
	OnOperationalAlert  func(tenantID uint64, level, title, body string)
	StaleOutputTimeout  time.Duration
	OfflineGracePeriod  time.Duration
	WatchdogInterval    time.Duration
	ClosedSessionGrace  time.Duration
	ExitedProcessGrace  time.Duration
	TerminalExitGrace   time.Duration
	execLocalScriptFn   func(ctx context.Context, repoDir string, isWin bool, scriptContent, cfgJSON string) (string, error)
	aiResolveConflictFn func(ctx context.Context, filePath, conflictedContent, targetBranch, sourceBranch string) (string, error)
}

func NewService(db *gorm.DB, termHub *term.Hub) *Service {
	return &Service{db: db, termHub: termHub}
}

func (s *Service) SetLLMService(llmSvc *llm.Service) {
	s.llmSvc = llmSvc
}

func (s *Service) GetDevControl(tenantID uint64) DevControlState {
	var ss model.SystemSetting
	if err := s.db.Where("tenant_id = ? AND key = ?", tenantID, SettingKeyDevControl).First(&ss).Error; err == nil {
		var st DevControlState
		if json.Unmarshal([]byte(ss.ValueJSON), &st) == nil && st.Mode != "" {
			return st
		}
	}
	return DevControlState{Mode: "enabled"}
}

func (s *Service) SetDevControl(tenantID, userID uint64, userName, mode, reason string) (DevControlState, error) {
	if mode != "enabled" && mode != "draining" && mode != "forced_off" {
		return DevControlState{}, errors.New("mode 仅支持 enabled / draining / forced_off")
	}
	st := DevControlState{
		Mode:          mode,
		Reason:        strings.TrimSpace(reason),
		UpdatedByName: userName,
		UpdatedAt:     time.Now(),
	}
	raw, _ := json.Marshal(st)
	ss := model.SystemSetting{
		Key:       SettingKeyDevControl,
		TenantID:  tenantID,
		ValueJSON: string(raw),
		UpdatedBy: userID,
		UpdatedAt: st.UpdatedAt,
	}
	if err := s.db.Save(&ss).Error; err != nil {
		return st, err
	}
	if mode == "forced_off" {
		now := time.Now()
		var active []model.WorkflowRun
		_ = s.db.Where("tenant_id = ? AND status IN ?", tenantID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).Find(&active).Error
		for _, run := range active {
			_ = s.db.Model(&run).Updates(map[string]any{
				"status":       model.WfRunAttention,
				"block_kind":   2,
				"block_reason": "全局开发停止开关已强制触发：" + st.Reason,
				"ended_at":     &now,
			}).Error
			_ = s.db.Model(&model.Requirement{}).Where("id = ?", run.RequirementID).Update("ai_locked", false).Error
			if run.AgentID != "" && run.SessionName != "" && s.termHub != nil {
				s.termHub.CloseSession(run.AgentID, run.SessionName, "全局开发停止开关已强制触发")
			}
		}
	}
	return st, nil
}

func (s *Service) agentDisplayLabel(tenantID uint64, agentID string) string {
	var node model.AgentNode
	if err := s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).First(&node).Error; err == nil {
		if strings.TrimSpace(node.Name) != "" {
			return fmt.Sprintf("%s (%s)", node.Name, agentID)
		}
		if strings.TrimSpace(node.Hostname) != "" {
			return fmt.Sprintf("%s (%s)", node.Hostname, agentID)
		}
	}
	return agentID
}

// CloseRunSessionIfDestroyOnDone automatically closes the workflow's terminal session when
// workflow.DestroyOnDone is enabled (with optional grace delay so trailing CLI output flushes cleanly).
func (s *Service) CloseRunSessionIfDestroyOnDone(run *model.WorkflowRun, delay time.Duration) {
	if s == nil || s.termHub == nil || run == nil || run.AgentID == "" || run.SessionName == "" {
		return
	}
	destroy := true
	if run.WorkflowID > 0 {
		var wf model.Workflow
		if err := s.db.Select("id, destroy_on_done").First(&wf, run.WorkflowID).Error; err == nil {
			destroy = wf.DestroyOnDone
		}
	}
	if !destroy {
		return
	}
	agentID := run.AgentID
	sessName := run.SessionName
	runID := run.ID
	doClose := func() {
		// Guard: do not close if a newer active WorkflowRun reused the exact same session name
		var activeCnt int64
		_ = s.db.Model(&model.WorkflowRun{}).
			Where("agent_id = ? AND session_name = ? AND id != ? AND status IN ?",
				agentID, sessName, runID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
			Count(&activeCnt).Error
		if activeCnt > 0 {
			return
		}
		s.termHub.CloseSession(agentID, sessName, fmt.Sprintf("工作流 Run #%d 已完成，自动关闭终端会话", runID))
	}
	if delay > 0 {
		go func() {
			time.Sleep(delay)
			doClose()
		}()
	} else {
		doClose()
	}
}

// OnRunsCompleted triggers auto-destroy for completed workflow runs (e.g., via MCP progress=100).
func (s *Service) OnRunsCompleted(runs []model.WorkflowRun) {
	for i := range runs {
		r := runs[i]
		s.CloseRunSessionIfDestroyOnDone(&r, 5*time.Second)
	}
}

// GetUnmetPrereqs returns upstream prerequisite requirements whose code is not yet ready
// (status not in Testing / PendingRelease / Completed / Deleted).
func (s *Service) GetUnmetPrereqs(reqID uint64) []model.Requirement {
	var links []model.RequirementPrereq
	if err := s.db.Where("requirement_id = ?", reqID).Find(&links).Error; err != nil || len(links) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(links))
	for _, l := range links {
		ids = append(ids, l.PrereqID)
	}
	var unmet []model.Requirement
	_ = s.db.Select("id, title, status, progress").
		Where("id IN ? AND status NOT IN ?", ids, model.PrereqSatisfiedStatuses()).
		Order("id ASC").
		Find(&unmet).Error
	return unmet
}

// ResolveOnlineAgentForProject strictly enforces Project.PreferredAgentID (or explicit preferAgentID)
// when configured, failing fast if the pinned node is offline instead of silently drifting to another machine.
func (s *Service) ResolveOnlineAgentForProject(tenantID uint64, proj *model.Project, preferAgentID, preferSessName string) (string, *model.TermSession, error) {
	if s.termHub == nil {
		return "", nil, errors.New("终端调度中心未初始化")
	}
	pinned := strings.TrimSpace(preferAgentID)
	pinnedFromProject := false
	if pinned == "" && proj != nil && strings.TrimSpace(proj.PreferredAgentID) != "" {
		pinned = strings.TrimSpace(proj.PreferredAgentID)
		pinnedFromProject = true
	}
	if pinned != "" {
		var node model.AgentNode
		if err := s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, pinned).First(&node).Error; err != nil {
			if pinnedFromProject {
				return "", nil, fmt.Errorf("项目绑定执行节点 [%s] 不存在，请在项目配置中重新选择", pinned)
			}
			return "", nil, fmt.Errorf("指定的执行节点 [%s] 不存在", pinned)
		}
		if !s.termHub.IsAgentOnline(pinned) {
			label := s.agentDisplayLabel(tenantID, pinned)
			if pinnedFromProject {
				return "", nil, fmt.Errorf("项目绑定执行节点 [%s] 当前离线，请先启动该节点", label)
			}
			return "", nil, fmt.Errorf("指定执行节点 [%s] 当前离线，请先启动该节点", label)
		}
		if strings.TrimSpace(preferSessName) != "" {
			var es model.TermSession
			if s.db.Where("tenant_id = ? AND agent_id = ? AND name = ?", tenantID, pinned, strings.TrimSpace(preferSessName)).Order("id DESC").First(&es).Error == nil {
				return pinned, &es, nil
			}
		}
		return pinned, nil, nil
	}

	if strings.TrimSpace(preferSessName) != "" {
		var sess model.TermSession
		if err := s.db.Where("tenant_id = ? AND name = ?", tenantID, strings.TrimSpace(preferSessName)).Order("id DESC").First(&sess).Error; err == nil {
			if s.termHub.IsAgentOnline(sess.AgentID) {
				return sess.AgentID, &sess, nil
			}
		}
	}
	node, err := s.pickEligibleAgent(tenantID, "")
	if err == nil && node != nil && s.termHub.IsAgentOnline(node.AgentID) {
		return node.AgentID, nil, nil
	}
	return "", nil, errors.New("当前无在线执行节点")
}

func (s *Service) pickEligibleAgent(tenantID uint64, preferAgentID string) (*model.AgentNode, error) {
	if preferAgentID != "" {
		var node model.AgentNode
		if err := s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, preferAgentID).First(&node).Error; err != nil {
			return nil, errors.New("指定的执行节点不存在")
		}
		return &node, nil
	}
	var nodes []model.AgentNode
	_ = s.db.Where("tenant_id = ? AND enabled = ? AND remote_only = ?", tenantID, true, false).Order("pty_count ASC, cpu_percent ASC").Find(&nodes).Error
	for i := range nodes {
		n := &nodes[i]
		if s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
			if n.PTYCount < n.MaxConcurrency && (n.MemFreeGB == 0 || n.MemFreeGB >= n.MinFreeMemGB) {
				return n, nil
			}
		}
	}
	if len(nodes) > 0 {
		return &nodes[0], nil
	}
	return nil, nil
}

func (s *Service) IssueTempMCPKey(tenantID, userID, reqID, projectID uint64, keyType, name string, ttl time.Duration) (*model.MCPKey, string, error) {
	rawBytes := make([]byte, 20)
	_, _ = rand.Read(rawBytes)
	plain := "mcp_" + hex.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(plain))
	exp := time.Now().Add(ttl)
	projJSON, _ := json.Marshal([]uint64{projectID})
	k := &model.MCPKey{
		TenantID:       tenantID,
		UserID:         userID,
		Name:           name,
		KeyPrefix:      plain[:12] + "...",
		KeyPlaintext:   plain,
		KeyHash:        hex.EncodeToString(sum[:]),
		KeyType:        keyType,
		Writable:       true,
		Enabled:        true,
		RateLimitRPM:   6000,
		ScopeType:      "all",
		ProjectIDsJSON: string(projJSON),
		BoundReqID:     reqID,
		ExpiresAt:      &exp,
	}
	if err := s.db.Create(k).Error; err != nil {
		return nil, "", err
	}
	return k, plain, nil
}

func (s *Service) resolvePlatformBaseURL(tenantID uint64) string {
	var ss model.SystemSetting
	if err := s.db.Where("tenant_id = ? AND key = ?", tenantID, "platform_url").First(&ss).Error; err == nil {
		var obj struct {
			URL string `json:"url"`
		}
		if json.Unmarshal([]byte(ss.ValueJSON), &obj) == nil && strings.TrimSpace(obj.URL) != "" {
			return strings.TrimRight(strings.TrimSpace(obj.URL), "/")
		}
		raw := strings.Trim(strings.TrimSpace(ss.ValueJSON), `"`)
		if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
			return strings.TrimRight(raw, "/")
		}
	}
	return "http://127.0.0.1:8080"
}

func (s *Service) resolveMCPURL(tenantID uint64) string {
	return s.resolvePlatformBaseURL(tenantID) + "/mcp/v1"
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// resolveGatewayEnvForChannel computes the BaseURL and scoped credential to inject into a remote CLI session.
// Whenever a reachable platform_url is configured (or the upstream channel itself is loopback-only),
// traffic routes through /api/v1/llm-gateway/:channel_id/v1 using the run's short-lived MCP key
// so the master upstream API key NEVER leaves the server and developer laptops need zero local CLI login.
func (s *Service) resolveGatewayEnvForChannel(tenantID uint64, ch *model.ModelChannel, tempMCPKey string) (baseURL, apiKey, noProxyHost string, viaGateway bool) {
	if ch == nil {
		return "", "", "", false
	}
	platformBase := s.resolvePlatformBaseURL(tenantID)
	if strings.TrimSpace(tempMCPKey) != "" && platformBase != "" && (!isLoopbackURL(platformBase) || isLoopbackURL(ch.BaseURL)) {
		gwURL := fmt.Sprintf("%s/api/v1/llm-gateway/%d/v1", strings.TrimRight(platformBase, "/"), ch.ID)
		var host string
		if u, err := url.Parse(platformBase); err == nil {
			host = strings.TrimSpace(u.Hostname())
		}
		return gwURL, strings.TrimSpace(tempMCPKey), host, true
	}
	return strings.TrimSpace(ch.BaseURL), strings.TrimSpace(ch.APIKey), "", false
}

func (s *Service) RenderPrompt(tpl string, proj *model.Project, req *model.Requirement, laneNo, segNo int, mcpKey string) string {
	return s.RenderPromptWithTarget(tpl, proj, req, ExecTarget{Workdir: proj.LocalWorkdir}, laneNo, segNo, mcpKey)
}

func (s *Service) RenderPromptWithTarget(tpl string, proj *model.Project, req *model.Requirement, target ExecTarget, laneNo, segNo int, mcpKey string) string {
	effectiveWorkdir := strings.TrimSpace(target.Workdir)
	if effectiveWorkdir == "" {
		effectiveWorkdir = strings.TrimSpace(proj.LocalWorkdir)
	}
	var supps []model.RequirementSupplement
	_ = s.db.Where("requirement_id = ?", req.ID).Order("id ASC").Find(&supps).Error
	var suppLines []string
	for _, sp := range supps {
		suppLines = append(suppLines, fmt.Sprintf("- [%s] %s", sp.CreatedByName, sp.ContentMD))
	}
	var mods []model.RequirementModule
	_ = s.db.Where("requirement_id = ?", req.ID).Order("sort ASC, id ASC").Find(&mods).Error
	var modLines []string
	for _, m := range mods {
		modLines = append(modLines, fmt.Sprintf("- #%d %s (进度:%d%% 泳道:%d)", m.ID, m.Name, m.Progress, m.LaneNo))
	}
	reworkHist := s.BuildReworkHistory(req.ID)
	recentDiff := s.FetchQuickDiffSummary(req.TenantID, proj.ID)
	projRules := strings.TrimSpace(proj.CodingRules)
	if envURL := strings.TrimSpace(proj.TestEnvURL); envURL != "" {
		healthURL := strings.TrimSpace(proj.TestHealthURL)
		if healthURL == "" {
			healthURL = envURL
		}
		if !strings.Contains(projRules, envURL) {
			envHint := fmt.Sprintf("【平台默认测试环境约定】测试访问地址：%s；健康检查地址：%s（请确保服务支持对应端口监听与健康检查返回 HTTP 200，且将 test_server.log / test_server.err.log 加入 .gitignore）。", envURL, healthURL)
			if projRules != "" {
				projRules = projRules + "\n" + envHint
			} else {
				projRules = envHint
			}
		}
	}
	var fixRows []model.TestFixture
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", req.TenantID, proj.ID, true).Order("id ASC").Limit(20).Find(&fixRows).Error
	var fixLines []string
	for _, f := range fixRows {
		fixLines = append(fixLines, fmt.Sprintf("- [%s] %s (%s): %s", f.Category, f.Name, f.KeyName, strings.TrimSpace(f.Content)))
	}
	testFixturesStr := strings.Join(fixLines, "\n")

	// Inject pinned Project Panorama PRD docs & Epic context
	var prdDocs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND pinned_to_ai = ?", req.TenantID, proj.ID, true).Order("sort ASC, id ASC").Find(&prdDocs).Error
	var prdSb strings.Builder
	for _, d := range prdDocs {
		prdSb.WriteString(fmt.Sprintf("### %s (v%d)\n%s\n\n", d.Title, d.Version, strings.TrimSpace(d.ContentMD)))
	}
	projectPRDStr := strings.TrimSpace(prdSb.String())
	if r := []rune(projectPRDStr); len(r) > 4000 {
		projectPRDStr = string(r[:4000]) + "..."
	}

	epicCtxStr := ""
	if req.EpicID > 0 {
		var ep model.ProjectEpic
		if s.db.First(&ep, req.EpicID).Error == nil {
			var sibs []model.Requirement
			_ = s.db.Where("tenant_id = ? AND epic_id = ? AND status != ?", req.TenantID, ep.ID, model.ReqStatusDeleted).Order("id ASC").Find(&sibs).Error
			var esb strings.Builder
			esb.WriteString(fmt.Sprintf("所属史诗/版本：%s (%s · %s)\n整体目标：%s\n", ep.Title, ep.VersionTag, ep.Priority, strings.TrimSpace(ep.GoalMD)))
			if len(sibs) > 0 {
				esb.WriteString("同史诗下兄弟需求（注意协同避免重复建设）：\n")
				for _, sr := range sibs {
					curMark := ""
					if sr.ID == req.ID {
						curMark = " ← 当前任务"
					}
					esb.WriteString(fmt.Sprintf("- #%d [%d%%] %s%s\n", sr.ID, sr.Progress, sr.Title, curMark))
				}
			}
			epicCtxStr = strings.TrimSpace(esb.String())
		}
	}

	projectSkillsStr := s.BuildProjectSkillsPrompt(req.TenantID, proj.ID)

	repl := map[string]string{
		"project_name":    proj.Name,
		"project_id":      fmt.Sprintf("%d", proj.ID),
		"req_id":          fmt.Sprintf("%d", req.ID),
		"req_title":       req.Title,
		"req_body":        req.BodyMD,
		"req_category":    fmt.Sprintf("%d", req.Category),
		"lane_no":         fmt.Sprintf("%d", laneNo),
		"segment_no":      fmt.Sprintf("%d", segNo),
		"workdir":         effectiveWorkdir,
		"git_branch":      proj.DefaultBranch,
		"mcp_key":         mcpKey,
		"mcp_url":         s.resolveMCPURL(req.TenantID),
		"supplements":     strings.Join(suppLines, "\n"),
		"modules":         strings.Join(modLines, "\n"),
		"handoff_summary": "",
		"mode":            "standard",
		"rework_history":  reworkHist,
		"recent_diff":     recentDiff,
		"project_rules":   projRules,
		"test_fixtures":   testFixturesStr,
		"project_prd":     projectPRDStr,
		"epic_context":    epicCtxStr,
		"project_skills":  projectSkillsStr,
	}
	rendered := varPattern.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := varPattern.FindStringSubmatch(match)
		if len(sub) > 1 {
			if val, ok := repl[sub[1]]; ok {
				return val
			}
		}
		return match
	})
	// Always auto-inject project PRD, Epic context, coding rules, test fixtures, and rework context
	if projectPRDStr != "" && !strings.Contains(tpl, "project_prd") {
		rendered += "\n\n【项目全景需求文档 (PRD 全局上下文)】\n" + projectPRDStr
	}
	if epicCtxStr != "" && !strings.Contains(tpl, "epic_context") {
		rendered += "\n\n【当前所属史诗/版本规划 (Epic)】\n" + epicCtxStr
	}
	if projRules != "" && !strings.Contains(tpl, "project_rules") {
		rendered += "\n\n【项目级开发规范（必须遵守）】\n" + projRules
	}
	if projectSkillsStr != "" && !strings.Contains(tpl, "project_skills") {
		rendered += "\n\n" + projectSkillsStr
	}
	if testFixturesStr != "" && !strings.Contains(tpl, "test_fixtures") {
		rendered += "\n\n【项目测试资料与账号夹具（可供自测参考）】\n" + testFixturesStr
	}
	// Multi-Repo: inject targeted repos manifest & per-repo CLAUDE.md excerpts
	targetRepos := s.ResolveRequirementRepos(proj.TenantID, req)
	if len(targetRepos) > 0 {
		agentIDForRead := strings.TrimSpace(target.AgentID)
		if agentIDForRead == "" || s.termHub == nil || !s.termHub.IsAgentOnline(agentIDForRead) {
			agentIDForRead, _, _ = s.ResolveOnlineAgentForProject(proj.TenantID, proj, agentIDForRead, proj.TestSessionName)
		}
		var rb strings.Builder
		rb.WriteString(fmt.Sprintf("\n\n【本次需求涉及的多仓库 / 微服务模块清单（共 %d 个独立 Git 仓库，请严格按各自目录与分支规范改动）】\n", len(targetRepos)))
		if effectiveWorkdir != "" {
			rb.WriteString(fmt.Sprintf("- 工作区总父目录：%s\n", effectiveWorkdir))
		}
		for idx, rp := range targetRepos {
			rpDir := ResolveRepoDirForTarget(target, &rp)
			rb.WriteString(fmt.Sprintf("%d. **%s**（分组:%s · 角色:%s · 技术栈:%s · 默认分支:%s）\n   - 本地仓库路径：`%s`\n",
				idx+1, rp.Name, fallbackStr(rp.GroupName, "default"), fallbackStr(rp.RoleTag, "service"),
				fallbackStr(rp.TechStack, "custom"), fallbackStr(rp.DefaultBranch, "main"), rpDir))
			if rp.BuildCmd != "" {
				rb.WriteString(fmt.Sprintf("   - 构建命令：`%s`\n", rp.BuildCmd))
			}
			if rp.DeployCmd != "" {
				rb.WriteString(fmt.Sprintf("   - 部署命令：`%s`\n", rp.DeployCmd))
			}
			if rp.RestartCmd != "" {
				rb.WriteString(fmt.Sprintf("   - 重启命令：`%s`\n", rp.RestartCmd))
			}
			if rp.CodingRules != "" {
				rb.WriteString(fmt.Sprintf("   - 模块规范：%s\n", rp.CodingRules))
			}
			if rp.HasClaudeMD && agentIDForRead != "" && rpDir != "" && idx < 4 {
				sep := "/"
				if strings.Contains(rpDir, "\\") {
					sep = "\\"
				}
				doc := s.ReadAgentFileText(agentIDForRead, strings.TrimRight(rpDir, `/\`)+sep+"CLAUDE.md")
				if doc != "" {
					runes := []rune(doc)
					if len(runes) > 3200 {
						doc = string(runes[:3200]) + "\n...(完整内容请查阅该仓库根目录 CLAUDE.md)"
					}
					rb.WriteString(fmt.Sprintf("   - [%s/CLAUDE.md 摘录]：\n%s\n", rp.Name, doc))
				}
			}
		}
		if len(targetRepos) > 1 {
			rb.WriteString("- 跨仓协同提醒：如涉及下游微服务 `.proto` 变更，请务必同步更新上游网关仓的 `.proto` / 生成代码 / 路由装配，并在各仓库目录下分别检查 `git status`。\n")
		}
		rendered += rb.String()
	}
	if req.BackCount > 0 && !strings.Contains(tpl, "rework_history") {
		reworkBlock := fmt.Sprintf("【⚠️ 重要：本需求当前为第 %d 次返工修复，请务必优先针对以下打回原因/报错进行定位与修复】\n%s", req.BackCount, reworkHist)
		if recentDiff != "" {
			reworkBlock += "\n\n【当前仓库最近改动摘要】\n" + recentDiff
		}
		rendered = reworkBlock + "\n\n---\n\n" + rendered
	}
	return rendered
}

func (s *Service) StartRun(tenantID, userID uint64, userName string, reqID, workflowID uint64, preferAgentID string, laneNo int) (*model.WorkflowRun, string, error) {
	return s.StartRunWithOptions(tenantID, userID, userName, reqID, workflowID, preferAgentID, laneNo, false)
}

// ForceStartQueuedRun bypasses the project concurrency queue for a pending WorkflowRun and launches it immediately.
func (s *Service) ForceStartQueuedRun(tenantID, userID uint64, userName string, runID uint64) (*model.WorkflowRun, string, error) {
	var queued model.WorkflowRun
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, runID).First(&queued).Error; err != nil {
		return nil, "", errors.New("运行记录不存在")
	}
	if queued.Status != model.WfRunPending {
		return nil, "", errors.New("仅排队中的工作流支持跳过排队立即启动")
	}
	now := time.Now()
	_ = s.db.Model(&queued).Updates(map[string]any{
		"status":       model.WfRunReset,
		"block_reason": "人工跳过排队强制立即启动",
		"ended_at":     &now,
	}).Error
	return s.StartRunWithOptions(tenantID, userID, userName, queued.RequirementID, queued.WorkflowID, queued.AgentID, queued.LaneNo, true)
}

func (s *Service) StartRunWithOptions(tenantID, userID uint64, userName string, reqID, workflowID uint64, preferAgentID string, laneNo int, bypassQueue bool) (*model.WorkflowRun, string, error) {
	dc := s.GetDevControl(tenantID)
	if dc.Mode != "enabled" {
		return nil, "", fmt.Errorf("全局开发开关当前为 %s（%s），暂停启动新工作流", dc.Mode, dc.Reason)
	}
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, "", errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.First(&proj, req.ProjectID).Error; err != nil {
		return nil, "", errors.New("关联项目不存在")
	}

	scenarioKind := "general"
	if req.ExecMode == model.ExecModeParallel {
		scenarioKind = "complex"
	} else if req.Category == model.ReqCatBugfix {
		scenarioKind = "bugfix"
	} else if req.Category == model.ReqCatAutoTest {
		scenarioKind = "auto_test"
	} else if req.Category == model.ReqCatQuery {
		scenarioKind = "query"
	} else if req.Category == model.ReqCatSecurityScan {
		scenarioKind = "security_scan"
	}
	var boundWfID uint64
	if strings.TrimSpace(proj.WorkflowBindingsJSON) != "" {
		var bm map[string]uint64
		if json.Unmarshal([]byte(proj.WorkflowBindingsJSON), &bm) == nil {
			boundWfID = bm[scenarioKind]
			if boundWfID == 0 {
				boundWfID = bm["general"]
			}
		}
	}

	var wf model.Workflow
	if workflowID > 0 {
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, workflowID).First(&wf).Error; err != nil {
			return nil, "", errors.New("工作流不存在")
		}
	} else if boundWfID > 0 && s.db.Where("tenant_id = ? AND id = ? AND enabled = ?", tenantID, boundWfID, true).First(&wf).Error == nil {
		// Scenario-bound workflow for this project takes precedence
	} else if proj.DefaultWorkflowID > 0 && s.db.Where("tenant_id = ? AND id = ? AND enabled = ?", tenantID, proj.DefaultWorkflowID, true).First(&wf).Error == nil {
		// Project-level default workflow
	} else {
		lookupKind := scenarioKind
		if lookupKind == "bugfix" {
			lookupKind = "general"
		}
		if err := s.db.Where("tenant_id = ? AND kind = ? AND enabled = ?", tenantID, lookupKind, true).Order("is_default DESC, id ASC").First(&wf).Error; err != nil {
			if err := s.db.Where("tenant_id = ? AND enabled = ?", tenantID, true).Order("is_default DESC, id ASC").First(&wf).Error; err != nil {
				return nil, "", errors.New("未配置可用的工作流模板")
			}
		}
	}

	if laneNo <= 0 {
		laneNo = 1
	}

	// Plan A: Resolve developer's personal workspace (with fallback to project shared node/workdir)
	target := s.ResolveWorkspaceForUser(tenantID, userID, &proj, &req, preferAgentID)

	// Strictly enforce per-user node ownership isolation BEFORE concurrency check so
	// per-node concurrency counting accurately isolates different developer machines:
	// - Non-admin users can ONLY execute on their own enrolled terminals (1..N), never another user's node.
	// - Admin users can use explicit node, personal workspace, project preferred node, or auto-pick (preferring own nodes).
	agentID := ""
	if strings.TrimSpace(preferAgentID) != "" {
		node, err := s.pickEligibleAgentForUser(tenantID, target.OwnerUserID, target.AllowAnyNode, preferAgentID)
		if err != nil {
			return nil, "", err
		}
		if node != nil {
			agentID = node.AgentID
		}
	} else if target.FromUserWorkspace && target.AgentID != "" {
		if !target.AllowAnyNode && target.OwnerUserID > 0 && !s.IsAgentOwnedBy(tenantID, target.OwnerUserID, target.AgentID) {
			return nil, "", errors.New("个人工作区绑定节点不属于当前用户，请重新绑定您自己的终端节点")
		}
		resolvedID, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, target.AgentID, "")
		if err != nil {
			return nil, "", fmt.Errorf("个人工作区绑定节点不可用：%w", err)
		}
		agentID = resolvedID
	} else if !target.AllowAnyNode {
		node, err := s.pickEligibleAgentForUser(tenantID, target.OwnerUserID, false, target.AgentID)
		if err != nil {
			return nil, "", err
		}
		if node != nil {
			agentID = node.AgentID
		}
	} else if strings.TrimSpace(proj.PreferredAgentID) != "" {
		resolvedID, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, "", "")
		if err != nil {
			return nil, "", err
		}
		agentID = resolvedID
	} else {
		node, err := s.pickEligibleAgentForUser(tenantID, target.OwnerUserID, true, target.AgentID)
		if err != nil {
			return nil, "", err
		}
		if node != nil {
			agentID = node.AgentID
		}
	}
	target.AgentID = agentID
	s.applyNodeWorkspaceFallback(tenantID, &proj, &target)

	// Item 5 + M11: Concurrency guard (repo-level overlap for multi-repo projects, per-node cap for single-repo).
	// Runs executing on DIFFERENT developer machines have isolated local clones and never block each other.
	// Auto-heal any zombie active runs whose requirement was already deleted so they never deadlock the slot.
	s.cleanupOrphanedActiveRuns(tenantID, proj.ID)
	concMode, concLimit := s.projectConcurrencyLimit(&proj)
	targetRepos := s.ResolveRequirementRepos(tenantID, &req)
	reqRepoIDs := ParseRepoIDs(req.RepoIDsJSON)

	shouldQueue := false
	queueReason := ""
	if !bypassQueue {
		var allOtherActiveRuns []model.WorkflowRun
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND requirement_id != ? AND status IN ?", tenantID, proj.ID, req.ID, []int{model.WfRunStarting, model.WfRunRunning}).
			Find(&allOtherActiveRuns).Error
		otherActiveRuns := make([]model.WorkflowRun, 0, len(allOtherActiveRuns))
		for _, act := range allOtherActiveRuns {
			actAgent := strings.TrimSpace(act.AgentID)
			if agentID != "" && actAgent != "" && actAgent != agentID {
				continue
			}
			otherActiveRuns = append(otherActiveRuns, act)
		}

		if proj.RepoMode == "multi" && len(reqRepoIDs) > 0 && concMode == "serial" {
			reqRepoSet := map[uint64]bool{}
			for _, rid := range reqRepoIDs {
				reqRepoSet[rid] = true
			}
			repoNameByID := map[uint64]string{}
			for _, rp := range targetRepos {
				repoNameByID[rp.ID] = rp.Name
			}
			for _, act := range otherActiveRuns {
				actIDs := ParseRepoIDs(act.RepoIDsJSON)
				if len(actIDs) == 0 {
					// Active run holds whole workspace
					shouldQueue = true
					queueReason = fmt.Sprintf("需求 #%d 正在占用整个工作区，当前需求已进入等待队列", act.RequirementID)
					break
				}
				overlap := make([]string, 0)
				for _, aid := range actIDs {
					if reqRepoSet[aid] {
						nm := repoNameByID[aid]
						if nm == "" {
							nm = fmt.Sprintf("repo#%d", aid)
						}
						overlap = append(overlap, nm)
					}
				}
				if len(overlap) > 0 {
					shouldQueue = true
					queueReason = fmt.Sprintf("涉及共享仓库 [%s] 正被需求 #%d 占用，已进入仓库级串行队列（不同仓库需求仍可并行执行）", strings.Join(overlap, ", "), act.RequirementID)
					break
				}
			}
		} else if len(otherActiveRuns) >= concLimit {
			shouldQueue = true
			queueReason = fmt.Sprintf("项目并发策略为「%s」（单节点上限 %d），当前节点已有 %d 个需求正在开发，已进入等待队列，前序完成后将自动启动", concMode, concLimit, len(otherActiveRuns))
		}
	}

	if shouldQueue {
		nowQ := time.Now()
		sessNameQ := fmt.Sprintf("wf-r%d-l%d", req.ID, laneNo)
		// Avoid duplicate queued runs for the same requirement
		var existingQ model.WorkflowRun
		if err := s.db.Where("tenant_id = ? AND requirement_id = ? AND status = ?", tenantID, req.ID, model.WfRunPending).First(&existingQ).Error; err == nil {
			return &existingQ, "", nil
		}
		queuedAgentID := strings.TrimSpace(agentID)
		if queuedAgentID == "" {
			queuedAgentID = strings.TrimSpace(preferAgentID)
		}
		queuedRun := &model.WorkflowRun{
			TenantID:      tenantID,
			WorkflowID:    wf.ID,
			RequirementID: req.ID,
			ProjectID:     proj.ID,
			AgentID:       queuedAgentID,
			SessionName:   sessNameQ,
			Status:        model.WfRunPending,
			BlockReason:   queueReason,
			LaneNo:        laneNo,
			SegmentNo:     1,
			RepoIDsJSON:   req.RepoIDsJSON,
		}
		if err := s.db.Create(queuedRun).Error; err != nil {
			return nil, "", err
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     proj.ID,
			Action:        "workflow_queued",
			FromStatus:    req.Status,
			ToStatus:      req.Status,
			Note:          queuedRun.BlockReason,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     nowQ,
		}).Error
		return queuedRun, "", nil
	}

	tempKey, plainKey, err := s.IssueTempMCPKey(tenantID, userID, req.ID, proj.ID, "workflow_temp", fmt.Sprintf("wf-req-%d", req.ID), 12*time.Hour)
	if err != nil {
		return nil, "", err
	}

	sessName := fmt.Sprintf("wf-r%d-l%d", req.ID, laneNo)
	now := time.Now()
	// Mark any superseded active runs on the same requirement & session as reset so only the latest run shows as running
	var supersededRuns []model.WorkflowRun
	_ = s.db.Where("tenant_id = ? AND requirement_id = ? AND session_name = ? AND status IN ?", tenantID, req.ID, sessName, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
		Find(&supersededRuns).Error
	if len(supersededRuns) > 0 {
		_ = s.db.Model(&model.WorkflowRun{}).
			Where("tenant_id = ? AND requirement_id = ? AND session_name = ? AND status IN ?", tenantID, req.ID, sessName, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
			Updates(map[string]any{
				"status":       model.WfRunReset,
				"block_reason": "已被新的工作流运行替代",
				"ended_at":     &now,
			}).Error
		for _, oldRun := range supersededRuns {
			if oldRun.TempMCPKeyID > 0 && oldRun.TempMCPKeyID != tempKey.ID {
				_ = s.db.Model(&model.MCPKey{}).Where("id = ?", oldRun.TempMCPKeyID).Update("enabled", false).Error
			}
		}
	}

	// Create in WfRunStarting while Git/Worktree preparation & PTY session launch execute,
	// so Watchdog never misidentifies a prior closed session as an active-run crash mid-startup.
	status := model.WfRunStarting

	run := &model.WorkflowRun{
		TenantID:      tenantID,
		WorkflowID:    wf.ID,
		RequirementID: req.ID,
		ProjectID:     proj.ID,
		AgentID:       agentID,
		SessionName:   sessName,
		Status:        status,
		TempMCPKeyID:  tempKey.ID,
		LaneNo:        laneNo,
		SegmentNo:     1,
		RepoIDsJSON:   req.RepoIDsJSON,
		StartedAt:     &now,
	}
	if err := s.db.Create(run).Error; err != nil {
		return nil, "", err
	}

	// Lock requirement & transition DevPending -> InDev
	fromStatus := req.Status
	req.AILocked = true
	if req.Status == model.ReqStatusDevPending {
		req.Status = model.ReqStatusInDev
		req.StatusChangedAt = now
		req.DevStartedAt = &now
	}
	_ = s.db.Save(&req).Error

	cliTool := strings.TrimSpace(wf.CLITool)
	if cliTool == "" {
		cliTool = DetectCLITool(wf.LaunchCmd)
	}
	launchCmd := ResolveLaunchCmdForAgent(cliTool, wf.LaunchCmd, s.lookupAgentOS(tenantID, agentID))

	var ch *model.ModelChannel
	channelLabel := "本机CLI默认配置"
	gwURL, gwKey, gwHost, viaGW := "", "", "", false
	if wf.ChannelID > 0 {
		var found model.ModelChannel
		if err := s.db.Where("tenant_id = ? AND id = ? AND enabled = ?", tenantID, wf.ChannelID, true).First(&found).Error; err == nil {
			ch = &found
			gwURL, gwKey, gwHost, viaGW = s.resolveGatewayEnvForChannel(tenantID, ch, plainKey)
			if viaGW {
				channelLabel = found.Name + "（平台统一网关）"
			} else {
				channelLabel = found.Name
			}
		}
	}

	execWorkdir := strings.TrimSpace(target.Workdir)
	worktreeActive := false
	worktreeBranch := ""
	mainRepoDir := strings.TrimSpace(target.Workdir)
	if len(targetRepos) == 1 {
		if d := ResolveRepoDirForTarget(target, &targetRepos[0]); d != "" {
			execWorkdir = d
			mainRepoDir = d
		}
	}

	wsHint := ""
	if target.FromUserWorkspace {
		wsHint = fmt.Sprintf("，个人工作区：%s", execWorkdir)
	}
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     proj.ID,
		Action:        "workflow_start",
		FromStatus:    fromStatus,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("启动工作流「%s」 Run #%d（节点：%s，会话：%s，工具：%s，渠道：%s，模型：%s/%s%s）", wf.Name, run.ID, fallbackStr(agentID, "待节点上线"), sessName, cliTool, channelLabel, fallbackStr(wf.ModelName, "默认"), fallbackStr(wf.Effort, "默认"), wsHint),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	if agentID != "" && s.termHub != nil && s.termHub.IsAgentOnline(agentID) {
		if len(targetRepos) > 0 {
			if proj.GitBranchIsolate {
				br := fmt.Sprintf("feat/req-%d", req.ID)
				switched := make([]string, 0, len(targetRepos))
				for _, rp := range targetRepos {
					rpDir := ResolveRepoDirForTarget(target, &rp)
					if err := s.EnsureDirBranchWithBase(agentID, rpDir, br, rp.DefaultBranch, target.AutoSyncGit); err == nil {
						switched = append(switched, rp.Name)
					}
				}
				if len(switched) > 0 {
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      tenantID,
						RequirementID: req.ID,
						ProjectID:     proj.ID,
						Action:        "git_branch",
						Note:          fmt.Sprintf("已为涉及仓库 [%s] 自动切换同名需求分支 %s", strings.Join(switched, "、"), br),
						CreatedBy:     userID,
						CreatedByName: userName,
						CreatedAt:     time.Now(),
					}).Error
				}
			}
		} else if strings.TrimSpace(target.Workdir) != "" {
			if concMode == "worktree" {
				wtDir, wtBranch, wtErr := s.PrepareWorktreeWithDir(&proj, target.Workdir, req.ID, agentID, target.AutoSyncGit)
				if wtErr == nil && wtDir != "" {
					execWorkdir = wtDir
					worktreeActive = true
					worktreeBranch = wtBranch
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      tenantID,
						RequirementID: req.ID,
						ProjectID:     proj.ID,
						Action:        "git_branch",
						Note:          fmt.Sprintf("已为需求 #%d 创建隔离 Worktree（分支 %s · 目录 %s）", req.ID, wtBranch, wtDir),
						CreatedBy:     userID,
						CreatedByName: userName,
						CreatedAt:     time.Now(),
					}).Error
				} else if wtErr != nil {
					var otherActive int64
					_ = s.db.Model(&model.WorkflowRun{}).
						Where("tenant_id = ? AND project_id = ? AND agent_id = ? AND id != ? AND status IN ?",
							tenantID, proj.ID, agentID, run.ID, []int{model.WfRunStarting, model.WfRunRunning}).
						Count(&otherActive).Error
					if otherActive > 0 {
						abortMsg := fmt.Sprintf("创建需求隔离 Worktree 失败（%v），当前节点已有 %d 个并行任务在执行，为防止多任务共用主目录互相覆盖代码已中止启动；请检查 %s 的 Git 状态后重试", wtErr, otherActive, target.Workdir)
						s.releaseRunToAttention(run, 2, abortMsg, "workflow_worktree_failed", time.Now(), false)
						return run, "", errors.New(abortMsg)
					}
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      tenantID,
						RequirementID: req.ID,
						ProjectID:     proj.ID,
						Action:        "git_branch_warn",
						Note:          fmt.Sprintf("创建隔离 Worktree 失败（%v），当前无其他并发任务，已临时回退到主目录 %s 执行", wtErr, target.Workdir),
						CreatedBy:     userID,
						CreatedByName: userName,
						CreatedAt:     time.Now(),
					}).Error
				}
			} else if proj.GitBranchIsolate {
				if br, err := s.EnsureReqBranchWithDir(&proj, target.Workdir, req.ID, agentID, target.AutoSyncGit); err == nil && br != "" {
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      tenantID,
						RequirementID: req.ID,
						ProjectID:     proj.ID,
						Action:        "git_branch",
						Note:          fmt.Sprintf("已自动切换至需求隔离分支 %s", br),
						CreatedBy:     userID,
						CreatedByName: userName,
						CreatedAt:     time.Now(),
					}).Error
				}
			}
		}
	}

	promptTarget := target
	if execWorkdir != "" && len(targetRepos) == 0 {
		promptTarget.Workdir = execWorkdir
	}
	renderedPrompt := s.RenderPromptWithTarget(wf.PromptTemplate, &proj, &req, promptTarget, laneNo, 1, plainKey)
	renderedPrompt = AppendPlanModeInstructions(renderedPrompt, &wf, &req)
	if worktreeActive {
		renderedPrompt = AppendWorktreeGuardInstructions(renderedPrompt, execWorkdir, mainRepoDir, worktreeBranch)
	}

	if agentID != "" && s.termHub != nil {
		env := map[string]string{
			"AIDEV_MCP_KEY":      plainKey,
			"AIDEV_MCP_URL":      s.resolveMCPURL(tenantID),
			"AIDEV_REQ_ID":       fmt.Sprintf("%d", req.ID),
			"AIDEV_PROJECT_ID":   fmt.Sprintf("%d", proj.ID),
			"AIDEV_WORKFLOW_RUN": fmt.Sprintf("%d", run.ID),
			"AIDEV_PROMPT_B64":   base64.StdEncoding.EncodeToString([]byte(renderedPrompt)),
			"AIDEV_CLI_TOOL":     cliTool,
			"AIDEV_MODEL":        strings.TrimSpace(wf.ModelName),
			"AIDEV_EFFORT":       strings.TrimSpace(wf.Effort),
			"AIDEV_EXEC_WORKDIR": execWorkdir,
		}
		if worktreeActive && execWorkdir != "" && mainRepoDir != "" {
			env["AIDEV_WORKTREE_DIR"] = execWorkdir
			env["AIDEV_MAIN_REPO_DIR"] = mainRepoDir
			env["AIDEV_WT_GUARD_B64"] = WorktreeGuardHookBase64()
		}
		if ch != nil {
			env["AIDEV_CHANNEL_ID"] = fmt.Sprintf("%d", ch.ID)
			env["AIDEV_CHANNEL_NAME"] = ch.Name
			env["AIDEV_CHANNEL_PROVIDER"] = ch.Provider
			env["AIDEV_BASE_URL"] = gwURL
			env["AIDEV_API_KEY"] = gwKey
			if viaGW && gwHost != "" {
				noProxy := fmt.Sprintf("%s,localhost,127.0.0.1,::1", gwHost)
				env["NO_PROXY"] = noProxy
				env["no_proxy"] = noProxy
			}
		}
		sess, _ := s.termHub.EnsureSession(tenantID, userID, proj.ID, req.ID, agentID, sessName, execWorkdir, launchCmd, env)
		if sess != nil {
			note := fmt.Sprintf("[%s] #%d %s (%s · Run #%d)", proj.Name, req.ID, req.Title, wf.Name, run.ID)
			if len([]rune(note)) > 120 {
				note = string([]rune(note)[:120])
			}
			_ = s.db.Model(&model.TermSession{}).Where("id = ?", sess.ID).Update("note", note).Error
		}
		if s.termHub.IsAgentOnline(agentID) {
			launchedAt := time.Now()
			if res := s.db.Model(&model.WorkflowRun{}).
				Where("id = ? AND status = ?", run.ID, model.WfRunStarting).
				Updates(map[string]any{"status": model.WfRunRunning, "started_at": &launchedAt}); res.Error == nil && res.RowsAffected > 0 {
				run.Status = model.WfRunRunning
				run.StartedAt = &launchedAt
			}
		}
		// When LaunchCmd consumes AIDEV_PROMPT_B64 directly (non-TTY / Windows exec mode),
		// do not inject multi-line prompt text into shell stdin.
		if s.termHub.IsAgentOnline(agentID) && renderedPrompt != "" && !strings.Contains(launchCmd, "AIDEV_PROMPT_B64") {
			_ = s.termHub.SendPTYInput(tenantID, agentID, sessName, renderedPrompt+"\r")
		}
	}

	return run, renderedPrompt, nil
}

// DetectCLITool infers the CLI tool identifier from a workflow's launch command.
func DetectCLITool(launchCmd string) string {
	low := strings.ToLower(launchCmd)
	switch {
	case strings.Contains(low, "agy.exe") || strings.Contains(low, " agy ") || strings.HasPrefix(strings.TrimSpace(low), "agy "):
		return "agy"
	case strings.Contains(low, "claude"):
		return "claude"
	case strings.Contains(low, "codex"):
		return "codex"
	default:
		return "custom"
	}
}

// DefaultLaunchCmdForTool returns a Windows-compatible non-TTY PowerShell launch command
// that honors AIDEV_PROMPT_B64, AIDEV_MODEL, AIDEV_EFFORT, AIDEV_BASE_URL, and AIDEV_API_KEY.
func DefaultLaunchCmdForTool(cliTool string) string {
	switch strings.ToLower(strings.TrimSpace(cliTool)) {
	case "agy":
		return `chcp 65001 >nul && powershell -NoProfile -Command "$u=[Text.UTF8Encoding]::new($false); $OutputEncoding=$u; [Console]::OutputEncoding=$u; $q=[string][char]34; $bq='\'+$q; $txt=$u.GetString([Convert]::FromBase64String($env:AIDEV_PROMPT_B64)); Write-Host ('[AGY] Start req #'+$env:AIDEV_REQ_ID+' model='+$env:AIDEV_MODEL+' effort='+$env:AIDEV_EFFORT); $a=@('--dangerously-skip-permissions','--disable-slash-commands','--output-format','stream-json'); if($env:AIDEV_MODEL){$a+=@('--model',$env:AIDEV_MODEL)}; if($env:AIDEV_EFFORT){$a+=@('--effort',$env:AIDEV_EFFORT)}; $tmp=''; if($txt.Length -gt 12000){$tmp=Join-Path $env:TEMP ('aidev-p-'+$env:AIDEV_WORKFLOW_RUN+'.txt'); [IO.File]::WriteAllText($tmp,$txt,$u); $a+=@('--add-dir',$env:TEMP,'-p',('Read and strictly execute the task instructions in file: '+$tmp))} else {$a+=@('-p',$txt.Replace($q,$bq))}; & agy.exe @a | ForEach-Object { $l=$_; try { $o=$l|ConvertFrom-Json; if($o.event -eq 'init'){ Write-Host ('[AGY] Connected model='+$o.init.model+' cwd='+$o.init.cwd) } elseif($o.event -eq 'step_update'){ $s=$o.step_update; if($s.step_type -eq 'tool' -and $s.state -eq 'ACTIVE'){ $arg=''; if($s.tool_info -and $s.tool_info.parameters){ $p=$s.tool_info.parameters; $arg=($p.CommandLine,$p.TargetFile,$p.Path,$p.AbsolutePath,$p.Query | Where-Object {$_} | Select-Object -First 1); if($arg -and $arg.Length -gt 100){$arg=$arg.Substring(0,100)+'...'} }; Write-Host ('[TOOL #'+$s.step_index+'] '+$s.tool_name+' '+$arg) } elseif($s.step_type -eq 'tool' -and $s.state -eq 'DONE'){ Write-Host ('[TOOL #'+$s.step_index+'] done ('+[math]::Round([double]$s.duration_seconds,1)+'s)') } elseif($s.step_type -eq 'agent_response' -and $s.text_delta){ Write-Host -NoNewline $s.text_delta } } elseif($o.event -eq 'result'){ $r=$o.result; Write-Host ''; Write-Host ('[AGY] Done status='+$r.status+' duration='+[math]::Round([double]$r.duration_seconds,1)+'s turns='+$r.num_turns+' tokens='+$r.usage.total_tokens) } } catch { if($l){Write-Host $l} } }; if($tmp){Remove-Item $tmp -ErrorAction SilentlyContinue}"`
	case "claude":
		return `chcp 65001 >nul && powershell -NoProfile -Command "$u=[Text.UTF8Encoding]::new($false); $OutputEncoding=$u; [Console]::OutputEncoding=$u; $e=[char]27; $q=[string][char]34; if($env:AIDEV_EXEC_WORKDIR){ if(Test-Path -LiteralPath $env:AIDEV_EXEC_WORKDIR){ Set-Location -LiteralPath $env:AIDEV_EXEC_WORKDIR } else { Write-Error ('[ERR] 工作目录不存在: '+$env:AIDEV_EXEC_WORKDIR); Write-Host '[AIDEV_WF_EXIT code=1]'; exit 1 } }; $f=Join-Path $env:TEMP ('aidev-p-'+$env:AIDEV_WORKFLOW_RUN+'.txt'); [IO.File]::WriteAllBytes($f,[Convert]::FromBase64String($env:AIDEV_PROMPT_B64)); $claudeBin=(Get-Command claude.cmd,claude.exe,claude -ErrorAction SilentlyContinue | Select-Object -First 1); if(-not $claudeBin){ Write-Error '[ERR] 本机未检测到 claude CLI，请先安装 @anthropic-ai/claude-code 并确保已加入 PATH'; Write-Host '[AIDEV_WF_EXIT code=1]'; Remove-Item $f -ErrorAction SilentlyContinue; exit 1 }; Write-Host ($e+'[33m[AI] 启动 Claude/Gemini CLI req=#'+$env:AIDEV_REQ_ID+' model='+$env:AIDEV_MODEL+' effort='+$env:AIDEV_EFFORT+$e+'[0m'); $a=@('-p','--permission-mode','bypassPermissions','--no-session-persistence','--verbose','--output-format','stream-json'); if($env:AIDEV_MODEL){$a+=@('--model',$env:AIDEV_MODEL)}; if($env:AIDEV_MODEL -and $env:AIDEV_MODEL -match 'gemini'){$sysP='You are a senior full-stack software engineer working autonomously in a local git repository. Before major phases (exploration, design, editing, testing, fixing), emit a brief 1-sentence Chinese progress note explaining what you found and what you are doing next. Use the provided tools to read code, implement changes cleanly, run automated tests, and report results via the platform MCP HTTP API.'; if($env:AIDEV_WORKTREE_DIR -and $env:AIDEV_MAIN_REPO_DIR){ $sysP+=' STRICT WORKTREE ISOLATION: You are working inside isolated worktree '+$env:AIDEV_WORKTREE_DIR+'. NEVER read, edit, write, or cd into main repository '+$env:AIDEV_MAIN_REPO_DIR+' outside this worktree.' }; $a+=@('--system-prompt',$sysP)}; if($env:AIDEV_EFFORT){$ef=$env:AIDEV_EFFORT; if($ef -eq 'xhigh'){$ef='max'}; $a+=@('--effort',$ef)}; $cfgDir=''; if($env:AIDEV_BASE_URL -and $env:AIDEV_API_KEY){ $cfgDir=Join-Path $env:TEMP ('aidev-claude-'+$env:AIDEV_WORKFLOW_RUN); New-Item -ItemType Directory -Force -Path $cfgDir | Out-Null; $env:CLAUDE_CONFIG_DIR=$cfgDir; if($env:AIDEV_WORKTREE_DIR -and $env:AIDEV_MAIN_REPO_DIR -and $env:AIDEV_WT_GUARD_B64){ $gjs=Join-Path $cfgDir 'wt-guard.cjs'; [IO.File]::WriteAllBytes($gjs,[Convert]::FromBase64String($env:AIDEV_WT_GUARD_B64)); $sObj=@{hooks=@{PreToolUse=@(@{matcher='Edit|Write|MultiEdit|NotebookEdit|Read|Glob|Grep|LS|Bash';hooks=@(@{type='command';command=('node '+$q+$gjs+$q)})})}}; [IO.File]::WriteAllText((Join-Path $cfgDir 'settings.json'),($sObj | ConvertTo-Json -Depth 8 -Compress),$u) }; Remove-Item Env:HTTP_PROXY,Env:HTTPS_PROXY,Env:ALL_PROXY,Env:http_proxy,Env:https_proxy,Env:all_proxy -ErrorAction SilentlyContinue; $b=$env:AIDEV_BASE_URL -replace '/v1/?$',''; $env:ANTHROPIC_BASE_URL=$b; $env:ANTHROPIC_AUTH_TOKEN=$env:AIDEV_API_KEY; $env:ANTHROPIC_API_KEY=''; if($env:AIDEV_MODEL){ $env:ANTHROPIC_DEFAULT_HAIKU_MODEL=$env:AIDEV_MODEL; $env:ANTHROPIC_DEFAULT_SONNET_MODEL=$env:AIDEV_MODEL; $env:ANTHROPIC_DEFAULT_OPUS_MODEL=$env:AIDEV_MODEL; $env:ANTHROPIC_SMALL_FAST_MODEL=$env:AIDEV_MODEL }; $env:CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC='1'; $env:CLAUDE_CODE_ATTRIBUTION_HEADER='0' }; $tools=@{}; $lastTxt=''; $hadApiErr=$false; $ec=0; try { Get-Content -Raw -Encoding UTF8 $f | & $claudeBin.Source @a 2>&1 | ForEach-Object { $l=[string]$_; if(-not $l.Trim()){ return }; try { $o=$l | ConvertFrom-Json -ErrorAction Stop; if($o.type -eq 'system' -and $o.subtype -eq 'init'){ Write-Host ($e+'[36m[INIT] model='+$o.model+' cwd='+$o.cwd+$e+'[0m') } elseif($o.type -eq 'system' -and $o.subtype -eq 'api_retry'){ Write-Host ($e+'[33m[RETRY #'+$o.attempt+'] status='+$o.error_status+' '+$o.error+$e+'[0m') } elseif($o.type -eq 'assistant' -and $o.message -and $o.message.content){ foreach($b in $o.message.content){ if($b.type -eq 'thinking' -and $b.thinking){ $th=([string]$b.thinking).Trim() -replace '(\r?\n){3,}',[Environment]::NewLine; if($th.Length -gt 600){ $th=$th.Substring(0,600)+'...' }; Write-Host ($e+'[90m[THINK] '+$th+$e+'[0m') } elseif($b.type -eq 'text' -and $b.text){ $tx=([string]$b.text).Trim(); if($tx){ $lastTxt=$tx; if($tx -match 'Failed to authenticate|API Error:\s*40[23]|insufficient balance|billing_error'){ $hadApiErr=$true }; Write-Host ($e+'[32m[AI]'+$e+'[0m '+$tx) } } elseif($b.type -eq 'tool_use'){ if($b.id){ $tools[[string]$b.id]=[string]$b.name }; $arg=''; if($b.input){ $p=$b.input; foreach($k in @('command','file_path','path','pattern','query','url','description')){ if($p.PSObject.Properties[$k] -and $p.$k){ $arg=[string]$p.$k; break } } }; $arg=$arg -replace '[\r\n]+',' '; if($arg.Length -gt 180){ $arg=$arg.Substring(0,180)+'...' }; Write-Host ($e+'[36m[TOOL] '+$b.name+$e+'[0m '+$arg) } } } elseif($o.type -eq 'user' -and $o.message -and $o.message.content){ foreach($b in $o.message.content){ if($b.type -eq 'tool_result'){ $tn=''; if($b.tool_use_id -and $tools.ContainsKey([string]$b.tool_use_id)){ $tn=$tools[[string]$b.tool_use_id] }; $txt=''; if($b.content -is [string]){ $txt=$b.content } elseif($b.content){ $parts=@(); foreach($c in @($b.content)){ if($c -is [string]){ $parts+=$c } elseif($c.text){ $parts+=[string]$c.text } }; $txt=($parts -join [Environment]::NewLine) }; $txt=$txt.Trim(); $ls=@(); if($txt){ $ls=@($txt -split '\r?\n') }; if($b.is_error){ $et=($ls | Select-Object -First 8) -join [Environment]::NewLine; if($et.Length -gt 600){ $et=$et.Substring(0,600)+'...' }; Write-Host ($e+'[31m[ERR '+$tn+'] '+$et+$e+'[0m') } elseif($tn -match '^(Read|Glob|Grep|LS)$'){ Write-Host ($e+'[90m  [OK] '+$tn+' ('+$ls.Count+' 行, '+$txt.Length+' 字符)'+$e+'[0m') } elseif($tn -match '^(Write|Edit|MultiEdit|NotebookEdit)$'){ $fl=''; if($ls.Count -gt 0){ $fl=$ls[0] }; if($fl.Length -gt 160){ $fl=$fl.Substring(0,160)+'...' }; Write-Host ($e+'[32m  [OK] '+$fl+$e+'[0m') } else{ if(-not $txt){ Write-Host ($e+'[90m  [OUT] (无输出)'+$e+'[0m') } else { if($ls.Count -le 12){ $show=$ls -join [Environment]::NewLine } else { $show=(($ls | Select-Object -First 6) + @('  ... (省略 '+($ls.Count-12)+' 行) ...') + ($ls | Select-Object -Last 6)) -join [Environment]::NewLine }; if($show.Length -gt 1000){ $show=$show.Substring(0,1000)+'...' }; Write-Host ($e+'[90m  [OUT] '+$show+$e+'[0m') } } } } } elseif($o.type -eq 'result'){ $sec=0; if($o.duration_ms){$sec=[math]::Round([double]$o.duration_ms/1000,1)}; $tok=''; if($o.usage){ $tok=' tokens=in:'+$o.usage.input_tokens+'/out:'+$o.usage.output_tokens }; $st=[string]$o.subtype; if($o.is_error -or $hadApiErr){ $st='error'; $hadApiErr=$true }; Write-Host ($e+'[33m[DONE] status='+$st+' turns='+$o.num_turns+' duration='+$sec+'s'+$tok+$e+'[0m'); if($o.result){ $rs=([string]$o.result).Trim(); if($rs -and $rs -ne $lastTxt){ if($o.is_error -or $hadApiErr){ Write-Host ($e+'[31m[ERR] '+$rs+$e+'[0m') } else { Write-Host ($e+'[32m[SUMMARY]'+$e+'[0m '+$rs) } } } } } catch { if($l -notmatch 'unrecognized_model'){ Write-Host $l } } }; $ec=$LASTEXITCODE; if($hadApiErr -and $ec -eq 0){ $ec=1 } } finally { Write-Host ('[AIDEV_WF_EXIT code='+$ec+']'); Remove-Item $f -ErrorAction SilentlyContinue; if($cfgDir){ Remove-Item -Recurse -Force $cfgDir -ErrorAction SilentlyContinue } }; exit $ec"`
	default:
		return `powershell -NoProfile -Command "$u=[Text.UTF8Encoding]::new($false); $OutputEncoding=$u; [Console]::OutputEncoding=$u; if($env:AIDEV_EXEC_WORKDIR -and (Test-Path -LiteralPath $env:AIDEV_EXEC_WORKDIR)){ Set-Location -LiteralPath $env:AIDEV_EXEC_WORKDIR }; $q='\'+[char]34; $f=Join-Path $env:TEMP ('aidev-p-'+$env:AIDEV_WORKFLOW_RUN+'.txt'); [IO.File]::WriteAllBytes($f,[Convert]::FromBase64String($env:AIDEV_PROMPT_B64)); $codexBin=(Get-Command codex.cmd,codex.exe,codex -ErrorAction SilentlyContinue | Select-Object -First 1); if(-not $codexBin){ Write-Error '[ERR] 本机未检测到 codex CLI，请先安装并确保已加入 PATH'; Remove-Item $f -ErrorAction SilentlyContinue; exit 1 }; $a=@('exec','--dangerously-bypass-approvals-and-sandbox','--skip-git-repo-check'); if($env:AIDEV_MODEL){$a+=@('-m',$env:AIDEV_MODEL)}; if($env:AIDEV_EFFORT){$a+=@('-c',('model_reasoning_effort='+$env:AIDEV_EFFORT))}; $codexHome=''; if($env:AIDEV_BASE_URL -and $env:AIDEV_API_KEY){ $baseDir=$env:LOCALAPPDATA; if(-not $baseDir){$baseDir=$env:TEMP}; $codexHome=Join-Path $baseDir ('aidev-codex-'+$env:AIDEV_WORKFLOW_RUN); New-Item -ItemType Directory -Force -Path $codexHome | Out-Null; $env:CODEX_HOME=$codexHome; Remove-Item Env:HTTP_PROXY,Env:HTTPS_PROXY,Env:ALL_PROXY,Env:http_proxy,Env:https_proxy,Env:all_proxy -ErrorAction SilentlyContinue; $env:CODEX_API_KEY=$env:AIDEV_API_KEY; $a+=@('-c',('model_provider='+$q+'aidev_ch'+$q),'-c',('model_providers.aidev_ch.name='+$q+'AIDevChannel'+$q),'-c',('model_providers.aidev_ch.base_url='+$q+$env:AIDEV_BASE_URL+$q),'-c',('model_providers.aidev_ch.env_key='+$q+'AIDEV_API_KEY'+$q),'-c',('model_providers.aidev_ch.wire_api='+$q+'responses'+$q)) }; $a+='-'; try { Get-Content -Raw -Encoding UTF8 $f | & $codexBin.Source @a } finally { Remove-Item $f -ErrorAction SilentlyContinue; if($codexHome){ Remove-Item -Recurse -Force $codexHome -ErrorAction SilentlyContinue } }"`
	}
}

func fallbackStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// AutoTriggerIfEnabled evaluates project automation settings (AutoStartDev / AutoWorkflow)
// and automatically starts a workflow run when conditions are satisfied.
// It is idempotent and never fails the caller's HTTP transition if no online agent is available.
func (s *Service) AutoTriggerIfEnabled(tenantID, userID uint64, userName string, reqID uint64) (*model.WorkflowRun, error) {
	return s.AutoTriggerForReq(tenantID, userID, userName, reqID, false)
}

func (s *Service) AutoTriggerForReq(tenantID, userID uint64, userName string, reqID uint64, bypassPrereq bool) (*model.WorkflowRun, error) {
	if s.GetDevControl(tenantID).Mode != "enabled" {
		return nil, nil
	}
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, nil
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, nil
	}
	if !proj.AutoWorkflow {
		return nil, nil
	}

	// Ensure all prerequisite requirements are code-ready (Testing / PendingRelease / Completed) before auto-starting
	if !bypassPrereq {
		unmet := s.GetUnmetPrereqs(req.ID)
		if len(unmet) > 0 {
			ids := make([]string, 0, len(unmet))
			for _, u := range unmet {
				ids = append(ids, fmt.Sprintf("#%d", u.ID))
			}
			var lastLog model.RequirementLog
			_ = s.db.Where("requirement_id = ?", req.ID).Order("id DESC").First(&lastLog).Error
			if lastLog.Action != "workflow_prereq_waiting" {
				_ = s.db.Create(&model.RequirementLog{
					TenantID:      tenantID,
					RequirementID: req.ID,
					ProjectID:     req.ProjectID,
					Action:        "workflow_prereq_waiting",
					FromStatus:    req.Status,
					ToStatus:      req.Status,
					Note:          fmt.Sprintf("前置依赖门禁生效：等待上游需求 %s 开发就绪（进入待测试/已完成）后自动唤醒", strings.Join(ids, "、")),
					CreatedBy:     userID,
					CreatedByName: fallbackStr(userName, "依赖门禁"),
					CreatedAt:     time.Now(),
				}).Error
			}
			return nil, nil
		}
	}

	// Optional zero-click transition: DevPending -> InDev when project enables AutoStartDev
	if req.Status == model.ReqStatusDevPending && proj.AutoStartDev {
		now := time.Now()
		req.Status = model.ReqStatusInDev
		if req.DeveloperID == 0 {
			req.DeveloperID = userID
		}
		if req.DevStartedAt == nil {
			req.DevStartedAt = &now
		}
		req.StatusChangedAt = now
		if err := s.db.Save(&req).Error; err != nil {
			return nil, err
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     req.ProjectID,
			Action:        "start_dev",
			FromStatus:    model.ReqStatusDevPending,
			ToStatus:      model.ReqStatusInDev,
			Note:          "项目已开启自动进入开发，自动推进至开发中",
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     now,
		}).Error
	}

	if req.Status != model.ReqStatusInDev {
		return nil, nil
	}

	// Avoid duplicate concurrent runs for the same requirement
	var activeRunCnt int64
	s.db.Model(&model.WorkflowRun{}).
		Where("tenant_id = ? AND requirement_id = ? AND status IN ?", tenantID, req.ID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
		Count(&activeRunCnt)
	if activeRunCnt > 0 {
		return nil, nil
	}

	// Honor developer's personal workspace node first, then project's pinned PreferredAgentID or eligible online agent
	target, _, resolveErr := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, &req, "", "")
	agentID := target.AgentID
	if resolveErr != nil || agentID == "" {
		note := "项目已开启自动工作流，但当前无在线执行节点；待节点上线后可在详情「工作流」页手动启动"
		if resolveErr != nil {
			note = "项目已开启自动工作流，但未能自动派发：" + resolveErr.Error()
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     req.ProjectID,
			Action:        "workflow_auto_skipped",
			FromStatus:    req.Status,
			ToStatus:      req.Status,
			Note:          note,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     time.Now(),
		}).Error
		return nil, nil
	}

	run, _, err := s.StartRun(tenantID, userID, userName, req.ID, 0, agentID, 1)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// WakeDownstreamRequirements checks all downstream requirements depending on completedReqID
// and auto-wakes any whose prerequisites are now completely satisfied.
func (s *Service) WakeDownstreamRequirements(tenantID, userID uint64, userName string, projectID, completedReqID uint64) {
	if completedReqID == 0 {
		return
	}
	var links []model.RequirementPrereq
	_ = s.db.Where("prereq_id = ?", completedReqID).Find(&links).Error
	for _, l := range links {
		var downReq model.Requirement
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, l.RequirementID).First(&downReq).Error; err != nil {
			continue
		}
		if downReq.Status != model.ReqStatusDevPending && downReq.Status != model.ReqStatusInDev {
			continue
		}
		if len(s.GetUnmetPrereqs(downReq.ID)) > 0 {
			continue
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: downReq.ID,
			ProjectID:     downReq.ProjectID,
			Action:        "prereq_unblocked",
			FromStatus:    downReq.Status,
			ToStatus:      downReq.Status,
			Note:          fmt.Sprintf("上游前置需求 #%d 已开发就绪，所有前置依赖已满足，正在自动唤醒下游需求", completedReqID),
			CreatedBy:     userID,
			CreatedByName: fallbackStr(userName, "依赖调度器"),
			CreatedAt:     time.Now(),
		}).Error
		_, _ = s.AutoTriggerIfEnabled(tenantID, userID, fallbackStr(userName, "依赖调度器"), downReq.ID)
	}
	if projectID > 0 {
		s.DispatchNextQueued(tenantID, projectID)
	}
}

// DeployTestEnv starts or restarts a project's configured test environment in a WebTerm session on an online agent.
func (s *Service) DeployTestEnv(tenantID, userID uint64, userName string, projectID, reqID uint64, reason string) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	cmd := strings.TrimSpace(proj.TestStartCmd)
	if cmd == "" {
		return nil, errors.New("项目尚未配置「测试环境启动命令」")
	}
	sessName := strings.TrimSpace(proj.TestSessionName)
	if sessName == "" {
		slug := strings.TrimSpace(proj.Code)
		if slug == "" {
			slug = fmt.Sprintf("p%d", proj.ID)
		}
		sessName = slug + "-test"
	}

	var reqPtr *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&r).Error == nil {
			reqPtr = &r
		}
	}

	// Prefer project's explicitly configured shared test node; otherwise strictly use the developer's own workspace/node.
	var agentID string
	var existingSess *model.TermSession
	var resolveErr error
	isSharedTestNode := strings.TrimSpace(proj.PreferredAgentID) != ""
	testWorkdir := strings.TrimSpace(proj.LocalWorkdir)
	if isSharedTestNode {
		agentID, existingSess, resolveErr = s.ResolveOnlineAgentForProject(tenantID, &proj, "", sessName)
		if resolveErr == nil && agentID != "" {
			testWorkdir = s.resolveTestWorkdirForAgent(tenantID, &proj, agentID)
		}
	} else {
		// 纯本地模式（未配共享测试机且未配远端 Git）下，若当前触发者未绑定个人工作区、非项目创建者，
		// 且已有其他成员绑定了个人工作区，直接提示配置「远端 Git + 共享测试机」避免在无代码本机空跑报错。
		if strings.TrimSpace(proj.GitURL) == "" && userID > 0 && userID != proj.CreatedBy {
			var myWSCnt, otherWSCnt int64
			s.db.Model(&model.ProjectWorkspace{}).Where("tenant_id = ? AND project_id = ? AND user_id = ?", tenantID, proj.ID, userID).Count(&myWSCnt)
			s.db.Model(&model.ProjectWorkspace{}).Where("tenant_id = ? AND project_id = ? AND user_id != ?", tenantID, proj.ID, userID).Count(&otherWSCnt)
			if myWSCnt == 0 && otherWSCnt > 0 {
				return nil, errors.New("该项目未配置远端 Git 与共享测试机（当前为纯本地开发模式），您本机暂无项目代码；请由管理员在项目设置中配置「远端 Git + 共享测试机」，或由代码所在开发者启动测试环境")
			}
		}
		var target ExecTarget
		target, existingSess, resolveErr = s.ResolveOnlineTargetForUser(tenantID, userID, &proj, reqPtr, "", sessName)
		agentID = target.AgentID
		if strings.TrimSpace(target.Workdir) != "" {
			testWorkdir = strings.TrimSpace(target.Workdir)
		}
	}
	hasExistingSess := existingSess != nil && existingSess.Status == "active"
	if resolveErr != nil || agentID == "" {
		errMsg := "当前无在线执行节点，无法启动测试环境"
		if resolveErr != nil {
			errMsg = resolveErr.Error()
		}
		if reqID > 0 {
			_ = s.db.Create(&model.RequirementLog{
				TenantID:      tenantID,
				RequirementID: reqID,
				ProjectID:     proj.ID,
				Action:        "test_env_deploy_skipped",
				FromStatus:    model.ReqStatusTesting,
				ToStatus:      model.ReqStatusTesting,
				Note:          "未能自动启动测试环境：" + errMsg,
				CreatedBy:     userID,
				CreatedByName: userName,
				CreatedAt:     time.Now(),
			}).Error
		}
		return nil, errors.New(errMsg)
	}

	// Plan 1: Before starting/restarting the test environment, clone/pull latest default branch from remote Git
	// BEFORE creating the WebTerm PTY so fresh shared test workspaces exist and are up to date on first deploy.
	syncNote := ""
	if strings.TrimSpace(proj.GitURL) != "" && testWorkdir != "" && s.termHub.IsAgentOnline(agentID) {
		ctxSync, cancelSync := context.WithTimeout(context.Background(), 60*time.Second)
		rawSync, syncErr := s.termHub.CallAgentRPC(ctxSync, agentID, "git_clone_or_sync", "", map[string]any{
			"repo_dir":       testWorkdir,
			"git_url":        proj.GitURL,
			"default_branch": proj.DefaultBranch,
			"auto_pull":      true,
		})
		cancelSync()
		if syncErr == nil {
			var out map[string]any
			if json.Unmarshal(rawSync, &out) == nil {
				if msg, _ := out["message"].(string); msg != "" {
					syncNote = fmt.Sprintf("\r\n[AI自动化开发平台] 远端代码同步：%s\r\n", msg)
				}
			}
		} else if isSharedTestNode {
			nowFail := time.Now()
			errMsg := fmt.Sprintf("共享测试机拉取远端 Git 代码失败（%s）：%s", testWorkdir, syncErr.Error())
			_ = s.db.Model(&model.Project{}).Where("id = ?", proj.ID).Updates(map[string]any{
				"test_status":     "unhealthy",
				"test_status_msg": errMsg,
				"test_checked_at": &nowFail,
			}).Error
			return nil, errors.New(errMsg)
		} else {
			syncNote = fmt.Sprintf("\r\n[AI自动化开发平台] 远端代码同步跳过（将直接使用当前本地代码启动）：%s\r\n", syncErr.Error())
		}
	}

	// Ensure the WebTerm session exists without killing an already-live session
	if !hasExistingSess {
		if _, err := s.termHub.EnsureSession(tenantID, userID, proj.ID, 0, agentID, sessName, testWorkdir, "", nil); err != nil {
			return nil, err
		}
		time.Sleep(350 * time.Millisecond)
	} else if existingSess.ProjectID == 0 {
		_ = s.db.Model(&existingSess).Update("project_id", proj.ID).Error
	}
	if syncNote != "" {
		s.termHub.AppendOutput(tenantID, agentID, sessName, syncNote)
	}

	banner := fmt.Sprintf("\r\n[AI自动化开发平台] 触发测试环境启动/重启：%s\r\n", reason)
	s.termHub.AppendOutput(tenantID, agentID, sessName, banner)
	sendCmd := ResolveTestCmdForAgent("start", cmd, s.lookupAgentOS(tenantID, agentID), testWorkdir, proj.TestEnvURL, proj.TestHealthURL)
	if !strings.HasSuffix(sendCmd, "\r") && !strings.HasSuffix(sendCmd, "\n") {
		sendCmd += "\r"
	}
	if err := s.termHub.SendPTYInput(tenantID, agentID, sessName, sendCmd); err != nil {
		return nil, err
	}

	nowStart := time.Now()
	_ = s.db.Model(&model.Project{}).Where("id = ?", proj.ID).Updates(map[string]any{
		"test_agent_id":   agentID,
		"test_status":     "starting",
		"test_status_msg": "正在同步代码、编译启动测试服务并等待健康探针...",
		"test_checked_at": &nowStart,
	}).Error

	if strings.TrimSpace(proj.TestHealthURL) != "" || strings.TrimSpace(proj.TestEnvURL) != "" {
		go s.probeTestEnvAsync(tenantID, userID, proj.ID, reqID, agentID)
	}

	if reqID > 0 {
		note := fmt.Sprintf("系统已自动触发测试环境启动/重启（会话 %s · %s）", sessName, reason)
		if strings.TrimSpace(proj.TestEnvURL) != "" {
			note += "，测试地址：" + strings.TrimSpace(proj.TestEnvURL)
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: reqID,
			ProjectID:     proj.ID,
			Action:        "test_env_deploy",
			FromStatus:    model.ReqStatusTesting,
			ToStatus:      model.ReqStatusTesting,
			Note:          note,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     time.Now(),
		}).Error
	}

	return map[string]any{
		"triggered":          true,
		"agent_id":           agentID,
		"session_name":       sessName,
		"test_workdir":       testWorkdir,
		"is_shared_test_env": isSharedTestNode,
		"test_env_url":       strings.TrimSpace(proj.TestEnvURL),
		"test_status":        "starting",
	}, nil
}

// AutoDeployTestEnvIfEnabled automatically merges any isolated requirement worktree/branch back
// to the project's default branch and launches/restarts the project's test environment when a requirement enters Testing.
func (s *Service) AutoDeployTestEnvIfEnabled(tenantID, userID uint64, userName string, reqID uint64, reason string) (map[string]any, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, nil
	}
	var proj model.Project
	if err := s.db.First(&proj, req.ProjectID).Error; err != nil {
		return nil, nil
	}
	// Ensure isolated worktree/branch code is committed & merged into main before deploying test env
	if _, mergeErr := s.EnsureWorktreeMergedForTesting(tenantID, userID, userName, proj.ID, req.ID); mergeErr != nil {
		now := time.Now()
		_ = s.db.Model(&model.Project{}).Where("id = ?", proj.ID).Updates(map[string]any{
			"test_status":     "unhealthy",
			"test_status_msg": "测试部署前自动合并需求分支失败：" + mergeErr.Error(),
			"test_checked_at": &now,
		}).Error
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     proj.ID,
			Action:        "git_merge_conflict",
			Note:          "测试环境自动部署中止（Worktree 自动合并失败）：" + mergeErr.Error(),
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     now,
		}).Error
		return nil, mergeErr
	}
	// Trigger any multi-environment cards bound to Testing status
	go s.AutoDeployEnvsForStatus(tenantID, userID, userName, proj.ID, req.ID, model.ReqStatusTesting)

	if !proj.AutoDeployTest || strings.TrimSpace(proj.TestStartCmd) == "" {
		return nil, nil
	}
	if reason == "" {
		reason = fmt.Sprintf("需求 #%d「%s」进入待测试", req.ID, req.Title)
	}
	return s.DeployTestEnv(tenantID, userID, userName, proj.ID, req.ID, reason)
}

func (s *Service) lookupAgentOS(tenantID uint64, agentID string) string {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return ""
	}
	var node model.AgentNode
	if err := s.db.Select("os").Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).First(&node).Error; err == nil {
		return strings.TrimSpace(node.OS)
	}
	return ""
}

// cleanupOrphanedActiveRuns auto-heals any pending/starting/running workflow runs whose requirement
// has already been moved to trash (status=0) or deleted, preventing deadlocked serial concurrency slots.
func (s *Service) cleanupOrphanedActiveRuns(tenantID, projectID uint64) int {
	var activeRuns []model.WorkflowRun
	q := s.db.Where("status IN ?", []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning})
	if tenantID > 0 {
		q = q.Where("tenant_id = ?", tenantID)
	}
	if projectID > 0 {
		q = q.Where("project_id = ?", projectID)
	}
	if err := q.Find(&activeRuns).Error; err != nil || len(activeRuns) == 0 {
		return 0
	}

	reqIDs := make([]uint64, 0, len(activeRuns))
	seen := make(map[uint64]bool, len(activeRuns))
	for _, r := range activeRuns {
		if r.RequirementID > 0 && !seen[r.RequirementID] {
			seen[r.RequirementID] = true
			reqIDs = append(reqIDs, r.RequirementID)
		}
	}
	statusByReq := make(map[uint64]int, len(reqIDs))
	if len(reqIDs) > 0 {
		var reqs []model.Requirement
		rqQ := s.db.Select("id, status").Where("id IN ?", reqIDs)
		if tenantID > 0 {
			rqQ = rqQ.Where("tenant_id = ?", tenantID)
		}
		_ = rqQ.Find(&reqs).Error
		for _, rq := range reqs {
			statusByReq[rq.ID] = rq.Status
		}
	}

	now := time.Now()
	cleaned := 0
	for _, run := range activeRuns {
		st, exists := statusByReq[run.RequirementID]
		if !exists || st == model.ReqStatusDeleted {
			_ = s.db.Model(&model.WorkflowRun{}).Where("id = ?", run.ID).Updates(map[string]any{
				"status":       model.WfRunReset,
				"block_reason": "所属需求已删除，自动释放并发槽位",
				"ended_at":     &now,
			}).Error
			if run.TempMCPKeyID > 0 {
				_ = s.db.Model(&model.MCPKey{}).Where("id = ?", run.TempMCPKeyID).Update("enabled", false).Error
			}
			cleaned++
		}
	}
	return cleaned
}

// AbortActiveRunsForRequirement terminates any active/queued workflow runs bound to reqID
// (e.g., when a requirement is moved to trash or sent back to dev-pending), revokes their temporary MCP keys,
// unlocks AI editing lock, and wakes the next queued requirement in the same project.
func (s *Service) AbortActiveRunsForRequirement(tenantID, reqID uint64, reason string) {
	if reqID == 0 {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "需求已删除或退回，自动中止活动工作流并释放并发槽位"
	}

	var runs []model.WorkflowRun
	if err := s.db.Where("tenant_id = ? AND requirement_id = ? AND status IN ?", tenantID, reqID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
		Find(&runs).Error; err != nil || len(runs) == 0 {
		return
	}

	now := time.Now()
	var freedProjectID uint64
	for _, r := range runs {
		_ = s.db.Model(&model.WorkflowRun{}).Where("id = ?", r.ID).Updates(map[string]any{
			"status":       model.WfRunReset,
			"block_reason": reason,
			"ended_at":     &now,
		}).Error
		if r.TempMCPKeyID > 0 {
			_ = s.db.Model(&model.MCPKey{}).Where("id = ?", r.TempMCPKeyID).Update("enabled", false).Error
		}
		if (r.Status == model.WfRunStarting || r.Status == model.WfRunRunning) && r.ProjectID > 0 {
			freedProjectID = r.ProjectID
		}
	}
	_ = s.db.Model(&model.Requirement{}).Where("tenant_id = ? AND id = ?", tenantID, reqID).Update("ai_locked", false).Error

	if freedProjectID > 0 {
		go s.DispatchNextQueued(tenantID, freedProjectID)
	}
}
