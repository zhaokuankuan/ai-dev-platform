package planning

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/asyncjob"
	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db      *gorm.DB
	svc     *Service
	jobs    *asyncjob.Manager
	authSvc *auth.Service
	audit   *auth.AuditLogger
}

func NewHandler(db *gorm.DB, svc *Service, jobs *asyncjob.Manager, authSvc *auth.Service, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, svc: svc, jobs: jobs, authSvc: authSvc, audit: audit}
}

func (h *Handler) requireProjPerm(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := auth.MustPrincipal(c)
		pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
		if h.authSvc != nil && !h.authSvc.HasProjectPerm(p, pid, perm) {
			httpx.Forbidden(c, "无权限执行该全景规划操作")
			c.Abort()
			return
		}
		c.Next()
	}
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	// Project Panorama PRD Docs & Revisions
	api.GET("/projects/:id/docs", h.requireProjPerm(auth.PermPlanningView), h.listDocs)
	api.POST("/projects/:id/docs", h.requireProjPerm(auth.PermPlanningManage), h.createDoc)
	api.PUT("/projects/:id/docs/:docId", h.requireProjPerm(auth.PermPlanningManage), h.updateDoc)
	api.DELETE("/projects/:id/docs/:docId", h.requireProjPerm(auth.PermPlanningManage), h.deleteDoc)
	api.GET("/projects/:id/docs/:docId/revisions", h.requireProjPerm(auth.PermPlanningView), h.listRevisions)
	api.POST("/projects/:id/docs/:docId/revisions/:revId/restore", h.requireProjPerm(auth.PermPlanningManage), h.restoreRevision)
	api.POST("/projects/:id/docs/init-template", h.requireProjPerm(auth.PermPlanningManage), h.initTemplate)
	api.POST("/projects/:id/docs/ai-bootstrap", h.requireProjPerm(auth.PermPlanningManage), h.aiBootstrapPRD)
	api.POST("/projects/:id/docs/smart-merge", h.requireProjPerm(auth.PermPlanningManage), h.smartMergeChatToPRD)
	api.POST("/projects/:id/docs/apply-smart-merge", h.requireProjPerm(auth.PermPlanningManage), h.applySmartMergePRD)
	api.POST("/projects/:id/docs/import", h.requireProjPerm(auth.PermPlanningManage), h.importDocToPRD)
	api.POST("/projects/:id/docs/:docId/sync-from-req", h.requireProjPerm(auth.PermPlanningManage), h.syncFromReq)

	// Project Epics / Milestones & AI Decompose
	api.GET("/projects/:id/epics", h.requireProjPerm(auth.PermPlanningView), h.listEpics)
	api.POST("/projects/:id/epics", h.requireProjPerm(auth.PermPlanningManage), h.createEpic)
	api.PUT("/projects/:id/epics/:epicId", h.requireProjPerm(auth.PermPlanningManage), h.updateEpic)
	api.DELETE("/projects/:id/epics/:epicId", h.requireProjPerm(auth.PermPlanningManage), h.deleteEpic)
	api.POST("/projects/:id/epics/:epicId/assign", h.requireProjPerm(auth.PermPlanningManage), h.assignEpicReqs)
	api.POST("/projects/:id/epics/ai-decompose", h.requireProjPerm(auth.PermPlanningManage), h.aiDecompose)
	api.POST("/projects/:id/epics/batch-commit", h.requireProjPerm(auth.PermPlanningManage), h.batchCommit)
	api.GET("/projects/:id/epics/:epicId/release-note", h.requireProjPerm(auth.PermPlanningView), h.getEpicReleaseNote)
	api.POST("/projects/:id/epics/:epicId/release-note/ai-polish", h.requireProjPerm(auth.PermPlanningManage), h.aiPolishReleaseNote)
	api.POST("/projects/:id/epics/:epicId/release", h.requireProjPerm(auth.PermPlanningManage), h.publishEpicRelease)
}

func (h *Handler) listDocs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.ProjectDoc
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("sort ASC, id ASC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createDoc(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Title      string `json:"title"`
		DocType    string `json:"doc_type"`
		ContentMD  string `json:"content_md"`
		PinnedToAI *bool  `json:"pinned_to_ai"`
		Sort       int    `json:"sort"`
		ChangeNote string `json:"change_note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Title) == "" {
		httpx.BadRequest(c, "文档标题必填")
		return
	}
	if !IsStandardDocType(body.DocType) {
		httpx.BadRequest(c, "全景 PRD 仅支持 5 种标准章节类型（overview / business_flow / modules / architecture / roadmap）")
		return
	}
	var dupCnt int64
	h.db.Model(&model.ProjectDoc{}).
		Where("tenant_id = ? AND project_id = ? AND doc_type = ?", p.User.TenantID, pid, body.DocType).
		Count(&dupCnt)
	if dupCnt > 0 {
		httpx.BadRequest(c, "该标准类型的全景文档已存在，每个类型仅允许保留 1 篇，请直接编辑对应章节")
		return
	}
	var proj model.Project
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error
	stdCh, _ := StandardChapterByType(&proj, body.DocType)
	pinned := stdCh.PinnedToAI
	if body.PinnedToAI != nil {
		pinned = *body.PinnedToAI
	}
	doc := model.ProjectDoc{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		Title:         stdCh.Title,
		DocType:       stdCh.DocType,
		ContentMD:     body.ContentMD,
		Version:       1,
		PinnedToAI:    pinned,
		Sort:          stdCh.Sort,
		UpdatedByName: p.User.Nickname,
	}
	if err := h.db.Create(&doc).Error; err != nil {
		httpx.InternalError(c, "创建文档失败")
		return
	}
	note := strings.TrimSpace(body.ChangeNote)
	if note == "" {
		note = "创建初始版本"
	}
	_ = h.db.Create(&model.ProjectDocRevision{
		TenantID: p.User.TenantID, DocID: doc.ID, Version: 1, Title: doc.Title,
		ContentMD: doc.ContentMD, ChangeNote: note, ChangedByName: p.User.Nickname,
	}).Error
	h.audit.Record(c, "全景规划", "新建文档", fmt.Sprintf("项目 #%d 新建文档「%s」", pid, doc.Title), "")
	httpx.OK(c, doc)
}

func (h *Handler) updateDoc(c *gin.Context) {
	p := auth.MustPrincipal(c)
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	var doc model.ProjectDoc
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, docID).First(&doc).Error; err != nil {
		httpx.NotFound(c, "文档不存在")
		return
	}
	var body struct {
		Title      *string `json:"title"`
		DocType    *string `json:"doc_type"`
		ContentMD  *string `json:"content_md"`
		PinnedToAI *bool   `json:"pinned_to_ai"`
		Sort       *int    `json:"sort"`
		ChangeNote string  `json:"change_note"`
	}
	_ = c.ShouldBindJSON(&body)
	contentChanged := false
	isStd := IsStandardDocType(doc.DocType)
	if !isStd {
		if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
			doc.Title = strings.TrimSpace(*body.Title)
		}
		if body.DocType != nil && *body.DocType != "" {
			doc.DocType = *body.DocType
		}
	}
	if body.ContentMD != nil && *body.ContentMD != doc.ContentMD {
		doc.ContentMD = *body.ContentMD
		contentChanged = true
	}
	if body.PinnedToAI != nil {
		doc.PinnedToAI = *body.PinnedToAI
	}
	if body.Sort != nil {
		doc.Sort = *body.Sort
	}
	doc.UpdatedByName = p.User.Nickname
	if contentChanged {
		doc.Version++
	}
	_ = h.db.Save(&doc).Error
	if contentChanged {
		note := strings.TrimSpace(body.ChangeNote)
		if note == "" {
			note = "更新文档内容"
		}
		_ = h.db.Create(&model.ProjectDocRevision{
			TenantID: p.User.TenantID, DocID: doc.ID, Version: doc.Version, Title: doc.Title,
			ContentMD: doc.ContentMD, ChangeNote: note, ChangedByName: p.User.Nickname,
		}).Error
	}
	httpx.OK(c, doc)
}

func (h *Handler) deleteDoc(c *gin.Context) {
	p := auth.MustPrincipal(c)
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	var doc model.ProjectDoc
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, docID).First(&doc).Error; err != nil {
		httpx.NotFound(c, "文档不存在")
		return
	}
	if IsStandardDocType(doc.DocType) {
		httpx.BadRequest(c, "默认 5 大标准全景文档章节不可删除，仅支持编辑或补充内容")
		return
	}
	_ = h.db.Where("tenant_id = ? AND doc_id = ?", p.User.TenantID, docID).Delete(&model.ProjectDocRevision{}).Error
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, docID).Delete(&model.ProjectDoc{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) listRevisions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	var items []model.ProjectDocRevision
	_ = h.db.Where("tenant_id = ? AND doc_id = ?", p.User.TenantID, docID).Order("version DESC, id DESC").Limit(30).Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) restoreRevision(c *gin.Context) {
	p := auth.MustPrincipal(c)
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	revID, _ := strconv.ParseUint(c.Param("revId"), 10, 64)
	var doc model.ProjectDoc
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, docID).First(&doc).Error; err != nil {
		httpx.NotFound(c, "文档不存在")
		return
	}
	var rev model.ProjectDocRevision
	if err := h.db.Where("tenant_id = ? AND doc_id = ? AND id = ?", p.User.TenantID, docID, revID).First(&rev).Error; err != nil {
		httpx.NotFound(c, "修订版本不存在")
		return
	}
	doc.Version++
	doc.Title = rev.Title
	doc.ContentMD = rev.ContentMD
	doc.UpdatedByName = p.User.Nickname
	_ = h.db.Save(&doc).Error
	_ = h.db.Create(&model.ProjectDocRevision{
		TenantID: p.User.TenantID, DocID: doc.ID, Version: doc.Version, Title: doc.Title,
		ContentMD: doc.ContentMD, ChangeNote: fmt.Sprintf("回滚至 v%d", rev.Version), ChangedByName: p.User.Nickname,
	}).Error
	httpx.OK(c, doc)
}

func (h *Handler) initTemplate(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	docs, epics, err := h.svc.InitStandardDocs(p.User.TenantID, pid, p.User.Nickname)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, gin.H{"docs": docs, "epics": epics})
}

func (h *Handler) aiBootstrapPRD(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if c.Query("sync") == "1" || h.jobs == nil {
		docs, err := h.svc.AIBootstrapPRD(p.User.TenantID, p.User.ID, p.User.Nickname, pid)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		h.audit.Record(c, "全景规划", "AI 生成全景 PRD", fmt.Sprintf("项目 #%d 由 AI 反推生成 %d 章节全景 PRD", pid, len(docs)), "")
		httpx.OK(c, gin.H{"items": docs})
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindAIBootstrapPRD,
		Title:         fmt.Sprintf("AI 逆向生成全景 PRD（项目 #%d）", pid),
		InitialMsg:    "正在扫描项目历史需求、开发规范与测试资料，调用大模型撰写 5 章节全景 PRD...",
		TargetPath:    fmt.Sprintf("/planning?project_id=%d", pid),
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("大模型正在分析项目现状并撰写 5 章节全景 PRD（通常需 30～90 秒）...")
		docs, err := h.svc.AIBootstrapPRD(tenantID, userID, userName, pid)
		if err != nil {
			return nil, err
		}
		return gin.H{"items": docs, "count": len(docs)}, nil
	})
	if err != nil {
		httpx.InternalError(c, "创建后台任务失败")
		return
	}
	h.audit.Record(c, "全景规划", "AI 生成全景 PRD", fmt.Sprintf("项目 #%d 已启动后台 AI 逆向生成 PRD 任务 #%d", pid, job.ID), "")
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func (h *Handler) syncFromReq(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	docID, _ := strconv.ParseUint(c.Param("docId"), 10, 64)
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.RequirementID == 0 {
		httpx.BadRequest(c, "请指定要同步的需求 ID")
		return
	}
	if c.Query("sync") == "1" || h.jobs == nil {
		doc, err := h.svc.SyncRequirementToDoc(p.User.TenantID, p.User.ID, p.User.Nickname, pid, docID, body.RequirementID)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		httpx.OK(c, doc)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	reqID := body.RequirementID
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindPRDSync,
		Title:         fmt.Sprintf("需求 #%d 交付反哺全景 PRD", reqID),
		InitialMsg:    fmt.Sprintf("正在将需求 #%d 的交付变更增量融合到全景 PRD...", reqID),
		TargetPath:    fmt.Sprintf("/planning?project_id=%d", pid),
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report(fmt.Sprintf("大模型正在把需求 #%d 的功能与规则合并进全景 PRD...", reqID))
		return h.svc.SyncRequirementToDoc(tenantID, userID, userName, pid, docID, reqID)
	})
	if err != nil {
		httpx.InternalError(c, "创建后台同步任务失败")
		return
	}
	httpx.OK(c, gin.H{"job": job, "async": true})
}

// ==================== Epics / Milestones ====================

func (h *Handler) listEpics(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.ProjectEpic
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("sort ASC, id ASC").Find(&items).Error
	h.svc.EnrichEpics(p.User.TenantID, pid, items)

	// Include lightweight requirements per epic for direct roadmap drill-down
	var reqs []model.Requirement
	_ = h.db.Select("id, project_id, epic_id, title, status, category, progress, billing_points, back_count").
		Where("tenant_id = ? AND project_id = ? AND status != ?", p.User.TenantID, pid, model.ReqStatusDeleted).
		Order("id ASC").Find(&reqs).Error
	reqsByEpic := map[uint64][]model.Requirement{}
	var unassigned []model.Requirement
	for _, r := range reqs {
		if r.EpicID > 0 {
			reqsByEpic[r.EpicID] = append(reqsByEpic[r.EpicID], r)
		} else {
			unassigned = append(unassigned, r)
		}
	}
	type epicWithReqs struct {
		model.ProjectEpic
		Requirements []model.Requirement `json:"requirements"`
	}
	out := make([]epicWithReqs, 0, len(items))
	for _, ep := range items {
		rs := reqsByEpic[ep.ID]
		if rs == nil {
			rs = []model.Requirement{}
		}
		out = append(out, epicWithReqs{ProjectEpic: ep, Requirements: rs})
	}
	if unassigned == nil {
		unassigned = []model.Requirement{}
	}
	httpx.OK(c, gin.H{"items": out, "unassigned_requirements": unassigned})
}

func (h *Handler) createEpic(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		DocID      uint64 `json:"doc_id"`
		Title      string `json:"title"`
		VersionTag string `json:"version_tag"`
		GoalMD     string `json:"goal_md"`
		Status     string `json:"status"`
		Priority   string `json:"priority"`
		TargetDate string `json:"target_date"`
		Sort       int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Title) == "" {
		httpx.BadRequest(c, "史诗/里程碑名称必填")
		return
	}
	if body.Status == "" {
		body.Status = "planning"
	}
	if body.Priority == "" {
		body.Priority = "P1"
	}
	ep := model.ProjectEpic{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		DocID:         body.DocID,
		Title:         strings.TrimSpace(body.Title),
		VersionTag:    strings.TrimSpace(body.VersionTag),
		GoalMD:        strings.TrimSpace(body.GoalMD),
		Status:        body.Status,
		Priority:      body.Priority,
		TargetDate:    strings.TrimSpace(body.TargetDate),
		Sort:          body.Sort,
		CreatedByName: p.User.Nickname,
	}
	if err := h.db.Create(&ep).Error; err != nil {
		httpx.InternalError(c, "创建史诗失败")
		return
	}
	h.audit.Record(c, "全景规划", "新建史诗", fmt.Sprintf("项目 #%d 新建史诗「%s」(%s)", pid, ep.Title, ep.VersionTag), "")
	httpx.OK(c, ep)
}

func (h *Handler) updateEpic(c *gin.Context) {
	p := auth.MustPrincipal(c)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	var ep model.ProjectEpic
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, epicID).First(&ep).Error; err != nil {
		httpx.NotFound(c, "史诗不存在")
		return
	}
	var body struct {
		DocID      *uint64 `json:"doc_id"`
		Title      *string `json:"title"`
		VersionTag *string `json:"version_tag"`
		GoalMD     *string `json:"goal_md"`
		Status     *string `json:"status"`
		Priority   *string `json:"priority"`
		TargetDate *string `json:"target_date"`
		Sort       *int    `json:"sort"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.DocID != nil {
		ep.DocID = *body.DocID
	}
	if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
		ep.Title = strings.TrimSpace(*body.Title)
	}
	if body.VersionTag != nil {
		ep.VersionTag = strings.TrimSpace(*body.VersionTag)
	}
	if body.GoalMD != nil {
		ep.GoalMD = strings.TrimSpace(*body.GoalMD)
	}
	if body.Status != nil && *body.Status != "" {
		ep.Status = *body.Status
	}
	if body.Priority != nil && *body.Priority != "" {
		ep.Priority = *body.Priority
	}
	if body.TargetDate != nil {
		ep.TargetDate = strings.TrimSpace(*body.TargetDate)
	}
	if body.Sort != nil {
		ep.Sort = *body.Sort
	}
	_ = h.db.Save(&ep).Error
	httpx.OK(c, ep)
}

func (h *Handler) deleteEpic(c *gin.Context) {
	p := auth.MustPrincipal(c)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	_ = h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND epic_id = ?", p.User.TenantID, epicID).Update("epic_id", 0).Error
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, epicID).Delete(&model.ProjectEpic{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) assignEpicReqs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	var body struct {
		RequirementIDs []uint64 `json:"requirement_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.RequirementIDs) == 0 {
		httpx.BadRequest(c, "请选择要归属的需求")
		return
	}
	if epicID > 0 {
		var ep model.ProjectEpic
		if err := h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, epicID).First(&ep).Error; err != nil {
			httpx.NotFound(c, "史诗不存在")
			return
		}
	}
	res := h.db.Model(&model.Requirement{}).
		Where("tenant_id = ? AND project_id = ? AND id IN ? AND status != ?", p.User.TenantID, pid, body.RequirementIDs, model.ReqStatusDeleted).
		Update("epic_id", epicID)
	if res.Error != nil {
		httpx.InternalError(c, "更新需求史诗归属失败")
		return
	}
	h.audit.Record(c, "全景规划", "归属史诗需求", fmt.Sprintf("项目 #%d 将 %d 条需求归属至史诗 #%d", pid, res.RowsAffected, epicID), "")
	httpx.OK(c, gin.H{"updated": res.RowsAffected, "epic_id": epicID})
}

func (h *Handler) aiDecompose(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		DocID       uint64 `json:"doc_id"`
		EpicID      uint64 `json:"epic_id"`
		ExtraPrompt string `json:"extra_prompt"`
	}
	_ = c.ShouldBindJSON(&body)
	if c.Query("sync") == "1" || h.jobs == nil {
		res, err := h.svc.AIDecompose(p.User.TenantID, p.User.ID, p.User.Nickname, pid, body.DocID, body.EpicID, body.ExtraPrompt)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		httpx.OK(c, res)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	docID, epicID, extra := body.DocID, body.EpicID, body.ExtraPrompt
	title := fmt.Sprintf("AI 拆解史诗需求（项目 #%d）", pid)
	if epicID > 0 {
		var ep model.ProjectEpic
		if h.db.Select("title, version_tag").First(&ep, epicID).Error == nil && ep.Title != "" {
			title = fmt.Sprintf("AI 拆解：%s %s", ep.VersionTag, ep.Title)
		}
	} else if docID > 0 {
		var d model.ProjectDoc
		if h.db.Select("title").First(&d, docID).Error == nil && d.Title != "" {
			title = fmt.Sprintf("AI 拆解：%s", d.Title)
		}
	}
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindAIDecompose,
		Title:         strings.TrimSpace(title),
		InitialMsg:    "正在读取项目全景 PRD 与已有需求，准备调用大模型拆解原子需求与依赖链...",
		TargetPath:    fmt.Sprintf("/planning?project_id=%d", pid),
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("大模型正在后台深度拆解子需求并规划 DAG 前置依赖链（通常需 30～90 秒，可安全关闭弹窗或切换页面）...")
		res, err := h.svc.AIDecompose(tenantID, userID, userName, pid, docID, epicID, extra)
		if err != nil {
			return nil, err
		}
		return gin.H{
			"doc_id":         docID,
			"epic_id":        epicID,
			"suggested_epic": res.SuggestedEpic,
			"requirements":   res.Requirements,
		}, nil
	})
	if err != nil {
		httpx.InternalError(c, "创建后台拆解任务失败")
		return
	}
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func (h *Handler) batchCommit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body BatchCommitReq
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	body.ProjectID = pid
	res, err := h.svc.BatchCommitDecomposed(p.User.TenantID, p.User.ID, p.User.Nickname, body)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "全景规划", "批量入库拆解需求", fmt.Sprintf("项目 #%d 批量入库 %v 条子需求（前置依赖 %v 条）", pid, res["count"], res["prereq_links"]), "")
	httpx.OK(c, res)
}

func (h *Handler) getEpicReleaseNote(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	res, err := h.svc.BuildEpicReleaseNote(p.User.TenantID, pid, epicID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, res)
}

func (h *Handler) aiPolishReleaseNote(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	var body struct {
		DraftMD  string `json:"draft_md"`
		Audience string `json:"audience"`
	}
	_ = c.ShouldBindJSON(&body)
	if h.jobs == nil {
		res, err := h.svc.PolishReleaseNoteWithAI(p.User.TenantID, p.User.ID, pid, epicID, body.DraftMD, body.Audience)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		httpx.OK(c, res)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	draftMD, audience := body.DraftMD, body.Audience
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindReleaseNotePolish,
		Title:         fmt.Sprintf("AI 润色版本发布说明（史诗 #%d）", epicID),
		InitialMsg:    "正在由大模型润色结构化 Release Note，提炼版本亮点与上线清单...",
		TargetPath:    fmt.Sprintf("/planning?project_id=%d", pid),
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("大模型正在生成面向干系人的正式 Release Note（通常需 15～40 秒）...")
		return h.svc.PolishReleaseNoteWithAI(tenantID, userID, pid, epicID, draftMD, audience)
	})
	if err != nil {
		httpx.InternalError(c, "创建 AI 润色任务失败")
		return
	}
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func (h *Handler) publishEpicRelease(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	epicID, _ := strconv.ParseUint(c.Param("epicId"), 10, 64)
	var body PublishEpicReleaseReq
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	res, err := h.svc.PublishEpicRelease(p.User.TenantID, p.User.ID, p.User.Nickname, pid, epicID, body)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "全景规划", "史诗版本发布", fmt.Sprintf("项目 #%d 史诗 #%d 发布版本 %s（环境 #%d）", pid, epicID, body.VersionTag, body.EnvID), "")
	httpx.OK(c, res)
}

func (h *Handler) smartMergeChatToPRD(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		ChatID    uint64 `json:"chat_id"`
		ContentMD string `json:"content_md"`
		ChatTitle string `json:"chat_title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.ChatID == 0 && strings.TrimSpace(body.ContentMD) == "") {
		httpx.BadRequest(c, "请提供会话 ID 或待沉淀内容")
		return
	}
	// Fast pre-check so we immediately tell the user if the project has no PRD chapters yet
	var docCount int64
	h.db.Model(&model.ProjectDoc{}).
		Where("tenant_id = ? AND project_id = ? AND doc_type != ?", p.User.TenantID, pid, "release_note").
		Count(&docCount)
	if docCount == 0 {
		httpx.BadRequest(c, "该项目尚未创建全景 PRD 章节，请先在项目全景文档中创建章节后再进行沉淀")
		return
	}
	if body.ChatID > 0 {
		if _, resolvedTitle, msgCnt, err := h.svc.BuildFullChatTranscript(p.User.TenantID, body.ChatID); err != nil {
			httpx.BadRequest(c, err.Error())
			return
		} else {
			if strings.TrimSpace(body.ChatTitle) == "" {
				body.ChatTitle = resolvedTitle
			}
			_ = msgCnt
		}
	}
	if h.jobs == nil {
		res, err := h.svc.PlanSmartMergeFromChat(p.User.TenantID, p.User.ID, pid, body.ChatID, body.ContentMD, body.ChatTitle, nil)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		httpx.OK(c, res)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	chatID, contentMD, chatTitle := body.ChatID, body.ContentMD, body.ChatTitle
	title := fmt.Sprintf("AI 全量总结融合全景 PRD（项目 #%d）", pid)
	if strings.TrimSpace(chatTitle) != "" {
		title = fmt.Sprintf("全量沉淀「%s」至全景 PRD", chatTitle)
	}
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindPRDSmartMerge,
		Title:         title,
		InitialMsg:    fmt.Sprintf("正在全量读取本场会话完整记录，并比对项目现有 %d 个全景 PRD 章节...", docCount),
		TargetPath:    "/smart-chat",
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report(fmt.Sprintf("正在对整场对话做全量提炼与分章融合（项目共 %d 个 PRD 章节）...", docCount))
		return h.svc.PlanSmartMergeFromChat(tenantID, userID, pid, chatID, contentMD, chatTitle, report)
	})
	if err != nil {
		httpx.InternalError(c, "创建智能融合后台任务失败")
		return
	}
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func (h *Handler) applySmartMergePRD(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		ChatTitle string                `json:"chat_title"`
		Items     []ApplySmartMergeItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Items) == 0 {
		httpx.BadRequest(c, "请至少选择一个要写入的章节")
		return
	}
	updated, err := h.svc.ApplySmartMergeUpdates(p.User.TenantID, p.User.Nickname, pid, body.ChatTitle, body.Items)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	titles := make([]string, 0, len(updated))
	for _, d := range updated {
		titles = append(titles, fmt.Sprintf("%s(v%d)", d.Title, d.Version))
	}
	h.audit.Record(c, "全景规划", "智能会话融合更新PRD", fmt.Sprintf("项目 #%d 自动融合更新 %d 个章节：%s", pid, len(updated), strings.Join(titles, "、")), "")
	httpx.OK(c, gin.H{"updated_count": len(updated), "docs": updated})
}

func (h *Handler) importDocToPRD(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		httpx.BadRequest(c, "请上传 .md、.docx、.doc 或 .txt 文档文件")
		return
	}
	if fh.Size > 15*1024*1024 {
		httpx.BadRequest(c, "单个导入文档大小不能超过 15MB")
		return
	}
	f, err := fh.Open()
	if err != nil {
		httpx.BadRequest(c, "读取上传文件失败")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 15*1024*1024+1))
	if err != nil {
		httpx.BadRequest(c, "读取上传文件内容失败")
		return
	}
	docText, err := ExtractImportedDocumentText(fh.Filename, raw)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	mode := strings.TrimSpace(c.PostForm("mode"))
	if mode != "overwrite" {
		mode = "merge"
	}
	filename := fh.Filename

	if h.jobs == nil {
		res, err := h.svc.ImportDocumentToPRD(p.User.TenantID, p.User.ID, p.User.Nickname, pid, filename, docText, mode, nil)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		h.audit.Record(c, "全景规划", "导入文档补充PRD", fmt.Sprintf("项目 #%d 导入「%s」完成", pid, filename), "")
		httpx.OK(c, res)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindPRDImportDoc,
		Title:         fmt.Sprintf("导入文档「%s」解析补充全景 PRD", filename),
		InitialMsg:    fmt.Sprintf("已提取文档正文（%d 字），正在归类并补充至 5 大标准全景 PRD 章节...", len([]rune(docText))),
		TargetPath:    fmt.Sprintf("/planning?project_id=%d", pid),
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		return h.svc.ImportDocumentToPRD(tenantID, userID, userName, pid, filename, docText, mode, report)
	})
	if err != nil {
		httpx.InternalError(c, "创建文档导入后台任务失败")
		return
	}
	h.audit.Record(c, "全景规划", "导入文档补充PRD", fmt.Sprintf("项目 #%d 启动导入「%s」任务 #%d", pid, filename, job.ID), "")
	httpx.OK(c, gin.H{"job": job, "async": true, "extracted_chars": len([]rune(docText))})
}
