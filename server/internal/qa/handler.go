package qa

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
			httpx.Forbidden(c, "无权限执行该质量测试操作")
			c.Abort()
			return
		}
		c.Next()
	}
}

func (h *Handler) RegisterPublicRoutes(api *gin.RouterGroup) {
	api.GET("/qa/screenshots/:filename", h.serveScreenshot)
}

func (h *Handler) RegisterProtectedRoutes(api *gin.RouterGroup) {
	// Suites
	api.GET("/projects/:id/qa/suites", h.requireProjPerm(auth.PermQAView), h.listSuites)
	api.POST("/projects/:id/qa/suites", h.requireProjPerm(auth.PermQAManage), h.createSuite)
	api.PUT("/projects/:id/qa/suites/:suiteId", h.requireProjPerm(auth.PermQAManage), h.updateSuite)
	api.DELETE("/projects/:id/qa/suites/:suiteId", h.requireProjPerm(auth.PermQAManage), h.deleteSuite)

	// Cases
	api.GET("/projects/:id/qa/cases", h.requireProjPerm(auth.PermQAView), h.listCases)
	api.POST("/projects/:id/qa/cases", h.requireProjPerm(auth.PermQAManage), h.createCase)
	api.PUT("/projects/:id/qa/cases/:caseId", h.requireProjPerm(auth.PermQAManage), h.updateCase)
	api.DELETE("/projects/:id/qa/cases/:caseId", h.requireProjPerm(auth.PermQAManage), h.deleteCase)
	api.POST("/projects/:id/qa/cases/promote", h.requireProjPerm(auth.PermQAManage), h.promoteCases)

	// Fixtures (Test Data / Accounts / Docs)
	api.GET("/projects/:id/qa/fixtures", h.requireProjPerm(auth.PermQAView), h.listFixtures)
	api.POST("/projects/:id/qa/fixtures", h.requireProjPerm(auth.PermQAManage), h.createFixture)
	api.PUT("/projects/:id/qa/fixtures/:fixtureId", h.requireProjPerm(auth.PermQAManage), h.updateFixture)
	api.DELETE("/projects/:id/qa/fixtures/:fixtureId", h.requireProjPerm(auth.PermQAManage), h.deleteFixture)

	// Runner & AI Generator
	api.POST("/projects/:id/qa/run", h.requireProjPerm(auth.PermQAManage), h.runTests)
	api.POST("/projects/:id/qa/ai-generate-cases", h.requireProjPerm(auth.PermQAManage), h.aiGenerateCases)
	api.GET("/projects/:id/qa/runs", h.requireProjPerm(auth.PermQAView), h.listRuns)
	api.GET("/requirements/:id/qa-timeline", h.reqQATimeline)
	api.GET("/qa/runs/:runId", h.getRunDetail)
	api.POST("/qa/runs/:runId/fix-with-ai", auth.RequireGlobalPerm(auth.PermQAManage), h.fixWithAI)
	api.POST("/qa/run-items/:itemId/calibrate-with-ai", auth.RequireGlobalPerm(auth.PermQAManage), h.calibrateWithAI)
}

func (h *Handler) serveScreenshot(c *gin.Context) {
	fn := filepath.Base(c.Param("filename"))
	if fn == "" || fn == "." || fn == ".." || !strings.HasPrefix(fn, "qa_") {
		httpx.BadRequest(c, "无效截图名称")
		return
	}
	full := filepath.Join(h.svc.ScreenshotDir(), fn)
	if _, err := os.Stat(full); err != nil {
		httpx.NotFound(c, "截图不存在")
		return
	}
	c.File(full)
}

// ==================== Suites ====================

func (h *Handler) listSuites(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.TestSuite
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("is_smoke DESC, sort ASC, id ASC").Find(&items).Error
	for i := range items {
		h.db.Model(&model.TestCase{}).Where("tenant_id = ? AND suite_id = ?", p.User.TenantID, items[i].ID).Count(&items[i].CaseCount)
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createSuite(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		IsSmoke     bool   `json:"is_smoke"`
		Sort        int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "测试套件名称必填")
		return
	}
	s := model.TestSuite{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		Name:          strings.TrimSpace(body.Name),
		Description:   strings.TrimSpace(body.Description),
		IsSmoke:       body.IsSmoke,
		Sort:          body.Sort,
		CreatedByName: p.User.Nickname,
	}
	if err := h.db.Create(&s).Error; err != nil {
		httpx.InternalError(c, "创建套件失败")
		return
	}
	httpx.OK(c, s)
}

func (h *Handler) updateSuite(c *gin.Context) {
	p := auth.MustPrincipal(c)
	sid, _ := strconv.ParseUint(c.Param("suiteId"), 10, 64)
	var s model.TestSuite
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, sid).First(&s).Error; err != nil {
		httpx.NotFound(c, "测试套件不存在")
		return
	}
	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		IsSmoke     *bool   `json:"is_smoke"`
		Sort        *int    `json:"sort"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		s.Name = strings.TrimSpace(*body.Name)
	}
	if body.Description != nil {
		s.Description = strings.TrimSpace(*body.Description)
	}
	if body.IsSmoke != nil {
		s.IsSmoke = *body.IsSmoke
	}
	if body.Sort != nil {
		s.Sort = *body.Sort
	}
	_ = h.db.Save(&s).Error
	httpx.OK(c, s)
}

func (h *Handler) deleteSuite(c *gin.Context) {
	p := auth.MustPrincipal(c)
	sid, _ := strconv.ParseUint(c.Param("suiteId"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND suite_id = ?", p.User.TenantID, sid).Delete(&model.TestCase{}).Error
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, sid).Delete(&model.TestSuite{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Cases ====================

func (h *Handler) listCases(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	q := h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid)
	if sidStr := c.Query("suite_id"); sidStr != "" {
		if sid, err := strconv.ParseUint(sidStr, 10, 64); err == nil && sid > 0 {
			q = q.Where("suite_id = ?", sid)
		}
	}
	if ct := strings.TrimSpace(c.Query("case_type")); ct != "" {
		q = q.Where("case_type = ?", ct)
	}
	if rs := strings.TrimSpace(c.Query("review_status")); rs != "" {
		if rs == "approved" {
			q = q.Where("review_status = '' OR review_status = 'approved'")
		} else {
			q = q.Where("review_status = ?", rs)
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR description LIKE ?", like, like)
	}
	var items []model.TestCase
	_ = q.Order("sort ASC, id ASC").Find(&items).Error

	// Enrich with source requirement title & historical pass rate
	type caseRow struct {
		model.TestCase
		SourceReqTitle string `json:"source_req_title,omitempty"`
		RunCount       int64  `json:"run_count"`
		PassCount      int64  `json:"pass_count"`
	}
	reqTitleMap := map[uint64]string{}
	reqIDs := make([]uint64, 0)
	caseIDs := make([]uint64, 0, len(items))
	for _, it := range items {
		caseIDs = append(caseIDs, it.ID)
		if it.SourceReqID > 0 {
			reqIDs = append(reqIDs, it.SourceReqID)
		}
	}
	if len(reqIDs) > 0 {
		var reqs []model.Requirement
		_ = h.db.Select("id, title").Where("tenant_id = ? AND id IN ?", p.User.TenantID, reqIDs).Find(&reqs).Error
		for _, r := range reqs {
			reqTitleMap[r.ID] = r.Title
		}
	}
	type statRow struct {
		CaseID    uint64
		RunCount  int64
		PassCount int64
	}
	statMap := map[uint64]statRow{}
	if len(caseIDs) > 0 {
		var stats []statRow
		_ = h.db.Model(&model.TestRunItem{}).
			Select("case_id, COUNT(*) AS run_count, SUM(CASE WHEN status = 'passed' THEN 1 ELSE 0 END) AS pass_count").
			Where("tenant_id = ? AND case_id IN ?", p.User.TenantID, caseIDs).
			Group("case_id").Scan(&stats).Error
		for _, st := range stats {
			statMap[st.CaseID] = st
		}
	}
	enriched := make([]caseRow, 0, len(items))
	for _, it := range items {
		st := statMap[it.ID]
		enriched = append(enriched, caseRow{
			TestCase:       it,
			SourceReqTitle: reqTitleMap[it.SourceReqID],
			RunCount:       st.RunCount,
			PassCount:      st.PassCount,
		})
	}
	httpx.OK(c, gin.H{"items": enriched})
}

func (h *Handler) reqQATimeline(c *gin.Context) {
	p := auth.MustPrincipal(c)
	reqID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req model.Requirement
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, reqID).First(&req).Error; err != nil {
		httpx.NotFound(c, "需求不存在")
		return
	}
	var proj model.Project
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, req.ProjectID).First(&proj).Error
	gateMode := strings.ToLower(strings.TrimSpace(proj.QAGateMode))
	if gateMode == "" {
		if proj.AutoSmokeTest {
			gateMode = "block"
		} else {
			gateMode = "off"
		}
	}

	var runs []model.TestRun
	_ = h.db.Where("tenant_id = ? AND requirement_id = ?", p.User.TenantID, reqID).Order("id DESC").Limit(20).Find(&runs).Error
	for i := range runs {
		_ = json.Unmarshal([]byte(runs[i].ScreenshotsJSON), &runs[i].Screenshots)
	}

	// 4-type coverage across project test library vs latest run for this requirement
	type typeCov struct {
		CaseType   string `json:"case_type"`
		TotalCases int    `json:"total_cases"`
		RanCases   int    `json:"ran_cases"`
		Passed     int    `json:"passed"`
		Failed     int    `json:"failed"`
	}
	covMap := map[string]*typeCov{
		"api":    {CaseType: "api"},
		"unit":   {CaseType: "unit"},
		"e2e":    {CaseType: "e2e"},
		"manual": {CaseType: "manual"},
	}
	var allCases []model.TestCase
	_ = h.db.Select("id, case_type, enabled").Where("tenant_id = ? AND project_id = ? AND enabled = ?", p.User.TenantID, req.ProjectID, true).Find(&allCases).Error
	for _, tc := range allCases {
		if cRow := covMap[tc.CaseType]; cRow != nil {
			cRow.TotalCases++
		}
	}
	var latestItems []model.TestRunItem
	if len(runs) > 0 {
		_ = h.db.Where("tenant_id = ? AND run_id = ?", p.User.TenantID, runs[0].ID).Order("id ASC").Find(&latestItems).Error
		for i := range latestItems {
			_ = json.Unmarshal([]byte(latestItems[i].ScreenshotsJSON), &latestItems[i].Screenshots)
			if cRow := covMap[latestItems[i].CaseType]; cRow != nil {
				cRow.RanCases++
				if latestItems[i].Status == "passed" {
					cRow.Passed++
				} else if latestItems[i].Status == "failed" {
					cRow.Failed++
				}
			}
		}
	}
	covList := []typeCov{*covMap["api"], *covMap["unit"], *covMap["e2e"], *covMap["manual"]}

	var createdCases []model.TestCase
	_ = h.db.Where("tenant_id = ? AND source_req_id = ?", p.User.TenantID, reqID).Order("id DESC").Find(&createdCases).Error

	httpx.OK(c, gin.H{
		"gate_mode":     gateMode,
		"runs":          runs,
		"latest_items":  latestItems,
		"coverage":      covList,
		"created_cases": createdCases,
	})
}

func (h *Handler) createCase(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		SuiteID     uint64 `json:"suite_id"`
		Name        string `json:"name"`
		CaseType    string `json:"case_type"`
		Priority    string `json:"priority"`
		Description string `json:"description"`
		ConfigJSON  string `json:"config_json"`
		SourceReqID uint64 `json:"source_req_id"`
		Enabled     *bool  `json:"enabled"`
		Sort        int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "用例名称必填")
		return
	}
	if body.CaseType == "" {
		body.CaseType = "api"
	}
	if body.Priority == "" {
		body.Priority = "P1"
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	cfgJSON := strings.TrimSpace(body.ConfigJSON)
	if cfgJSON == "" {
		cfgJSON = "{}"
	}
	tc := model.TestCase{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		SuiteID:       body.SuiteID,
		Name:          strings.TrimSpace(body.Name),
		CaseType:      body.CaseType,
		Priority:      body.Priority,
		Description:   strings.TrimSpace(body.Description),
		ConfigJSON:    cfgJSON,
		SourceReqID:   body.SourceReqID,
		Enabled:       enabled,
		Sort:          body.Sort,
		LastStatus:    "untested",
		CreatedByName: p.User.Nickname,
	}
	if err := h.db.Create(&tc).Error; err != nil {
		httpx.InternalError(c, "创建用例失败")
		return
	}
	httpx.OK(c, tc)
}

func (h *Handler) updateCase(c *gin.Context) {
	p := auth.MustPrincipal(c)
	cid, _ := strconv.ParseUint(c.Param("caseId"), 10, 64)
	var tc model.TestCase
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, cid).First(&tc).Error; err != nil {
		httpx.NotFound(c, "用例不存在")
		return
	}
	var body struct {
		SuiteID     *uint64 `json:"suite_id"`
		Name        *string `json:"name"`
		CaseType    *string `json:"case_type"`
		Priority    *string `json:"priority"`
		Description *string `json:"description"`
		ConfigJSON   *string `json:"config_json"`
		ReviewStatus *string `json:"review_status"`
		Enabled      *bool   `json:"enabled"`
		Sort         *int    `json:"sort"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.SuiteID != nil {
		tc.SuiteID = *body.SuiteID
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		tc.Name = strings.TrimSpace(*body.Name)
	}
	if body.CaseType != nil && *body.CaseType != "" {
		tc.CaseType = *body.CaseType
	}
	if body.Priority != nil && *body.Priority != "" {
		tc.Priority = *body.Priority
	}
	if body.Description != nil {
		tc.Description = strings.TrimSpace(*body.Description)
	}
	if body.ConfigJSON != nil {
		tc.ConfigJSON = strings.TrimSpace(*body.ConfigJSON)
	}
	if body.ReviewStatus != nil && (*body.ReviewStatus == "approved" || *body.ReviewStatus == "pending") {
		tc.ReviewStatus = *body.ReviewStatus
	}
	if body.Enabled != nil {
		tc.Enabled = *body.Enabled
	}
	if body.Sort != nil {
		tc.Sort = *body.Sort
	}
	_ = h.db.Save(&tc).Error
	httpx.OK(c, tc)
}

func (h *Handler) deleteCase(c *gin.Context) {
	p := auth.MustPrincipal(c)
	cid, _ := strconv.ParseUint(c.Param("caseId"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, cid).Delete(&model.TestCase{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) promoteCases(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		CaseIDs       []uint64 `json:"case_ids"`
		RequirementID uint64   `json:"requirement_id"`
		AddToSmoke    bool     `json:"add_to_smoke"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	cnt, err := h.svc.PromoteCases(p.User.TenantID, pid, body.CaseIDs, body.RequirementID, body.AddToSmoke)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "质量测试", "晋升正式测试用例", fmt.Sprintf("项目 #%d 晋升 %d 条 AI 待审用例为正式回归用例（加入冒烟=%v）", pid, cnt, body.AddToSmoke), "")
	httpx.OK(c, gin.H{"promoted": cnt})
}

// ==================== Fixtures ====================

func (h *Handler) listFixtures(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.TestFixture
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("category ASC, id ASC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) createFixture(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		Name        string `json:"name"`
		Category    string `json:"category"`
		KeyName     string `json:"key_name"`
		Content     string `json:"content"`
		Description string `json:"description"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "资料名称必填")
		return
	}
	if body.Category == "" {
		body.Category = "env"
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	f := model.TestFixture{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		Name:          strings.TrimSpace(body.Name),
		Category:      body.Category,
		KeyName:       strings.TrimSpace(body.KeyName),
		Content:       body.Content,
		Description:   strings.TrimSpace(body.Description),
		Enabled:       enabled,
		CreatedByName: p.User.Nickname,
	}
	if err := h.db.Create(&f).Error; err != nil {
		httpx.InternalError(c, "保存测试资料失败")
		return
	}
	httpx.OK(c, f)
}

func (h *Handler) updateFixture(c *gin.Context) {
	p := auth.MustPrincipal(c)
	fid, _ := strconv.ParseUint(c.Param("fixtureId"), 10, 64)
	var f model.TestFixture
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, fid).First(&f).Error; err != nil {
		httpx.NotFound(c, "测试资料不存在")
		return
	}
	var body struct {
		Name        *string `json:"name"`
		Category    *string `json:"category"`
		KeyName     *string `json:"key_name"`
		Content     *string `json:"content"`
		Description *string `json:"description"`
		Enabled     *bool   `json:"enabled"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		f.Name = strings.TrimSpace(*body.Name)
	}
	if body.Category != nil && *body.Category != "" {
		f.Category = *body.Category
	}
	if body.KeyName != nil {
		f.KeyName = strings.TrimSpace(*body.KeyName)
	}
	if body.Content != nil {
		f.Content = *body.Content
	}
	if body.Description != nil {
		f.Description = strings.TrimSpace(*body.Description)
	}
	if body.Enabled != nil {
		f.Enabled = *body.Enabled
	}
	_ = h.db.Save(&f).Error
	httpx.OK(c, f)
}

func (h *Handler) deleteFixture(c *gin.Context) {
	p := auth.MustPrincipal(c)
	fid, _ := strconv.ParseUint(c.Param("fixtureId"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, fid).Delete(&model.TestFixture{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Runner, History, AI Generator & Auto-Fix ====================

func (h *Handler) runTests(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body RunTestsRequest
	_ = c.ShouldBindJSON(&body)
	body.ProjectID = pid
	if body.TriggerSource == "" {
		body.TriggerSource = "manual"
	}
	if c.Query("sync") == "1" || h.jobs == nil {
		run, items, err := h.svc.RunTests(p.User.TenantID, p.User.ID, p.User.Nickname, body)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		h.audit.Record(c, "质量测试", "执行自动化测试", fmt.Sprintf("项目 #%d 执行 Run #%d（%s -> %s）", pid, run.ID, run.SuiteName, run.Status), "")
		httpx.OK(c, gin.H{"run": run, "items": items})
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	reqCopy := body
	title := fmt.Sprintf("执行自动化测试（项目 #%d）", pid)
	if reqCopy.SmokeOnly {
		title = fmt.Sprintf("执行 P0 冒烟回归（项目 #%d）", pid)
	}
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindQARun,
		Title:         title,
		InitialMsg:    "已调度执行节点运行 API / 单测 / Playwright E2E 自动化测试...",
		TargetPath:    "/qa",
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("正在本地节点执行自动化测试套件与截图采集，请稍候...")
		run, items, err := h.svc.RunTests(tenantID, userID, userName, reqCopy)
		if err != nil {
			return nil, err
		}
		return gin.H{"run": run, "items": items}, nil
	})
	if err != nil {
		httpx.InternalError(c, "创建自动化测试后台任务失败")
		return
	}
	h.audit.Record(c, "质量测试", "执行自动化测试", fmt.Sprintf("项目 #%d 已启动后台自动化测试任务 #%d", pid, job.ID), "")
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func (h *Handler) aiGenerateCases(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		SuiteID       uint64 `json:"suite_id"`
		RequirementID uint64 `json:"requirement_id"`
		ExtraPrompt   string `json:"extra_prompt"`
	}
	_ = c.ShouldBindJSON(&body)
	if c.Query("sync") == "1" || h.jobs == nil {
		items, err := h.svc.AIGenerateCases(p.User.TenantID, p.User.ID, p.User.Nickname, pid, body.SuiteID, body.RequirementID, body.ExtraPrompt)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		h.audit.Record(c, "质量测试", "AI 生成用例", fmt.Sprintf("项目 #%d AI 生成 %d 条自动化测试用例", pid, len(items)), "")
		httpx.OK(c, gin.H{"items": items, "count": len(items)})
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	suiteID, reqID, extra := body.SuiteID, body.RequirementID, body.ExtraPrompt
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     pid,
		Kind:          asyncjob.KindQAAIGen,
		Title:         fmt.Sprintf("AI 一键生成测试用例（项目 #%d）", pid),
		InitialMsg:    "正在读取项目规范、测试夹具与需求上下文，准备生成自动化用例...",
		TargetPath:    "/qa",
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("大模型正在编写 API / 单测 / Playwright E2E 用例并入库（通常需 25～60 秒）...")
		items, err := h.svc.AIGenerateCases(tenantID, userID, userName, pid, suiteID, reqID, extra)
		if err != nil {
			return nil, err
		}
		return gin.H{"items": items, "count": len(items)}, nil
	})
	if err != nil {
		httpx.InternalError(c, "创建 AI 生成用例后台任务失败")
		return
	}
	h.audit.Record(c, "质量测试", "AI 生成用例", fmt.Sprintf("项目 #%d 已启动后台 AI 生成用例任务 #%d", pid, job.ID), "")
	httpx.OK(c, gin.H{"job": job, "async": true})
}

func decodeRunScreenshots(r *model.TestRun) {
	if r.ScreenshotsJSON != "" {
		_ = json.Unmarshal([]byte(r.ScreenshotsJSON), &r.Screenshots)
	}
	if r.Screenshots == nil {
		r.Screenshots = []string{}
	}
}

func decodeRunItemScreenshots(it *model.TestRunItem) {
	if it.ScreenshotsJSON != "" {
		_ = json.Unmarshal([]byte(it.ScreenshotsJSON), &it.Screenshots)
	}
	if it.Screenshots == nil {
		it.Screenshots = []string{}
	}
}

func (h *Handler) listRuns(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.TestRun
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("id DESC").Limit(30).Find(&items).Error
	for i := range items {
		decodeRunScreenshots(&items[i])
	}
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) getRunDetail(c *gin.Context) {
	p := auth.MustPrincipal(c)
	runID, _ := strconv.ParseUint(c.Param("runId"), 10, 64)
	var run model.TestRun
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, runID).First(&run).Error; err != nil {
		httpx.NotFound(c, "执行记录不存在")
		return
	}
	decodeRunScreenshots(&run)
	var items []model.TestRunItem
	_ = h.db.Where("run_id = ?", run.ID).Order("id ASC").Find(&items).Error
	for i := range items {
		decodeRunItemScreenshots(&items[i])
	}
	httpx.OK(c, gin.H{"run": run, "items": items})
}

func (h *Handler) fixWithAI(c *gin.Context) {
	p := auth.MustPrincipal(c)
	runID, _ := strconv.ParseUint(c.Param("runId"), 10, 64)
	res, err := h.svc.TriggerFixFromRun(p.User.TenantID, p.User.ID, p.User.Nickname, runID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "质量测试", "失败用例回传 AI 修复", fmt.Sprintf("Run #%d 失败用例回传 AI 自动修复", runID), "")
	httpx.OK(c, res)
}

func (h *Handler) calibrateWithAI(c *gin.Context) {
	p := auth.MustPrincipal(c)
	itemID, _ := strconv.ParseUint(c.Param("itemId"), 10, 64)
	var item model.TestRunItem
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, itemID).First(&item).Error; err != nil {
		httpx.NotFound(c, "测试执行明细不存在")
		return
	}
	var run model.TestRun
	_ = h.db.First(&run, item.RunID).Error
	if c.Query("sync") == "1" || h.jobs == nil {
		res, err := h.svc.CalibrateCaseWithAI(p.User.TenantID, p.User.ID, p.User.Nickname, itemID)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		httpx.OK(c, res)
		return
	}
	tenantID, userID, userName := p.User.TenantID, p.User.ID, p.User.Nickname
	job, err := h.jobs.Start(asyncjob.StartSpec{
		TenantID:      tenantID,
		ProjectID:     run.ProjectID,
		Kind:          asyncjob.KindQACalibrate,
		Title:         fmt.Sprintf("AI 校准用例「%s」并复测", item.CaseName),
		InitialMsg:    "正在分析真实接口响应、报错日志与代码变更，校准测试断言配置...",
		TargetPath:    "/qa",
		CreatedBy:     userID,
		CreatedByName: userName,
	}, func(report func(string)) (any, error) {
		report("大模型正在修复测试用例配置并自动触发单条复测验证...")
		return h.svc.CalibrateCaseWithAI(tenantID, userID, userName, itemID)
	})
	if err != nil {
		httpx.InternalError(c, "创建后台校准任务失败")
		return
	}
	h.audit.Record(c, "质量测试", "AI 校准测试用例", fmt.Sprintf("启动后台校准任务 #%d（RunItem #%d %s）", job.ID, itemID, item.CaseName), "")
	httpx.OK(c, gin.H{"job": job, "async": true})
}
