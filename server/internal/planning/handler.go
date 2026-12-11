package planning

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
	// Project Panorama PRD Docs & Revisions
	api.GET("/projects/:id/docs", h.listDocs)
	api.POST("/projects/:id/docs", h.createDoc)
	api.PUT("/projects/:id/docs/:docId", h.updateDoc)
	api.DELETE("/projects/:id/docs/:docId", h.deleteDoc)
	api.GET("/projects/:id/docs/:docId/revisions", h.listRevisions)
	api.POST("/projects/:id/docs/:docId/revisions/:revId/restore", h.restoreRevision)
	api.POST("/projects/:id/docs/init-template", h.initTemplate)
	api.POST("/projects/:id/docs/ai-bootstrap", h.aiBootstrapPRD)
	api.POST("/projects/:id/docs/:docId/sync-from-req", h.syncFromReq)

	// Project Epics / Milestones & AI Decompose
	api.GET("/projects/:id/epics", h.listEpics)
	api.POST("/projects/:id/epics", h.createEpic)
	api.PUT("/projects/:id/epics/:epicId", h.updateEpic)
	api.DELETE("/projects/:id/epics/:epicId", h.deleteEpic)
	api.POST("/projects/:id/epics/:epicId/assign", h.assignEpicReqs)
	api.POST("/projects/:id/epics/ai-decompose", h.aiDecompose)
	api.POST("/projects/:id/epics/batch-commit", h.batchCommit)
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
	if body.DocType == "" {
		body.DocType = "prd"
	}
	pinned := true
	if body.PinnedToAI != nil {
		pinned = *body.PinnedToAI
	}
	doc := model.ProjectDoc{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		Title:         strings.TrimSpace(body.Title),
		DocType:       body.DocType,
		ContentMD:     body.ContentMD,
		Version:       1,
		PinnedToAI:    pinned,
		Sort:          body.Sort,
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
	if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
		doc.Title = strings.TrimSpace(*body.Title)
	}
	if body.DocType != nil && *body.DocType != "" {
		doc.DocType = *body.DocType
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
	docs, err := h.svc.AIBootstrapPRD(p.User.TenantID, p.User.ID, p.User.Nickname, pid)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "全景规划", "AI 生成全景 PRD", fmt.Sprintf("项目 #%d 由 AI 反推生成 %d 章节全景 PRD", pid, len(docs)), "")
	httpx.OK(c, gin.H{"items": docs})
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
	doc, err := h.svc.SyncRequirementToDoc(p.User.TenantID, p.User.ID, p.User.Nickname, pid, docID, body.RequirementID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, doc)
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
	res, err := h.svc.AIDecompose(p.User.TenantID, p.User.ID, p.User.Nickname, pid, body.DocID, body.EpicID, body.ExtraPrompt)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, res)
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
