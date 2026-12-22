package workflow

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

// AppendPlanModeInstructions appends either Phase-1 (Plan-Only) or Phase-2 (Approved Plan) instructions
// to the rendered workflow prompt when a workflow enables RequirePlanApproval or a requirement has an approved plan.
func AppendPlanModeInstructions(rendered string, wf *model.Workflow, req *model.Requirement) string {
	if req == nil {
		return rendered
	}
	if wf != nil && wf.RequirePlanApproval && req.PlanStatus != "approved" {
		var sb strings.Builder
		sb.WriteString(rendered)
		sb.WriteString("\n\n【重要执行模式：先审后写 (Plan Approval Phase 1)】\n")
		sb.WriteString("本工作流已开启「先审后写」模式，当前处于**方案审阅阶段**：\n")
		sb.WriteString("1. **严禁直接修改任何业务代码文件**，请先只读探索仓库结构、关联模块与依赖关系。\n")
		sb.WriteString("2. 整理一份清晰、可落地的 Markdown 实施方案，至少包含：改动文件清单、数据模型/接口变更、边界与风险分析、自测验证计划。\n")
		sb.WriteString(fmt.Sprintf("3. 立即调用 MCP 工具 `submit_dev_plan(requirement_id=%d, plan_md=\"...\")` 提交方案；提交成功后立即停止本轮任务，等待人工审批通过后再进入编码阶段。\n", req.ID))
		if req.PlanStatus == "rejected" && strings.TrimSpace(req.PlanComment) != "" {
			sb.WriteString("\n【上一版方案的打回修改意见（请务必响应）】\n")
			sb.WriteString(strings.TrimSpace(req.PlanComment) + "\n")
		}
		return sb.String()
	}
	if req.PlanStatus == "approved" && strings.TrimSpace(req.PlanMD) != "" {
		var sb strings.Builder
		sb.WriteString(rendered)
		sb.WriteString("\n\n【已人工审阅批准的实施方案（Phase 2：请严格按此方案完成编码与自测）】\n")
		sb.WriteString(strings.TrimSpace(req.PlanMD) + "\n")
		if strings.TrimSpace(req.PlanComment) != "" {
			sb.WriteString("\n**审批人补充说明**：" + strings.TrimSpace(req.PlanComment) + "\n")
		}
		return sb.String()
	}
	return rendered
}

func (s *Service) ApproveReqPlan(tenantID, userID uint64, userName string, reqID uint64, comment string, autoStart bool) (uint64, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return 0, errors.New("需求不存在")
	}
	now := time.Now()
	_ = s.db.Model(&model.Requirement{}).Where("id = ?", req.ID).Updates(map[string]any{
		"plan_status":  "approved",
		"plan_comment": strings.TrimSpace(comment),
	}).Error
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     req.ProjectID,
		Action:        "plan_approved",
		FromStatus:    req.Status,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("%s 批准实施方案%s", userName, formatOptionalNote(comment)),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	var runID uint64
	if autoStart {
		// Find last workflow used on this requirement so Phase 2 resumes with the same engine
		var lastRun model.WorkflowRun
		var wfID uint64
		var agentID string
		if s.db.Where("tenant_id = ? AND requirement_id = ?", tenantID, req.ID).Order("id DESC").First(&lastRun).Error == nil {
			wfID = lastRun.WorkflowID
			agentID = lastRun.AgentID
		}
		if run, _, err := s.StartRun(tenantID, userID, userName, req.ID, wfID, agentID, 1); err == nil && run != nil {
			runID = run.ID
		}
	}
	return runID, nil
}

func (s *Service) RejectReqPlan(tenantID, userID uint64, userName string, reqID uint64, comment string, autoReplan bool) (uint64, error) {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return 0, errors.New("退回方案必须填写修改意见")
	}
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return 0, errors.New("需求不存在")
	}
	now := time.Now()
	_ = s.db.Model(&model.Requirement{}).Where("id = ?", req.ID).Updates(map[string]any{
		"plan_status":  "rejected",
		"plan_comment": comment,
	}).Error
	_ = s.db.Create(&model.RequirementSupplement{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ContentMD:     fmt.Sprintf("【实施方案评审意见（%s）】\n%s", userName, comment),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error
	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     req.ProjectID,
		Action:        "plan_rejected",
		FromStatus:    req.Status,
		ToStatus:      req.Status,
		Note:          fmt.Sprintf("%s 退回实施方案修改：%s", userName, comment),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	var runID uint64
	if autoReplan {
		var lastRun model.WorkflowRun
		var wfID uint64
		var agentID string
		if s.db.Where("tenant_id = ? AND requirement_id = ?", tenantID, req.ID).Order("id DESC").First(&lastRun).Error == nil {
			wfID = lastRun.WorkflowID
			agentID = lastRun.AgentID
		}
		if run, _, err := s.StartRun(tenantID, userID, userName, req.ID, wfID, agentID, 1); err == nil && run != nil {
			runID = run.ID
		}
	}
	return runID, nil
}

// SyncProjectMemory aggregates repository architecture, coding rules, recent Code Review insights,
// and test report learnings into a pinned project document (doc_type='ai_memory') so future AI runs
// automatically inherit battle-tested project knowledge without re-discovering conventions.
func (s *Service) SyncProjectMemory(tenantID, userID uint64, userName string, projectID uint64) (*model.ProjectDoc, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s — AI 架构记忆与踩坑指南\n\n", proj.Name))
	sb.WriteString(fmt.Sprintf("> 自动汇总时间：%s · 技术栈：`%s` · 默认分支：`%s`\n\n",
		time.Now().Format("2006-01-02 15:04"), fallbackStr(proj.TechStack, "custom"), fallbackStr(proj.DefaultBranch, "main")))

	// 1. Multi-repo / module map
	var repos []model.ProjectRepo
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, projectID, true).Order("group_name ASC, sort ASC").Find(&repos).Error
	if len(repos) > 0 {
		sb.WriteString("## 1. 仓库与服务拓扑 (Repo Map)\n")
		for _, rp := range repos {
			sb.WriteString(fmt.Sprintf("- **%s** (`%s` · 角色:%s · 技术栈:%s · 目录:`%s`)", rp.Name, rp.Code, fallbackStr(rp.RoleTag, "service"), fallbackStr(rp.TechStack, "custom"), fallbackStr(rp.RelativePath, rp.LocalWorkdir)))
			if strings.TrimSpace(rp.BuildCmd) != "" {
				sb.WriteString(fmt.Sprintf(" · 构建:`%s`", strings.TrimSpace(rp.BuildCmd)))
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	// 2. Functional areas & core conventions
	var areas []model.ProjectFuncArea
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, projectID).Order("sort ASC, id ASC").Find(&areas).Error
	if len(areas) > 0 {
		names := make([]string, 0, len(areas))
		for _, a := range areas {
			names = append(names, a.Name)
		}
		sb.WriteString("## 2. 核心业务功能区\n")
		sb.WriteString(strings.Join(names, " / ") + "\n\n")
	}
	if strings.TrimSpace(proj.CodingRules) != "" {
		sb.WriteString("## 3. 工程约束与编码规范\n")
		sb.WriteString(strings.TrimSpace(proj.CodingRules) + "\n\n")
	}
	if strings.TrimSpace(proj.PreMergeCheckCmd) != "" {
		sb.WriteString(fmt.Sprintf("- **合入前门禁预检命令**：`%s`\n\n", strings.TrimSpace(proj.PreMergeCheckCmd)))
	}

	// 3. Lessons learned from recent Code Reviews (especially changes_requested & approved comments)
	var reviews []model.CodeReviewRequest
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND review_comment != ''", tenantID, projectID).
		Order("id DESC").Limit(15).Find(&reviews).Error
	if len(reviews) > 0 {
		sb.WriteString("## 4. 近期 Code Review 踩坑沉淀\n")
		for _, cr := range reviews {
			sb.WriteString(fmt.Sprintf("- [需求 #%d · %s · 评审人:%s] %s\n", cr.RequirementID, cr.Status, fallbackStr(cr.ReviewerName, "-"), strings.TrimSpace(cr.ReviewComment)))
		}
		sb.WriteString("\n")
	}

	// 4. Recent test failure / verification insights
	var reports []model.RequirementTestReport
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND summary != ''", tenantID, projectID).
		Order("id DESC").Limit(10).Find(&reports).Error
	if len(reports) > 0 {
		sb.WriteString("## 5. 近期自动化自测与验证要点\n")
		for _, rep := range reports {
			sb.WriteString(fmt.Sprintf("- [需求 #%d · %s (%d通过/%d失败)] %s\n", rep.RequirementID, rep.Status, rep.PassedCount, rep.FailedCount, strings.TrimSpace(rep.Summary)))
		}
		sb.WriteString("\n")
	}

	content := strings.TrimSpace(sb.String())
	now := time.Now()
	var doc model.ProjectDoc
	err := s.db.Where("tenant_id = ? AND project_id = ? AND doc_type = ?", tenantID, projectID, "ai_memory").First(&doc).Error
	if err != nil {
		doc = model.ProjectDoc{
			TenantID:      tenantID,
			ProjectID:     projectID,
			Title:         "AI 架构记忆与踩坑指南",
			DocType:       "ai_memory",
			ContentMD:     content,
			PinnedToAI:    true,
			Version:       1,
			Sort:          90,
			UpdatedByName: fallbackStr(userName, "系统"),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := s.db.Create(&doc).Error; err != nil {
			return nil, err
		}
	} else {
		doc.ContentMD = content
		doc.PinnedToAI = true
		doc.Version++
		doc.UpdatedByName = fallbackStr(userName, "系统")
		doc.UpdatedAt = now
		if err := s.db.Save(&doc).Error; err != nil {
			return nil, err
		}
	}
	return &doc, nil
}

// ==================== Plan Approval & Project Memory HTTP Handlers ====================

func (h *Handler) approveReqPlan(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Comment   string `json:"comment"`
		AutoStart *bool  `json:"auto_start"`
	}
	_ = c.ShouldBindJSON(&body)
	autoStart := true
	if body.AutoStart != nil {
		autoStart = *body.AutoStart
	}
	runID, err := h.svc.ApproveReqPlan(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, body.Comment, autoStart)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "工作流", "批准实施方案", fmt.Sprintf("需求 #%d 方案已批准（auto_start=%v, run=%d）", reqID, autoStart, runID), "")
	httpx.OK(c, gin.H{"requirement_id": reqID, "plan_status": "approved", "triggered_run_id": runID})
}

func (h *Handler) rejectReqPlan(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Comment    string `json:"comment"`
		AutoReplan bool   `json:"auto_replan"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	runID, err := h.svc.RejectReqPlan(p.User.TenantID, p.User.ID, p.User.Nickname, reqID, body.Comment, body.AutoReplan)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "工作流", "退回实施方案", fmt.Sprintf("需求 #%d 方案已退回修改（auto_replan=%v, run=%d）", reqID, body.AutoReplan, runID), "")
	httpx.OK(c, gin.H{"requirement_id": reqID, "plan_status": "rejected", "triggered_run_id": runID})
}

func (h *Handler) syncProjectMemory(c *gin.Context) {
	p := auth.MustPrincipal(c)
	projID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	doc, err := h.svc.SyncProjectMemory(p.User.TenantID, p.User.ID, p.User.Nickname, projID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "项目管理", "同步 AI 架构记忆", fmt.Sprintf("刷新项目 #%d AI 架构记忆文档 #%d (v%d)", projID, doc.ID, doc.Version), "")
	httpx.OK(c, gin.H{"doc_id": doc.ID, "title": doc.Title, "version": doc.Version, "length": len([]rune(doc.ContentMD))})
}
