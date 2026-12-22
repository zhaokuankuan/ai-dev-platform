package requirement

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Handler struct {
	db                 *gorm.DB
	cfg                *config.Config
	authSvc            *auth.Service
	svc                *Service
	audit              *auth.AuditLogger
	OnRequirementReady      func(tenantID, userID uint64, userName string, reqID uint64)
	OnRequirementReadyForce func(tenantID, userID uint64, userName string, reqID uint64, force bool)
	OnEnterTesting          func(tenantID, userID uint64, userName string, reqID uint64, reason string)
	OnPrepareRelease        func(tenantID, userID uint64, userName string, projectID, reqID uint64) (map[string]any, error)
	OnWorkflowSlotFreed     func(tenantID, projectID uint64)
	OnWorkflowRunsCompleted func(runs []model.WorkflowRun)
	OnRequirementAborted    func(tenantID, reqID uint64, reason string)
	OnAutoCommit        func(tenantID, userID uint64, userName string, projectID, reqID uint64, message string, push bool, mergeTo string) (map[string]any, error)
	OnCompleted         func(tenantID, userID uint64, userName string, projectID, reqID uint64)
	OnSyncPRD           func(tenantID, userID uint64, userName string, projectID, reqID uint64)
	OnPromoteQACases    func(tenantID, projectID, reqID uint64, addToSmoke bool) (int64, error)
	OnGenQACases        func(tenantID, userID uint64, userName string, projectID, reqID uint64)
	OnPrereqSatisfied   func(tenantID, userID uint64, userName string, projectID, completedReqID uint64)
	IsAgentOnline       func(agentID string) bool
}

func NewHandler(db *gorm.DB, cfg *config.Config, authSvc *auth.Service, audit *auth.AuditLogger) *Handler {
	return &Handler{
		db:      db,
		cfg:     cfg,
		authSvc: authSvc,
		svc:     NewService(db, authSvc),
		audit:   audit,
	}
}

func (h *Handler) Service() *Service {
	return h.svc
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/requirements", h.List)
	rg.GET("/requirements/export", h.ExportCSV)
	rg.POST("/requirements", h.Create)
	rg.GET("/requirements/:id", h.Detail)
	rg.PUT("/requirements/:id", h.Update)
	rg.DELETE("/requirements/:id", h.Delete)
	rg.POST("/requirements/:id/restore", h.Restore)

	// State transitions
	rg.POST("/requirements/:id/submit", h.SubmitDraft)
	rg.POST("/requirements/:id/withdraw", h.WithdrawToDraft)
	rg.POST("/requirements/:id/review-pass", h.ReviewPass)
	rg.POST("/requirements/:id/review-reject", h.ReviewReject)
	rg.POST("/requirements/:id/review-back", h.ReviewBack)
	rg.POST("/requirements/:id/resubmit", h.Resubmit)
	rg.POST("/requirements/:id/start-dev", h.StartDev)
	rg.POST("/requirements/:id/reject", h.RejectDev)
	rg.POST("/requirements/:id/dev-back", h.DevBack)
	rg.POST("/requirements/:id/progress", h.UpdateProgress)
	rg.POST("/requirements/:id/release", h.Release)
	rg.POST("/requirements/:id/test-confirm", h.TestConfirm)
	rg.POST("/requirements/:id/test-back", h.TestBack)
	rg.POST("/requirements/:id/done-back", h.DoneBack)
	rg.PUT("/requirements/:id/remark", h.UpdateRemark)
	rg.PUT("/requirements/:id/assignees", h.UpdateAssignees)

	// Batch operations
	rg.POST("/requirements/batch-start-dev", h.BatchStartDev)
	rg.POST("/requirements/batch-release", h.BatchRelease)

	// Modules, Supplements, Prereqs, Logs
	rg.POST("/requirements/:id/modules", h.SplitModules)
	rg.PUT("/modules/:mid", h.UpdateModule)
	rg.DELETE("/modules/:mid", h.DeleteModule)
	rg.POST("/modules/:mid/progress", h.UpdateModuleProgress)
	rg.POST("/requirements/:id/supplements", h.AddSupplement)
	rg.PUT("/requirements/:id/prereqs", h.SetPrereqs)
	rg.GET("/requirements/:id/logs", h.ListLogs)

	// Personal Tags
	rg.GET("/requirement-tags", h.ListTags)
	rg.POST("/requirement-tags", h.CreateTag)
	rg.PUT("/requirement-tags/:tid", h.UpdateTag)
	rg.DELETE("/requirement-tags/:tid", h.DeleteTag)
	rg.PUT("/requirements/:id/tags", h.SetRequirementTags)

	// Attachments
	rg.POST("/attachments/upload", h.UploadAttachment)
	rg.GET("/requirements/:id/attachments", h.ListAttachments)
	rg.GET("/requirements/:id/attachments/bundle", h.BundleAttachments)
	rg.GET("/files/:fileKey", h.ServeFile)
}

func (h *Handler) List(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		httpx.InternalError(c, "查询项目范围失败")
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}

	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ?", p.User.TenantID)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{"items": []any{}, "total": 0, "page": page, "page_size": pageSize})
			return
		}
		q = q.Where("project_id IN ?", ids)
	}

	if pidStr := c.Query("project_id"); pidStr != "" {
		if pid, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pid > 0 {
			q = q.Where("project_id = ?", pid)
		}
	}
	if epicStr := c.Query("epic_id"); epicStr != "" {
		if eid, err := strconv.ParseUint(epicStr, 10, 64); err == nil && eid > 0 {
			q = q.Where("epic_id = ?", eid)
		}
	}
	if faStr := c.Query("func_area_id"); faStr != "" {
		if fid, err := strconv.ParseUint(faStr, 10, 64); err == nil {
			q = q.Where("func_area_id = ?", fid)
		}
	}
	if repoStr := strings.TrimSpace(c.Query("repo_id")); repoStr != "" {
		if rid, err := strconv.ParseUint(repoStr, 10, 64); err == nil && rid > 0 {
			q = q.Where("repo_ids_json LIKE ? OR repo_ids_json LIKE ? OR repo_ids_json LIKE ? OR repo_ids_json = ?",
				fmt.Sprintf("%%,%d,%%", rid),
				fmt.Sprintf("[%d,%%", rid),
				fmt.Sprintf("%%,%d]", rid),
				fmt.Sprintf("[%d]", rid),
			)
		}
	}
	if statusesStr := strings.TrimSpace(c.Query("statuses")); statusesStr != "" {
		var sts []int
		for _, part := range strings.Split(statusesStr, ",") {
			if st, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				sts = append(sts, st)
			}
		}
		if len(sts) > 0 {
			q = q.Where("status IN ?", sts)
		}
	} else if c.Query("include_deleted") != "1" {
		q = q.Where("status != ?", model.ReqStatusDeleted)
	}

	if catStr := c.Query("category"); catStr != "" {
		if cat, err := strconv.Atoi(catStr); err == nil {
			q = q.Where("category = ?", cat)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		if numID, err := strconv.ParseUint(strings.TrimPrefix(kw, "#"), 10, 64); err == nil && numID > 0 {
			q = q.Where("id = ? OR title LIKE ? OR body_md LIKE ?", numID, like, like)
		} else {
			q = q.Where("title LIKE ? OR body_md LIKE ?", like, like)
		}
	}
	if minBackStr := c.Query("min_back_count"); minBackStr != "" {
		if mb, err := strconv.Atoi(minBackStr); err == nil && mb > 0 {
			q = q.Where("back_count >= ?", mb)
		}
	}
	if tagIDStr := c.Query("tag_id"); tagIDStr != "" {
		if tid, err := strconv.ParseUint(tagIDStr, 10, 64); err == nil && tid > 0 {
			var reqIDs []uint64
			h.db.Model(&model.RequirementTagLink{}).Where("user_id = ? AND tag_id = ?", p.User.ID, tid).Pluck("requirement_id", &reqIDs)
			if len(reqIDs) == 0 {
				httpx.OK(c, gin.H{"items": []any{}, "total": 0, "page": page, "page_size": pageSize})
				return
			}
			q = q.Where("id IN ?", reqIDs)
		}
	}

	var total int64
	q.Count(&total)

	order := "id DESC"
	if sortBy := c.Query("sort_by"); sortBy != "" {
		dir := "DESC"
		if strings.EqualFold(c.Query("sort_dir"), "asc") {
			dir = "ASC"
		}
		allowed := map[string]string{
			"id":             "id",
			"billing_points": "billing_points",
			"back_count":     "back_count",
			"progress":       "progress",
			"created_at":     "created_at",
			"updated_at":     "updated_at",
			"submitted_at":   "submitted_at",
			"dev_started_at": "dev_started_at",
		}
		if col, ok := allowed[sortBy]; ok {
			order = fmt.Sprintf("%s %s, id DESC", col, dir)
		}
	}

	var reqs []model.Requirement
	_ = q.Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&reqs).Error
	httpx.OK(c, gin.H{
		"items":     h.enrichRequirements(p, reqs),
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (h *Handler) Create(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		ProjectID         uint64   `json:"project_id"`
		Title             string   `json:"title"`
		BodyMD            string   `json:"body_md"`
		Category          int      `json:"category"`
		ExecMode          int      `json:"exec_mode"`
		EpicID            uint64   `json:"epic_id"`
		RepoIDs           []uint64 `json:"repo_ids"`
		FeatureCategoryID uint64   `json:"feature_category_id"`
		FuncAreaID        uint64   `json:"func_area_id"`
		BillingPoints     float64  `json:"billing_points"`
		EstimatedDays     float64  `json:"estimated_days"`
		SaveAsDraft       bool     `json:"save_as_draft"`
		PrereqIDs         []uint64 `json:"prereq_ids"`
		AttachmentIDs     []uint64 `json:"attachment_ids"`
		TagNames          []string `json:"tag_names"`
		Modules           []struct {
			Name          string  `json:"name"`
			Description   string  `json:"description"`
			BillingPoints float64 `json:"billing_points"`
			EstimatedDays float64 `json:"estimated_days"`
		} `json:"modules"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	if req.ProjectID == 0 {
		httpx.BadRequest(c, "请选择所属项目")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqCreate) {
		httpx.Forbidden(c, "您在该项目没有录入需求权限")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, req.ProjectID).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	if proj.Status == model.ProjectStatusArchived {
		httpx.BadRequest(c, "已归档项目不可录入新需求")
		return
	}

	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.BodyMD)
	if title == "" {
		if body == "" {
			httpx.BadRequest(c, "需求标题和正文不能同时为空")
			return
		}
		firstLine := strings.Split(body, "\n")[0]
		runes := []rune(strings.TrimSpace(firstLine))
		if len(runes) > 60 {
			runes = runes[:60]
		}
		title = string(runes)
	}
	cat := req.Category
	if cat == 0 {
		cat = model.ReqCatFeature
	}

	now := time.Now()
	status := InitialSubmittedStatus(&proj, cat)
	var submittedAt *time.Time
	action := "submit"
	if req.SaveAsDraft {
		status = model.ReqStatusDraft
		action = "draft_save"
	} else {
		submittedAt = &now
	}

	repoIDsJSON := ""
	if len(req.RepoIDs) > 0 {
		if b, err := json.Marshal(req.RepoIDs); err == nil {
			repoIDsJSON = string(b)
		}
	}
	item := model.Requirement{
		TenantID:          p.User.TenantID,
		ProjectID:         req.ProjectID,
		Title:             title,
		BodyMD:            body,
		Category:          cat,
		Status:            status,
		ExecMode:          req.ExecMode,
		EpicID:            req.EpicID,
		RepoIDsJSON:       repoIDsJSON,
		RepoIDs:           req.RepoIDs,
		FeatureCategoryID: req.FeatureCategoryID,
		FuncAreaID:        req.FuncAreaID,
		BillingPoints:     req.BillingPoints,
		EstimatedDays:     req.EstimatedDays,
		CreatedBy:         p.User.ID,
		StatusChangedAt:   now,
		SubmittedAt:       submittedAt,
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		if len(req.Modules) > 0 {
			for idx, m := range req.Modules {
				if strings.TrimSpace(m.Name) == "" {
					continue
				}
				if err := tx.Create(&model.RequirementModule{
					TenantID:      p.User.TenantID,
					RequirementID: item.ID,
					Name:          strings.TrimSpace(m.Name),
					Description:   strings.TrimSpace(m.Description),
					Sort:          idx + 1,
					BillingPoints: m.BillingPoints,
					EstimatedDays: m.EstimatedDays,
				}).Error; err != nil {
					return err
				}
			}
			_, _ = h.svc.RecalcRequirementFromModules(tx, &item)
		}
		if len(req.AttachmentIDs) > 0 {
			_ = tx.Model(&model.RequirementAttachment{}).
				Where("tenant_id = ? AND id IN ? AND uploaded_by = ? AND requirement_id = 0", p.User.TenantID, req.AttachmentIDs, p.User.ID).
				Updates(map[string]any{"requirement_id": item.ID, "kind": model.AttachKindRequirement}).Error
		}
		return h.svc.AppendLog(tx, &item, action, 0, status, "", p)
	})
	if err != nil {
		httpx.InternalError(c, "创建需求失败: "+err.Error())
		return
	}

	if len(req.PrereqIDs) > 0 {
		if err := h.svc.SetPrereqs(p.User.TenantID, req.ProjectID, item.ID, req.PrereqIDs); err != nil {
			httpx.BadRequest(c, "需求已创建，但前置需求设置失败："+err.Error())
			return
		}
	}
	if len(req.TagNames) > 0 {
		_ = h.applyTagNames(p, item.ID, req.TagNames)
	}

	h.audit.Record(c, "需求管理", "录入需求", fmt.Sprintf("项目 #%d 录入需求 #%d「%s」", proj.ID, item.ID, item.Title), "")
	if item.Status == model.ReqStatusDevPending && h.OnRequirementReady != nil {
		h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, item.ID)
		_ = h.db.First(&item, item.ID).Error
	}
	httpx.OK(c, item)
}

func (h *Handler) Detail(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if !h.authSvc.HasAnyProjectPerm(p, req.ProjectID, auth.PermReqView, auth.PermDevView) {
		httpx.Forbidden(c, "无权查看该需求")
		return
	}

	modules := make([]model.RequirementModule, 0)
	_ = h.db.Where("requirement_id = ?", req.ID).Order("sort ASC, id ASC").Find(&modules).Error
	for i := range modules {
		modules[i].DependsOn = auth.DecodeUint64Slice(modules[i].DependsOnJSON)
	}

	supplements := make([]model.RequirementSupplement, 0)
	_ = h.db.Where("requirement_id = ?", req.ID).Order("id ASC").Find(&supplements).Error

	logs := make([]model.RequirementLog, 0)
	_ = h.db.Where("requirement_id = ?", req.ID).Order("created_at ASC, id ASC").Find(&logs).Error

	attachments := make([]model.RequirementAttachment, 0)
	_ = h.db.Where("requirement_id = ?", req.ID).Order("id ASC").Find(&attachments).Error

	var prereqLinks []model.RequirementPrereq
	_ = h.db.Where("requirement_id = ?", req.ID).Find(&prereqLinks).Error
	prereqIDs := make([]uint64, 0, len(prereqLinks))
	for _, l := range prereqLinks {
		prereqIDs = append(prereqIDs, l.PrereqID)
	}
	prereqReqs := make([]model.Requirement, 0)
	if len(prereqIDs) > 0 {
		_ = h.db.Select("id, title, status, progress").Where("id IN ?", prereqIDs).Find(&prereqReqs).Error
	}
	unmetPrereqs := make([]model.Requirement, 0)
	for _, pr := range prereqReqs {
		if !model.IsPrereqSatisfiedStatus(pr.Status) {
			unmetPrereqs = append(unmetPrereqs, pr)
		}
	}

	var downstreamLinks []model.RequirementPrereq
	_ = h.db.Where("prereq_id = ?", req.ID).Find(&downstreamLinks).Error
	downstreamIDs := make([]uint64, 0, len(downstreamLinks))
	for _, l := range downstreamLinks {
		downstreamIDs = append(downstreamIDs, l.RequirementID)
	}
	downstreamReqs := make([]model.Requirement, 0)
	if len(downstreamIDs) > 0 {
		_ = h.db.Select("id, title, status, progress").Where("id IN ? AND status != ?", downstreamIDs, model.ReqStatusDeleted).Find(&downstreamReqs).Error
	}

	enriched := h.enrichRequirements(p, []model.Requirement{*req})
	var proj model.Project
	_ = h.db.First(&proj, req.ProjectID).Error
	type detailProject struct {
		model.Project
		PreferredAgentName       string `json:"preferred_agent_name"`
		PreferredAgentOnline     bool   `json:"preferred_agent_online"`
		PreferredAgentShared     bool   `json:"preferred_agent_shared"`
		PreferredAgentPublicHost string `json:"preferred_agent_public_host"`
		TestAgentName            string `json:"test_agent_name"`
		TestAgentOnline          bool   `json:"test_agent_online"`
	}
	dProj := detailProject{Project: proj}
	lookupNode := func(aid string) (name string, online bool, shared bool, pubHost string) {
		aid = strings.TrimSpace(aid)
		if aid == "" {
			return "", false, false, ""
		}
		var an model.AgentNode
		if h.db.Select("agent_id, name, hostname, online, is_shared, public_host").
			Where("tenant_id = ? AND agent_id = ?", p.User.TenantID, aid).First(&an).Error == nil {
			lbl := strings.TrimSpace(an.Name)
			if lbl == "" {
				lbl = strings.TrimSpace(an.Hostname)
			}
			if lbl == "" {
				lbl = an.AgentID
			}
			on := an.Online
			if h.IsAgentOnline != nil {
				on = h.IsAgentOnline(aid)
			}
			return lbl, on, an.IsShared, strings.TrimSpace(an.PublicHost)
		}
		return aid, false, false, ""
	}
	if strings.TrimSpace(proj.PreferredAgentID) != "" {
		dProj.PreferredAgentName, dProj.PreferredAgentOnline, dProj.PreferredAgentShared, dProj.PreferredAgentPublicHost = lookupNode(proj.PreferredAgentID)
	}
	effectiveTestAgent := strings.TrimSpace(proj.TestAgentID)
	if effectiveTestAgent == "" {
		effectiveTestAgent = strings.TrimSpace(proj.PreferredAgentID)
	}
	if effectiveTestAgent != "" {
		dProj.TestAgentName, dProj.TestAgentOnline, _, _ = lookupNode(effectiveTestAgent)
		if !dProj.TestAgentOnline && (dProj.TestStatus == "healthy" || dProj.TestStatus == "starting") {
			dProj.TestStatus = "offline"
			dProj.TestStatusMsg = fmt.Sprintf("测试承载节点「%s」当前离线，服务不可达", dProj.TestAgentName)
		}
	}

	testReports := make([]model.RequirementTestReport, 0)
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, req.ID).Order("id DESC").Limit(10).Find(&testReports).Error
	for i := range testReports {
		if testReports[i].ChecksJSON != "" {
			_ = json.Unmarshal([]byte(testReports[i].ChecksJSON), &testReports[i].Checks)
		}
		if testReports[i].Checks == nil {
			testReports[i].Checks = []model.TestCheckItem{}
		}
		if testReports[i].ScreenshotsJSON != "" {
			_ = json.Unmarshal([]byte(testReports[i].ScreenshotsJSON), &testReports[i].Screenshots)
		}
		if testReports[i].Screenshots == nil {
			testReports[i].Screenshots = []string{}
		}
	}

	var totalQACases, pendingQACases int64
	_ = h.db.Model(&model.TestCase{}).Where("tenant_id = ? AND project_id = ? AND source_req_id = ?", p.User.TenantID, req.ProjectID, req.ID).Count(&totalQACases).Error
	_ = h.db.Model(&model.TestCase{}).Where("tenant_id = ? AND project_id = ? AND source_req_id = ? AND review_status = ?", p.User.TenantID, req.ProjectID, req.ID, "pending").Count(&pendingQACases).Error

	httpx.OK(c, gin.H{
		"requirement":           enriched[0],
		"project":               dProj,
		"modules":               modules,
		"supplements":           supplements,
		"history":               logs,
		"attachments":           attachments,
		"test_reports":          testReports,
		"prereqs":               prereqReqs,
		"unmet_prereqs":         unmetPrereqs,
		"downstream_reqs":       downstreamReqs,
		"total_qa_case_count":   totalQACases,
		"pending_qa_case_count": pendingQACases,
		"can_review":            h.svc.CanReviewRequirement(p, req),
		"can_test_confirm":      req.CreatedBy == p.User.ID || h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqTestConfirm),
	})
}

func (h *Handler) Update(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.AILocked {
		httpx.Forbidden(c, "本需求已处于 AI 开发锁定状态，请先退回开发待审或通过「补充信息」追加说明")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqEdit) {
		httpx.Forbidden(c, "无权编辑此需求")
		return
	}
	if req.Status == model.ReqStatusCompleted || req.Status == model.ReqStatusDeleted {
		httpx.BadRequest(c, "已完成或已删除的需求不可编辑")
		return
	}

	var body struct {
		Title             *string  `json:"title"`
		BodyMD            *string  `json:"body_md"`
		Category          *int     `json:"category"`
		ExecMode          *int     `json:"exec_mode"`
		EpicID            *uint64  `json:"epic_id"`
		RepoIDs           []uint64 `json:"repo_ids"`
		FeatureCategoryID *uint64  `json:"feature_category_id"`
		FuncAreaID        *uint64  `json:"func_area_id"`
		BillingPoints     *float64 `json:"billing_points"`
		EstimatedDays     *float64 `json:"estimated_days"`
		AttachmentIDs     []uint64 `json:"attachment_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
		req.Title = strings.TrimSpace(*body.Title)
	}
	if body.BodyMD != nil {
		req.BodyMD = strings.TrimSpace(*body.BodyMD)
	}
	if body.Category != nil {
		req.Category = *body.Category
	}
	if body.ExecMode != nil {
		req.ExecMode = *body.ExecMode
	}
	if body.EpicID != nil {
		req.EpicID = *body.EpicID
	}
	if body.RepoIDs != nil {
		if len(body.RepoIDs) == 0 {
			req.RepoIDsJSON = ""
			req.RepoIDs = []uint64{}
		} else if b, err := json.Marshal(body.RepoIDs); err == nil {
			req.RepoIDsJSON = string(b)
			req.RepoIDs = body.RepoIDs
		}
	}
	if body.FeatureCategoryID != nil {
		req.FeatureCategoryID = *body.FeatureCategoryID
	}
	if body.FuncAreaID != nil {
		req.FuncAreaID = *body.FuncAreaID
	}
	var modCount int64
	h.db.Model(&model.RequirementModule{}).Where("requirement_id = ?", req.ID).Count(&modCount)
	if modCount == 0 {
		if body.BillingPoints != nil {
			req.BillingPoints = *body.BillingPoints
		}
		if body.EstimatedDays != nil {
			req.EstimatedDays = *body.EstimatedDays
		}
	}
	if err := h.db.Save(req).Error; err != nil {
		httpx.InternalError(c, "保存失败")
		return
	}
	if body.AttachmentIDs != nil {
		_ = h.db.Model(&model.RequirementAttachment{}).
			Where("tenant_id = ? AND requirement_id = ? AND kind = ?", p.User.TenantID, req.ID, model.AttachKindRequirement).
			Update("requirement_id", 0).Error
		if len(body.AttachmentIDs) > 0 {
			_ = h.db.Model(&model.RequirementAttachment{}).
				Where("tenant_id = ? AND id IN ?", p.User.TenantID, body.AttachmentIDs).
				Updates(map[string]any{"requirement_id": req.ID, "kind": model.AttachKindRequirement}).Error
		}
	}
	httpx.OK(c, req)
}

func (h *Handler) Delete(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status == model.ReqStatusDeleted {
		httpx.BadRequest(c, "需求已在回收站中")
		return
	}
	canDelete := (req.CreatedBy == p.User.ID && h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqDelete)) ||
		h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqDeleteAny)
	if !canDelete {
		httpx.Forbidden(c, "无权删除此需求")
		return
	}
	if req.Status == model.ReqStatusInDev || req.Status == model.ReqStatusPendingRelease || req.Status == model.ReqStatusTesting {
		httpx.BadRequest(c, "开发中、待上线或待测试的需求不能直接删除，请先退回")
		return
	}
	// Guard: check if unfinished downstream requirements depend on this requirement
	var blocking int64
	h.db.Table("requirement_prereqs").
		Joins("JOIN requirements ON requirements.id = requirement_prereqs.requirement_id").
		Where("requirement_prereqs.prereq_id = ? AND requirements.status IN ?", req.ID, []int{
			model.ReqStatusReviewPending, model.ReqStatusDevPending, model.ReqStatusInDev,
		}).Count(&blocking)
	if blocking > 0 {
		httpx.BadRequest(c, fmt.Sprintf("有 %d 条未开发完成的后续需求以本需求为前置依赖，请先解除前置关系", blocking))
		return
	}

	now := time.Now()
	prev := req.Status
	req.PrevStatus = prev
	req.Status = model.ReqStatusDeleted
	req.DeletedAt = &now
	req.StatusChangedAt = now
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "delete", prev, model.ReqStatusDeleted, "移入回收站", p)
	})
	if h.OnRequirementAborted != nil {
		h.OnRequirementAborted(p.User.TenantID, req.ID, "需求已移入回收站，自动中止活动工作流并释放并发槽位")
	}
	h.audit.Record(c, "需求管理", "删除需求", fmt.Sprintf("将需求 #%d「%s」移入回收站", req.ID, req.Title), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) Restore(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusDeleted {
		httpx.BadRequest(c, "该需求不在回收站中")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqRestore) {
		httpx.Forbidden(c, "缺少恢复需求权限")
		return
	}
	target := req.PrevStatus
	if target == 0 {
		target = model.ReqStatusReviewPending
	}
	req.Status = target
	req.DeletedAt = nil
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "restore", model.ReqStatusDeleted, target, "从回收站恢复", p)
	})
	httpx.OK(c, req)
}

// ==================== State Machine Transitions ====================

func (h *Handler) SubmitDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusDraft {
		httpx.BadRequest(c, "只有草稿状态才能提交")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqEdit) {
		httpx.Forbidden(c, "无权提交该草稿")
		return
	}
	var proj model.Project
	_ = h.db.First(&proj, req.ProjectID).Error
	target := InitialSubmittedStatus(&proj, req.Category)
	now := time.Now()
	req.Status = target
	req.SubmittedAt = &now
	req.StatusChangedAt = now
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "draft_submit", model.ReqStatusDraft, target, "提交草稿", p)
	})
	if req.Status == model.ReqStatusDevPending && h.OnRequirementReady != nil {
		h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID)
		_ = h.db.First(req, req.ID).Error
	}
	httpx.OK(c, req)
}

func (h *Handler) WithdrawToDraft(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusReviewPending && req.Status != model.ReqStatusDevPending {
		httpx.BadRequest(c, "仅需求待审或开发待审可撤回为草稿")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqEdit) {
		httpx.Forbidden(c, "无权撤回")
		return
	}
	from := req.Status
	req.Status = model.ReqStatusDraft
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "draft_withdraw", from, model.ReqStatusDraft, "撤回为草稿", p)
	})
	if h.OnRequirementAborted != nil {
		h.OnRequirementAborted(p.User.TenantID, req.ID, "需求已撤回草稿，自动取消排队或活动工作流")
	}
	httpx.OK(c, req)
}

func (h *Handler) ReviewPass(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusReviewPending {
		httpx.BadRequest(c, "当前不是需求待审状态")
		return
	}
	if !h.svc.CanReviewRequirement(p, req) {
		httpx.Forbidden(c, "无权审核该需求（需需求审核权限或在功能分类审核人名单内）")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	req.Status = model.ReqStatusDevPending
	req.ReviewerID = p.User.ID
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "review_pass", model.ReqStatusReviewPending, model.ReqStatusDevPending, body.Note, p)
	})
	if h.OnRequirementReady != nil {
		h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID)
		_ = h.db.First(req, req.ID).Error
	}
	httpx.OK(c, req)
}

func (h *Handler) ReviewReject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusReviewPending {
		httpx.BadRequest(c, "当前不是需求待审状态")
		return
	}
	if !h.svc.CanReviewRequirement(p, req) {
		httpx.Forbidden(c, "无权审核打回该需求")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Reason) == "" {
		httpx.BadRequest(c, "请填写打回原因")
		return
	}
	req.Status = model.ReqStatusRejected
	req.ReviewerID = p.User.ID
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "review_reject", model.ReqStatusReviewPending, model.ReqStatusRejected, strings.TrimSpace(body.Reason), p)
	})
	httpx.OK(c, req)
}

func (h *Handler) ReviewBack(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusDevPending {
		httpx.BadRequest(c, "仅开发待审需求可退回需求待审")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqReviewBack) {
		httpx.Forbidden(c, "缺少退回需求待审权限")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Reason) == "" {
		httpx.BadRequest(c, "请填写退回原因")
		return
	}
	req.Status = model.ReqStatusReviewPending
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "review_back", model.ReqStatusDevPending, model.ReqStatusReviewPending, strings.TrimSpace(body.Reason), p)
	})
	httpx.OK(c, req)
}

func (h *Handler) Resubmit(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusRejected {
		httpx.BadRequest(c, "仅已打回的需求可重新提交")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqEdit) {
		httpx.Forbidden(c, "无权重新提交")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	var proj model.Project
	_ = h.db.First(&proj, req.ProjectID).Error
	target := InitialSubmittedStatus(&proj, req.Category)
	now := time.Now()
	req.Status = target
	req.SubmittedAt = &now
	req.StatusChangedAt = now
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "resubmit", model.ReqStatusRejected, target, body.Note, p)
	})
	httpx.OK(c, req)
}

func (h *Handler) StartDev(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusDevPending {
		httpx.BadRequest(c, "仅开发待审需求可进入开发")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevStart) {
		httpx.Forbidden(c, "缺少设置进入开发权限")
		return
	}
	var body struct {
		DeveloperID uint64 `json:"developer_id"`
		Note        string `json:"note"`
		Force       bool   `json:"force"`
	}
	_ = c.ShouldBindJSON(&body)
	unmet := h.svc.GetUnmetPrereqs(req.ID)
	if len(unmet) > 0 && !body.Force {
		ids := make([]string, 0, len(unmet))
		for _, u := range unmet {
			ids = append(ids, fmt.Sprintf("#%d", u.ID))
		}
		msg := fmt.Sprintf("存在 %d 条未就绪的前置需求（%s），请待上游进入待测试/已完成，或强制跳过门禁", len(unmet), strings.Join(ids, "、"))
		c.JSON(http.StatusConflict, gin.H{
			"code":    40901,
			"msg":     msg,
			"message": msg,
			"data": gin.H{
				"prereq_blocked": true,
				"unmet_prereqs":  unmet,
			},
		})
		return
	}
	devID := body.DeveloperID
	if devID == 0 {
		devID = p.User.ID
	}
	now := time.Now()
	req.Status = model.ReqStatusInDev
	req.DeveloperID = devID
	// Preserve first dev_started_at on rework
	if req.DevStartedAt == nil {
		req.DevStartedAt = &now
	}
	req.StatusChangedAt = now
	logNote := strings.TrimSpace(body.Note)
	if len(unmet) > 0 && body.Force {
		ids := make([]string, 0, len(unmet))
		for _, u := range unmet {
			ids = append(ids, fmt.Sprintf("#%d", u.ID))
		}
		prefix := fmt.Sprintf("[强制跳过前置门禁：未就绪 %s]", strings.Join(ids, "、"))
		if logNote != "" {
			logNote = prefix + " " + logNote
		} else {
			logNote = prefix
		}
	}
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "start_dev", model.ReqStatusDevPending, model.ReqStatusInDev, logNote, p)
	})
	if body.Force && h.OnRequirementReadyForce != nil {
		h.OnRequirementReadyForce(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID, true)
		_ = h.db.First(req, req.ID).Error
	} else if h.OnRequirementReady != nil {
		h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID)
		_ = h.db.First(req, req.ID).Error
	}
	httpx.OK(c, req)
}

func (h *Handler) RejectDev(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusDevPending {
		httpx.BadRequest(c, "仅开发待审需求可拒绝开发")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevReject) {
		httpx.Forbidden(c, "缺少拒绝开发权限")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Reason) == "" {
		httpx.BadRequest(c, "请填写拒绝原因")
		return
	}
	req.Status = model.ReqStatusRejected
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "reject", model.ReqStatusDevPending, model.ReqStatusRejected, strings.TrimSpace(body.Reason), p)
	})
	if h.OnRequirementAborted != nil {
		h.OnRequirementAborted(p.User.TenantID, req.ID, "需求已拒绝开发，自动取消排队或活动工作流")
	}
	httpx.OK(c, req)
}

func (h *Handler) DevBack(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusInDev {
		httpx.BadRequest(c, "仅开发中需求可退回开发待审")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevBackToPending) {
		httpx.Forbidden(c, "缺少退回开发待审权限")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Reason) == "" {
		httpx.BadRequest(c, "请填写退回原因")
		return
	}
	req.Status = model.ReqStatusDevPending
	req.DeveloperID = 0
	req.AILocked = false
	if req.BackCount == 0 {
		req.DevStartedAt = nil
	}
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "dev_back", model.ReqStatusInDev, model.ReqStatusDevPending, strings.TrimSpace(body.Reason), p)
	})
	if h.OnRequirementAborted != nil {
		h.OnRequirementAborted(p.User.TenantID, req.ID, "需求已退回开发待审，自动中止活动工作流并释放并发槽位")
	}
	httpx.OK(c, req)
}

func (h *Handler) UpdateProgress(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusInDev {
		httpx.BadRequest(c, "仅开发中需求可更新进度")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevUpdateProgress) {
		httpx.Forbidden(c, "缺少更新进度权限")
		return
	}
	var modCount int64
	h.db.Model(&model.RequirementModule{}).Where("requirement_id = ?", req.ID).Count(&modCount)
	if modCount > 0 {
		httpx.BadRequest(c, "已拆分功能模块的需求请在各模块上更新进度")
		return
	}
	var body struct {
		Progress      int      `json:"progress"`
		Note          string   `json:"note"`
		AttachmentIDs []uint64 `json:"attachment_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Progress < 0 || body.Progress > 100 {
		httpx.BadRequest(c, "进度需为 0~100 整数")
		return
	}
	if body.Progress == 100 && req.Category == model.ReqCatQuery && strings.TrimSpace(body.Note) == "" {
		httpx.BadRequest(c, "问题查询需求完成时必须在进度说明中填写完整答复")
		return
	}

	var proj model.Project
	_ = h.db.First(&proj, req.ProjectID).Error
	from := req.Status
	req.Progress = body.Progress
	action := "progress"
	if body.Progress == 100 {
		now := time.Now()
		req.Status = TargetStatusAfterDevDone(&proj, req.Category)
		req.DevDoneAt = &now
		req.StatusChangedAt = now
		req.AILocked = false
		action = "dev_done"
	}
	var completedRuns []model.WorkflowRun
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		if body.Progress == 100 {
			now := time.Now()
			_ = tx.Where("tenant_id = ? AND requirement_id = ? AND status IN ?", p.User.TenantID, req.ID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
				Find(&completedRuns).Error
			_ = tx.Model(&model.WorkflowRun{}).
				Where("tenant_id = ? AND requirement_id = ? AND status IN ?", p.User.TenantID, req.ID, []int{model.WfRunPending, model.WfRunStarting, model.WfRunRunning}).
				Updates(map[string]any{"status": model.WfRunCompleted, "ended_at": &now}).Error
		}
		logEntry := model.RequirementLog{
			TenantID:      req.TenantID,
			RequirementID: req.ID,
			ProjectID:     req.ProjectID,
			Action:        action,
			FromStatus:    from,
			ToStatus:      req.Status,
			Note:          strings.TrimSpace(body.Note),
			CreatedBy:     p.User.ID,
			CreatedByName: p.User.Nickname,
		}
		if err := tx.Create(&logEntry).Error; err != nil {
			return err
		}
		if len(body.AttachmentIDs) > 0 {
			_ = tx.Model(&model.RequirementAttachment{}).
				Where("tenant_id = ? AND id IN ? AND uploaded_by = ?", p.User.TenantID, body.AttachmentIDs, p.User.ID).
				Updates(map[string]any{"requirement_id": req.ID, "log_id": logEntry.ID, "kind": model.AttachKindProgress}).Error
		}
		return nil
	})
	if req.Status == model.ReqStatusTesting && from != model.ReqStatusTesting && h.OnEnterTesting != nil {
		h.OnEnterTesting(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID, fmt.Sprintf("需求 #%d 开发完成(进度 100%%)进入待测试", req.ID))
	}
	if len(completedRuns) > 0 && h.OnWorkflowRunsCompleted != nil {
		h.OnWorkflowRunsCompleted(completedRuns)
	}
	if body.Progress == 100 && h.OnWorkflowSlotFreed != nil {
		go h.OnWorkflowSlotFreed(p.User.TenantID, req.ProjectID)
	}
	if model.IsPrereqSatisfiedStatus(req.Status) && !model.IsPrereqSatisfiedStatus(from) && h.OnPrereqSatisfied != nil {
		go h.OnPrereqSatisfied(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	httpx.OK(c, req)
}

func (h *Handler) Release(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusPendingRelease {
		httpx.BadRequest(c, "仅待上线需求可执行发布上线")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqRelease) {
		httpx.Forbidden(c, "缺少发布上线权限")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&body)
	if h.OnPrepareRelease != nil {
		if _, err := h.OnPrepareRelease(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID); err != nil {
			httpx.BadRequest(c, "发布前自动合并 Worktree/需求分支失败："+err.Error())
			return
		}
	}
	now := time.Now()
	req.Status = model.ReqStatusTesting
	req.ReleasedAt = &now
	req.StatusChangedAt = now
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "release", model.ReqStatusPendingRelease, model.ReqStatusTesting, strings.TrimSpace(body.Note), p)
	})
	if h.OnEnterTesting != nil {
		h.OnEnterTesting(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID, fmt.Sprintf("需求 #%d 发布上线进入待测试", req.ID))
	}
	httpx.OK(c, req)
}

func (h *Handler) TestConfirm(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusTesting {
		httpx.BadRequest(c, "仅待测试需求可执行测试确认")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqTestConfirm) {
		httpx.Forbidden(c, "缺少测试确认权限（需求录入人本人可直接确认）")
		return
	}
	var body struct {
		Note           string `json:"note"`
		AutoCommit     bool   `json:"auto_commit"`
		CommitMessage  string `json:"commit_message"`
		AutoPush       bool   `json:"auto_push"`
		MergeToDefault bool   `json:"merge_to_default"`
		SyncPRD        bool   `json:"sync_prd"`
		PromoteQACases bool   `json:"promote_qa_cases"`
		AddToSmoke     bool   `json:"add_to_smoke"`
		GenQACases     bool   `json:"gen_qa_cases"`
	}
	_ = c.ShouldBindJSON(&body)
	now := time.Now()
	req.Status = model.ReqStatusCompleted
	req.TesterID = p.User.ID
	req.TestedAt = &now
	req.StatusChangedAt = now
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "test_pass", model.ReqStatusTesting, model.ReqStatusCompleted, strings.TrimSpace(body.Note), p)
	})
	var gitResult map[string]any
	var gitErr string
	if body.AutoCommit && h.OnAutoCommit != nil {
		mergeTo := ""
		var proj model.Project
		if h.db.First(&proj, req.ProjectID).Error == nil {
			if body.MergeToDefault || strings.TrimSpace(proj.ConcurrencyMode) == "worktree" || proj.GitBranchIsolate {
				mergeTo = strings.TrimSpace(proj.DefaultBranch)
				if mergeTo == "" {
					mergeTo = "main"
				}
			}
		}
		if res, err := h.OnAutoCommit(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID, body.CommitMessage, body.AutoPush, mergeTo); err != nil {
			gitErr = err.Error()
		} else {
			gitResult = res
		}
	}
	if h.OnCompleted != nil {
		go h.OnCompleted(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	if h.OnPrereqSatisfied != nil {
		go h.OnPrereqSatisfied(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	if body.SyncPRD && h.OnSyncPRD != nil {
		go h.OnSyncPRD(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	var promotedCases int64
	if body.PromoteQACases && h.OnPromoteQACases != nil {
		promotedCases, _ = h.OnPromoteQACases(p.User.TenantID, req.ProjectID, req.ID, body.AddToSmoke)
	}
	if body.GenQACases && h.OnGenQACases != nil {
		go h.OnGenQACases(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	httpx.OK(c, gin.H{
		"requirement":        req,
		"git_result":         gitResult,
		"git_error":          gitErr,
		"prd_sync_triggered": body.SyncPRD,
		"promoted_qa_cases":  promotedCases,
		"gen_qa_triggered":   body.GenQACases,
	})
}

func (h *Handler) TestBack(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusTesting && req.Status != model.ReqStatusPendingRelease {
		httpx.BadRequest(c, "仅待测试或待上线需求可退回开发")
		return
	}
	if req.Status == model.ReqStatusTesting {
		if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqTestConfirm) {
			httpx.Forbidden(c, "缺少测试确认/退回权限")
			return
		}
	} else if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqRelease) {
		httpx.Forbidden(c, "缺少发布上线/退回权限")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Reason) == "" {
		httpx.BadRequest(c, "请填写退回原因")
		return
	}
	from := req.Status
	req.Status = model.ReqStatusDevPending
	req.BackCount++
	req.AILocked = false
	req.DevDoneAt = nil
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "test_back", from, model.ReqStatusDevPending, strings.TrimSpace(body.Reason), p)
	})
	if h.OnRequirementReady != nil {
		h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID)
	}
	httpx.OK(c, req)
}

func (h *Handler) DoneBack(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.Status != model.ReqStatusCompleted {
		httpx.BadRequest(c, "仅已完成需求可回退至待测试")
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqTestConfirm) {
		httpx.Forbidden(c, "缺少回退权限")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	req.Status = model.ReqStatusTesting
	req.TestedAt = nil
	req.StatusChangedAt = time.Now()
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(req).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "done_back", model.ReqStatusCompleted, model.ReqStatusTesting, strings.TrimSpace(body.Reason), p)
	})
	httpx.OK(c, req)
}

func (h *Handler) UpdateRemark(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if !h.authSvc.HasAnyProjectPerm(p, req.ProjectID, auth.PermReqView, auth.PermDevView) {
		httpx.Forbidden(c, "无权修改备注")
		return
	}
	var body struct {
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	_ = h.db.Model(req).Update("remark", strings.TrimSpace(body.Remark)).Error
	httpx.OK(c, gin.H{"remark": strings.TrimSpace(body.Remark)})
}

func (h *Handler) UpdateAssignees(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqAssignee) {
		httpx.Forbidden(c, "缺少修改职责人权限")
		return
	}
	var body struct {
		ReviewerID  *uint64 `json:"reviewer_id"`
		DeveloperID *uint64 `json:"developer_id"`
		TesterID    *uint64 `json:"tester_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if body.ReviewerID != nil {
		req.ReviewerID = *body.ReviewerID
	}
	if body.DeveloperID != nil {
		req.DeveloperID = *body.DeveloperID
	}
	if body.TesterID != nil {
		req.TesterID = *body.TesterID
	}
	_ = h.db.Save(req).Error
	_ = h.svc.AppendLog(h.db, req, "change_assignee", req.Status, req.Status, "更新职责人", p)
	httpx.OK(c, req)
}

func (h *Handler) BatchStartDev(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var body struct {
		IDs         []uint64 `json:"ids"`
		DeveloperID uint64   `json:"developer_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.IDs) == 0 {
		httpx.BadRequest(c, "请选择待进入开发的需求")
		return
	}
	devID := body.DeveloperID
	if devID == 0 {
		devID = p.User.ID
	}
	var reqs []model.Requirement
	_ = h.db.Where("tenant_id = ? AND id IN ?", p.User.TenantID, body.IDs).Find(&reqs).Error
	okCount := 0
	var skipped []gin.H
	now := time.Now()
	for i := range reqs {
		r := &reqs[i]
		if r.Status != model.ReqStatusDevPending {
			skipped = append(skipped, gin.H{"id": r.ID, "reason": "非开发待审状态"})
			continue
		}
		if !h.authSvc.HasProjectPerm(p, r.ProjectID, auth.PermDevStart) {
			skipped = append(skipped, gin.H{"id": r.ID, "reason": "无权限"})
			continue
		}
		if unmet := h.svc.GetUnmetPrereqs(r.ID); len(unmet) > 0 {
			uIDs := make([]string, 0, len(unmet))
			for _, u := range unmet {
				uIDs = append(uIDs, fmt.Sprintf("#%d", u.ID))
			}
			skipped = append(skipped, gin.H{"id": r.ID, "reason": "前置需求未就绪：" + strings.Join(uIDs, "、")})
			continue
		}
		r.Status = model.ReqStatusInDev
		r.DeveloperID = devID
		if r.DevStartedAt == nil {
			r.DevStartedAt = &now
		}
		r.StatusChangedAt = now
		_ = h.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(r).Error; err != nil {
				return err
			}
			return h.svc.AppendLog(tx, r, "start_dev", model.ReqStatusDevPending, model.ReqStatusInDev, "批量进入开发", p)
		})
		if h.OnRequirementReady != nil {
			h.OnRequirementReady(p.User.TenantID, p.User.ID, p.User.Nickname, r.ID)
		}
		okCount++
	}
	httpx.OK(c, gin.H{"succeeded": okCount, "skipped": skipped})
}

func (h *Handler) BatchRelease(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var body struct {
		IDs  []uint64 `json:"ids"`
		Note string   `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.IDs) == 0 {
		httpx.BadRequest(c, "请选择待上线需求")
		return
	}
	var reqs []model.Requirement
	_ = h.db.Where("tenant_id = ? AND id IN ?", p.User.TenantID, body.IDs).Find(&reqs).Error
	okCount := 0
	var skipped []gin.H
	deployedProj := map[uint64]bool{}
	now := time.Now()
	for i := range reqs {
		r := &reqs[i]
		if r.Status != model.ReqStatusPendingRelease {
			skipped = append(skipped, gin.H{"id": r.ID, "reason": "非待上线状态"})
			continue
		}
		if !h.authSvc.HasProjectPerm(p, r.ProjectID, auth.PermReqRelease) {
			skipped = append(skipped, gin.H{"id": r.ID, "reason": "无权限"})
			continue
		}
		if h.OnPrepareRelease != nil {
			if _, err := h.OnPrepareRelease(p.User.TenantID, p.User.ID, p.User.Nickname, r.ProjectID, r.ID); err != nil {
				skipped = append(skipped, gin.H{"id": r.ID, "reason": "合并分支冲突：" + err.Error()})
				continue
			}
		}
		r.Status = model.ReqStatusTesting
		r.ReleasedAt = &now
		r.StatusChangedAt = now
		_ = h.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(r).Error; err != nil {
				return err
			}
			return h.svc.AppendLog(tx, r, "release", model.ReqStatusPendingRelease, model.ReqStatusTesting, strings.TrimSpace(body.Note), p)
		})
		if h.OnEnterTesting != nil && !deployedProj[r.ProjectID] {
			deployedProj[r.ProjectID] = true
			h.OnEnterTesting(p.User.TenantID, p.User.ID, p.User.Nickname, r.ID, fmt.Sprintf("批量发布上线需求 #%d 进入待测试", r.ID))
		}
		okCount++
	}
	httpx.OK(c, gin.H{"succeeded": okCount, "skipped": skipped})
}

// ==================== Modules, Supplements, Prereqs ====================

func (h *Handler) SplitModules(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevSplitModule) {
		httpx.Forbidden(c, "缺少拆分功能模块权限")
		return
	}
	if req.Status != model.ReqStatusReviewPending && req.Status != model.ReqStatusDevPending && req.Status != model.ReqStatusInDev {
		httpx.BadRequest(c, "当前状态不可拆分模块")
		return
	}
	var body struct {
		Modules []struct {
			Name          string  `json:"name"`
			Description   string  `json:"description"`
			BillingPoints float64 `json:"billing_points"`
			EstimatedDays float64 `json:"estimated_days"`
		} `json:"modules"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Modules) == 0 {
		httpx.BadRequest(c, "请至少添加一个功能模块")
		return
	}
	var existingCnt int64
	h.db.Model(&model.RequirementModule{}).Where("requirement_id = ?", req.ID).Count(&existingCnt)
	err := h.db.Transaction(func(tx *gorm.DB) error {
		for idx, m := range body.Modules {
			if strings.TrimSpace(m.Name) == "" {
				continue
			}
			if err := tx.Create(&model.RequirementModule{
				TenantID:      req.TenantID,
				RequirementID: req.ID,
				Name:          strings.TrimSpace(m.Name),
				Description:   strings.TrimSpace(m.Description),
				Sort:          int(existingCnt) + idx + 1,
				BillingPoints: m.BillingPoints,
				EstimatedDays: m.EstimatedDays,
			}).Error; err != nil {
				return err
			}
		}
		_, err := h.svc.RecalcRequirementFromModules(tx, req)
		if err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "split", req.Status, req.Status, fmt.Sprintf("新增拆分 %d 个功能模块", len(body.Modules)), p)
	})
	if err != nil {
		httpx.InternalError(c, "拆分模块失败")
		return
	}
	var mods []model.RequirementModule
	_ = h.db.Where("requirement_id = ?", req.ID).Order("sort ASC, id ASC").Find(&mods).Error
	httpx.OK(c, gin.H{"requirement": req, "modules": mods})
}

func (h *Handler) UpdateModule(c *gin.Context) {
	p := auth.MustPrincipal(c)
	mid, _ := strconv.ParseUint(c.Param("mid"), 10, 64)
	var mod model.RequirementModule
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, mid).First(&mod).Error; err != nil {
		httpx.NotFound(c, "模块不存在")
		return
	}
	var req model.Requirement
	if err := h.db.First(&req, mod.RequirementID).Error; err != nil {
		httpx.NotFound(c, "所属需求不存在")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevSplitModule) && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevAdjust) {
		httpx.Forbidden(c, "缺少编辑模块权限")
		return
	}
	var body struct {
		Name          *string  `json:"name"`
		Description   *string  `json:"description"`
		BillingPoints *float64 `json:"billing_points"`
		EstimatedDays *float64 `json:"estimated_days"`
		Sort          *int     `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		mod.Name = strings.TrimSpace(*body.Name)
	}
	if body.Description != nil {
		mod.Description = strings.TrimSpace(*body.Description)
	}
	if body.BillingPoints != nil {
		mod.BillingPoints = *body.BillingPoints
	}
	if body.EstimatedDays != nil {
		mod.EstimatedDays = *body.EstimatedDays
	}
	if body.Sort != nil {
		mod.Sort = *body.Sort
	}
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&mod).Error; err != nil {
			return err
		}
		_, err := h.svc.RecalcRequirementFromModules(tx, &req)
		return err
	})
	httpx.OK(c, gin.H{"module": mod, "requirement": req})
}

func (h *Handler) DeleteModule(c *gin.Context) {
	p := auth.MustPrincipal(c)
	mid, _ := strconv.ParseUint(c.Param("mid"), 10, 64)
	var mod model.RequirementModule
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, mid).First(&mod).Error; err != nil {
		httpx.NotFound(c, "模块不存在")
		return
	}
	var req model.Requirement
	_ = h.db.First(&req, mod.RequirementID).Error
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevSplitModule) {
		httpx.Forbidden(c, "缺少删除模块权限")
		return
	}
	if req.Status == model.ReqStatusInDev && mod.Progress > 0 {
		httpx.BadRequest(c, "开发中且进度非 0 的模块禁止删除")
		return
	}
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&mod).Error; err != nil {
			return err
		}
		_, err := h.svc.RecalcRequirementFromModules(tx, &req)
		return err
	})
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateModuleProgress(c *gin.Context) {
	p := auth.MustPrincipal(c)
	mid, _ := strconv.ParseUint(c.Param("mid"), 10, 64)
	var mod model.RequirementModule
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, mid).First(&mod).Error; err != nil {
		httpx.NotFound(c, "模块不存在")
		return
	}
	var req model.Requirement
	if err := h.db.First(&req, mod.RequirementID).Error; err != nil {
		httpx.NotFound(c, "所属需求不存在")
		return
	}
	if req.Status != model.ReqStatusInDev {
		httpx.BadRequest(c, "仅开发中需求可更新模块进度")
		return
	}
	if !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermDevUpdateProgress) {
		httpx.Forbidden(c, "缺少更新进度权限")
		return
	}
	var body struct {
		Progress int    `json:"progress"`
		Note     string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Progress < 0 || body.Progress > 100 {
		httpx.BadRequest(c, "进度需为 0~100")
		return
	}
	var proj model.Project
	_ = h.db.First(&proj, req.ProjectID).Error
	from := req.Status
	mod.Progress = body.Progress

	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&mod).Error; err != nil {
			return err
		}
		allDone, err := h.svc.RecalcRequirementFromModules(tx, &req)
		if err != nil {
			return err
		}
		action := "progress"
		if allDone {
			now := time.Now()
			req.Status = TargetStatusAfterDevDone(&proj, req.Category)
			req.DevDoneAt = &now
			req.StatusChangedAt = now
			action = "dev_done"
			if err := tx.Save(&req).Error; err != nil {
				return err
			}
		}
		note := fmt.Sprintf("模块「%s」进度更新为 %d%%", mod.Name, mod.Progress)
		if strings.TrimSpace(body.Note) != "" {
			note += "：" + strings.TrimSpace(body.Note)
		}
		return h.svc.AppendLog(tx, &req, action, from, req.Status, note, p)
	})
	if req.Status == model.ReqStatusTesting && from != model.ReqStatusTesting && h.OnEnterTesting != nil {
		h.OnEnterTesting(p.User.TenantID, p.User.ID, p.User.Nickname, req.ID, fmt.Sprintf("需求 #%d 模块全部完成进入待测试", req.ID))
	}
	if model.IsPrereqSatisfiedStatus(req.Status) && !model.IsPrereqSatisfiedStatus(from) && h.OnPrereqSatisfied != nil {
		go h.OnPrereqSatisfied(p.User.TenantID, p.User.ID, p.User.Nickname, req.ProjectID, req.ID)
	}
	httpx.OK(c, gin.H{"module": mod, "requirement": req})
}

func (h *Handler) AddSupplement(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqSupplement) {
		httpx.Forbidden(c, "缺少新增补充信息权限")
		return
	}
	var body struct {
		ContentMD string `json:"content_md"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.ContentMD) == "" {
		httpx.BadRequest(c, "补充信息内容不能为空")
		return
	}
	sup := model.RequirementSupplement{
		TenantID:      req.TenantID,
		RequirementID: req.ID,
		ContentMD:     strings.TrimSpace(body.ContentMD),
		CreatedBy:     p.User.ID,
		CreatedByName: p.User.Nickname,
	}
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&sup).Error; err != nil {
			return err
		}
		return h.svc.AppendLog(tx, req, "supplement", req.Status, req.Status, sup.ContentMD, p)
	})
	httpx.OK(c, sup)
}

func (h *Handler) SetPrereqs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	if req.CreatedBy != p.User.ID && !h.authSvc.HasProjectPerm(p, req.ProjectID, auth.PermReqEdit) {
		httpx.Forbidden(c, "无权配置前置需求")
		return
	}
	var body struct {
		PrereqIDs []uint64 `json:"prereq_ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if err := h.svc.SetPrereqs(req.TenantID, req.ProjectID, req.ID, body.PrereqIDs); err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	_ = h.svc.AppendLog(h.db, req, "prereq", req.Status, req.Status, fmt.Sprintf("更新前置需求：%v", body.PrereqIDs), p)
	httpx.OK(c, gin.H{"prereq_ids": body.PrereqIDs})
}

func (h *Handler) ListLogs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	order := "created_at DESC, id DESC"
	if strings.EqualFold(c.Query("sort_dir"), "asc") {
		order = "created_at ASC, id ASC"
	}
	var logs []model.RequirementLog
	_ = h.db.Where("requirement_id = ?", req.ID).Order(order).Find(&logs).Error
	httpx.OK(c, logs)
}

// ==================== Personal Tags ====================

func (h *Handler) ListTags(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var tags []model.RequirementTag
	_ = h.db.Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Order("id ASC").Find(&tags).Error
	type tagRow struct {
		model.RequirementTag
		UsageCount int64 `json:"usage_count"`
	}
	out := make([]tagRow, 0, len(tags))
	for _, t := range tags {
		var cnt int64
		h.db.Model(&model.RequirementTagLink{}).Where("user_id = ? AND tag_id = ?", p.User.ID, t.ID).Count(&cnt)
		out = append(out, tagRow{RequirementTag: t, UsageCount: cnt})
	}
	httpx.OK(c, out)
}

func (h *Handler) CreateTag(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "标记名称不能为空")
		return
	}
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > 20 {
		httpx.BadRequest(c, "标记名称最长 20 个字符")
		return
	}
	color := strings.TrimSpace(body.Color)
	if color == "" {
		color = "blue"
	}
	var existing model.RequirementTag
	if err := h.db.Where("tenant_id = ? AND user_id = ? AND name = ?", p.User.TenantID, p.User.ID, name).First(&existing).Error; err == nil {
		httpx.OK(c, existing)
		return
	}
	tag := model.RequirementTag{TenantID: p.User.TenantID, UserID: p.User.ID, Name: name, Color: color}
	_ = h.db.Create(&tag).Error
	httpx.OK(c, tag)
}

func (h *Handler) UpdateTag(c *gin.Context) {
	p := auth.MustPrincipal(c)
	tid, _ := strconv.ParseUint(c.Param("tid"), 10, 64)
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	updates := map[string]any{}
	if strings.TrimSpace(body.Name) != "" {
		updates["name"] = strings.TrimSpace(body.Name)
	}
	if strings.TrimSpace(body.Color) != "" {
		updates["color"] = strings.TrimSpace(body.Color)
	}
	_ = h.db.Model(&model.RequirementTag{}).Where("tenant_id = ? AND user_id = ? AND id = ?", p.User.TenantID, p.User.ID, tid).Updates(updates).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) DeleteTag(c *gin.Context) {
	p := auth.MustPrincipal(c)
	tid, _ := strconv.ParseUint(c.Param("tid"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND user_id = ? AND tag_id = ?", p.User.TenantID, p.User.ID, tid).Delete(&model.RequirementTagLink{}).Error
	_ = h.db.Where("tenant_id = ? AND user_id = ? AND id = ?", p.User.TenantID, p.User.ID, tid).Delete(&model.RequirementTag{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) SetRequirementTags(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	var body struct {
		TagNames []string `json:"tag_names"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if err := h.applyTagNames(p, req.ID, body.TagNames); err != nil {
		httpx.InternalError(c, "更新标记失败")
		return
	}
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) applyTagNames(p *auth.Principal, reqID uint64, names []string) error {
	return h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND user_id = ? AND requirement_id = ?", p.User.TenantID, p.User.ID, reqID).Delete(&model.RequirementTagLink{}).Error; err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, raw := range names {
			name := strings.TrimSpace(raw)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			var tag model.RequirementTag
			if err := tx.Where("tenant_id = ? AND user_id = ? AND name = ?", p.User.TenantID, p.User.ID, name).First(&tag).Error; err != nil {
				tag = model.RequirementTag{TenantID: p.User.TenantID, UserID: p.User.ID, Name: name, Color: "blue"}
				if err := tx.Create(&tag).Error; err != nil {
					return err
				}
			}
			_ = tx.Create(&model.RequirementTagLink{
				TenantID:      p.User.TenantID,
				UserID:        p.User.ID,
				RequirementID: reqID,
				TagID:         tag.ID,
			}).Error
		}
		return nil
	})
}

// ==================== Attachments ====================

func (h *Handler) UploadAttachment(c *gin.Context) {
	p := auth.MustPrincipal(c)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		httpx.BadRequest(c, "请选择要上传的文件")
		return
	}
	maxBytes := h.cfg.Upload.FileMaxMB * 1024 * 1024
	if maxBytes <= 0 {
		maxBytes = 50 * 1024 * 1024
	}
	if fileHeader.Size > maxBytes {
		httpx.BadRequest(c, fmt.Sprintf("单文件不能超过 %d MB", maxBytes/1024/1024))
		return
	}
	kind := c.DefaultPostForm("kind", model.AttachKindRequirement)
	if kind != model.AttachKindBodyImage && kind != model.AttachKindRequirement && kind != model.AttachKindProgress {
		kind = model.AttachKindRequirement
	}
	reqID, _ := strconv.ParseUint(c.DefaultPostForm("requirement_id", "0"), 10, 64)

	if err := os.MkdirAll(h.cfg.Upload.Dir, 0o755); err != nil {
		httpx.InternalError(c, "创建上传目录失败")
		return
	}
	src, err := fileHeader.Open()
	if err != nil {
		httpx.InternalError(c, "读取上传文件失败")
		return
	}
	defer src.Close()

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	fileKey := uuid.NewString() + ext
	dstPath := filepath.Join(h.cfg.Upload.Dir, fileKey)
	dst, err := os.Create(dstPath)
	if err != nil {
		httpx.InternalError(c, "保存文件失败")
		return
	}
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(dst, hasher), src)
	_ = dst.Close()
	if err != nil {
		_ = os.Remove(dstPath)
		httpx.InternalError(c, "写入文件失败")
		return
	}

	att := model.RequirementAttachment{
		TenantID:      p.User.TenantID,
		RequirementID: reqID,
		Kind:          kind,
		FileName:      filepath.Base(fileHeader.Filename),
		FileKey:       fileKey,
		MimeType:      fileHeader.Header.Get("Content-Type"),
		SizeBytes:     written,
		Sha256:        hex.EncodeToString(hasher.Sum(nil)),
		UploadedBy:    p.User.ID,
	}
	if err := h.db.Create(&att).Error; err != nil {
		_ = os.Remove(dstPath)
		httpx.InternalError(c, "记录附件失败")
		return
	}
	httpx.OK(c, att)
}

func (h *Handler) ListAttachments(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	var list []model.RequirementAttachment
	_ = h.db.Where("requirement_id = ?", req.ID).Order("id ASC").Find(&list).Error
	httpx.OK(c, list)
}

func (h *Handler) BundleAttachments(c *gin.Context) {
	p := auth.MustPrincipal(c)
	req, ok := h.mustLoadReq(c, p)
	if !ok {
		return
	}
	var list []model.RequirementAttachment
	_ = h.db.Where("requirement_id = ?", req.ID).Order("id ASC").Find(&list).Error
	if len(list) == 0 {
		httpx.BadRequest(c, "该需求暂无可打包的附件")
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	usedNames := map[string]int{}
	added := 0
	for _, att := range list {
		fullPath := filepath.Join(h.cfg.Upload.Dir, att.FileKey)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		folder := "01_需求附件"
		switch att.Kind {
		case model.AttachKindProgress:
			folder = "02_开发与验收资料"
		case model.AttachKindBodyImage:
			folder = "03_正文插图"
		}
		baseName := filepath.Base(strings.TrimSpace(att.FileName))
		if baseName == "" || baseName == "." {
			baseName = att.FileKey
		}
		entryPath := folder + "/" + baseName
		if n := usedNames[entryPath]; n > 0 {
			ext := filepath.Ext(baseName)
			stem := strings.TrimSuffix(baseName, ext)
			entryPath = fmt.Sprintf("%s/%s_%d%s", folder, stem, n+1, ext)
		}
		usedNames[folder+"/"+baseName]++
		w, err := zw.Create(entryPath)
		if err != nil {
			continue
		}
		if _, err := w.Write(raw); err == nil {
			added++
		}
	}
	_ = zw.Close()
	if added == 0 {
		httpx.BadRequest(c, "附件文件在磁盘上不存在，无法打包")
		return
	}
	zipName := fmt.Sprintf("req-%d-attachments.zip", req.ID)
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zipName))
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

func (h *Handler) ServeFile(c *gin.Context) {
	p := auth.MustPrincipal(c)
	key := filepath.Base(c.Param("fileKey"))
	if key == "" || key == "." || key == ".." {
		httpx.BadRequest(c, "无效文件标识")
		return
	}
	var att model.RequirementAttachment
	if err := h.db.Where("tenant_id = ? AND file_key = ?", p.User.TenantID, key).First(&att).Error; err != nil {
		httpx.NotFound(c, "附件不存在")
		return
	}
	if att.RequirementID > 0 {
		var req model.Requirement
		if err := h.db.First(&req, att.RequirementID).Error; err == nil {
			if !h.authSvc.HasAnyProjectPerm(p, req.ProjectID, auth.PermReqView, auth.PermDevView) {
				httpx.Forbidden(c, "无权访问该附件")
				return
			}
		}
	}
	fullPath := filepath.Join(h.cfg.Upload.Dir, att.FileKey)
	if _, err := os.Stat(fullPath); err != nil {
		httpx.NotFound(c, "文件已丢失")
		return
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", att.FileName))
	}
	c.File(fullPath)
}

// ==================== Helpers ====================

func (h *Handler) mustLoadReq(c *gin.Context, p *auth.Principal) (*model.Requirement, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpx.BadRequest(c, "无效需求 ID")
		return nil, false
	}
	var req model.Requirement
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&req).Error; err != nil {
		httpx.NotFound(c, "需求不存在")
		return nil, false
	}
	return &req, true
}

type EnrichedRequirement struct {
	model.Requirement
	ProjectName         string                 `json:"project_name"`
	CreatorName         string                 `json:"creator_name"`
	ReviewerName        string                 `json:"reviewer_name"`
	DeveloperName       string                 `json:"developer_name"`
	TesterName          string                 `json:"tester_name"`
	FeatureCategoryName string                 `json:"feature_category_name"`
	FuncAreaName        string                 `json:"func_area_name"`
	EpicTitle           string                 `json:"epic_title"`
	EpicVersionTag      string                 `json:"epic_version_tag"`
	RepoNames           []string               `json:"repo_names"`
	ModuleCount         int64                  `json:"module_count"`
	PrereqIDs           []uint64               `json:"prereq_ids"`
	UnmetPrereqIDs      []uint64               `json:"unmet_prereq_ids"`
	PrereqBlocked       bool                   `json:"prereq_blocked"`
	DownstreamIDs       []uint64               `json:"downstream_ids"`
	Tags                []model.RequirementTag `json:"tags"`
}

func (h *Handler) enrichRequirements(p *auth.Principal, reqs []model.Requirement) []EnrichedRequirement {
	if len(reqs) == 0 {
		return []EnrichedRequirement{}
	}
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
	var fcs []model.ProjectFeatureCategory
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&fcs).Error
	fcMap := map[uint64]string{}
	for _, fc := range fcs {
		fcMap[fc.ID] = fc.Name
	}
	var fas []model.ProjectFuncArea
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&fas).Error
	faMap := map[uint64]string{}
	for _, fa := range fas {
		faMap[fa.ID] = fa.Name
	}
	var epics []model.ProjectEpic
	_ = h.db.Select("id, title, version_tag").Where("tenant_id = ?", p.User.TenantID).Find(&epics).Error
	epicMap := map[uint64]model.ProjectEpic{}
	for _, ep := range epics {
		epicMap[ep.ID] = ep
	}
	var allRepos []model.ProjectRepo
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&allRepos).Error
	repoNameMap := map[uint64]string{}
	for _, rp := range allRepos {
		repoNameMap[rp.ID] = rp.Name
	}

	reqIDs := make([]uint64, 0, len(reqs))
	for _, r := range reqs {
		reqIDs = append(reqIDs, r.ID)
	}

	// Prereqs & downstreams
	var upLinks, downLinks []model.RequirementPrereq
	_ = h.db.Where("requirement_id IN ?", reqIDs).Find(&upLinks).Error
	_ = h.db.Where("prereq_id IN ?", reqIDs).Find(&downLinks).Error
	upMap := map[uint64][]uint64{}
	allUpIDSet := map[uint64]bool{}
	for _, l := range upLinks {
		upMap[l.RequirementID] = append(upMap[l.RequirementID], l.PrereqID)
		allUpIDSet[l.PrereqID] = true
	}
	upStatusMap := map[uint64]int{}
	if len(allUpIDSet) > 0 {
		allUpIDs := make([]uint64, 0, len(allUpIDSet))
		for id := range allUpIDSet {
			allUpIDs = append(allUpIDs, id)
		}
		var upReqs []model.Requirement
		_ = h.db.Select("id, status").Where("id IN ?", allUpIDs).Find(&upReqs).Error
		for _, ur := range upReqs {
			upStatusMap[ur.ID] = ur.Status
		}
	}
	downMap := map[uint64][]uint64{}
	for _, l := range downLinks {
		downMap[l.PrereqID] = append(downMap[l.PrereqID], l.RequirementID)
	}

	// Personal tags
	var myTags []model.RequirementTag
	_ = h.db.Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Find(&myTags).Error
	tagByID := map[uint64]model.RequirementTag{}
	for _, t := range myTags {
		tagByID[t.ID] = t
	}
	var tagLinks []model.RequirementTagLink
	_ = h.db.Where("user_id = ? AND requirement_id IN ?", p.User.ID, reqIDs).Find(&tagLinks).Error
	reqTags := map[uint64][]model.RequirementTag{}
	for _, tl := range tagLinks {
		if t, ok := tagByID[tl.TagID]; ok {
			reqTags[tl.RequirementID] = append(reqTags[tl.RequirementID], t)
		}
	}

	out := make([]EnrichedRequirement, 0, len(reqs))
	for _, r := range reqs {
		var mc int64
		h.db.Model(&model.RequirementModule{}).Where("requirement_id = ?", r.ID).Count(&mc)
		up := upMap[r.ID]
		if up == nil {
			up = []uint64{}
		}
		unmetIDs := make([]uint64, 0)
		for _, pid := range up {
			if st, ok := upStatusMap[pid]; ok && !model.IsPrereqSatisfiedStatus(st) {
				unmetIDs = append(unmetIDs, pid)
			}
		}
		dn := downMap[r.ID]
		if dn == nil {
			dn = []uint64{}
		}
		tg := reqTags[r.ID]
		if tg == nil {
			tg = []model.RequirementTag{}
		}
		var rIDs []uint64
		if strings.TrimSpace(r.RepoIDsJSON) != "" {
			_ = json.Unmarshal([]byte(r.RepoIDsJSON), &rIDs)
		}
		r.RepoIDs = rIDs
		rNames := make([]string, 0, len(rIDs))
		for _, rid := range rIDs {
			if rn, ok := repoNameMap[rid]; ok && rn != "" {
				rNames = append(rNames, rn)
			}
		}
		out = append(out, EnrichedRequirement{
			Requirement:         r,
			ProjectName:         pMap[r.ProjectID],
			CreatorName:         uMap[r.CreatedBy],
			ReviewerName:        uMap[r.ReviewerID],
			DeveloperName:       uMap[r.DeveloperID],
			TesterName:          uMap[r.TesterID],
			FeatureCategoryName: fcMap[r.FeatureCategoryID],
			FuncAreaName:        faMap[r.FuncAreaID],
			EpicTitle:           epicMap[r.EpicID].Title,
			EpicVersionTag:      epicMap[r.EpicID].VersionTag,
			RepoNames:           rNames,
			ModuleCount:         mc,
			PrereqIDs:           up,
			UnmetPrereqIDs:      unmetIDs,
			PrereqBlocked:       len(unmetIDs) > 0 && !model.IsPrereqSatisfiedStatus(r.Status),
			DownstreamIDs:       dn,
			Tags:                tg,
		})
	}
	return out
}

// Keep net/http imported cleanly if needed
var _ = http.StatusOK

func (h *Handler) ExportCSV(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		httpx.InternalError(c, "导出失败")
		return
	}
	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status != ?", p.User.TenantID, model.ReqStatusDeleted)
	if !all {
		if len(ids) == 0 {
			c.Data(http.StatusOK, "text/csv; charset=utf-8", []byte("\xEF\xBB\xBF编号,项目,标题,状态,进度,点数,工期\n"))
			return
		}
		q = q.Where("project_id IN ?", ids)
	}
	if pidStr := c.Query("project_id"); pidStr != "" {
		if pid, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pid > 0 {
			q = q.Where("project_id = ?", pid)
		}
	}
	if epicStr := c.Query("epic_id"); epicStr != "" {
		if eid, err := strconv.ParseUint(epicStr, 10, 64); err == nil && eid > 0 {
			q = q.Where("epic_id = ?", eid)
		}
	}
	if faStr := c.Query("func_area_id"); faStr != "" {
		if fid, err := strconv.ParseUint(faStr, 10, 64); err == nil {
			q = q.Where("func_area_id = ?", fid)
		}
	}
	if repoStr := strings.TrimSpace(c.Query("repo_id")); repoStr != "" {
		if rid, err := strconv.ParseUint(repoStr, 10, 64); err == nil && rid > 0 {
			q = q.Where("repo_ids_json LIKE ? OR repo_ids_json LIKE ? OR repo_ids_json LIKE ? OR repo_ids_json = ?",
				fmt.Sprintf("%%,%d,%%", rid),
				fmt.Sprintf("[%d,%%", rid),
				fmt.Sprintf("%%,%d]", rid),
				fmt.Sprintf("[%d]", rid),
			)
		}
	}
	if stStr := strings.TrimSpace(c.Query("statuses")); stStr != "" {
		var stList []int
		for _, part := range strings.Split(stStr, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				stList = append(stList, n)
			}
		}
		if len(stList) > 0 {
			q = q.Where("status IN ?", stList)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("title LIKE ? OR body_md LIKE ?", like, like)
	}
	var reqs []model.Requirement
	_ = q.Order("id DESC").Limit(2000).Find(&reqs).Error
	enriched := h.enrichRequirements(p, reqs)

	var sb strings.Builder
	sb.WriteString("\xEF\xBB\xBF编号,项目,标题,分类,状态,进度(%),点数,工期(天),返工次数,发起人,开发人,创建时间\n")
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "\"", "\"\"")
		return "\"" + s + "\""
	}
	stNames := map[int]string{1: "开发待审", 2: "已打回", 3: "开发中", 4: "待测试", 5: "已完成", 6: "需求待审", 7: "待上线", 8: "草稿"}
	for _, r := range enriched {
		sb.WriteString(fmt.Sprintf("%d,%s,%s,%d,%s,%d,%.2f,%.2f,%d,%s,%s,%s\n",
			r.ID, esc(r.ProjectName), esc(r.Title), r.Category, esc(stNames[r.Status]),
			r.Progress, r.BillingPoints, r.EstimatedDays, r.BackCount,
			esc(r.CreatorName), esc(r.DeveloperName), r.CreatedAt.Format("2006-01-02 15:04"),
		))
	}
	c.Header("Content-Disposition", `attachment; filename="requirements-export.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", []byte(sb.String()))
}
