package planning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/requirement"
	"gorm.io/gorm"
)

type Service struct {
	db     *gorm.DB
	llmSvc *llm.Service
	reqSvc *requirement.Service

	OnRequirementCreated func(tenantID, userID uint64, userName string, reqID uint64)
}

func NewService(db *gorm.DB, llmSvc *llm.Service, reqSvc *requirement.Service) *Service {
	return &Service{db: db, llmSvc: llmSvc, reqSvc: reqSvc}
}

type standardChapter struct {
	DocType    string
	Title      string
	PinnedToAI bool
	Sort       int
	Template   string
}

func defaultChapters(proj *model.Project) []standardChapter {
	return []standardChapter{
		{
			DocType: "overview", Title: "1. 产品愿景与用户角色", PinnedToAI: true, Sort: 10,
			Template: fmt.Sprintf("# %s — 产品愿景与用户角色\n\n## 一句话定位\n%s\n\n## 目标用户与角色权限\n- **管理员**：系统配置、账号权限与全局监控\n- **核心业务用户**：日常高频业务操作\n\n## 本期非目标（Non-Goals）\n- 明确暂不涵盖的边缘场景，防止范围蔓延\n", proj.Name, fallback(proj.Description, "待补充项目核心定位与业务目标")),
		},
		{
			DocType: "business_flow", Title: "2. 核心业务流程与规则", PinnedToAI: true, Sort: 20,
			Template: "# 核心业务流程与规则\n\n## 端到端主链路\n1. 用户进入系统并完成身份鉴权\n2. 发起核心业务操作并持久化状态\n3. 实时流转、统计观测与闭环归档\n\n## 全局业务规则\n- 关键状态流转约束\n- 权限校验与异常处理规范\n",
		},
		{
			DocType: "modules", Title: "3. 功能模块蓝图", PinnedToAI: true, Sort: 30,
			Template: "# 功能模块蓝图\n\n## 已规划核心模块\n- **基础认证与权限模块**：登录、角色、账号管理\n- **核心业务工作台**：主流程交互与数据操作\n- **观测与报表模块**：实时监控指标与统计大屏\n",
		},
		{
			DocType: "architecture", Title: "4. 数据模型与接口约定", PinnedToAI: true, Sort: 40,
			Template: fmt.Sprintf("# 数据模型与接口约定\n\n## 技术栈与运行约定\n- 技术栈：%s\n- 测试地址：%s\n\n## 核心实体与表结构\n- 待补充核心实体字段与关系\n\n## API 规范\n- 统一鉴权方式、响应结构与错误码约定\n", fallback(proj.TechStack, "待补充"), fallback(proj.TestEnvURL, "待配置")),
		},
		{
			DocType: "roadmap", Title: "5. 非功能要求与版本路线图", PinnedToAI: false, Sort: 50,
			Template: "# 非功能要求与版本路线图\n\n## 质量与安全要求\n- 核心接口响应耗时 < 500ms\n- 每次改动须通过自动化回归与单测\n\n## 版本规划\n- **V1.0**：核心业务最小闭环\n- **V1.1**：权限治理与数据观测\n",
		},
	}
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return strings.TrimSpace(s)
}

// InitStandardDocs seeds 5 standard PRD chapters & starter Epics for a project if none exist yet.
func (s *Service) InitStandardDocs(tenantID, projectID uint64, userName string) ([]model.ProjectDoc, []model.ProjectEpic, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, nil, errors.New("项目不存在")
	}

	var docCnt int64
	s.db.Model(&model.ProjectDoc{}).Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Count(&docCnt)
	if docCnt == 0 {
		for _, ch := range defaultChapters(&proj) {
			doc := model.ProjectDoc{
				TenantID:      tenantID,
				ProjectID:     proj.ID,
				Title:         ch.Title,
				DocType:       ch.DocType,
				ContentMD:     ch.Template,
				Version:       1,
				PinnedToAI:    ch.PinnedToAI,
				Sort:          ch.Sort,
				UpdatedByName: userName,
			}
			if err := s.db.Create(&doc).Error; err == nil {
				_ = s.db.Create(&model.ProjectDocRevision{
					TenantID: tenantID, DocID: doc.ID, Version: 1, Title: doc.Title, ContentMD: doc.ContentMD,
					ChangeNote: "初始化标准全景 PRD 模板", ChangedByName: userName,
				}).Error
			}
		}
	}

	var epicCnt int64
	s.db.Model(&model.ProjectEpic{}).Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Count(&epicCnt)
	if epicCnt == 0 {
		starters := []model.ProjectEpic{
			{
				TenantID: tenantID, ProjectID: proj.ID, Title: "核心业务闭环", VersionTag: "V1.0",
				GoalMD: "完成项目核心主流程、基础鉴权与端到端可运行闭环。", Status: "in_progress", Priority: "P0", Sort: 10, CreatedByName: userName,
			},
			{
				TenantID: tenantID, ProjectID: proj.ID, Title: "待规划需求池 (Backlog)", VersionTag: "Backlog",
				GoalMD: "收纳日常灵感与后续版本待评估需求，避免打断当前主线版本。", Status: "planning", Priority: "P2", Sort: 99, CreatedByName: userName,
			},
		}
		for _, ep := range starters {
			_ = s.db.Create(&ep).Error
		}
	}

	var docs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Order("sort ASC, id ASC").Find(&docs).Error
	var epics []model.ProjectEpic
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Order("sort ASC, id ASC").Find(&epics).Error
	s.EnrichEpics(tenantID, proj.ID, epics)
	return docs, epics, nil
}

// EnrichEpics computes aggregated requirement counts, weighted progress, points, and AI cost per Epic.
func (s *Service) EnrichEpics(tenantID, projectID uint64, epics []model.ProjectEpic) {
	if len(epics) == 0 {
		return
	}
	var reqs []model.Requirement
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND status != ? AND epic_id > 0", tenantID, projectID, model.ReqStatusDeleted).Find(&reqs).Error
	reqIDs := make([]uint64, 0, len(reqs))
	byEpic := map[uint64][]model.Requirement{}
	for _, r := range reqs {
		byEpic[r.EpicID] = append(byEpic[r.EpicID], r)
		reqIDs = append(reqIDs, r.ID)
	}

	costByReq := map[uint64]float64{}
	if len(reqIDs) > 0 {
		type costRow struct {
			RequirementID uint64
			TotalCost     float64
		}
		var rows []costRow
		_ = s.db.Model(&model.TokenUsageRecord{}).
			Select("requirement_id, SUM(cost_cny) as total_cost").
			Where("tenant_id = ? AND requirement_id IN ?", tenantID, reqIDs).
			Group("requirement_id").Scan(&rows).Error
		for _, cr := range rows {
			costByReq[cr.RequirementID] = cr.TotalCost
		}
	}

	for i := range epics {
		list := byEpic[epics[i].ID]
		epics[i].TotalReqs = len(list)
		var pts, weightedProg, totalWeight, cost float64
		for _, r := range list {
			pts += r.BillingPoints
			cost += costByReq[r.ID]
			w := r.BillingPoints
			if w <= 0 {
				w = 1
			}
			totalWeight += w
			p := float64(r.Progress)
			switch r.Status {
			case model.ReqStatusCompleted:
				epics[i].CompletedReqs++
				p = 100
			case model.ReqStatusTesting, model.ReqStatusPendingRelease:
				epics[i].TestingReqs++
				if p < 90 {
					p = 90
				}
			case model.ReqStatusInDev:
				epics[i].InDevReqs++
			}
			weightedProg += p * w
		}
		epics[i].TotalPoints = math.Round(pts*100) / 100
		epics[i].TotalCostCNY = math.Round(cost*10000) / 10000
		if totalWeight > 0 {
			epics[i].ProgressPercent = int(math.Round(weightedProg / totalWeight))
		}
	}
}

// AIBootstrapPRD synthesizes a complete 5-chapter Panorama PRD from existing project requirements, rules & fixtures.
func (s *Service) AIBootstrapPRD(tenantID, userID uint64, userName string, projectID uint64) ([]model.ProjectDoc, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	var reqs []model.Requirement
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND status != ?", tenantID, proj.ID, model.ReqStatusDeleted).Order("id ASC").Limit(40).Find(&reqs).Error
	var reqLines []string
	for _, r := range reqs {
		reqLines = append(reqLines, fmt.Sprintf("- #%d [%d%%] %s：%s", r.ID, r.Progress, r.Title, truncateRunes(r.BodyMD, 220)))
	}
	var fixtures []model.TestFixture
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Find(&fixtures).Error
	var fixLines []string
	for _, f := range fixtures {
		fixLines = append(fixLines, fmt.Sprintf("- [%s] %s: %s", f.Category, f.Name, truncateRunes(f.Content, 160)))
	}

	prompt := fmt.Sprintf(`请为项目「%s」生成一份结构清晰、精炼准确的项目全景需求文档（PRD），严格输出 JSON 数组，包含 5 个章节对象：
项目信息：
- 名称：%s（标识：%s）
- 简介：%s
- 技术栈：%s
- 测试地址：%s
- 开发规范：
%s

已有测试资料与契约：
%s

项目历史与当前需求清单：
%s

请严格只输出 JSON 数组（不要 Markdown 外壳说明），格式如下：
[
  {"doc_type": "overview", "title": "1. 产品愿景与用户角色", "content_md": "...Markdown正文..."},
  {"doc_type": "business_flow", "title": "2. 核心业务流程与规则", "content_md": "..."},
  {"doc_type": "modules", "title": "3. 功能模块蓝图", "content_md": "..."},
  {"doc_type": "architecture", "title": "4. 数据模型与接口约定", "content_md": "..."},
  {"doc_type": "roadmap", "title": "5. 非功能要求与版本路线图", "content_md": "..."}
]`, proj.Name, proj.Name, proj.Code, proj.Description, proj.TechStack, proj.TestEnvURL, proj.CodingRules, strings.Join(fixLines, "\n"), strings.Join(reqLines, "\n"))

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(ctx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深产品架构师。请基于真实项目资料提炼精炼、结构化的中文项目全景 PRD，只输出合法 JSON 数组。"},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(ctx, tenantID, proj.ID, 0, userID, "prd_bootstrap", res.ModelName, res.Usage)

	rawArr := extractJSONBlock(res.Content, '[', ']')
	var chapters []struct {
		DocType   string `json:"doc_type"`
		Title     string `json:"title"`
		ContentMD string `json:"content_md"`
	}
	if err := json.Unmarshal([]byte(rawArr), &chapters); err != nil || len(chapters) == 0 {
		return nil, fmt.Errorf("AI 返回全景 PRD JSON 解析失败，请重试（片段：%s）", truncateRunes(res.Content, 160))
	}

	for idx, chItem := range chapters {
		dt := strings.TrimSpace(chItem.DocType)
		if dt == "" {
			dt = "prd"
		}
		var existing model.ProjectDoc
		if err := s.db.Where("tenant_id = ? AND project_id = ? AND doc_type = ?", tenantID, proj.ID, dt).First(&existing).Error; err == nil {
			existing.Title = fallback(chItem.Title, existing.Title)
			existing.ContentMD = chItem.ContentMD
			existing.Version++
			existing.UpdatedByName = "AI反推(" + userName + ")"
			_ = s.db.Save(&existing).Error
			_ = s.db.Create(&model.ProjectDocRevision{
				TenantID: tenantID, DocID: existing.ID, Version: existing.Version, Title: existing.Title,
				ContentMD: existing.ContentMD, ChangeNote: "AI 基于项目现状自动反推更新", ChangedByName: existing.UpdatedByName,
			}).Error
		} else {
			nd := model.ProjectDoc{
				TenantID: tenantID, ProjectID: proj.ID, Title: chItem.Title, DocType: dt,
				ContentMD: chItem.ContentMD, Version: 1, PinnedToAI: dt != "roadmap",
				Sort: (idx + 1) * 10, UpdatedByName: "AI反推(" + userName + ")",
			}
			if err := s.db.Create(&nd).Error; err == nil {
				_ = s.db.Create(&model.ProjectDocRevision{
					TenantID: tenantID, DocID: nd.ID, Version: 1, Title: nd.Title,
					ContentMD: nd.ContentMD, ChangeNote: "AI 基于项目现状自动生成初版", ChangedByName: nd.UpdatedByName,
				}).Error
			}
		}
	}

	var docs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Order("sort ASC, id ASC").Find(&docs).Error
	return docs, nil
}

// SyncRequirementToDoc merges a delivered requirement's new capabilities into a ProjectDoc and records a revision.
func (s *Service) SyncRequirementToDoc(tenantID, userID uint64, userName string, projectID, docID, reqID uint64) (*model.ProjectDoc, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	if projectID == 0 {
		projectID = req.ProjectID
	}
	var doc model.ProjectDoc
	if docID > 0 {
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, docID).First(&doc).Error; err != nil {
			return nil, errors.New("目标全景文档不存在")
		}
	} else {
		// Default to "modules" chapter, else first doc, else init standard docs first
		if err := s.db.Where("tenant_id = ? AND project_id = ? AND doc_type = ?", tenantID, projectID, "modules").First(&doc).Error; err != nil {
			if err2 := s.db.Where("tenant_id = ? AND project_id = ?", tenantID, projectID).Order("sort ASC, id ASC").First(&doc).Error; err2 != nil {
				docs, _, errInit := s.InitStandardDocs(tenantID, projectID, userName)
				if errInit != nil || len(docs) == 0 {
					return nil, errors.New("项目暂无全景文档")
				}
				doc = docs[0]
				for _, d := range docs {
					if d.DocType == "modules" {
						doc = d
						break
					}
				}
			}
		}
	}

	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	var logs []model.RequirementLog
	_ = s.db.Where("requirement_id = ?", req.ID).Order("id DESC").Limit(6).Find(&logs).Error
	var logLines []string
	for _, l := range logs {
		if strings.TrimSpace(l.Note) != "" {
			logLines = append(logLines, "- "+l.Note)
		}
	}

	prompt := fmt.Sprintf(`请将已交付需求 #%d「%s」的新增功能、路由、接口或业务规则增量融合到下面的项目全景文档中。
要求：
1. 保留原有文档结构与已有模块内容，不要误删历史内容；
2. 将本次新增能力清晰合并到对应小节中，保持 Markdown 简洁规范；
3. 直接输出融合后的完整 Markdown 正文，不要包裹在多余解释中。

【原文档：%s】
%s

【本次已交付需求 #%d：%s】
%s

【交付与验收记录】
%s`, req.ID, req.Title, doc.Title, doc.ContentMD, req.ID, req.Title, req.BodyMD, strings.Join(logLines, "\n"))

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(ctx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深产品技术文档维护专家，擅长增量更新活文档（Living PRD）。只输出更新后的完整 Markdown。"},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(ctx, tenantID, projectID, req.ID, userID, "prd_sync", res.ModelName, res.Usage)

	merged := strings.TrimSpace(res.Content)
	if merged == "" {
		return nil, errors.New("AI 返回空文档")
	}
	doc.ContentMD = merged
	doc.Version++
	doc.UpdatedByName = "验收反哺(" + userName + ")"
	_ = s.db.Save(&doc).Error
	_ = s.db.Create(&model.ProjectDocRevision{
		TenantID: tenantID, DocID: doc.ID, Version: doc.Version, Title: doc.Title,
		ContentMD: doc.ContentMD, ChangeNote: fmt.Sprintf("验收反哺：同步需求 #%d「%s」交付变更", req.ID, req.Title),
		ChangedByName: doc.UpdatedByName,
	}).Error
	_ = s.db.Create(&model.RequirementLog{
		TenantID: tenantID, RequirementID: req.ID, ProjectID: projectID, Action: "prd_sync",
		Note:      fmt.Sprintf("已将需求 #%d 交付变更自动反哺至全景文档「%s」v%d", req.ID, doc.Title, doc.Version),
		CreatedBy: userID, CreatedByName: userName, CreatedAt: time.Now(),
	}).Error
	return &doc, nil
}

// ==================== AI One-Click Decompose & Batch Commit ====================

type DecomposedReqItem struct {
	Index            int     `json:"index"`
	Title            string  `json:"title"`
	Category         int     `json:"category"`
	BodyMD           string  `json:"body_md"`
	BillingPoints    float64 `json:"billing_points"`
	EstimatedDays    float64 `json:"estimated_days"`
	DependsOnIndices []int   `json:"depends_on_indices"`
}

type DecomposeResult struct {
	SuggestedEpic struct {
		Title      string `json:"title"`
		VersionTag string `json:"version_tag"`
		GoalMD     string `json:"goal_md"`
		Priority   string `json:"priority"`
	} `json:"suggested_epic"`
	Requirements []DecomposedReqItem `json:"requirements"`
}

func (s *Service) AIDecompose(tenantID, userID uint64, userName string, projectID, docID, epicID uint64, extraPrompt string) (*DecomposeResult, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	prdCtx := s.BuildProjectPRDContext(tenantID, proj.ID, 6000)
	var focusBlock strings.Builder
	if docID > 0 {
		var d model.ProjectDoc
		if s.db.First(&d, docID).Error == nil {
			focusBlock.WriteString(fmt.Sprintf("【重点拆解目标文档：%s】\n%s\n\n", d.Title, truncateRunes(d.ContentMD, 3500)))
		}
	}
	if epicID > 0 {
		var ep model.ProjectEpic
		if s.db.First(&ep, epicID).Error == nil {
			focusBlock.WriteString(fmt.Sprintf("【重点拆解目标史诗 Epic：%s (%s)】\n%s\n\n", ep.Title, ep.VersionTag, ep.GoalMD))
		}
	}

	var existingReqs []model.Requirement
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND status != ?", tenantID, proj.ID, model.ReqStatusDeleted).Order("id ASC").Limit(50).Find(&existingReqs).Error
	var existLines []string
	for _, r := range existingReqs {
		existLines = append(existLines, fmt.Sprintf("- #%d %s", r.ID, r.Title))
	}

	prompt := fmt.Sprintf(`请根据以下项目全景文档与目标大需求，拆解出一组粒度合理、可执行、带明确先后前置依赖的原子开发需求（通常 3~6 条），让 AI 开发 Agent 可以按依赖顺序逐条完成并自测。

【项目】%s（技术栈：%s）
【项目全景 PRD 上下文】
%s

%s
【已有需求（严禁重复拆解已存在的功能）】
%s

【用户补充拆解要求】
%s

请严格只输出合法 JSON 对象（不要额外说明文字），格式如下：
{
  "suggested_epic": {
    "title": "建议的史诗/版本名称",
    "version_tag": "V1.2",
    "priority": "P1",
    "goal_md": "本史诗的整体业务目标与验收标准"
  },
  "requirements": [
    {
      "index": 1,
      "title": "简明清晰的需求标题",
      "category": 1,
      "body_md": "## 背景与目标\n...\n## 功能清单\n- ...\n## 验收标准\n- ...",
      "billing_points": 3,
      "estimated_days": 1,
      "depends_on_indices": []
    },
    {
      "index": 2,
      "title": "依赖第 1 条的后续需求",
      "category": 1,
      "body_md": "...",
      "billing_points": 2,
      "estimated_days": 0.5,
      "depends_on_indices": [1]
    }
  ]
}
注意：category 取值 1=功能开发, 2=Bug修复, 4=自动化测试；depends_on_indices 只能引用序号更小的 index（不能形成环）。`,
		proj.Name, proj.TechStack, prdCtx, focusBlock.String(), strings.Join(existLines, "\n"), fallback(extraPrompt, "按底座/数据模型 → 后端接口 → 前端页面与验收顺序合理拆解"))

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(ctx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深软件架构师与敏捷产品经理，擅长把宏观 PRD 拆解为高质量原子需求与 DAG 依赖链。严格只输出合法 JSON 对象。"},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(ctx, tenantID, proj.ID, 0, userID, "epic_decompose", res.ModelName, res.Usage)

	rawObj := extractJSONBlock(res.Content, '{', '}')
	var out DecomposeResult
	if err := json.Unmarshal([]byte(rawObj), &out); err != nil || len(out.Requirements) == 0 {
		return nil, fmt.Errorf("AI 拆解结果 JSON 解析失败，请重试（片段：%s）", truncateRunes(res.Content, 180))
	}
	for i := range out.Requirements {
		if out.Requirements[i].Index <= 0 {
			out.Requirements[i].Index = i + 1
		}
		if out.Requirements[i].Category == 0 {
			out.Requirements[i].Category = model.ReqCatFeature
		}
		if out.Requirements[i].BillingPoints <= 0 {
			out.Requirements[i].BillingPoints = 2
		}
		if out.Requirements[i].EstimatedDays <= 0 {
			out.Requirements[i].EstimatedDays = 1
		}
	}
	return &out, nil
}

type BatchCommitReq struct {
	ProjectID         uint64              `json:"project_id"`
	EpicID            uint64              `json:"epic_id"`
	CreateEpic        bool                `json:"create_epic"`
	EpicTitle         string              `json:"epic_title"`
	EpicVersionTag    string              `json:"epic_version_tag"`
	EpicGoalMD        string              `json:"epic_goal_md"`
	EpicPriority      string              `json:"epic_priority"`
	DocID             uint64              `json:"doc_id"`
	SubmitImmediately bool                `json:"submit_immediately"`
	Items             []DecomposedReqItem `json:"items"`
}

func (s *Service) BatchCommitDecomposed(tenantID, userID uint64, userName string, req BatchCommitReq) (map[string]any, error) {
	if len(req.Items) == 0 {
		return nil, errors.New("请至少选择一条拆解需求入库")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	epicID := req.EpicID
	var createdEpic *model.ProjectEpic
	if req.CreateEpic && strings.TrimSpace(req.EpicTitle) != "" {
		pr := strings.TrimSpace(req.EpicPriority)
		if pr == "" {
			pr = "P1"
		}
		ep := model.ProjectEpic{
			TenantID:      tenantID,
			ProjectID:     proj.ID,
			DocID:         req.DocID,
			Title:         strings.TrimSpace(req.EpicTitle),
			VersionTag:    strings.TrimSpace(req.EpicVersionTag),
			GoalMD:        strings.TrimSpace(req.EpicGoalMD),
			Status:        "in_progress",
			Priority:      pr,
			Sort:          10,
			CreatedByName: userName,
		}
		if err := s.db.Create(&ep).Error; err != nil {
			return nil, err
		}
		epicID = ep.ID
		createdEpic = &ep
	}

	now := time.Now()
	idxToReqID := map[int]uint64{}
	createdReqs := make([]model.Requirement, 0, len(req.Items))

	for i, it := range req.Items {
		if strings.TrimSpace(it.Title) == "" {
			continue
		}
		cat := it.Category
		if cat == 0 {
			cat = model.ReqCatFeature
		}
		st := model.ReqStatusDraft
		var subAt *time.Time
		if req.SubmitImmediately {
			st = requirement.InitialSubmittedStatus(&proj, cat)
			subAt = &now
		}
		r := model.Requirement{
			TenantID:        tenantID,
			ProjectID:       proj.ID,
			EpicID:          epicID,
			Title:           strings.TrimSpace(it.Title),
			BodyMD:          strings.TrimSpace(it.BodyMD),
			Category:        cat,
			Status:          st,
			ExecMode:        model.ExecModeSingle,
			BillingPoints:   it.BillingPoints,
			EstimatedDays:   it.EstimatedDays,
			CreatedBy:       userID,
			StatusChangedAt: now,
			SubmittedAt:     subAt,
		}
		if err := s.db.Create(&r).Error; err != nil {
			return nil, err
		}
		idx := it.Index
		if idx <= 0 {
			idx = i + 1
		}
		idxToReqID[idx] = r.ID
		createdReqs = append(createdReqs, r)
		_ = s.db.Create(&model.RequirementLog{
			TenantID: tenantID, RequirementID: r.ID, ProjectID: proj.ID, Action: "submit",
			FromStatus: model.ReqStatusDraft, ToStatus: st,
			Note:      fmt.Sprintf("由全景规划 AI 拆解批量入库（归属 Epic #%d）", epicID),
			CreatedBy: userID, CreatedByName: userName, CreatedAt: now,
		}).Error
	}

	// Bind prerequisite dependency chain
	prereqCount := 0
	for i, it := range req.Items {
		idx := it.Index
		if idx <= 0 {
			idx = i + 1
		}
		curReqID := idxToReqID[idx]
		if curReqID == 0 || len(it.DependsOnIndices) == 0 {
			continue
		}
		var depIDs []uint64
		for _, depIdx := range it.DependsOnIndices {
			if targetID := idxToReqID[depIdx]; targetID > 0 && targetID != curReqID {
				depIDs = append(depIDs, targetID)
			}
		}
		if len(depIDs) > 0 && s.reqSvc != nil {
			if err := s.reqSvc.SetPrereqs(tenantID, proj.ID, curReqID, depIDs); err == nil {
				prereqCount += len(depIDs)
			}
		}
	}

	// Auto-trigger workflow for ready requirements (roots without unfinished prereqs start immediately, others wait in dependency order!)
	if req.SubmitImmediately && s.OnRequirementCreated != nil {
		for _, r := range createdReqs {
			s.OnRequirementCreated(tenantID, userID, userName, r.ID)
		}
	}

	return map[string]any{
		"epic_id":      epicID,
		"epic":         createdEpic,
		"requirements": createdReqs,
		"count":        len(createdReqs),
		"prereq_links": prereqCount,
	}, nil
}

// ==================== Global AI Context Builders ====================

func (s *Service) BuildProjectPRDContext(tenantID, projectID uint64, maxRunes int) string {
	if projectID == 0 {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 4500
	}
	var docs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND pinned_to_ai = ?", tenantID, projectID, true).
		Order("sort ASC, id ASC").Find(&docs).Error
	if len(docs) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, d := range docs {
		sb.WriteString(fmt.Sprintf("### %s (v%d)\n%s\n\n", d.Title, d.Version, strings.TrimSpace(d.ContentMD)))
	}
	return truncateRunes(sb.String(), maxRunes)
}

func (s *Service) BuildEpicContext(tenantID, epicID, currentReqID uint64) string {
	if epicID == 0 {
		return ""
	}
	var ep model.ProjectEpic
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, epicID).First(&ep).Error; err != nil {
		return ""
	}
	var siblings []model.Requirement
	_ = s.db.Where("tenant_id = ? AND epic_id = ? AND status != ?", tenantID, epicID, model.ReqStatusDeleted).Order("id ASC").Find(&siblings).Error
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("所属史诗/版本：%s (%s · 优先级 %s)\n目标：%s\n", ep.Title, ep.VersionTag, ep.Priority, strings.TrimSpace(ep.GoalMD)))
	if len(siblings) > 0 {
		sb.WriteString("同史诗下兄弟需求（注意保持接口与数据结构协同，避免重复建设）：\n")
		for _, r := range siblings {
			mark := ""
			if r.ID == currentReqID {
				mark = " ← 当前任务"
			}
			sb.WriteString(fmt.Sprintf("- #%d [%d%%] %s%s\n", r.ID, r.Progress, r.Title, mark))
		}
	}
	return sb.String()
}

func extractJSONBlock(s string, openCh, closeCh byte) string {
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, openCh)
	end := strings.LastIndexByte(s, closeCh)
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return string(r)
}
