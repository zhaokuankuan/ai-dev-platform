package planning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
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
	OnStartWorkflow      func(tenantID, userID uint64, userName string, reqID uint64) error
	OnDeployEnv          func(tenantID, userID uint64, userName string, envID, reqID, epicID uint64, versionTag, releaseNoteMD, action string) (*model.DeploymentRecord, error)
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

var StandardDocTypes = []string{"overview", "business_flow", "modules", "architecture", "roadmap"}

func IsStandardDocType(docType string) bool {
	for _, t := range StandardDocTypes {
		if t == docType {
			return true
		}
	}
	return false
}

func StandardChapterByType(proj *model.Project, docType string) (standardChapter, bool) {
	if proj == nil {
		proj = &model.Project{}
	}
	for _, ch := range defaultChapters(proj) {
		if ch.DocType == docType {
			return ch, true
		}
	}
	return standardChapter{}, false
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

// EnsureStandardDocs ensures all 5 standard PRD chapters exist for a project (strictly 1 per type, never duplicating).
func (s *Service) EnsureStandardDocs(tenantID, projectID uint64, userName string) ([]model.ProjectDoc, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var existing []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND doc_type IN ?", tenantID, proj.ID, StandardDocTypes).
		Order("sort ASC, id ASC").Find(&existing).Error
	hasType := map[string]bool{}
	for _, d := range existing {
		hasType[d.DocType] = true
	}
	for _, ch := range defaultChapters(&proj) {
		if hasType[ch.DocType] {
			continue
		}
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
	var docs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND doc_type IN ?", tenantID, proj.ID, StandardDocTypes).
		Order("sort ASC, id ASC").Find(&docs).Error
	return docs, nil
}

// InitStandardDocs seeds 5 standard PRD chapters & starter Epics for a project if none exist yet.
func (s *Service) InitStandardDocs(tenantID, projectID uint64, userName string) ([]model.ProjectDoc, []model.ProjectEpic, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, nil, errors.New("项目不存在")
	}

	if _, err := s.EnsureStandardDocs(tenantID, projectID, userName); err != nil {
		return nil, nil, err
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
	ProjectID           uint64              `json:"project_id"`
	EpicID              uint64              `json:"epic_id"`
	CreateEpic          bool                `json:"create_epic"`
	EpicTitle           string              `json:"epic_title"`
	EpicVersionTag      string              `json:"epic_version_tag"`
	EpicGoalMD          string              `json:"epic_goal_md"`
	EpicPriority        string              `json:"epic_priority"`
	DocID               uint64              `json:"doc_id"`
	SubmitImmediately   bool                `json:"submit_immediately"`
	StartDevImmediately bool                `json:"start_dev_immediately"`
	Items               []DecomposedReqItem `json:"items"`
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
	hasUpstream := map[uint64]bool{}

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
		var devStartAt *time.Time
		var devID uint64
		if req.StartDevImmediately {
			subAt = &now
			devID = userID
			if len(it.DependsOnIndices) == 0 {
				st = model.ReqStatusInDev
				devStartAt = &now
			} else {
				st = model.ReqStatusDevPending
			}
		} else if req.SubmitImmediately {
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
			DeveloperID:     devID,
			StatusChangedAt: now,
			SubmittedAt:     subAt,
			DevStartedAt:    devStartAt,
		}
		if err := s.db.Create(&r).Error; err != nil {
			return nil, err
		}
		idx := it.Index
		if idx <= 0 {
			idx = i + 1
		}
		idxToReqID[idx] = r.ID
		if len(it.DependsOnIndices) > 0 {
			hasUpstream[r.ID] = true
		}
		createdReqs = append(createdReqs, r)
		note := fmt.Sprintf("由全景规划 AI 拆解批量入库（归属 Epic #%d）", epicID)
		if req.StartDevImmediately && st == model.ReqStatusInDev {
			note = fmt.Sprintf("由导入拆解向导一键入库并立即进入开发（归属 Epic #%d）", epicID)
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID: tenantID, RequirementID: r.ID, ProjectID: proj.ID, Action: "submit",
			FromStatus: model.ReqStatusDraft, ToStatus: st,
			Note:      note,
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

	// Trigger workflow for ready requirements
	startedWorkflows := 0
	workflowWarnings := make([]string, 0)
	if req.StartDevImmediately {
		for _, r := range createdReqs {
			if hasUpstream[r.ID] {
				continue
			}
			if s.OnStartWorkflow != nil {
				if err := s.OnStartWorkflow(tenantID, userID, userName, r.ID); err != nil {
					workflowWarnings = append(workflowWarnings, fmt.Sprintf("#%d: %s", r.ID, err.Error()))
				} else {
					startedWorkflows++
				}
			} else if s.OnRequirementCreated != nil {
				s.OnRequirementCreated(tenantID, userID, userName, r.ID)
			}
		}
	} else if req.SubmitImmediately && s.OnRequirementCreated != nil {
		for _, r := range createdReqs {
			s.OnRequirementCreated(tenantID, userID, userName, r.ID)
		}
	}

	return map[string]any{
		"epic_id":           epicID,
		"epic":              createdEpic,
		"requirements":      createdReqs,
		"count":             len(createdReqs),
		"prereq_links":      prereqCount,
		"started_workflows": startedWorkflows,
		"workflow_warnings": workflowWarnings,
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

// ==================== M9: Epic Release Note & One-Click Multi-Env Release ====================

func (s *Service) BuildEpicReleaseNote(tenantID, projectID, epicID uint64) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var epic model.ProjectEpic
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND id = ?", tenantID, projectID, epicID).First(&epic).Error; err != nil {
		return nil, errors.New("史诗/里程碑不存在")
	}

	var reqs []model.Requirement
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND epic_id = ? AND status != ?", tenantID, projectID, epicID, model.ReqStatusDeleted).
		Order("id ASC").Find(&reqs).Error

	reqIDs := make([]uint64, 0, len(reqs))
	var completedReqs, inProgressReqs []model.Requirement
	var features, bugfixes, others []model.Requirement
	var totalPoints, totalDays float64
	for _, r := range reqs {
		reqIDs = append(reqIDs, r.ID)
		totalPoints += r.BillingPoints
		totalDays += r.EstimatedDays
		if r.Status == model.ReqStatusCompleted {
			completedReqs = append(completedReqs, r)
		} else {
			inProgressReqs = append(inProgressReqs, r)
		}
		switch r.Category {
		case model.ReqCatBugfix:
			bugfixes = append(bugfixes, r)
		case model.ReqCatFeature:
			features = append(features, r)
		default:
			others = append(others, r)
		}
	}

	var totalCostCNY float64
	if len(reqIDs) > 0 {
		var costSum struct{ Total float64 }
		_ = s.db.Model(&model.TokenUsageRecord{}).
			Select("COALESCE(SUM(cost_cny), 0) AS total").
			Where("tenant_id = ? AND requirement_id IN ?", tenantID, reqIDs).
			Scan(&costSum).Error
		totalCostCNY = math.Round(costSum.Total*100) / 100
	}

	// Collect Git commit logs from child requirements
	type commitRow struct {
		RequirementID uint64    `json:"requirement_id"`
		Note          string    `json:"note"`
		CreatedByName string    `json:"created_by_name"`
		CreatedAt     time.Time `json:"created_at"`
	}
	commits := make([]commitRow, 0)
	if len(reqIDs) > 0 {
		var logs []model.RequirementLog
		_ = s.db.Where("tenant_id = ? AND requirement_id IN ? AND action = ?", tenantID, reqIDs, "git_commit").
			Order("id DESC").Limit(50).Find(&logs).Error
		for _, l := range logs {
			commits = append(commits, commitRow{
				RequirementID: l.RequirementID,
				Note:          l.Note,
				CreatedByName: l.CreatedByName,
				CreatedAt:     l.CreatedAt,
			})
		}
	}

	// Collect QA test runs summary
	var qaRuns []model.TestRun
	if len(reqIDs) > 0 {
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND (requirement_id IN ? OR requirement_id = 0)", tenantID, projectID, reqIDs).
			Order("id DESC").Limit(10).Find(&qaRuns).Error
	} else {
		_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, projectID).
			Order("id DESC").Limit(5).Find(&qaRuns).Error
	}
	qaTotal, qaPassed, qaFailed := 0, 0, 0
	var screenshots []string
	for _, tr := range qaRuns {
		qaTotal += tr.TotalCount
		qaPassed += tr.PassedCount
		qaFailed += tr.FailedCount
		if tr.ScreenshotsJSON != "" && len(screenshots) < 6 {
			var ss []string
			if json.Unmarshal([]byte(tr.ScreenshotsJSON), &ss) == nil {
				for _, u := range ss {
					if len(screenshots) < 6 {
						screenshots = append(screenshots, u)
					}
				}
			}
		}
	}
	qaPassRate := 0.0
	if qaTotal > 0 {
		qaPassRate = math.Round(float64(qaPassed)*1000/float64(qaTotal)) / 10
	}

	// Multi-environment targets & recent deployments
	var envs []model.ProjectEnvironment
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, projectID).Order("sort ASC, id ASC").Find(&envs).Error
	var recentDeploys []model.DeploymentRecord
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND epic_id = ?", tenantID, projectID, epicID).Order("id DESC").Limit(10).Find(&recentDeploys).Error

	// Render deterministic Markdown Release Note
	ver := strings.TrimSpace(epic.VersionTag)
	if ver == "" {
		ver = fmt.Sprintf("Epic #%d", epic.ID)
	}
	stLabel := func(st int) string {
		switch st {
		case model.ReqStatusCompleted:
			return "已完成"
		case model.ReqStatusTesting:
			return "待测试"
		case model.ReqStatusPendingRelease:
			return "待上线"
		case model.ReqStatusInDev:
			return "开发中"
		case model.ReqStatusDevPending:
			return "开发待审"
		case model.ReqStatusReviewPending:
			return "需求待审"
		default:
			return "进行中"
		}
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s %s 发布说明 (Release Note)\n\n", proj.Name, ver))
	sb.WriteString(fmt.Sprintf("- **里程碑**：%s（优先级 %s）\n", epic.Title, epic.Priority))
	sb.WriteString(fmt.Sprintf("- **生成时间**：%s\n", time.Now().Format("2006-01-02 15:04")))
	if strings.TrimSpace(epic.TargetDate) != "" {
		sb.WriteString(fmt.Sprintf("- **目标发布日**：%s\n", epic.TargetDate))
	}
	sb.WriteString(fmt.Sprintf("- **交付统计**：共 %d 条需求（已完成 %d 条，进行中 %d 条）· 计费 %.1f 点 · 预估 %.1f 人天 · AI 成本 ¥%.2f\n",
		len(reqs), len(completedReqs), len(inProgressReqs), totalPoints, totalDays, totalCostCNY))
	if qaTotal > 0 {
		sb.WriteString(fmt.Sprintf("- **质量与自动化测试**：近 %d 次回归累计执行 %d 条用例，通过 %d 条，失败 %d 条（通过率 **%.1f%%**）\n",
			len(qaRuns), qaTotal, qaPassed, qaFailed, qaPassRate))
	}
	sb.WriteString("\n")
	if strings.TrimSpace(epic.GoalMD) != "" {
		sb.WriteString("## 版本目标\n\n")
		sb.WriteString(strings.TrimSpace(epic.GoalMD) + "\n\n")
	}
	if len(features) > 0 {
		sb.WriteString("## ✨ 新增功能\n\n")
		for _, r := range features {
			sb.WriteString(fmt.Sprintf("- **#%d %s**（%s · 进度 %d%%）\n", r.ID, r.Title, stLabel(r.Status), r.Progress))
		}
		sb.WriteString("\n")
	}
	if len(bugfixes) > 0 {
		sb.WriteString("## 🐛 问题修复\n\n")
		for _, r := range bugfixes {
			sb.WriteString(fmt.Sprintf("- **#%d %s**（%s · 进度 %d%%）\n", r.ID, r.Title, stLabel(r.Status), r.Progress))
		}
		sb.WriteString("\n")
	}
	if len(others) > 0 {
		sb.WriteString("## 🔧 优化与测试项\n\n")
		for _, r := range others {
			sb.WriteString(fmt.Sprintf("- **#%d %s**（%s · 进度 %d%%）\n", r.ID, r.Title, stLabel(r.Status), r.Progress))
		}
		sb.WriteString("\n")
	}
	if len(commits) > 0 {
		sb.WriteString("## 📦 代码提交记录\n\n")
		for i, cm := range commits {
			if i >= 20 {
				sb.WriteString(fmt.Sprintf("- ... 其余 %d 条提交记录略\n", len(commits)-i))
				break
			}
			sb.WriteString(fmt.Sprintf("- [#%d] %s（%s · %s）\n", cm.RequirementID, cm.Note, cm.CreatedByName, cm.CreatedAt.Format("01-02 15:04")))
		}
		sb.WriteString("\n")
	}
	if len(inProgressReqs) > 0 {
		sb.WriteString("## ⚠️ 尚未完全验收的需求提醒\n\n")
		for _, r := range inProgressReqs {
			sb.WriteString(fmt.Sprintf("- #%d %s（当前状态：%s · 进度 %d%%）\n", r.ID, r.Title, stLabel(r.Status), r.Progress))
		}
		sb.WriteString("\n")
	}
	sb.WriteString("## ✅ 上线与回滚检查清单\n\n")
	sb.WriteString("- [ ] 已核对数据库迁移与配置项变更\n")
	sb.WriteString("- [ ] 已确认 P0 冒烟自动化测试通过\n")
	sb.WriteString("- [ ] 已通知相关业务与测试人员进行线上冒烟验证\n")

	return map[string]any{
		"epic":               epic,
		"version_tag":        ver,
		"markdown":           sb.String(),
		"requirements":       reqs,
		"git_commits":        commits,
		"environments":       envs,
		"recent_deployments": recentDeploys,
		"stats": map[string]any{
			"total_reqs":     len(reqs),
			"completed_reqs": len(completedReqs),
			"pending_reqs":   len(inProgressReqs),
			"total_points":   math.Round(totalPoints*100) / 100,
			"total_days":     math.Round(totalDays*100) / 100,
			"total_cost_cny": totalCostCNY,
			"qa_runs":        len(qaRuns),
			"qa_total":       qaTotal,
			"qa_passed":      qaPassed,
			"qa_failed":      qaFailed,
			"qa_pass_rate":   qaPassRate,
			"screenshots":    screenshots,
		},
	}, nil
}

func (s *Service) PolishReleaseNoteWithAI(tenantID, userID, projectID, epicID uint64, draftMD, audience string) (map[string]any, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(draftMD) == "" {
		built, err := s.BuildEpicReleaseNote(tenantID, projectID, epicID)
		if err != nil {
			return nil, err
		}
		draftMD, _ = built["markdown"].(string)
	}
	aud := strings.TrimSpace(audience)
	if aud == "" {
		aud = "面向产品、研发、测试与业务干系人的正式发版公告"
	}
	prompt := fmt.Sprintf(`请将下面这份版本发布说明草稿润色为结构清晰、专业精炼的中文 Markdown Release Note。
目标受众：%s

要求：
1. 保留所有真实的需求编号（#ID）、版本号、QA 通过率、工时成本和关键提交数据，严禁虚构不存在的功能或数据；
2. 提炼一个「版本亮点摘要（3~5 条）」放在开头，让业务方 10 秒看懂本次发布价值；
3. 按「新增功能 / 问题修复 / 质量验收结论 / 上线注意事项」清晰分节，使用 GFM 表格或列表提升可读性；
4. 直接输出最终 Markdown 正文，不要用 `+"```markdown"+` 外层包裹。

【Release Note 草稿】
%s`, aud, draftMD)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(ctx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深发版经理与技术文档专家，擅长撰写清晰、准确、可读性极高的 Release Note。"},
		{Role: "user", Content: prompt},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(ctx, tenantID, projectID, 0, userID, "release_note_polish", res.ModelName, res.Usage)
	return map[string]any{
		"epic_id":  epicID,
		"markdown": strings.TrimSpace(res.Content),
	}, nil
}

type PublishEpicReleaseReq struct {
	VersionTag        string `json:"version_tag"`
	ReleaseNoteMD     string `json:"release_note_md"`
	SaveToDoc         bool   `json:"save_to_doc"`
	MarkEpicCompleted bool   `json:"mark_epic_completed"`
	EnvID             uint64 `json:"env_id"`
}

func (s *Service) PublishEpicRelease(tenantID, userID uint64, userName string, projectID, epicID uint64, req PublishEpicReleaseReq) (map[string]any, error) {
	var epic model.ProjectEpic
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND id = ?", tenantID, projectID, epicID).First(&epic).Error; err != nil {
		return nil, errors.New("史诗/里程碑不存在")
	}
	ver := strings.TrimSpace(req.VersionTag)
	if ver == "" {
		ver = strings.TrimSpace(epic.VersionTag)
	}
	if ver == "" {
		ver = fmt.Sprintf("Epic-%d", epic.ID)
	}
	md := strings.TrimSpace(req.ReleaseNoteMD)
	if md == "" {
		built, err := s.BuildEpicReleaseNote(tenantID, projectID, epicID)
		if err != nil {
			return nil, err
		}
		md, _ = built["markdown"].(string)
	}

	var savedDoc *model.ProjectDoc
	if req.SaveToDoc {
		docTitle := fmt.Sprintf("版本发布说明 · %s %s", ver, epic.Title)
		var existing model.ProjectDoc
		if err := s.db.Where("tenant_id = ? AND project_id = ? AND doc_type = ? AND title = ?", tenantID, projectID, "release_note", docTitle).First(&existing).Error; err == nil {
			existing.ContentMD = md
			existing.Version++
			existing.UpdatedByName = userName
			_ = s.db.Save(&existing).Error
			_ = s.db.Create(&model.ProjectDocRevision{
				TenantID: tenantID, DocID: existing.ID, Version: existing.Version, Title: existing.Title,
				ContentMD: md, ChangeNote: fmt.Sprintf("更新 %s 发布说明", ver), ChangedByName: userName,
			}).Error
			savedDoc = &existing
		} else {
			doc := model.ProjectDoc{
				TenantID: tenantID, ProjectID: projectID, Title: docTitle, DocType: "release_note",
				ContentMD: md, Version: 1, PinnedToAI: false, Sort: 90, UpdatedByName: userName,
			}
			if err := s.db.Create(&doc).Error; err == nil {
				_ = s.db.Create(&model.ProjectDocRevision{
					TenantID: tenantID, DocID: doc.ID, Version: 1, Title: doc.Title,
					ContentMD: md, ChangeNote: fmt.Sprintf("归档 %s 版本发布说明", ver), ChangedByName: userName,
				}).Error
				savedDoc = &doc
			}
		}
	}

	if req.MarkEpicCompleted {
		epic.Status = "completed"
		if ver != "" && epic.VersionTag == "" {
			epic.VersionTag = ver
		}
		_ = s.db.Save(&epic).Error
	}

	var deployRec *model.DeploymentRecord
	var deployErr string
	if req.EnvID > 0 {
		if s.OnDeployEnv == nil {
			deployErr = "部署执行服务未初始化"
		} else {
			rec, err := s.OnDeployEnv(tenantID, userID, userName, req.EnvID, 0, epic.ID, ver, md, "deploy")
			deployRec = rec
			if err != nil {
				deployErr = err.Error()
			}
		}
	}

	return map[string]any{
		"epic":         epic,
		"saved_doc":    savedDoc,
		"deployment":   deployRec,
		"deploy_error": deployErr,
	}, nil
}

// ==================== SmartChat Auto-Match & Rewrite Existing PRD Chapters ====================

type SmartMergeChapterUpdate struct {
	DocID             uint64   `json:"doc_id"`
	Title             string   `json:"title"`
	DocType           string   `json:"doc_type"`
	CurrentVersion    int      `json:"current_version"`
	Reason            string   `json:"reason"`
	Changes           []string `json:"changes"`
	OriginalContentMD string   `json:"original_content_md"`
	UpdatedContentMD  string   `json:"updated_content_md"`
}

type SmartMergeSkippedDoc struct {
	DocID   uint64 `json:"doc_id"`
	Title   string `json:"title"`
	DocType string `json:"doc_type"`
}

type SmartMergeProposal struct {
	ProjectID      uint64                    `json:"project_id"`
	OverallSummary string                    `json:"overall_summary"`
	Updates        []SmartMergeChapterUpdate `json:"updates"`
	SkippedDocs    []SmartMergeSkippedDoc    `json:"skipped_docs"`
}

func (s *Service) BuildFullChatTranscript(tenantID, chatID uint64) (string, string, int, error) {
	var chat model.SmartChat
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, chatID).First(&chat).Error; err != nil {
		return "", "", 0, errors.New("智能会话不存在")
	}
	var msgs []model.SmartChatMessage
	_ = s.db.Where("tenant_id = ? AND chat_id = ? AND role IN ?", tenantID, chatID, []int{model.SmartChatMsgUser, model.SmartChatMsgAI}).
		Order("seq ASC, id ASC").Find(&msgs).Error
	if len(msgs) == 0 {
		return "", chat.Title, 0, errors.New("该会话尚无有效对话内容，无法沉淀到全景 PRD")
	}

	var sb strings.Builder
	turn := 0
	for _, m := range msgs {
		txt := strings.TrimSpace(m.ContentMD)
		if txt == "" {
			continue
		}
		if m.Role == model.SmartChatMsgUser {
			turn++
			sb.WriteString(fmt.Sprintf("### [第 %d 轮 · 用户提问]\n%s\n\n", turn, truncateRunes(txt, 1800)))
		} else {
			sb.WriteString(fmt.Sprintf("### [第 %d 轮 · AI 方案探讨]\n%s\n\n", turn, truncateRunes(txt, 2500)))
		}
	}

	// Include already distilled structured drafts from this conversation as high-signal conclusions
	var drafts []model.SmartChatDraft
	_ = s.db.Where("tenant_id = ? AND chat_id = ? AND status IN ?", tenantID, chatID, []int{model.DraftStatusPending, model.DraftStatusEntered}).
		Order("draft_no ASC").Find(&drafts).Error
	if len(drafts) > 0 {
		sb.WriteString("\n### [本场会话已提炼出的结构化需求清单（供全景对齐参考）]\n")
		for _, d := range drafts {
			sb.WriteString(fmt.Sprintf("- **#%d %s**\n%s\n\n", d.DraftNo, d.Title, truncateRunes(d.BodyMD, 1200)))
		}
	}

	transcript := strings.TrimSpace(sb.String())
	if r := []rune(transcript); len(r) > 16000 {
		// Preserve beginning context (4000 runes) + latest converged conclusions (11500 runes)
		transcript = string(r[:4000]) + "\n\n...(中间探索性对话略)...\n\n" + string(r[len(r)-11500:])
	}
	return transcript, chat.Title, len(msgs), nil
}

func (s *Service) PlanSmartMergeFromChat(tenantID, userID, projectID, chatID uint64, contentMD, chatTitle string, onProgress func(string)) (*SmartMergeProposal, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	report := func(msg string) {
		if onProgress != nil && strings.TrimSpace(msg) != "" {
			onProgress(msg)
		}
	}
	if chatID > 0 {
		fullTranscript, resolvedTitle, _, err := s.BuildFullChatTranscript(tenantID, chatID)
		if err != nil {
			return nil, err
		}
		contentMD = fullTranscript
		if strings.TrimSpace(chatTitle) == "" {
			chatTitle = resolvedTitle
		}
	}
	contentMD = strings.TrimSpace(contentMD)
	if contentMD == "" {
		return nil, errors.New("待沉淀的会话内容不能为空")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var docs []model.ProjectDoc
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND doc_type != ?", tenantID, projectID, "release_note").
		Order("sort ASC, id ASC").Find(&docs).Error
	if len(docs) == 0 {
		return nil, errors.New("该项目尚未创建全景 PRD 章节，请先在项目全景文档中初始化或创建章节后再进行沉淀")
	}

	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	docByID := map[uint64]model.ProjectDoc{}
	var dirSb strings.Builder
	for _, d := range docs {
		docByID[d.ID] = d
		dirSb.WriteString(fmt.Sprintf("- doc_id=%d | 类型=%s | 标题=「%s」 | 当前版本=v%d\n  现有内容摘要：%s\n\n",
			d.ID, d.DocType, d.Title, d.Version, truncateRunes(d.ContentMD, 600)))
	}

	// ==================== Stage 1: Lightweight Chapter Routing Plan ====================
	// Keep Stage 1 output compact (~300-600 tokens, NO full Markdown bodies) so it NEVER hits max_tokens truncation.
	report(fmt.Sprintf("阶段 1/2：正在通读全量会话，路由匹配项目现有的 %d 个全景 PRD 章节...", len(docs)))
	routePrompt := fmt.Sprintf(`你是项目「%s」的首席产品架构师，负责维护项目全景 PRD 活文档。
下面提供了该项目**已有的全部全景 PRD 章节目录**，以及一场「智能会话（%s）」从头到尾的**完整全量对话记录**。

请先完成【第 1 阶段 · 章节路由规划】：通读整场多轮对话，以**最终达成一致的方案为准**，判断需要更新哪些已有章节，并给出每章的融合改写重点（**不要在此步骤输出章节完整正文**）。

【严格规则】
1. 只能从下面给定的已有章节 doc_id 中选择，严禁臆造或新增不存在的 doc_id！
2. 仅列出真正受本场讨论最终结论影响需要更新的章节；无关章节不要放入 targets。
3. 严格只输出如下紧凑合法 JSON 对象（不要输出章节正文，不要任何多余说明）：
{
  "overall_summary": "一句话总结本场完整对话提炼出的核心产品结论，以及共优化了哪几个全景 PRD 章节",
  "targets": [
    {
      "doc_id": 12,
      "reason": "为何匹配到该章节（简短一句话）",
      "focus": "本章需融合的新增/修正核心规格要点（50~200字简明条目）"
    }
  ]
}

【项目现有全景 PRD 章节目录】
%s

【本场智能会话完整全量对话记录】
%s`, proj.Name, fallback(chatTitle, "方案讨论"), dirSb.String(), contentMD)

	routeCtx, routeCancel := context.WithTimeout(context.Background(), 90*time.Second)
	routeRes, err := s.llmSvc.StreamChat(routeCtx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深产品架构师。阶段 1 只输出紧凑的章节路由规划 JSON（不包含文档正文），严格合法 JSON。"},
		{Role: "user", Content: routePrompt},
	}, nil)
	routeCancel()
	if err != nil {
		return nil, fmt.Errorf("章节路由分析失败：%w", err)
	}
	_ = s.llmSvc.RecordUsage(context.Background(), tenantID, projectID, 0, userID, "prd_smart_merge", routeRes.ModelName, routeRes.Usage)

	type routeTarget struct {
		DocID  uint64 `json:"doc_id"`
		Reason string `json:"reason"`
		Focus  string `json:"focus"`
	}
	var routeParsed struct {
		OverallSummary string        `json:"overall_summary"`
		Targets        []routeTarget `json:"targets"`
	}
	rawRoute := extractJSONBlock(routeRes.Content, '{', '}')
	if err := json.Unmarshal([]byte(rawRoute), &routeParsed); err != nil {
		return nil, fmt.Errorf("AI 章节路由规划解析失败，请重试（输出 %d 字符，片段：%s）", len([]rune(routeRes.Content)), truncateRunes(routeRes.Content, 180))
	}

	seenTarget := map[uint64]bool{}
	validTargets := make([]routeTarget, 0, len(routeParsed.Targets))
	for _, t := range routeParsed.Targets {
		if _, ok := docByID[t.DocID]; !ok || seenTarget[t.DocID] {
			continue
		}
		seenTarget[t.DocID] = true
		validTargets = append(validTargets, t)
	}
	if len(validTargets) == 0 {
		return nil, errors.New("AI 未匹配到需要改写的已有章节，请检查讨论内容或项目已有章节后再试")
	}

	// ==================== Stage 2: Per-Chapter Concurrent Markdown Rewrite ====================
	// Each chapter gets its own dedicated output budget and plain delimited Markdown format (zero JSON escaping fragility).
	totalTargets := len(validTargets)
	report(fmt.Sprintf("阶段 2/2：已路由命中 %d/%d 个章节，正在逐章深度融合改写正式 PRD...", totalTargets, len(docs)))

	type chapterResult struct {
		update *SmartMergeChapterUpdate
		err    error
		title  string
	}
	results := make([]chapterResult, totalTargets)
	sem := make(chan struct{}, 2) // Controlled concurrency = 2 to stay fast while avoiding upstream rate limits
	var wg sync.WaitGroup
	var progMu sync.Mutex
	completedCount := 0

	for idx, tgt := range validTargets {
		wg.Add(1)
		go func(i int, target routeTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			orig := docByID[target.DocID]
			progMu.Lock()
			report(fmt.Sprintf("阶段 2/2：正在改写章节（已完成 %d/%d）：「%s」...", completedCount, totalTargets, orig.Title))
			progMu.Unlock()

			chapterPrompt := fmt.Sprintf(`你是项目「%s」的首席产品架构师，请专门负责融合改写全景 PRD 的单个章节：**「%s」**（类型：%s，当前版本：v%d）。

【本章节本次融合改写重点】
- 命中原因：%s
- 重点融入内容：%s

【严格写作规范】
1. **彻底去对话化（极重要）**：以整场讨论最终达成一致的方案为准，剔除中间探索过程、被推翻的旧想法与问答口吻（严禁出现「你提到」「好的」「根据上面的讨论」「我们可以」等对话体措辞！）。
2. **标准正式 PRD 规格格式**：使用清晰层级标题（## / ###）、业务规则清单、角色权限表、状态流转表、数据模型与约束、边界与异常处理等专业结构化 Markdown。
3. **深度融合改写**：保留原章节中仍然有效的历史内容，将新规格自然融合到对应小节并优化整体结构与排版，不要机械拼在文末。
4. **只写本章节职责范围内容**，不要越界重复其他章节的完整内容，保持精炼专业（建议 800~2500 字，确保结构完整不冗长）。
5. **严格按以下双段分隔格式输出（禁止输出 JSON，禁止用三反引号包裹整体）**：

===CHANGES===
- 本次变更要点 1（简洁具体）
- 本次变更要点 2
- 本次变更要点 3
===CONTENT===
（此处直接输出改写后的本章节完整正式 PRD Markdown 正文）

【原章节当前内容（v%d）】
%s

【本场智能会话完整全量对话记录】
%s`, proj.Name, orig.Title, orig.DocType, orig.Version,
				fallback(strings.TrimSpace(target.Reason), "根据会话结论更新本章规格"),
				fallback(strings.TrimSpace(target.Focus), "将本场讨论中与本章相关的最终产品规格融入正文"),
				orig.Version,
				fallback(truncateRunes(orig.ContentMD, 6000), "（当前章节暂无正文，请基于会话最终结论编写本章正式 PRD 规格）"),
				contentMD)

			chCtx, chCancel := context.WithTimeout(context.Background(), 120*time.Second)
			chRes, chErr := s.llmSvc.StreamChat(chCtx, ch, "", []llm.ChatMessage{
				{Role: "system", Content: "你是资深产品架构师与技术文档专家，专注撰写结构清晰、无对话体口吻的正式 PRD Markdown 章节。严格按 ===CHANGES=== 与 ===CONTENT=== 分隔输出。"},
				{Role: "user", Content: chapterPrompt},
			}, nil)
			chCancel()

			if chErr != nil {
				results[i] = chapterResult{err: chErr, title: orig.Title}
				return
			}
			_ = s.llmSvc.RecordUsage(context.Background(), tenantID, projectID, 0, userID, "prd_smart_merge", chRes.ModelName, chRes.Usage)

			changes, updatedMD := parseChapterRewriteOutput(chRes.Content, target.Reason)
			if strings.TrimSpace(updatedMD) == "" {
				results[i] = chapterResult{err: errors.New("模型返回章节正文为空"), title: orig.Title}
				return
			}

			results[i] = chapterResult{
				title: orig.Title,
				update: &SmartMergeChapterUpdate{
					DocID:             orig.ID,
					Title:             orig.Title,
					DocType:           orig.DocType,
					CurrentVersion:    orig.Version,
					Reason:            strings.TrimSpace(target.Reason),
					Changes:           changes,
					OriginalContentMD: orig.ContentMD,
					UpdatedContentMD:  updatedMD,
				},
			}

			progMu.Lock()
			completedCount++
			report(fmt.Sprintf("阶段 2/2：已完成 %d/%d 章（「%s」已生成）...", completedCount, totalTargets, orig.Title))
			progMu.Unlock()
		}(idx, tgt)
	}
	wg.Wait()

	matchedSet := map[uint64]bool{}
	updates := make([]SmartMergeChapterUpdate, 0, totalTargets)
	var failedNotes []string
	for _, r := range results {
		if r.update != nil {
			matchedSet[r.update.DocID] = true
			updates = append(updates, *r.update)
		} else if r.err != nil {
			failedNotes = append(failedNotes, fmt.Sprintf("「%s」:%v", r.title, r.err))
		}
	}
	if len(updates) == 0 {
		if len(failedNotes) > 0 {
			return nil, fmt.Errorf("所有命中章节改写均失败：%s", strings.Join(failedNotes, "；"))
		}
		return nil, errors.New("AI 未生成有效的章节改写内容，请重试")
	}

	skipped := make([]SmartMergeSkippedDoc, 0)
	for _, d := range docs {
		if !matchedSet[d.ID] {
			skipped = append(skipped, SmartMergeSkippedDoc{DocID: d.ID, Title: d.Title, DocType: d.DocType})
		}
	}
	summary := strings.TrimSpace(routeParsed.OverallSummary)
	if summary == "" {
		summary = fmt.Sprintf("已自动匹配并优化改写 %d 个已有全景 PRD 章节（其余 %d 章无需改动）", len(updates), len(skipped))
	}
	if len(failedNotes) > 0 {
		summary += fmt.Sprintf("（注：有 %d 个章节因上游临时异常跳过：%s）", len(failedNotes), strings.Join(failedNotes, "；"))
	}

	return &SmartMergeProposal{
		ProjectID:      projectID,
		OverallSummary: summary,
		Updates:        updates,
		SkippedDocs:    skipped,
	}, nil
}

func parseChapterRewriteOutput(raw, fallbackReason string) ([]string, string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil, ""
	}
	upper := strings.ToUpper(text)
	changesIdx := strings.Index(upper, "===CHANGES===")
	contentIdx := strings.Index(upper, "===CONTENT===")

	var changes []string
	var content string

	if contentIdx >= 0 {
		content = strings.TrimSpace(text[contentIdx+len("===CONTENT==="):])
		if changesIdx >= 0 && changesIdx < contentIdx {
			changesBlock := strings.TrimSpace(text[changesIdx+len("===CHANGES==="):contentIdx])
			for _, line := range strings.Split(changesBlock, "\n") {
				ln := strings.TrimSpace(line)
				ln = strings.TrimLeft(ln, "-*•· ")
				// Strip leading numbered prefix like "1. " or "1、"
				if len(ln) >= 3 && ln[0] >= '0' && ln[0] <= '9' {
					if ln[1] == '.' || ln[1] == ')' {
						ln = strings.TrimSpace(ln[2:])
					} else if strings.HasPrefix(ln[1:], "、") {
						ln = strings.TrimSpace(strings.TrimPrefix(ln[1:], "、"))
					}
				}
				if ln != "" {
					changes = append(changes, ln)
				}
			}
		}
	} else {
		// Graceful fallback: model omitted markers and directly returned Markdown
		content = text
	}

	content = stripOuterMarkdownFence(content)
	if len(changes) == 0 && strings.TrimSpace(fallbackReason) != "" {
		changes = []string{strings.TrimSpace(fallbackReason)}
	}
	if changes == nil {
		changes = []string{}
	}
	return changes, content
}

func stripOuterMarkdownFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	nl := strings.IndexByte(s, '\n')
	if nl < 0 {
		return s
	}
	firstLine := strings.TrimSpace(s[:nl])
	if !strings.HasPrefix(firstLine, "```") {
		return s
	}
	rest := s[nl+1:]
	if strings.HasSuffix(strings.TrimSpace(rest), "```") {
		idx := strings.LastIndex(rest, "```")
		if idx >= 0 {
			return strings.TrimSpace(rest[:idx])
		}
	}
	return strings.TrimSpace(rest)
}

type ApplySmartMergeItem struct {
	DocID            uint64 `json:"doc_id"`
	UpdatedContentMD string `json:"updated_content_md"`
	ChangeNote       string `json:"change_note"`
}

func (s *Service) ApplySmartMergeUpdates(tenantID uint64, userName string, projectID uint64, chatTitle string, items []ApplySmartMergeItem) ([]model.ProjectDoc, error) {
	if len(items) == 0 {
		return nil, errors.New("请至少勾选一个要更新的章节")
	}
	updatedDocs := make([]model.ProjectDoc, 0, len(items))
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, it := range items {
			if it.DocID == 0 || strings.TrimSpace(it.UpdatedContentMD) == "" {
				continue
			}
			var doc model.ProjectDoc
			if err := tx.Where("tenant_id = ? AND project_id = ? AND id = ?", tenantID, projectID, it.DocID).First(&doc).Error; err != nil {
				return fmt.Errorf("章节 #%d 不存在或不属于当前项目（智能会话不允许新建章节）", it.DocID)
			}
			doc.ContentMD = strings.TrimSpace(it.UpdatedContentMD)
			doc.Version++
			doc.UpdatedByName = userName
			if err := tx.Save(&doc).Error; err != nil {
				return err
			}
			note := strings.TrimSpace(it.ChangeNote)
			if note == "" {
				if strings.TrimSpace(chatTitle) != "" {
					note = fmt.Sprintf("从智能会话「%s」AI 智能匹配融合改写", strings.TrimSpace(chatTitle))
				} else {
					note = "从智能会话 AI 智能匹配融合改写"
				}
			}
			if err := tx.Create(&model.ProjectDocRevision{
				TenantID:      tenantID,
				DocID:         doc.ID,
				Version:       doc.Version,
				Title:         doc.Title,
				ContentMD:     doc.ContentMD,
				ChangeNote:    note,
				ChangedByName: userName,
			}).Error; err != nil {
				return err
			}
			updatedDocs = append(updatedDocs, doc)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(updatedDocs) == 0 {
		return nil, errors.New("未更新任何有效章节")
	}
	return updatedDocs, nil
}

// ImportDocumentToPRD parses an uploaded .md/.docx/.doc/.txt document and distributes/merges its content
// into the project's 5 standard PRD chapter types (strictly 1 per type) using the 2-stage AI pipeline.
func (s *Service) ImportDocumentToPRD(
	tenantID, userID uint64,
	userName string,
	projectID uint64,
	filename, docText, mode string,
	onProgress func(string),
) (map[string]any, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	report := func(msg string) {
		if onProgress != nil && strings.TrimSpace(msg) != "" {
			onProgress(msg)
		}
	}
	docText = strings.TrimSpace(docText)
	if docText == "" {
		return nil, errors.New("导入文档正文为空")
	}
	if mode != "overwrite" {
		mode = "merge"
	}

	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	report("正在校验并初始化 5 大标准全景 PRD 章节槽位...")
	docs, err := s.EnsureStandardDocs(tenantID, projectID, userName)
	if err != nil {
		return nil, err
	}
	// Keep strictly 1 chapter per standard type
	docByType := map[string]model.ProjectDoc{}
	docByID := map[uint64]model.ProjectDoc{}
	orderedDocs := make([]model.ProjectDoc, 0, len(StandardDocTypes))
	for _, d := range docs {
		if !IsStandardDocType(d.DocType) {
			continue
		}
		if _, dup := docByType[d.DocType]; dup {
			continue
		}
		docByType[d.DocType] = d
		docByID[d.ID] = d
		orderedDocs = append(orderedDocs, d)
	}
	if len(orderedDocs) == 0 {
		return nil, errors.New("未找到标准全景 PRD 章节")
	}

	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	// Trim ultra-long source doc gracefully while keeping beginning & end
	sourceForAI := docText
	if r := []rune(sourceForAI); len(r) > 20000 {
		sourceForAI = string(r[:14000]) + "\n\n...(中段篇幅略，已保留首尾核心内容)...\n\n" + string(r[len(r)-5500:])
	}

	var dirSb strings.Builder
	for _, d := range orderedDocs {
		dirSb.WriteString(fmt.Sprintf("- doc_id=%d | 类型=%s | 标题=「%s」 | 当前版本=v%d\n  现有内容摘要：%s\n\n",
			d.ID, d.DocType, d.Title, d.Version, truncateRunes(d.ContentMD, 500)))
	}

	// Stage 1: Lightweight routing across ONLY the 5 standard PRD types
	report(fmt.Sprintf("阶段 1/2：正在分析导入文档「%s」，自动归类到 5 大标准 PRD 章节...", filename))
	routePrompt := fmt.Sprintf(`你是项目「%s」的首席产品架构师。用户上传了一份外部需求文档「%s」，请完成【第 1 阶段 · 章节归类路由】：
通读整份导入文档，判断文档内容应当补充归类到以下 5 个标准全景 PRD 章节中的哪几个，并给出每章应抽取/补充的重点内容清单（**不要在此步骤输出完整正文**）。

【严格规则】
1. 只能从下面给定的 5 个标准章节 doc_id 中选择，严禁新增其他章节或不存在的 doc_id！每个类型仅保留 1 篇。
2. 只列出导入文档中确实包含相关信息的章节；文档里完全没涉及的章节不要放入 targets。
3. 严格只输出如下紧凑合法 JSON 对象：
{
  "overall_summary": "一句话总结该文档的主要内容以及归类补充到了哪几个标准章节",
  "targets": [
    {
      "doc_id": 1,
      "reason": "该文档哪部分内容匹配本章节（简短一句话）",
      "focus": "需从导入文档抽取并融合到本章节的具体要点（50~200字）"
    }
  ]
}

【项目 5 大标准全景 PRD 章节目录】
%s

【用户导入的文档内容（%s）】
%s`, proj.Name, filename, dirSb.String(), filename, sourceForAI)

	routeCtx, routeCancel := context.WithTimeout(context.Background(), 90*time.Second)
	routeRes, err := s.llmSvc.StreamChat(routeCtx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深产品架构师。阶段 1 只输出紧凑的 5 章节归类路由 JSON，严格合法 JSON。"},
		{Role: "user", Content: routePrompt},
	}, nil)
	routeCancel()
	if err != nil {
		return nil, fmt.Errorf("导入文档归类分析失败：%w", err)
	}
	_ = s.llmSvc.RecordUsage(context.Background(), tenantID, projectID, 0, userID, "prd_import_doc", routeRes.ModelName, routeRes.Usage)

	type routeTarget struct {
		DocID  uint64 `json:"doc_id"`
		Reason string `json:"reason"`
		Focus  string `json:"focus"`
	}
	var routeParsed struct {
		OverallSummary string        `json:"overall_summary"`
		Targets        []routeTarget `json:"targets"`
	}
	if err := json.Unmarshal([]byte(extractJSONBlock(routeRes.Content, '{', '}')), &routeParsed); err != nil {
		return nil, fmt.Errorf("AI 文档归类解析失败，请重试（片段：%s）", truncateRunes(routeRes.Content, 180))
	}

	seen := map[uint64]bool{}
	validTargets := make([]routeTarget, 0, len(routeParsed.Targets))
	for _, t := range routeParsed.Targets {
		if _, ok := docByID[t.DocID]; !ok || seen[t.DocID] {
			continue
		}
		seen[t.DocID] = true
		validTargets = append(validTargets, t)
	}
	if len(validTargets) == 0 {
		return nil, errors.New("未从导入文档中识别出可归类到 5 大标准 PRD 章节的有效内容")
	}

	// Stage 2: Concurrent per-chapter pure-Markdown synthesis
	totalTargets := len(validTargets)
	report(fmt.Sprintf("阶段 2/2：已归类命中 %d/5 个标准章节，正在逐章解析补充内容...", totalTargets))

	mergeRule := "保留原章节中仍然有效的既有规格内容（剔除纯占位符如「待补充」），将导入文档中的对应内容自然融入相应小节并优化排版。"
	if mode == "overwrite" {
		mergeRule = "以本次导入文档中与本章节相关的核心内容为主导，完整重构并输出本章节的正式 PRD 规格。"
	}

	type chRes struct {
		item   *ApplySmartMergeItem
		update *SmartMergeChapterUpdate
		err    error
		title  string
	}
	results := make([]chRes, totalTargets)
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	doneCnt := 0

	for idx, tgt := range validTargets {
		wg.Add(1)
		go func(i int, target routeTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			orig := docByID[target.DocID]
			mu.Lock()
			report(fmt.Sprintf("阶段 2/2：正在解析补充（已完成 %d/%d）：「%s」...", doneCnt, totalTargets, orig.Title))
			mu.Unlock()

			chPrompt := fmt.Sprintf(`你是项目「%s」的首席产品架构师，请将用户导入文档「%s」中的相关内容整理并写入标准全景 PRD 章节：**「%s」**（类型：%s）。

【归类重点】
- 命中说明：%s
- 抽取与补充要点：%s

【融合策略】
- %s
- 使用清晰、专业、结构化的正式 PRD Markdown（层级标题、业务规则列表、状态/角色/字段表格、边界异常约束）。
- 只保留属于本章节职责范围的内容，不要把其他章节的内容整段复制进来。
- 严格按以下双段分隔格式输出（禁止输出 JSON，禁止用三反引号包裹整体）：

===CHANGES===
- 本次从导入文档补充的要点 1
- 本次从导入文档补充的要点 2
===CONTENT===
（此处直接输出更新后的本章节完整正式 PRD Markdown 正文）

【原章节当前内容（v%d）】
%s

【用户导入文档内容（%s）】
%s`, proj.Name, filename, orig.Title, orig.DocType,
				fallback(strings.TrimSpace(target.Reason), "导入文档包含本章节规格"),
				fallback(strings.TrimSpace(target.Focus), "提取导入文档中属于本章节的核心产品规格"),
				mergeRule, orig.Version,
				truncateRunes(orig.ContentMD, 6000),
				filename, sourceForAI)

			ctx2, cancel2 := context.WithTimeout(context.Background(), 120*time.Second)
			res2, err2 := s.llmSvc.StreamChat(ctx2, ch, "", []llm.ChatMessage{
				{Role: "system", Content: "你是资深产品架构师，擅长将外部需求文档解析整理为标准 PRD Markdown 章节。严格按 ===CHANGES=== 与 ===CONTENT=== 分隔输出。"},
				{Role: "user", Content: chPrompt},
			}, nil)
			cancel2()
			if err2 != nil {
				results[i] = chRes{err: err2, title: orig.Title}
				return
			}
			_ = s.llmSvc.RecordUsage(context.Background(), tenantID, projectID, 0, userID, "prd_import_doc", res2.ModelName, res2.Usage)

			changes, updatedMD := parseChapterRewriteOutput(res2.Content, target.Reason)
			if strings.TrimSpace(updatedMD) == "" {
				results[i] = chRes{err: errors.New("生成正文为空"), title: orig.Title}
				return
			}
			note := fmt.Sprintf("导入文档「%s」自动解析补充", filename)
			if len(changes) > 0 {
				note += "：" + truncateRunes(strings.Join(changes, "；"), 100)
			}
			results[i] = chRes{
				title: orig.Title,
				item: &ApplySmartMergeItem{
					DocID:            orig.ID,
					UpdatedContentMD: updatedMD,
					ChangeNote:       note,
				},
				update: &SmartMergeChapterUpdate{
					DocID:             orig.ID,
					Title:             orig.Title,
					DocType:           orig.DocType,
					CurrentVersion:    orig.Version,
					Reason:            strings.TrimSpace(target.Reason),
					Changes:           changes,
					OriginalContentMD: orig.ContentMD,
					UpdatedContentMD:  updatedMD,
				},
			}
			mu.Lock()
			doneCnt++
			report(fmt.Sprintf("阶段 2/2：已完成 %d/%d 章（「%s」解析完成）...", doneCnt, totalTargets, orig.Title))
			mu.Unlock()
		}(idx, tgt)
	}
	wg.Wait()

	applyItems := make([]ApplySmartMergeItem, 0, totalTargets)
	updates := make([]SmartMergeChapterUpdate, 0, totalTargets)
	var failedNotes []string
	for _, r := range results {
		if r.item != nil && r.update != nil {
			applyItems = append(applyItems, *r.item)
			updates = append(updates, *r.update)
		} else if r.err != nil {
			failedNotes = append(failedNotes, fmt.Sprintf("「%s」:%v", r.title, r.err))
		}
	}
	if len(applyItems) == 0 {
		return nil, fmt.Errorf("导入文档解析补充失败：%s", strings.Join(failedNotes, "；"))
	}

	report(fmt.Sprintf("正在将解析结果写入 %d 个标准全景 PRD 章节（自动保留修订历史）...", len(applyItems)))
	updatedDocs, err := s.ApplySmartMergeUpdates(tenantID, userName, projectID, filename, applyItems)
	if err != nil {
		return nil, err
	}
	updatedTitles := make([]string, 0, len(updatedDocs))
	for _, ud := range updatedDocs {
		updatedTitles = append(updatedTitles, fmt.Sprintf("%s(v%d)", ud.Title, ud.Version))
	}
	summary := strings.TrimSpace(routeParsed.OverallSummary)
	if summary == "" {
		summary = fmt.Sprintf("已解析文档「%s」并自动补充至 %d 个标准全景 PRD 章节", filename, len(updatedDocs))
	}
	return map[string]any{
		"filename":        filename,
		"mode":            mode,
		"overall_summary": summary,
		"updated_count":   len(updatedDocs),
		"updated_titles":  updatedTitles,
		"updates":         updates,
	}, nil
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
