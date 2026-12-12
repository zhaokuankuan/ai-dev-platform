package dashboard

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db        *gorm.DB
	authSvc   *auth.Service
	telemetry store.TelemetryStore
}

func NewHandler(db *gorm.DB, authSvc *auth.Service, telemetry store.TelemetryStore) *Handler {
	return &Handler{db: db, authSvc: authSvc, telemetry: telemetry}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/dashboard/summary", h.Summary)
	rg.GET("/dashboard/flowboard", h.FlowBoard)
	rg.GET("/dashboard/gantt", h.Gantt)
	rg.GET("/dashboard/analytics", h.Analytics)
	rg.GET("/dashboard/recent-logs", h.RecentLogs)
	rg.GET("/me/todos", h.MyTodos)
}

func (h *Handler) projectScope(c *gin.Context, p *auth.Principal) ([]uint64, bool, bool) {
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		return nil, false, false
	}
	if pidStr := c.Query("project_id"); pidStr != "" {
		if pid, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pid > 0 {
			if !all {
				allowed := false
				for _, id := range ids {
					if id == pid {
						allowed = true
						break
					}
				}
				if !allowed {
					return []uint64{}, false, true
				}
			}
			return []uint64{pid}, false, true
		}
	}
	return ids, all, true
}

func (h *Handler) Summary(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询项目范围失败")
		return
	}

	projQ := h.db.Model(&model.Project{}).Where("tenant_id = ? AND status = ?", p.User.TenantID, model.ProjectStatusActive)
	reqQ := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status != ?", p.User.TenantID, model.ReqStatusDeleted)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{
				"active_projects": 0, "total_requirements": 0, "in_progress": 0,
				"pending_review": 0, "pending_test": 0, "completed": 0,
				"bug_count": 0, "rework_count": 0, "total_points": 0.0, "total_days": 0.0,
				"clickhouse_enabled": h.telemetry.IsClickHouseEnabled(),
			})
			return
		}
		projQ = projQ.Where("id IN ?", ids)
		reqQ = reqQ.Where("project_id IN ?", ids)
	}

	var activeProjects int64
	projQ.Count(&activeProjects)

	var reqs []model.Requirement
	_ = reqQ.Find(&reqs).Error

	var inProgress, pendingReview, pendingTest, completed, bugCount, reworkCount int
	var totalPoints, totalDays float64
	for _, r := range reqs {
		totalPoints += r.BillingPoints
		totalDays += r.EstimatedDays
		if r.Category == model.ReqCatBugfix {
			bugCount++
		}
		if r.BackCount > 0 {
			reworkCount++
		}
		switch r.Status {
		case model.ReqStatusReviewPending:
			pendingReview++
		case model.ReqStatusDevPending, model.ReqStatusInDev, model.ReqStatusPendingRelease:
			inProgress++
		case model.ReqStatusTesting:
			pendingTest++
		case model.ReqStatusCompleted:
			completed++
		}
	}

	httpx.OK(c, gin.H{
		"active_projects":    activeProjects,
		"total_requirements": len(reqs),
		"in_progress":        inProgress,
		"pending_review":     pendingReview,
		"pending_test":       pendingTest,
		"completed":          completed,
		"bug_count":          bugCount,
		"rework_count":       reworkCount,
		"total_points":       math.Round(totalPoints*100) / 100,
		"total_days":         math.Round(totalDays*100) / 100,
		"clickhouse_enabled": h.telemetry.IsClickHouseEnabled(),
	})
}

func (h *Handler) FlowBoard(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询失败")
		return
	}
	includeDraft := c.Query("include_draft") == "1"
	includeDeleted := c.Query("include_deleted") == "1"

	statuses := []int{
		model.ReqStatusReviewPending,
		model.ReqStatusDevPending,
		model.ReqStatusRejected,
		model.ReqStatusInDev,
		model.ReqStatusPendingRelease,
		model.ReqStatusTesting,
		model.ReqStatusCompleted,
	}
	if includeDraft {
		statuses = append([]int{model.ReqStatusDraft}, statuses...)
	}
	if includeDeleted {
		statuses = append(statuses, model.ReqStatusDeleted)
	}

	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status IN ?", p.User.TenantID, statuses)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{"columns": []any{}, "prereq_edges": []any{}})
			return
		}
		q = q.Where("project_id IN ?", ids)
	}
	if epicStr := c.Query("epic_id"); epicStr != "" {
		if eid, err := strconv.ParseUint(epicStr, 10, 64); err == nil && eid > 0 {
			q = q.Where("epic_id = ?", eid)
		}
	}
	var reqs []model.Requirement
	_ = q.Order("status_changed_at DESC, id DESC").Find(&reqs).Error

	// Lookup maps
	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	uMap := map[uint64]string{}
	for _, u := range users {
		uMap[u.ID] = u.Nickname
	}
	var projs []model.Project
	_ = h.db.Select("id, name, test_env_url, test_session_name, test_start_cmd, test_status, test_status_msg").Where("tenant_id = ?", p.User.TenantID).Find(&projs).Error
	pMap := map[uint64]model.Project{}
	for _, pr := range projs {
		pMap[pr.ID] = pr
	}
	var epics []model.ProjectEpic
	_ = h.db.Select("id, title, version_tag").Where("tenant_id = ?", p.User.TenantID).Find(&epics).Error
	eMap := map[uint64]model.ProjectEpic{}
	for _, ep := range epics {
		eMap[ep.ID] = ep
	}

	// Latest test report per requirement & queued workflow runs
	latestReport := map[uint64]model.RequirementTestReport{}
	queuedReq := map[uint64]bool{}
	if len(reqs) > 0 {
		idsAll := make([]uint64, 0, len(reqs))
		for _, r := range reqs {
			idsAll = append(idsAll, r.ID)
		}
		var reps []model.RequirementTestReport
		_ = h.db.Where("tenant_id = ? AND requirement_id IN ?", p.User.TenantID, idsAll).Order("id DESC").Find(&reps).Error
		for _, rep := range reps {
			if _, exists := latestReport[rep.RequirementID]; !exists {
				latestReport[rep.RequirementID] = rep
			}
		}
		var qRuns []model.WorkflowRun
		_ = h.db.Select("requirement_id").Where("tenant_id = ? AND requirement_id IN ? AND status = ?", p.User.TenantID, idsAll, model.WfRunPending).Find(&qRuns).Error
		for _, qr := range qRuns {
			queuedReq[qr.RequirementID] = true
		}
	}

	reqIDs := make([]uint64, 0, len(reqs))
	for _, r := range reqs {
		reqIDs = append(reqIDs, r.ID)
	}
	var edges []model.RequirementPrereq
	if len(reqIDs) > 0 {
		_ = h.db.Where("requirement_id IN ? OR prereq_id IN ?", reqIDs, reqIDs).Find(&edges).Error
	}
	upCount := map[uint64]int{}
	downCount := map[uint64]int{}
	upIDsByReq := map[uint64][]uint64{}
	allUpIDSet := map[uint64]bool{}
	type edgeDTO struct {
		RequirementID uint64 `json:"requirement_id"`
		PrereqID      uint64 `json:"prereq_id"`
	}
	edgeDTOs := make([]edgeDTO, 0, len(edges))
	for _, e := range edges {
		upCount[e.RequirementID]++
		downCount[e.PrereqID]++
		upIDsByReq[e.RequirementID] = append(upIDsByReq[e.RequirementID], e.PrereqID)
		allUpIDSet[e.PrereqID] = true
		edgeDTOs = append(edgeDTOs, edgeDTO{RequirementID: e.RequirementID, PrereqID: e.PrereqID})
	}
	reqStatusMap := map[uint64]int{}
	for _, r := range reqs {
		reqStatusMap[r.ID] = r.Status
	}
	missingUpIDs := make([]uint64, 0)
	for id := range allUpIDSet {
		if _, ok := reqStatusMap[id]; !ok {
			missingUpIDs = append(missingUpIDs, id)
		}
	}
	if len(missingUpIDs) > 0 {
		var extraReqs []model.Requirement
		_ = h.db.Select("id, status").Where("id IN ?", missingUpIDs).Find(&extraReqs).Error
		for _, er := range extraReqs {
			reqStatusMap[er.ID] = er.Status
		}
	}

	type cardDTO struct {
		ID              uint64    `json:"id"`
		ProjectID       uint64    `json:"project_id"`
		ProjectName     string    `json:"project_name"`
		Title           string    `json:"title"`
		Category        int       `json:"category"`
		Status          int       `json:"status"`
		ExecMode        int       `json:"exec_mode"`
		Progress        int       `json:"progress"`
		BillingPoints   float64   `json:"billing_points"`
		BackCount       int       `json:"back_count"`
		AILocked        bool      `json:"ai_locked"`
		CreatorName     string    `json:"creator_name"`
		DeveloperName   string    `json:"developer_name"`
		DwellSeconds    int64     `json:"dwell_seconds"`
		PrereqCount     int       `json:"prereq_count"`
		UnmetPrereqIDs  []uint64  `json:"unmet_prereq_ids"`
		PrereqBlocked   bool      `json:"prereq_blocked"`
		DownstreamCount int       `json:"downstream_count"`
		StatusChangedAt time.Time `json:"status_changed_at"`
		TestEnvURL       string    `json:"test_env_url"`
		TestSessionName  string    `json:"test_session_name"`
		HasTestCmd       bool      `json:"has_test_cmd"`
		TestStatus       string    `json:"test_status"`
		LatestTestStatus string    `json:"latest_test_status"`
		TestPassedCount  int       `json:"test_passed_count"`
		TestFailedCount  int       `json:"test_failed_count"`
		QueuedWorkflow   bool      `json:"queued_workflow"`
		EpicID           uint64    `json:"epic_id"`
		EpicTitle        string    `json:"epic_title"`
		EpicVersionTag   string    `json:"epic_version_tag"`
	}

	byStatus := map[int][]cardDTO{}
	now := time.Now()
	for _, r := range reqs {
		ref := r.StatusChangedAt
		if ref.IsZero() {
			ref = r.UpdatedAt
		}
		dwell := int64(now.Sub(ref).Seconds())
		if dwell < 0 {
			dwell = 0
		}
		pr := pMap[r.ProjectID]
		rep := latestReport[r.ID]
		unmetIDs := make([]uint64, 0)
		for _, pid := range upIDsByReq[r.ID] {
			if st, ok := reqStatusMap[pid]; ok && !model.IsPrereqSatisfiedStatus(st) {
				unmetIDs = append(unmetIDs, pid)
			}
		}
		byStatus[r.Status] = append(byStatus[r.Status], cardDTO{
			ID:               r.ID,
			ProjectID:        r.ProjectID,
			ProjectName:      pr.Name,
			Title:            r.Title,
			Category:         r.Category,
			Status:           r.Status,
			ExecMode:         r.ExecMode,
			Progress:         r.Progress,
			BillingPoints:    r.BillingPoints,
			BackCount:        r.BackCount,
			AILocked:         r.AILocked,
			CreatorName:      uMap[r.CreatedBy],
			DeveloperName:    uMap[r.DeveloperID],
			DwellSeconds:     dwell,
			PrereqCount:      upCount[r.ID],
			UnmetPrereqIDs:   unmetIDs,
			PrereqBlocked:    len(unmetIDs) > 0 && !model.IsPrereqSatisfiedStatus(r.Status),
			DownstreamCount:  downCount[r.ID],
			StatusChangedAt:  ref,
			TestEnvURL:       pr.TestEnvURL,
			TestSessionName:  pr.TestSessionName,
			HasTestCmd:       strings.TrimSpace(pr.TestStartCmd) != "",
			TestStatus:       pr.TestStatus,
			LatestTestStatus: rep.Status,
			TestPassedCount:  rep.PassedCount,
			TestFailedCount:  rep.FailedCount,
			QueuedWorkflow:   queuedReq[r.ID],
			EpicID:           r.EpicID,
			EpicTitle:        eMap[r.EpicID].Title,
			EpicVersionTag:   eMap[r.EpicID].VersionTag,
		})
	}

	statusNames := map[int]string{
		model.ReqStatusDraft:          "草稿",
		model.ReqStatusReviewPending:  "需求待审",
		model.ReqStatusDevPending:     "开发待审",
		model.ReqStatusRejected:       "已打回",
		model.ReqStatusInDev:          "开发中",
		model.ReqStatusPendingRelease: "待上线",
		model.ReqStatusTesting:        "待测试",
		model.ReqStatusCompleted:      "已完成",
		model.ReqStatusDeleted:        "回收站",
	}

	type columnDTO struct {
		Status          int       `json:"status"`
		Name            string    `json:"name"`
		Count           int       `json:"count"`
		TotalPoints     float64   `json:"total_points"`
		MedianDwellSecs int64     `json:"median_dwell_seconds"`
		MaxDwellSecs    int64     `json:"max_dwell_seconds"`
		Cards           []cardDTO `json:"cards"`
	}

	columns := make([]columnDTO, 0, len(statuses))
	for _, st := range statuses {
		cards := byStatus[st]
		if cards == nil {
			cards = []cardDTO{}
		}
		var pts float64
		dwells := make([]int64, 0, len(cards))
		for _, cd := range cards {
			pts += cd.BillingPoints
			dwells = append(dwells, cd.DwellSeconds)
		}
		var med, maxD int64
		if len(dwells) > 0 {
			sort.Slice(dwells, func(i, j int) bool { return dwells[i] < dwells[j] })
			maxD = dwells[len(dwells)-1]
			med = dwells[len(dwells)/2]
		}
		columns = append(columns, columnDTO{
			Status:          st,
			Name:            statusNames[st],
			Count:           len(cards),
			TotalPoints:     math.Round(pts*100) / 100,
			MedianDwellSecs: med,
			MaxDwellSecs:    maxD,
			Cards:           cards,
		})
	}

	httpx.OK(c, gin.H{"columns": columns, "prereq_edges": edgeDTOs})
}

func (h *Handler) Analytics(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询失败")
		return
	}
	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status NOT IN ?", p.User.TenantID, []int{model.ReqStatusDeleted, model.ReqStatusDraft})
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{"status_distribution": []any{}, "member_stats": []any{}, "func_area_stats": []any{}, "monthly_trend": []any{}})
			return
		}
		q = q.Where("project_id IN ?", ids)
	}
	var reqs []model.Requirement
	_ = q.Find(&reqs).Error

	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	uMap := map[uint64]string{}
	for _, u := range users {
		uMap[u.ID] = u.Nickname
	}
	var fas []model.ProjectFuncArea
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&fas).Error
	faMap := map[uint64]string{}
	for _, fa := range fas {
		faMap[fa.ID] = fa.Name
	}

	// 1. Status distribution
	type stDist struct {
		Status int     `json:"status"`
		Count  int     `json:"count"`
		Points float64 `json:"points"`
	}
	stAgg := map[int]*stDist{}
	// 2. Member workload
	type memRow struct {
		UserID         uint64 `json:"user_id"`
		Name           string `json:"name"`
		InDev          int    `json:"in_dev"`
		PendingRelease int    `json:"pending_release"`
		Testing        int    `json:"testing"`
		Completed      int    `json:"completed"`
		Total          int    `json:"total"`
	}
	memAgg := map[uint64]*memRow{}
	// 3. Func area stats (feature count, bug ratio, query ratio)
	type faRow struct {
		FuncAreaID   uint64  `json:"func_area_id"`
		Name         string  `json:"name"`
		Total        int     `json:"total"`
		FeatureCount int     `json:"feature_count"`
		BugCount     int     `json:"bug_count"`
		QueryCount   int     `json:"query_count"`
		BugRatio     float64 `json:"bug_ratio"`
		QueryRatio   float64 `json:"query_ratio"`
	}
	faAgg := map[uint64]*faRow{}
	// 4. Monthly trend (last 6 months)
	type mRow struct {
		Month     string `json:"month"`
		Created   int    `json:"created"`
		Completed int    `json:"completed"`
	}
	monthAgg := map[string]*mRow{}

	for _, r := range reqs {
		sd := stAgg[r.Status]
		if sd == nil {
			sd = &stDist{Status: r.Status}
			stAgg[r.Status] = sd
		}
		sd.Count++
		sd.Points = math.Round((sd.Points+r.BillingPoints)*100) / 100

		mr := memAgg[r.CreatedBy]
		if mr == nil {
			mr = &memRow{UserID: r.CreatedBy, Name: uMap[r.CreatedBy]}
			memAgg[r.CreatedBy] = mr
		}
		mr.Total++
		switch r.Status {
		case model.ReqStatusInDev:
			mr.InDev++
		case model.ReqStatusPendingRelease:
			mr.PendingRelease++
		case model.ReqStatusTesting:
			mr.Testing++
		case model.ReqStatusCompleted:
			mr.Completed++
		}

		faName := faMap[r.FuncAreaID]
		if faName == "" {
			faName = "待判定"
		}
		fr := faAgg[r.FuncAreaID]
		if fr == nil {
			fr = &faRow{FuncAreaID: r.FuncAreaID, Name: faName}
			faAgg[r.FuncAreaID] = fr
		}
		fr.Total++
		if r.Category == model.ReqCatFeature {
			fr.FeatureCount++
		} else if r.Category == model.ReqCatBugfix {
			fr.BugCount++
		} else if r.Category == model.ReqCatQuery {
			fr.QueryCount++
		}

		cm := r.CreatedAt.Format("2006-01")
		if monthAgg[cm] == nil {
			monthAgg[cm] = &mRow{Month: cm}
		}
		monthAgg[cm].Created++
		if r.TestedAt != nil {
			tm := r.TestedAt.Format("2006-01")
			if monthAgg[tm] == nil {
				monthAgg[tm] = &mRow{Month: tm}
			}
			monthAgg[tm].Completed++
		}
	}

	statusList := make([]stDist, 0, len(stAgg))
	for _, v := range stAgg {
		statusList = append(statusList, *v)
	}
	memList := make([]memRow, 0, len(memAgg))
	for _, v := range memAgg {
		memList = append(memList, *v)
	}
	sort.Slice(memList, func(i, j int) bool { return memList[i].Total > memList[j].Total })

	faList := make([]faRow, 0, len(faAgg))
	for _, v := range faAgg {
		if v.FeatureCount > 0 {
			v.BugRatio = math.Round(float64(v.BugCount)/float64(v.FeatureCount)*100) / 100
		}
		if v.Total > 0 {
			v.QueryRatio = math.Round(float64(v.QueryCount)/float64(v.Total)*1000) / 10
		}
		faList = append(faList, *v)
	}
	sort.Slice(faList, func(i, j int) bool { return faList[i].Total > faList[j].Total })

	monthList := make([]mRow, 0, len(monthAgg))
	for _, v := range monthAgg {
		monthList = append(monthList, *v)
	}
	sort.Slice(monthList, func(i, j int) bool { return monthList[i].Month < monthList[j].Month })

	httpx.OK(c, gin.H{
		"status_distribution": statusList,
		"member_stats":        memList,
		"func_area_stats":     faList,
		"monthly_trend":       monthList,
	})
}

func (h *Handler) RecentLogs(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询失败")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if limit < 1 || limit > 100 {
		limit = 20
	}
	q := h.db.Model(&model.RequirementLog{}).Where("tenant_id = ?", p.User.TenantID)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, []any{})
			return
		}
		q = q.Where("project_id IN ?", ids)
	}
	var logs []model.RequirementLog
	_ = q.Order("created_at DESC, id DESC").Limit(limit).Find(&logs).Error
	httpx.OK(c, logs)
}

func (h *Handler) Gantt(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, ok := h.projectScope(c, p)
	if !ok {
		httpx.InternalError(c, "查询甘特图失败")
		return
	}
	q := h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND status NOT IN ?", p.User.TenantID, []int{model.ReqStatusDeleted, model.ReqStatusDraft})
	if !all {
		if len(ids) == 0 {
			now := time.Now()
			httpx.OK(c, gin.H{"items": []any{}, "range_start": now, "range_end": now.Add(24 * time.Hour)})
			return
		}
		q = q.Where("project_id IN ?", ids)
	}
	var reqs []model.Requirement
	_ = q.Order("id DESC").Limit(100).Find(&reqs).Error
	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	uMap := map[uint64]string{}
	for _, u := range users {
		uMap[u.ID] = u.Nickname
	}
	var projs []model.Project
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&projs).Error
	pMap := map[uint64]model.Project{}
	for _, pr := range projs {
		pMap[pr.ID] = pr
	}
	type ganttRow struct {
		ID              uint64    `json:"id"`
		ProjectID       uint64    `json:"project_id"`
		ProjectName     string    `json:"project_name"`
		Title           string    `json:"title"`
		Status          int       `json:"status"`
		Progress        int       `json:"progress"`
		BackCount       int       `json:"back_count"`
		EstimatedDays   float64   `json:"estimated_days"`
		DeveloperName   string    `json:"developer_name"`
		StartAt         time.Time `json:"start_at"`
		EndAt           time.Time `json:"end_at"`
		IsReworkWaiting bool      `json:"is_rework_waiting"`
	}
	rows := make([]ganttRow, 0, len(reqs))
	var rangeStart, rangeEnd time.Time
	for _, r := range reqs {
		start := r.CreatedAt
		if r.DevStartedAt != nil {
			start = *r.DevStartedAt
		}
		days := r.EstimatedDays
		if days <= 0 {
			days = 1
		}
		end := start.Add(time.Duration(days*24) * time.Hour)
		if r.TestedAt != nil {
			end = *r.TestedAt
		} else if r.DevDoneAt != nil {
			end = *r.DevDoneAt
		}
		if end.Before(start) {
			end = start.Add(24 * time.Hour)
		}
		if rangeStart.IsZero() || start.Before(rangeStart) {
			rangeStart = start
		}
		if rangeEnd.IsZero() || end.After(rangeEnd) {
			rangeEnd = end
		}
		rows = append(rows, ganttRow{
			ID:              r.ID,
			ProjectID:       r.ProjectID,
			ProjectName:     pMap[r.ProjectID].Name,
			Title:           r.Title,
			Status:          r.Status,
			Progress:        r.Progress,
			BackCount:       r.BackCount,
			EstimatedDays:   days,
			DeveloperName:   uMap[r.DeveloperID],
			StartAt:         start,
			EndAt:           end,
			IsReworkWaiting: r.Status == model.ReqStatusDevPending && r.BackCount > 0,
		})
	}
	if rangeStart.IsZero() {
		rangeStart = time.Now()
		rangeEnd = rangeStart.Add(24 * time.Hour)
	}
	httpx.OK(c, gin.H{
		"items":       rows,
		"range_start": rangeStart,
		"range_end":   rangeEnd,
	})
}

// MyTodos aggregates 4 actionable work buckets scoped to the current user's accessible projects & permissions:
// 1) pending_review  2) dev_or_rework  3) pending_test  4) qa_failures
func (h *Handler) MyTodos(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		httpx.InternalError(c, "查询待办失败")
		return
	}

	type todoItem struct {
		ID          uint64    `json:"id"`
		Kind        string    `json:"kind"` // pending_review | dev_or_rework | pending_test | qa_failures
		ProjectID   uint64    `json:"project_id"`
		ProjectName string    `json:"project_name"`
		Title       string    `json:"title"`
		Subtitle    string    `json:"subtitle"`
		Status      int       `json:"status,omitempty"`
		BackCount   int       `json:"back_count,omitempty"`
		TargetPath  string    `json:"target_path"`
		UpdatedAt   time.Time `json:"updated_at"`
	}

	reviewList := make([]todoItem, 0)
	devList := make([]todoItem, 0)
	testList := make([]todoItem, 0)
	qaList := make([]todoItem, 0)

	if !all && len(ids) == 0 {
		httpx.OK(c, gin.H{
			"total": 0,
			"counts": gin.H{
				"pending_review": 0,
				"dev_or_rework":  0,
				"pending_test":   0,
				"qa_failures":    0,
			},
			"items": gin.H{
				"pending_review": reviewList,
				"dev_or_rework":  devList,
				"pending_test":   testList,
				"qa_failures":    qaList,
			},
		})
		return
	}

	projQ := h.db.Model(&model.Project{}).Where("tenant_id = ? AND status = ?", p.User.TenantID, model.ProjectStatusActive)
	if !all {
		projQ = projQ.Where("id IN ?", ids)
	}
	var projects []model.Project
	_ = projQ.Find(&projects).Error
	projName := map[uint64]string{}
	activeProjIDs := make([]uint64, 0, len(projects))
	for _, pr := range projects {
		projName[pr.ID] = pr.Name
		activeProjIDs = append(activeProjIDs, pr.ID)
	}
	if len(activeProjIDs) == 0 {
		httpx.OK(c, gin.H{
			"total": 0,
			"counts": gin.H{"pending_review": 0, "dev_or_rework": 0, "pending_test": 0, "qa_failures": 0},
			"items":  gin.H{"pending_review": reviewList, "dev_or_rework": devList, "pending_test": testList, "qa_failures": qaList},
		})
		return
	}

	// Cache per-project permission checks
	canReview := map[uint64]bool{}
	canDev := map[uint64]bool{}
	canTest := map[uint64]bool{}
	canQA := map[uint64]bool{}
	for _, pid := range activeProjIDs {
		canReview[pid] = h.authSvc.HasProjectPerm(p, pid, auth.PermReqReview)
		canDev[pid] = h.authSvc.HasAnyProjectPerm(p, pid, auth.PermDevStart, auth.PermDevUpdateProgress)
		canTest[pid] = h.authSvc.HasAnyProjectPerm(p, pid, auth.PermReqTestConfirm, auth.PermReqRelease)
		canQA[pid] = h.authSvc.HasAnyProjectPerm(p, pid, auth.PermQAView, auth.PermQAManage)
	}

	var reqs []model.Requirement
	_ = h.db.Where("tenant_id = ? AND project_id IN ? AND status IN ?",
		p.User.TenantID, activeProjIDs,
		[]int{model.ReqStatusReviewPending, model.ReqStatusDevPending, model.ReqStatusRejected, model.ReqStatusInDev, model.ReqStatusPendingRelease, model.ReqStatusTesting},
	).Order("updated_at DESC, id DESC").Limit(150).Find(&reqs).Error

	for _, r := range reqs {
		path := "/requirements?project_id=" + strconv.FormatUint(r.ProjectID, 10) + "&req_id=" + strconv.FormatUint(r.ID, 10)
		switch r.Status {
		case model.ReqStatusReviewPending:
			if canReview[r.ProjectID] && len(reviewList) < 25 {
				reviewList = append(reviewList, todoItem{
					ID: r.ID, Kind: "pending_review", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: "待需求审核", Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		case model.ReqStatusDevPending:
			if canDev[r.ProjectID] && len(devList) < 25 {
				sub := "待进入开发"
				if r.BackCount > 0 {
					sub = "第 " + strconv.Itoa(r.BackCount) + " 次返工待开发"
				}
				devList = append(devList, todoItem{
					ID: r.ID, Kind: "dev_or_rework", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: sub, Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		case model.ReqStatusRejected:
			if (r.CreatedBy == p.User.ID || canDev[r.ProjectID]) && len(devList) < 25 {
				devList = append(devList, todoItem{
					ID: r.ID, Kind: "dev_or_rework", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: "已打回 · 待修改重提", Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		case model.ReqStatusInDev:
			if r.BackCount > 0 && (r.DeveloperID == p.User.ID || canDev[r.ProjectID]) && len(devList) < 25 {
				devList = append(devList, todoItem{
					ID: r.ID, Kind: "dev_or_rework", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: "返工修复中（第 " + strconv.Itoa(r.BackCount) + " 次）", Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		case model.ReqStatusPendingRelease:
			if canTest[r.ProjectID] && len(testList) < 25 {
				testList = append(testList, todoItem{
					ID: r.ID, Kind: "pending_test", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: "开发已完成 · 待发布上线", Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		case model.ReqStatusTesting:
			if (r.CreatedBy == p.User.ID || canTest[r.ProjectID]) && len(testList) < 25 {
				testList = append(testList, todoItem{
					ID: r.ID, Kind: "pending_test", ProjectID: r.ProjectID, ProjectName: projName[r.ProjectID],
					Title: r.Title, Subtitle: "待测试验收确认", Status: r.Status, BackCount: r.BackCount,
					TargetPath: path, UpdatedAt: r.UpdatedAt,
				})
			}
		}
	}

	qaProjIDs := make([]uint64, 0)
	for _, pid := range activeProjIDs {
		if canQA[pid] {
			qaProjIDs = append(qaProjIDs, pid)
		}
	}
	if len(qaProjIDs) > 0 {
		since := time.Now().AddDate(0, 0, -7)
		var runs []model.TestRun
		_ = h.db.Where("tenant_id = ? AND project_id IN ? AND status = ? AND started_at >= ?", p.User.TenantID, qaProjIDs, "failed", since).
			Order("id DESC").Limit(15).Find(&runs).Error
		for _, tr := range runs {
			title := strings.TrimSpace(tr.SuiteName)
			if title == "" {
				title = "QA 自动化测试 Run #" + strconv.FormatUint(tr.ID, 10)
			}
			qaList = append(qaList, todoItem{
				ID: tr.ID, Kind: "qa_failures", ProjectID: tr.ProjectID, ProjectName: projName[tr.ProjectID],
				Title: title,
				Subtitle: "失败 " + strconv.Itoa(tr.FailedCount) + "/" + strconv.Itoa(tr.TotalCount) + " 条用例",
				TargetPath: "/qa?project_id=" + strconv.FormatUint(tr.ProjectID, 10) + "&run_id=" + strconv.FormatUint(tr.ID, 10),
				UpdatedAt:  tr.StartedAt,
			})
		}
	}

	total := len(reviewList) + len(devList) + len(testList) + len(qaList)
	httpx.OK(c, gin.H{
		"total": total,
		"counts": gin.H{
			"pending_review": len(reviewList),
			"dev_or_rework":  len(devList),
			"pending_test":   len(testList),
			"qa_failures":    len(qaList),
		},
		"items": gin.H{
			"pending_review": reviewList,
			"dev_or_rework":  devList,
			"pending_test":   testList,
			"qa_failures":    qaList,
		},
	})
}
