package workflow

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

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
	"workdir": true, "git_branch": true, "mcp_key": true, "supplements": true,
	"modules": true, "handoff_summary": true, "mode": true,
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
	db      *gorm.DB
	termHub *term.Hub
}

func NewService(db *gorm.DB, termHub *term.Hub) *Service {
	return &Service{db: db, termHub: termHub}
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
				_ = s.termHub.SendFireAndForget(run.AgentID, "session_close", run.SessionName, nil)
			}
		}
	}
	return st, nil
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

func (s *Service) RenderPrompt(tpl string, proj *model.Project, req *model.Requirement, laneNo, segNo int, mcpKey string) string {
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
	repl := map[string]string{
		"project_name":    proj.Name,
		"project_id":      fmt.Sprintf("%d", proj.ID),
		"req_id":          fmt.Sprintf("%d", req.ID),
		"req_title":       req.Title,
		"req_body":        req.BodyMD,
		"req_category":    fmt.Sprintf("%d", req.Category),
		"lane_no":         fmt.Sprintf("%d", laneNo),
		"segment_no":      fmt.Sprintf("%d", segNo),
		"workdir":         proj.LocalWorkdir,
		"git_branch":      proj.DefaultBranch,
		"mcp_key":         mcpKey,
		"supplements":     strings.Join(suppLines, "\n"),
		"modules":         strings.Join(modLines, "\n"),
		"handoff_summary": "",
		"mode":            "standard",
	}
	return varPattern.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := varPattern.FindStringSubmatch(match)
		if len(sub) > 1 {
			if val, ok := repl[sub[1]]; ok {
				return val
			}
		}
		return match
	})
}

func (s *Service) StartRun(tenantID, userID uint64, userName string, reqID, workflowID uint64, preferAgentID string, laneNo int) (*model.WorkflowRun, string, error) {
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

	var wf model.Workflow
	if workflowID > 0 {
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, workflowID).First(&wf).Error; err != nil {
			return nil, "", errors.New("工作流不存在")
		}
	} else {
		kind := "general"
		if req.ExecMode == model.ExecModeParallel {
			kind = "complex"
		} else if req.Category == model.ReqCatAutoTest {
			kind = "auto_test"
		} else if req.Category == model.ReqCatQuery {
			kind = "query"
		}
		if err := s.db.Where("tenant_id = ? AND kind = ? AND enabled = ?", tenantID, kind, true).Order("is_default DESC, id ASC").First(&wf).Error; err != nil {
			if err := s.db.Where("tenant_id = ? AND enabled = ?", tenantID, true).Order("is_default DESC, id ASC").First(&wf).Error; err != nil {
				return nil, "", errors.New("未配置可用的工作流模板")
			}
		}
	}

	if laneNo <= 0 {
		laneNo = 1
	}
	tempKey, plainKey, err := s.IssueTempMCPKey(tenantID, userID, req.ID, proj.ID, "workflow_temp", fmt.Sprintf("wf-req-%d", req.ID), 12*time.Hour)
	if err != nil {
		return nil, "", err
	}

	node, err := s.pickEligibleAgent(tenantID, preferAgentID)
	if err != nil {
		return nil, "", err
	}
	agentID := ""
	if node != nil {
		agentID = node.AgentID
	}

	sessName := fmt.Sprintf("wf-r%d-l%d", req.ID, laneNo)
	now := time.Now()
	status := model.WfRunStarting
	if agentID != "" && s.termHub != nil && s.termHub.IsAgentOnline(agentID) {
		status = model.WfRunRunning
	}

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
		StartedAt:     &now,
	}
	if err := s.db.Create(run).Error; err != nil {
		return nil, "", err
	}

	renderedPrompt := s.RenderPrompt(wf.PromptTemplate, &proj, &req, laneNo, 1, plainKey)

	// Lock requirement & transition DevPending -> InDev
	fromStatus := req.Status
	req.AILocked = true
	if req.Status == model.ReqStatusDevPending {
		req.Status = model.ReqStatusInDev
		req.StatusChangedAt = now
		req.DevStartedAt = &now
	}
	_ = s.db.Save(&req).Error

	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     proj.ID,
		Action:        "workflow_start",
		FromStatus:    fromStatus,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("启动工作流「%s」 Run #%d（节点：%s，会话：%s）", wf.Name, run.ID, fallbackStr(agentID, "待节点上线"), sessName),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	if agentID != "" && s.termHub != nil {
		env := map[string]string{
			"AIDEV_MCP_KEY":      plainKey,
			"AIDEV_REQ_ID":       fmt.Sprintf("%d", req.ID),
			"AIDEV_PROJECT_ID":   fmt.Sprintf("%d", proj.ID),
			"AIDEV_WORKFLOW_RUN": fmt.Sprintf("%d", run.ID),
			"AIDEV_PROMPT_B64":   base64.StdEncoding.EncodeToString([]byte(renderedPrompt)),
		}
		_, _ = s.termHub.EnsureSession(tenantID, userID, proj.ID, req.ID, agentID, sessName, proj.LocalWorkdir, wf.LaunchCmd, env)
		// When LaunchCmd consumes AIDEV_PROMPT_B64 directly (non-TTY / Windows exec mode),
		// do not inject multi-line prompt text into shell stdin.
		if s.termHub.IsAgentOnline(agentID) && renderedPrompt != "" && !strings.Contains(wf.LaunchCmd, "AIDEV_PROMPT_B64") {
			_ = s.termHub.SendPTYInput(tenantID, agentID, sessName, renderedPrompt+"\r")
		}
	}

	return run, renderedPrompt, nil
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

	// Ensure all prerequisite requirements are completed before auto-starting dev/workflow
	var prereqLinks []model.RequirementPrereq
	_ = s.db.Where("requirement_id = ?", req.ID).Find(&prereqLinks).Error
	if len(prereqLinks) > 0 {
		prereqIDs := make([]uint64, 0, len(prereqLinks))
		for _, l := range prereqLinks {
			prereqIDs = append(prereqIDs, l.PrereqID)
		}
		var unfinished int64
		s.db.Model(&model.Requirement{}).
			Where("id IN ? AND status NOT IN ?", prereqIDs, []int{model.ReqStatusCompleted, model.ReqStatusDeleted}).
			Count(&unfinished)
		if unfinished > 0 {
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

	// Only auto-dispatch when an eligible agent is actually online
	node, err := s.pickEligibleAgent(tenantID, "")
	if err != nil || node == nil || s.termHub == nil || !s.termHub.IsAgentOnline(node.AgentID) {
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     req.ProjectID,
			Action:        "workflow_auto_skipped",
			FromStatus:    req.Status,
			ToStatus:      req.Status,
			Note:          "项目已开启自动工作流，但当前无在线执行节点；待节点上线后可在详情「工作流」页手动启动",
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     time.Now(),
		}).Error
		return nil, nil
	}

	run, _, err := s.StartRun(tenantID, userID, userName, req.ID, 0, node.AgentID, 1)
	if err != nil {
		return nil, err
	}
	return run, nil
}
