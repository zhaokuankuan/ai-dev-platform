package project

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db                *gorm.DB
	authSvc           *auth.Service
	audit             *auth.AuditLogger
	OnDeployTestEnv   func(tenantID, userID uint64, userName string, projectID, reqID uint64, reason string) (map[string]any, error)
	OnStopTestEnv     func(tenantID, userID uint64, userName string, projectID, reqID uint64) (map[string]any, error)
	OnCheckTestHealth func(tenantID, userID, projectID, reqID uint64) (map[string]any, error)
	OnInitLocalRepo     func(tenantID, projectID uint64, repoDir, defaultBranch, projectName, gitURL, preferredAgentID string) (map[string]any, error)
	OnScanParentRepos   func(tenantID, projectID uint64, parentDir, preferredAgentID string) ([]ScannedRepoInfo, string, error)
	OnScanParentDirMeta func(tenantID, projectID uint64, parentDir, preferredAgentID string) (*ParentDirScanMeta, error)
	OnExecRepoCmd     func(tenantID, userID uint64, userName string, projectID, repoID uint64, action, customCmd string) (map[string]any, error)
	OnSyncWorkspace   func(tenantID, userID uint64, userName string, projectID uint64, agentID, localWorkdir string, autoPull bool, repoIDs []uint64) (map[string]any, error)
	OnProjectCreated  func(tenantID, projectID uint64, userName string)
	IsAgentOnline     func(agentID string) bool
}

func NewHandler(db *gorm.DB, authSvc *auth.Service, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, authSvc: authSvc, audit: audit}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/my/projects", h.MyProjects)
	rg.GET("/projects", h.ListProjects)
	rg.GET("/projects/candidate-options", h.CandidateOptions)
	rg.POST("/projects/init-local-repo", h.InitLocalRepo)
	rg.POST("/projects/scan-parent-dir", h.ScanParentDirPreCreate)
	rg.POST("/projects", auth.RequireGlobalPerm(auth.PermProjectCreate), h.CreateProject)
	rg.GET("/projects/:id", h.GetProject)
	rg.GET("/projects/:id/pending-test-summary", h.PendingTestSummary)
	rg.PUT("/projects/:id", h.UpdateProject)
	rg.POST("/projects/:id/init-local-repo", h.InitLocalRepo)
	rg.POST("/projects/:id/archive", h.ArchiveProject)
	rg.POST("/projects/:id/unarchive", h.UnarchiveProject)
	rg.POST("/projects/:id/deploy-test-env", h.DeployTestEnv)
	rg.POST("/projects/:id/stop-test-env", h.StopTestEnv)
	rg.POST("/projects/:id/check-test-health", h.CheckTestHealth)
	rg.DELETE("/projects/:id", auth.RequireGlobalPerm(auth.PermProjectDelete), h.DeleteProject)

	// Members & project-scoped RBAC
	rg.GET("/projects/:id/members", h.ListMembers)
	rg.GET("/projects/:id/assignable-users", h.AssignableUsers)
	rg.POST("/projects/:id/members", h.AddMembers)
	rg.DELETE("/projects/:id/members/:uid", h.RemoveMember)
	rg.PUT("/projects/:id/members/:uid/role", h.SetMemberRole)
	rg.PUT("/projects/:id/members/:uid/extra-perms", h.SetMemberExtraPerms)

	// Feature categories (review scoping) & Func areas (analytics)
	rg.GET("/projects/:id/feature-categories", h.ListFeatureCategories)
	rg.POST("/projects/:id/feature-categories", h.CreateFeatureCategory)
	rg.PUT("/projects/:id/feature-categories/:cid", h.UpdateFeatureCategory)
	rg.DELETE("/projects/:id/feature-categories/:cid", h.DeleteFeatureCategory)

	rg.GET("/projects/:id/func-areas", h.ListFuncAreas)
	rg.POST("/projects/:id/func-areas", h.CreateFuncArea)
	rg.PUT("/projects/:id/func-areas/:aid", h.UpdateFuncArea)
	rg.DELETE("/projects/:id/func-areas/:aid", h.DeleteFuncArea)

	// Multi-Repo / Microservice Modules per Project
	rg.GET("/projects/:id/repos", h.ListRepos)
	rg.POST("/projects/:id/repos", h.CreateRepo)
	rg.PUT("/projects/:id/repos/:rid", h.UpdateRepo)
	rg.DELETE("/projects/:id/repos/:rid", h.DeleteRepo)
	rg.POST("/projects/:id/repos/scan", h.ScanParentRepos)
	rg.POST("/projects/:id/repos/batch-import", h.BatchImportRepos)
	rg.POST("/projects/:id/repos/:rid/exec", h.ExecRepoCmd)

	// Distributed per-developer local workspaces (Plan A)
	rg.GET("/projects/:id/workspaces", h.ListWorkspaces)
	rg.PUT("/projects/:id/workspaces/me", h.UpsertMyWorkspace)
	rg.DELETE("/projects/:id/workspaces/me", h.DeleteMyWorkspace)
	rg.POST("/projects/:id/workspaces/me/sync", h.SyncMyWorkspace)
}

func (h *Handler) MyProjects(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		httpx.InternalError(c, "查询项目失败")
		return
	}
	q := h.db.Model(&model.Project{}).Where("tenant_id = ? AND status = ?", p.User.TenantID, model.ProjectStatusActive)
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, []model.Project{})
			return
		}
		q = q.Where("id IN ?", ids)
	}
	var projects []model.Project
	_ = q.Order("id DESC").Find(&projects).Error
	httpx.OK(c, projects)
}

func (h *Handler) ListProjects(c *gin.Context) {
	p := auth.MustPrincipal(c)
	ids, all, err := h.authSvc.AccessibleProjectIDs(p)
	if err != nil {
		httpx.InternalError(c, "查询项目失败")
		return
	}
	q := h.db.Model(&model.Project{}).Where("tenant_id = ?", p.User.TenantID)
	type projectsSummary struct {
		TotalProjects      int64 `json:"total_projects"`
		ActiveProjects     int64 `json:"active_projects"`
		ArchivedProjects   int64 `json:"archived_projects"`
		TotalReqs          int64 `json:"total_reqs"`
		PendingReviewReqs  int64 `json:"pending_review_reqs"`
		DevPendingReqs     int64 `json:"dev_pending_reqs"`
		InDevReqs          int64 `json:"in_dev_reqs"`
		PendingReleaseReqs int64 `json:"pending_release_reqs"`
		TestingReqs        int64 `json:"testing_reqs"`
		CompletedReqs      int64 `json:"completed_reqs"`
		TotalTestCases     int64 `json:"total_test_cases"`
		TotalTestRuns      int64 `json:"total_test_runs"`
		PassedTestItems    int64 `json:"passed_test_items"`
		TotalTestItems     int64 `json:"total_test_items"`
		TestPassRate       int   `json:"test_pass_rate"`
		HealthyTestEnvs    int64 `json:"healthy_test_envs"`
	}
	summary := projectsSummary{}
	if !all {
		if len(ids) == 0 {
			httpx.OK(c, gin.H{"items": []any{}, "total": 0, "summary": summary})
			return
		}
		q = q.Where("id IN ?", ids)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR code LIKE ? OR description LIKE ?", like, like, like)
	}
	if stStr := c.Query("status"); stStr != "" {
		if st, err := strconv.Atoi(stStr); err == nil {
			q = q.Where("status = ?", st)
		}
	}
	var filterProjID uint64
	if pidStr := strings.TrimSpace(c.Query("project_id")); pidStr != "" {
		if pidVal, err := strconv.ParseUint(pidStr, 10, 64); err == nil && pidVal > 0 {
			filterProjID = pidVal
			q = q.Where("id = ?", filterProjID)
		}
	}

	var projects []model.Project
	_ = q.Order("status ASC, id DESC").Find(&projects).Error

	// Compute summary across visible projects (or the specifically selected project if project_id is provided)
	summaryProjQ := h.db.Model(&model.Project{}).Where("tenant_id = ?", p.User.TenantID)
	if !all {
		summaryProjQ = summaryProjQ.Where("id IN ?", ids)
	}
	if filterProjID > 0 {
		summaryProjQ = summaryProjQ.Where("id = ?", filterProjID)
	}
	var allVisibleProjs []model.Project
	_ = summaryProjQ.Select("id, status, test_status").Find(&allVisibleProjs).Error
	visibleProjIDs := make([]uint64, 0, len(allVisibleProjs))
	for _, vp := range allVisibleProjs {
		visibleProjIDs = append(visibleProjIDs, vp.ID)
		summary.TotalProjects++
		if vp.Status == model.ProjectStatusActive {
			summary.ActiveProjects++
		} else {
			summary.ArchivedProjects++
		}
		if vp.TestStatus == "healthy" {
			summary.HealthyTestEnvs++
		}
	}
	if len(visibleProjIDs) > 0 {
		type statusCnt struct {
			Status int
			Cnt    int64
		}
		var reqCounts []statusCnt
		_ = h.db.Model(&model.Requirement{}).
			Select("status, COUNT(*) AS cnt").
			Where("tenant_id = ? AND project_id IN ? AND status != ?", p.User.TenantID, visibleProjIDs, model.ReqStatusDeleted).
			Group("status").Scan(&reqCounts).Error
		for _, rc := range reqCounts {
			summary.TotalReqs += rc.Cnt
			switch rc.Status {
			case model.ReqStatusReviewPending:
				summary.PendingReviewReqs += rc.Cnt
			case model.ReqStatusDevPending:
				summary.DevPendingReqs += rc.Cnt
			case model.ReqStatusInDev:
				summary.InDevReqs += rc.Cnt
			case model.ReqStatusPendingRelease:
				summary.PendingReleaseReqs += rc.Cnt
			case model.ReqStatusTesting:
				summary.TestingReqs += rc.Cnt
			case model.ReqStatusCompleted:
				summary.CompletedReqs += rc.Cnt
			}
		}
		h.db.Model(&model.TestCase{}).
			Where("tenant_id = ? AND project_id IN ?", p.User.TenantID, visibleProjIDs).
			Count(&summary.TotalTestCases)
		var runAgg struct {
			RunCount int64
			Passed   int64
			Total    int64
		}
		_ = h.db.Model(&model.TestRun{}).
			Select("COUNT(*) AS run_count, COALESCE(SUM(passed_count), 0) AS passed, COALESCE(SUM(total_count), 0) AS total").
			Where("tenant_id = ? AND project_id IN ?", p.User.TenantID, visibleProjIDs).
			Scan(&runAgg).Error
		summary.TotalTestRuns = runAgg.RunCount
		summary.PassedTestItems = runAgg.Passed
		summary.TotalTestItems = runAgg.Total
		if runAgg.Total > 0 {
			summary.TestPassRate = int((runAgg.Passed*100 + runAgg.Total/2) / runAgg.Total)
		}
	}

	type projectRow struct {
		model.Project
		MemberCount          int64  `json:"member_count"`
		RepoCount            int64  `json:"repo_count"`
		ReqCount             int64  `json:"req_count"`
		ActiveReqs           int64  `json:"active_reqs"`
		DocCount             int64  `json:"doc_count"`
		EpicCount            int64  `json:"epic_count"`
		ActiveEpicTitle      string `json:"active_epic_title"`
		ActiveEpicVersion    string `json:"active_epic_version"`
		ActiveEpicProgress   int    `json:"active_epic_progress"`
		PreferredAgentName       string `json:"preferred_agent_name"`
		PreferredAgentOnline     bool   `json:"preferred_agent_online"`
		PreferredAgentShared     bool   `json:"preferred_agent_shared"`
		PreferredAgentPublicHost string `json:"preferred_agent_public_host"`
		TestAgentName            string `json:"test_agent_name"`
		TestAgentOnline          bool   `json:"test_agent_online"`
		MyWorkspaceAgentID     string `json:"my_workspace_agent_id"`
		MyWorkspaceAgentName   string `json:"my_workspace_agent_name"`
		MyWorkspaceAgentOnline bool   `json:"my_workspace_agent_online"`
		MyWorkspaceDir         string `json:"my_workspace_dir"`
		MyWorkspaceAutoSync    bool   `json:"my_workspace_auto_sync"`
		MyWorkspaceAutoPush    bool   `json:"my_workspace_auto_push"`
		WorkspaceCount         int64  `json:"workspace_count"`
		CreatorName            string `json:"creator_name"`
		CanManage              bool   `json:"can_manage"`
		CanEdit                bool   `json:"can_edit"`
		CanAssignMember        bool   `json:"can_assign_member"`
	}
	userNames := h.loadUserNames(p.User.TenantID)
	var agentNodes []model.AgentNode
	_ = h.db.Select("agent_id, name, hostname, is_shared, public_host").Where("tenant_id = ?", p.User.TenantID).Find(&agentNodes).Error
	agentNameMap := map[string]string{}
	agentSharedMap := map[string]bool{}
	agentPublicHostMap := map[string]string{}
	for _, an := range agentNodes {
		lbl := strings.TrimSpace(an.Name)
		if lbl == "" {
			lbl = strings.TrimSpace(an.Hostname)
		}
		if lbl == "" {
			lbl = an.AgentID
		}
		agentNameMap[an.AgentID] = lbl
		agentSharedMap[an.AgentID] = an.IsShared
		agentPublicHostMap[an.AgentID] = strings.TrimSpace(an.PublicHost)
	}
	var myWorkspaces []model.ProjectWorkspace
	_ = h.db.Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Find(&myWorkspaces).Error
	myWSMap := make(map[uint64]model.ProjectWorkspace, len(myWorkspaces))
	for _, w := range myWorkspaces {
		myWSMap[w.ProjectID] = w
	}

	items := make([]projectRow, 0, len(projects))
	for _, proj := range projects {
		var mc, repoCnt, wsCnt, rc, ac, dc, ec int64
		h.db.Model(&model.ProjectMember{}).Where("project_id = ?", proj.ID).Count(&mc)
		h.db.Model(&model.ProjectRepo{}).Where("project_id = ? AND enabled = ?", proj.ID, true).Count(&repoCnt)
		h.db.Model(&model.ProjectWorkspace{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, proj.ID).Count(&wsCnt)
		h.db.Model(&model.Requirement{}).Where("project_id = ? AND status != ?", proj.ID, model.ReqStatusDeleted).Count(&rc)
		h.db.Model(&model.Requirement{}).Where("project_id = ? AND status IN ?", proj.ID, []int{
			model.ReqStatusReviewPending, model.ReqStatusDevPending, model.ReqStatusInDev, model.ReqStatusPendingRelease, model.ReqStatusTesting,
		}).Count(&ac)
		h.db.Model(&model.ProjectDoc{}).Where("project_id = ?", proj.ID).Count(&dc)
		h.db.Model(&model.ProjectEpic{}).Where("project_id = ? AND status != ?", proj.ID, "archived").Count(&ec)

		var mainEpic model.ProjectEpic
		epicTitle, epicVer := "", ""
		epicProg := 0
		if h.db.Where("project_id = ? AND status IN ?", proj.ID, []string{"in_progress", "planning"}).Order("CASE WHEN status='in_progress' THEN 0 ELSE 1 END, sort ASC, id ASC").First(&mainEpic).Error == nil {
			epicTitle = mainEpic.Title
			epicVer = mainEpic.VersionTag
			var eReqs []model.Requirement
			_ = h.db.Select("status, progress").Where("project_id = ? AND epic_id = ? AND status != ?", proj.ID, mainEpic.ID, model.ReqStatusDeleted).Find(&eReqs).Error
			if len(eReqs) > 0 {
				sum := 0
				for _, er := range eReqs {
					if er.Status == model.ReqStatusCompleted {
						sum += 100
					} else if er.Status == model.ReqStatusTesting || er.Status == model.ReqStatusPendingRelease {
						if er.Progress < 90 {
							sum += 90
						} else {
							sum += er.Progress
						}
					} else {
						sum += er.Progress
					}
				}
				epicProg = sum / len(eReqs)
			}
		}

		agentOnline := false
		if proj.PreferredAgentID != "" && h.IsAgentOnline != nil {
			agentOnline = h.IsAgentOnline(proj.PreferredAgentID)
		}
		effectiveTestAgent := strings.TrimSpace(proj.TestAgentID)
		if effectiveTestAgent == "" {
			effectiveTestAgent = strings.TrimSpace(proj.PreferredAgentID)
		}
		testAgentOnline := false
		if effectiveTestAgent != "" && h.IsAgentOnline != nil {
			testAgentOnline = h.IsAgentOnline(effectiveTestAgent)
		}
		// Real-time offline degradation on read: never display a stale green light when the hosting node is offline.
		if effectiveTestAgent != "" && !testAgentOnline && (proj.TestStatus == "healthy" || proj.TestStatus == "starting") {
			proj.TestStatus = "offline"
			lbl := agentNameMap[effectiveTestAgent]
			if lbl == "" {
				lbl = effectiveTestAgent
			}
			proj.TestStatusMsg = fmt.Sprintf("测试承载节点「%s」当前离线，服务不可达", lbl)
		}
		hydrateProjectFields(&proj)
		proj.RepoMode = normalizeRepoMode(proj.RepoMode, int(repoCnt))
		proj.SourceMode = normalizeSourceMode(proj.SourceMode, proj.RepoMode, proj.GitURL, repoCnt)
		canAssignMember := h.authSvc.HasProjectPerm(p, proj.ID, auth.PermProjectAssignMember)
		canEdit := h.authSvc.HasProjectPerm(p, proj.ID, auth.PermProjectEdit) || proj.CreatedBy == p.User.ID
		canManage := canEdit || canAssignMember || h.authSvc.HasAnyProjectPerm(
			p, proj.ID,
			auth.PermProjectMemberRole,
			auth.PermProjectFeatureCategory,
			auth.PermProjectFuncArea,
			auth.PermProjectArchive,
		)
		myWS, hasMyWS := myWSMap[proj.ID]
		myWSAgentOnline := false
		if hasMyWS && myWS.AgentID != "" && h.IsAgentOnline != nil {
			myWSAgentOnline = h.IsAgentOnline(myWS.AgentID)
		}
		items = append(items, projectRow{
			Project:                proj,
			MemberCount:            mc,
			RepoCount:              repoCnt,
			ReqCount:               rc,
			ActiveReqs:             ac,
			DocCount:               dc,
			EpicCount:              ec,
			ActiveEpicTitle:        epicTitle,
			ActiveEpicVersion:      epicVer,
			ActiveEpicProgress:     epicProg,
			PreferredAgentName:       agentNameMap[proj.PreferredAgentID],
			PreferredAgentOnline:     agentOnline,
			PreferredAgentShared:     agentSharedMap[proj.PreferredAgentID],
			PreferredAgentPublicHost: agentPublicHostMap[proj.PreferredAgentID],
			TestAgentName:            agentNameMap[effectiveTestAgent],
			TestAgentOnline:          testAgentOnline,
			MyWorkspaceAgentID:     myWS.AgentID,
			MyWorkspaceAgentName:   agentNameMap[myWS.AgentID],
			MyWorkspaceAgentOnline: myWSAgentOnline,
			MyWorkspaceDir:         myWS.LocalWorkdir,
			MyWorkspaceAutoSync:    myWS.AutoSyncGit,
			MyWorkspaceAutoPush:    myWS.AutoPushGit,
			WorkspaceCount:         wsCnt,
			CreatorName:            userNames[proj.CreatedBy],
			CanManage:              canManage,
			CanEdit:                canEdit,
			CanAssignMember:        canAssignMember,
		})
	}
	httpx.OK(c, gin.H{"items": items, "total": len(items), "summary": summary})
}

type projectActionResp struct {
	model.Project
	AutoInitMessage   string `json:"auto_init_message,omitempty"`
	AutoInitWarning   string `json:"auto_init_warning,omitempty"`
	ImportedRepoCount int    `json:"imported_repo_count,omitempty"`
}

func (h *Handler) resolveDefaultAgentID(p *auth.Principal, preferred string) string {
	preferred = strings.TrimSpace(preferred)
	if preferred != "" || p == nil || h.IsAgentOnline == nil {
		return preferred
	}
	var nodes []model.AgentNode
	_ = h.db.Where("tenant_id = ? AND enabled = ? AND owner_id = ?", p.User.TenantID, true, p.User.ID).Order("id ASC").Find(&nodes).Error
	for _, n := range nodes {
		if h.IsAgentOnline(n.AgentID) {
			return n.AgentID
		}
	}
	return ""
}

func (h *Handler) CreateProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name               string `json:"name"`
		Code               string `json:"code"`
		Description        string `json:"description"`
		RepoMode           string `json:"repo_mode"`
		SourceMode         string `json:"source_mode"`
		GitURL             string `json:"git_url"`
		DefaultBranch      string `json:"default_branch"`
		LocalWorkdir       string `json:"local_workdir"`
		PreferredAgentID   string `json:"preferred_agent_id"`
		EnableReleaseStage      *bool             `json:"enable_release_stage"`
		SkipReview              bool              `json:"skip_review"`
		AutoWorkflow            *bool             `json:"auto_workflow"`
		AutoStartDev            bool              `json:"auto_start_dev"`
		AutoDeployTest          *bool             `json:"auto_deploy_test"`
		AutoSmokeTest           *bool             `json:"auto_smoke_test"`
		AutoGenTestCases        *bool             `json:"auto_gen_test_cases"`
		QAGateMode              string            `json:"qa_gate_mode"`
		WarnPendingTestOnCreate *bool             `json:"warn_pending_test_on_create"`
		WorkflowBindings        map[string]uint64 `json:"workflow_bindings"`
		TestStartCmd            string            `json:"test_start_cmd"`
		TestStopCmd             string            `json:"test_stop_cmd"`
		TestEnvURL              string            `json:"test_env_url"`
		TestHealthURL           string            `json:"test_health_url"`
		TestSessionName         string            `json:"test_session_name"`
		TestWorkdir             string            `json:"test_workdir"`
		GitBranchIsolate        *bool             `json:"git_branch_isolate"`
		GitCredentialID         uint64            `json:"git_credential_id"`
		RequireCodeReview       bool              `json:"require_code_review"`
		PreMergeCheckCmd        string            `json:"pre_merge_check_cmd"`
		ConcurrencyMode         string            `json:"concurrency_mode"`
		MaxConcurrentRuns       int               `json:"max_concurrent_runs"`
		TechStack               string            `json:"tech_stack"`
		CodingRules             string            `json:"coding_rules"`
		DefaultWorkflowID       uint64            `json:"default_workflow_id"`
		InitialMembers     []struct {
			UserID        uint64 `json:"user_id"`
			ProjectRoleID uint64 `json:"project_role_id"`
		} `json:"initial_members"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "项目名称不能为空")
		return
	}
	branch := strings.TrimSpace(req.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	boolOrDefault := func(ptr *bool, def bool) bool {
		if ptr == nil {
			return def
		}
		return *ptr
	}
	enableRelease := boolOrDefault(req.EnableReleaseStage, true)
	autoWorkflow := boolOrDefault(req.AutoWorkflow, true)
	autoDeployTest := boolOrDefault(req.AutoDeployTest, true)
	autoGenTestCases := boolOrDefault(req.AutoGenTestCases, true)
	gitBranchIsolate := boolOrDefault(req.GitBranchIsolate, true)
	warnPendingTest := boolOrDefault(req.WarnPendingTestOnCreate, true)

	concMode := strings.TrimSpace(req.ConcurrencyMode)
	if concMode == "" {
		concMode = "serial"
	}
	maxConc := req.MaxConcurrentRuns
	if concMode == "serial" {
		maxConc = 1
	} else if maxConc <= 0 {
		maxConc = 50
	}
	techStack := strings.TrimSpace(req.TechStack)
	if techStack == "" {
		techStack = "auto"
	}
	var qaGateMode string
	var autoSmokeTest bool
	if strings.TrimSpace(req.QAGateMode) == "" {
		if req.AutoSmokeTest != nil && !*req.AutoSmokeTest {
			qaGateMode = "off"
			autoSmokeTest = false
		} else {
			qaGateMode = "observe"
			autoSmokeTest = true
		}
	} else {
		smokeHint := boolOrDefault(req.AutoSmokeTest, true)
		qaGateMode = normalizeQAGateMode(req.QAGateMode, smokeHint)
		autoSmokeTest = qaGateMode != "off"
	}
	wfBindJSON := ""
	if len(req.WorkflowBindings) > 0 {
		if b, err := json.Marshal(req.WorkflowBindings); err == nil {
			wfBindJSON = string(b)
		}
	}
	repoMode := normalizeRepoMode(req.RepoMode, 0)
	sourceMode := normalizeSourceMode(req.SourceMode, repoMode, req.GitURL, 0)
	localWorkdir := strings.TrimSpace(req.LocalWorkdir)
	preferredAgentID := strings.TrimSpace(req.PreferredAgentID)

	var scannedForImport []ScannedRepoInfo
	var autoInitMessage, autoInitWarning string
	var importedRepoCount int

	// Multi-Repo + Local-Only validation: require non-empty parent dir, and when an online agent is available
	// validate that the parent directory actually contains >= 1 independent .git sub-repository.
	if repoMode == "multi" && sourceMode == "local_only" {
		if localWorkdir == "" {
			httpx.BadRequest(c, "多独立仓库的纯本地模式必须填写「本地多仓库总父目录」（如 E:\\git\\rayall）")
			return
		}
		if h.OnScanParentDirMeta != nil || h.OnScanParentRepos != nil {
			scanAgent := h.resolveDefaultAgentID(p, preferredAgentID)
			meta, err := h.scanParentDirMeta(p.User.TenantID, 0, localWorkdir, scanAgent)
			if err != nil {
				if isOfflineAgentErr(err) {
					autoInitWarning = "当前无在线执行节点，暂未校验本地多仓库父目录；节点上线后请在「工作区与仓库」执行扫描导入"
				} else {
					httpx.BadRequest(c, err.Error())
					return
				}
			} else if len(meta.Items) == 0 {
				httpx.BadRequest(c, buildMultiLocalValidationMsg(localWorkdir, meta))
				return
			} else {
				scannedForImport = meta.Items
			}
		}
	}

	proj := model.Project{
		TenantID:                p.User.TenantID,
		Name:                    strings.TrimSpace(req.Name),
		Code:                    strings.TrimSpace(req.Code),
		Description:             strings.TrimSpace(req.Description),
		Status:                  model.ProjectStatusActive,
		RepoMode:                repoMode,
		SourceMode:              sourceMode,
		GitURL:                  strings.TrimSpace(req.GitURL),
		DefaultBranch:           branch,
		LocalWorkdir:            localWorkdir,
		PreferredAgentID:        preferredAgentID,
		EnableReleaseStage:      enableRelease,
		SkipReview:              req.SkipReview,
		AutoWorkflow:            autoWorkflow,
		AutoStartDev:            req.AutoStartDev,
		AutoDeployTest:          autoDeployTest,
		AutoSmokeTest:           autoSmokeTest,
		AutoGenTestCases:        autoGenTestCases,
		QAGateMode:              qaGateMode,
		WarnPendingTestOnCreate: warnPendingTest,
		WorkflowBindingsJSON:    wfBindJSON,
		WorkflowBindings:        req.WorkflowBindings,
		TestStartCmd:            strings.TrimSpace(req.TestStartCmd),
		TestStopCmd:             strings.TrimSpace(req.TestStopCmd),
		TestEnvURL:              strings.TrimSpace(req.TestEnvURL),
		TestHealthURL:           strings.TrimSpace(req.TestHealthURL),
		TestSessionName:         strings.TrimSpace(req.TestSessionName),
		TestWorkdir:             strings.TrimSpace(req.TestWorkdir),
		TestStatus:              "unknown",
		GitBranchIsolate:        gitBranchIsolate,
		GitCredentialID:         req.GitCredentialID,
		RequireCodeReview:       req.RequireCodeReview,
		PreMergeCheckCmd:        strings.TrimSpace(req.PreMergeCheckCmd),
		ConcurrencyMode:         concMode,
		MaxConcurrentRuns:       maxConc,
		TechStack:               techStack,
		CodingRules:             strings.TrimSpace(req.CodingRules),
		DefaultWorkflowID:       req.DefaultWorkflowID,
		CreatedBy:               p.User.ID,
	}
	// Auto-fill default test URLs, health check, start/stop scripts and session name when omitted
	ApplyDefaultTestConfig(h.db, &proj)

	if err := h.db.Create(&proj).Error; err != nil {
		httpx.InternalError(c, "创建项目失败")
		return
	}
	if strings.TrimSpace(proj.TestSessionName) == "" {
		proj.TestSessionName = fmt.Sprintf("p%d-test", proj.ID)
		_ = h.db.Model(&model.Project{}).Where("id = ?", proj.ID).Update("test_session_name", proj.TestSessionName).Error
	}
	// Add creator as project owner
	var ownerRole model.Role
	var ownerRoleID uint64
	if err := h.db.Where("tenant_id = ? AND code = ?", p.User.TenantID, "proj_owner").First(&ownerRole).Error; err == nil {
		ownerRoleID = ownerRole.ID
	}
	_ = h.db.Create(&model.ProjectMember{
		TenantID:      p.User.TenantID,
		ProjectID:     proj.ID,
		UserID:        p.User.ID,
		ProjectRoleID: ownerRoleID,
		JoinedAt:      time.Now(),
	}).Error
	// Optional initial members configured at project creation time
	if len(req.InitialMembers) > 0 {
		seen := map[uint64]bool{p.User.ID: true}
		for _, im := range req.InitialMembers {
			if im.UserID == 0 || seen[im.UserID] {
				continue
			}
			var u model.User
			if h.db.Where("tenant_id = ? AND id = ? AND status = ?", p.User.TenantID, im.UserID, model.UserStatusActive).First(&u).Error != nil {
				continue
			}
			roleID := im.ProjectRoleID
			if roleID > 0 {
				var r model.Role
				if h.db.Where("tenant_id = ? AND id = ? AND scope = ?", p.User.TenantID, roleID, model.RoleScopeProject).First(&r).Error != nil {
					roleID = 0
				}
			}
			seen[im.UserID] = true
			_ = h.db.Create(&model.ProjectMember{
				TenantID:      p.User.TenantID,
				ProjectID:     proj.ID,
				UserID:        im.UserID,
				ProjectRoleID: roleID,
				JoinedAt:      time.Now(),
			}).Error
		}
	}
	// Default system func area
	_ = h.db.Create(&model.ProjectFuncArea{
		TenantID:  p.User.TenantID,
		ProjectID: proj.ID,
		Name:      "跨模块与基础",
		Sort:      99,
		IsSystem:  true,
	}).Error

	if h.OnProjectCreated != nil {
		h.OnProjectCreated(p.User.TenantID, proj.ID, p.User.Nickname)
	}

	// Post-create repo automation:
	// 1. Multi-Repo + Local-Only: auto-import all scanned independent .git sub-repos.
	// 2. Single-Repo + Local-Only: automatically create directory and run git init on online agent.
	if len(scannedForImport) > 0 {
		createdCnt, _ := h.upsertProjectRepos(p.User.TenantID, proj.ID, scannedForImport)
		importedRepoCount = createdCnt
		autoInitMessage = fmt.Sprintf("已自动校验目录并导入 %d 个独立 .git 子仓库", createdCnt)
	} else if proj.RepoMode == "single" && proj.SourceMode == "local_only" && proj.LocalWorkdir != "" && h.OnInitLocalRepo != nil {
		initAgent := h.resolveDefaultAgentID(p, proj.PreferredAgentID)
		if res, err := h.OnInitLocalRepo(p.User.TenantID, proj.ID, proj.LocalWorkdir, proj.DefaultBranch, proj.Name, proj.GitURL, initAgent); err == nil {
			if m, ok := res["message"].(string); ok && strings.TrimSpace(m) != "" {
				autoInitMessage = strings.TrimSpace(m)
			} else {
				autoInitMessage = "已在节点自动初始化本地 Git 仓库"
			}
		} else if isOfflineAgentErr(err) {
			autoInitWarning = "项目已创建，但当前无在线执行节点，暂未自动初始化 Git 仓库；节点上线后首次开工将自动初始化"
		} else {
			autoInitWarning = fmt.Sprintf("项目已创建，但本地 Git 自动初始化未完成：%v", err)
		}
	}

	h.audit.Record(c, "项目管理", "创建项目", fmt.Sprintf("创建项目「%s」(#%d)", proj.Name, proj.ID), "")
	httpx.OK(c, projectActionResp{
		Project:           proj,
		AutoInitMessage:   autoInitMessage,
		AutoInitWarning:   autoInitWarning,
		ImportedRepoCount: importedRepoCount,
	})
}

func (h *Handler) GetProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	perms, isMember, _ := h.authSvc.EffectiveProjectPerms(p, pid)
	if !isMember && !p.IsSystemAdmin && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "您不是该项目成员")
		return
	}
	permList := make([]string, 0, len(perms))
	for k, v := range perms {
		if v {
			permList = append(permList, k)
		}
	}
	hydrateProjectFields(&proj)
	httpx.OK(c, gin.H{"project": proj, "my_permissions": permList})
}

func hydrateProjectFields(proj *model.Project) {
	if proj == nil {
		return
	}
	proj.QAGateMode = normalizeQAGateMode(proj.QAGateMode, proj.AutoSmokeTest)
	proj.SourceMode = normalizeSourceMode(proj.SourceMode, proj.RepoMode, proj.GitURL, 0)
	if strings.TrimSpace(proj.WorkflowBindingsJSON) != "" {
		var m map[string]uint64
		if json.Unmarshal([]byte(proj.WorkflowBindingsJSON), &m) == nil && len(m) > 0 {
			proj.WorkflowBindings = m
		}
	}
}

func normalizeSourceMode(mode, repoMode, gitURL string, repoCount int64) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "remote_git", "local_only":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		if strings.TrimSpace(gitURL) != "" {
			return "remote_git"
		}
		if strings.TrimSpace(repoMode) == "multi" && repoCount > 0 {
			return "remote_git"
		}
		return "local_only"
	}
}

func normalizeQAGateMode(mode string, legacySmoke bool) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off", "observe", "block":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		if legacySmoke {
			return "block"
		}
		return "off"
	}
}

func (h *Handler) PendingTestSummary(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var count int64
	h.db.Model(&model.Requirement{}).
		Where("tenant_id = ? AND project_id = ? AND status = ?", p.User.TenantID, pid, model.ReqStatusTesting).
		Count(&count)
	var items []model.Requirement
	if count > 0 {
		_ = h.db.Select("id, title, developer_id, status_changed_at, updated_at").
			Where("tenant_id = ? AND project_id = ? AND status = ?", p.User.TenantID, pid, model.ReqStatusTesting).
			Order("status_changed_at ASC, id ASC").Limit(5).Find(&items).Error
	}
	httpx.OK(c, gin.H{
		"project_id":                 proj.ID,
		"project_name":               proj.Name,
		"warn_pending_test_on_create": proj.WarnPendingTestOnCreate,
		"count":                      count,
		"items":                      items,
	})
}

func (h *Handler) UpdateProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var req struct {
		Name               *string `json:"name"`
		Code               *string `json:"code"`
		Description        *string `json:"description"`
		RepoMode           *string `json:"repo_mode"`
		SourceMode         *string `json:"source_mode"`
		GitURL             *string `json:"git_url"`
		DefaultBranch      *string `json:"default_branch"`
		LocalWorkdir       *string `json:"local_workdir"`
		PreferredAgentID   *string `json:"preferred_agent_id"`
		EnableReleaseStage *bool   `json:"enable_release_stage"`
		SkipReview         *bool   `json:"skip_review"`
		AutoWorkflow       *bool   `json:"auto_workflow"`
		AutoStartDev       *bool   `json:"auto_start_dev"`
		AutoDeployTest          *bool             `json:"auto_deploy_test"`
		AutoSmokeTest           *bool             `json:"auto_smoke_test"`
		AutoGenTestCases        *bool             `json:"auto_gen_test_cases"`
		QAGateMode              *string           `json:"qa_gate_mode"`
		WarnPendingTestOnCreate *bool             `json:"warn_pending_test_on_create"`
		WorkflowBindings        map[string]uint64 `json:"workflow_bindings"`
		TestStartCmd       *string `json:"test_start_cmd"`
		TestStopCmd        *string `json:"test_stop_cmd"`
		TestEnvURL         *string `json:"test_env_url"`
		TestHealthURL      *string `json:"test_health_url"`
		TestSessionName    *string `json:"test_session_name"`
		TestWorkdir        *string `json:"test_workdir"`
		GitBranchIsolate   *bool   `json:"git_branch_isolate"`
		GitCredentialID    *uint64 `json:"git_credential_id"`
		RequireCodeReview  *bool   `json:"require_code_review"`
		PreMergeCheckCmd   *string `json:"pre_merge_check_cmd"`
		ConcurrencyMode    *string `json:"concurrency_mode"`
		MaxConcurrentRuns  *int    `json:"max_concurrent_runs"`
		TechStack          *string `json:"tech_stack"`
		CodingRules        *string `json:"coding_rules"`
		DefaultWorkflowID  *uint64 `json:"default_workflow_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	prevRepoMode := normalizeRepoMode(proj.RepoMode, 0)
	prevSourceMode := normalizeSourceMode(proj.SourceMode, prevRepoMode, proj.GitURL, 0)
	prevWorkdir := strings.TrimSpace(proj.LocalWorkdir)
	touchedRepoCfg := req.RepoMode != nil || req.SourceMode != nil || req.LocalWorkdir != nil
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		proj.Name = strings.TrimSpace(*req.Name)
	}
	if req.Code != nil {
		proj.Code = strings.TrimSpace(*req.Code)
	}
	if req.Description != nil {
		proj.Description = strings.TrimSpace(*req.Description)
	}
	if req.RepoMode != nil && (strings.TrimSpace(*req.RepoMode) == "single" || strings.TrimSpace(*req.RepoMode) == "multi") {
		proj.RepoMode = strings.TrimSpace(*req.RepoMode)
	}
	if req.SourceMode != nil {
		sm := strings.ToLower(strings.TrimSpace(*req.SourceMode))
		if sm == "remote_git" || sm == "local_only" {
			proj.SourceMode = sm
		}
	}
	if req.GitURL != nil {
		proj.GitURL = strings.TrimSpace(*req.GitURL)
	}
	if req.DefaultBranch != nil && strings.TrimSpace(*req.DefaultBranch) != "" {
		proj.DefaultBranch = strings.TrimSpace(*req.DefaultBranch)
	}
	if req.LocalWorkdir != nil {
		proj.LocalWorkdir = strings.TrimSpace(*req.LocalWorkdir)
	}
	if req.PreferredAgentID != nil {
		proj.PreferredAgentID = strings.TrimSpace(*req.PreferredAgentID)
	}
	if req.EnableReleaseStage != nil {
		proj.EnableReleaseStage = *req.EnableReleaseStage
	}
	if req.SkipReview != nil {
		proj.SkipReview = *req.SkipReview
	}
	if req.AutoWorkflow != nil {
		proj.AutoWorkflow = *req.AutoWorkflow
	}
	if req.AutoStartDev != nil {
		proj.AutoStartDev = *req.AutoStartDev
	}
	if req.AutoDeployTest != nil {
		proj.AutoDeployTest = *req.AutoDeployTest
	}
	if req.AutoSmokeTest != nil {
		proj.AutoSmokeTest = *req.AutoSmokeTest
		if req.QAGateMode == nil {
			if *req.AutoSmokeTest {
				if proj.QAGateMode == "" || proj.QAGateMode == "off" {
					proj.QAGateMode = "block"
				}
			} else {
				proj.QAGateMode = "off"
			}
		}
	}
	if req.QAGateMode != nil {
		m := normalizeQAGateMode(*req.QAGateMode, proj.AutoSmokeTest)
		proj.QAGateMode = m
		proj.AutoSmokeTest = m != "off"
	}
	if req.WarnPendingTestOnCreate != nil {
		proj.WarnPendingTestOnCreate = *req.WarnPendingTestOnCreate
	}
	if req.WorkflowBindings != nil {
		cleaned := map[string]uint64{}
		for k, v := range req.WorkflowBindings {
			if strings.TrimSpace(k) != "" && v > 0 {
				cleaned[strings.TrimSpace(k)] = v
			}
		}
		if len(cleaned) == 0 {
			proj.WorkflowBindingsJSON = ""
			proj.WorkflowBindings = nil
		} else if b, err := json.Marshal(cleaned); err == nil {
			proj.WorkflowBindingsJSON = string(b)
			proj.WorkflowBindings = cleaned
		}
	}
	if req.AutoGenTestCases != nil {
		proj.AutoGenTestCases = *req.AutoGenTestCases
	}
	if req.TestStartCmd != nil {
		proj.TestStartCmd = strings.TrimSpace(*req.TestStartCmd)
	}
	if req.TestStopCmd != nil {
		proj.TestStopCmd = strings.TrimSpace(*req.TestStopCmd)
	}
	if req.TestEnvURL != nil {
		proj.TestEnvURL = strings.TrimSpace(*req.TestEnvURL)
	}
	if req.GitCredentialID != nil {
		proj.GitCredentialID = *req.GitCredentialID
	}
	if req.RequireCodeReview != nil {
		proj.RequireCodeReview = *req.RequireCodeReview
	}
	if req.PreMergeCheckCmd != nil {
		proj.PreMergeCheckCmd = strings.TrimSpace(*req.PreMergeCheckCmd)
	}
	if req.TestHealthURL != nil {
		proj.TestHealthURL = strings.TrimSpace(*req.TestHealthURL)
	}
	if req.TestSessionName != nil {
		proj.TestSessionName = strings.TrimSpace(*req.TestSessionName)
	}
	if req.TestWorkdir != nil {
		proj.TestWorkdir = strings.TrimSpace(*req.TestWorkdir)
	}
	if req.GitBranchIsolate != nil {
		proj.GitBranchIsolate = *req.GitBranchIsolate
	}
	prevConcMode := strings.TrimSpace(proj.ConcurrencyMode)
	if req.ConcurrencyMode != nil && strings.TrimSpace(*req.ConcurrencyMode) != "" {
		proj.ConcurrencyMode = strings.TrimSpace(*req.ConcurrencyMode)
	}
	if req.MaxConcurrentRuns != nil && *req.MaxConcurrentRuns > 0 {
		proj.MaxConcurrentRuns = *req.MaxConcurrentRuns
	}
	if proj.ConcurrencyMode == "serial" {
		proj.MaxConcurrentRuns = 1
	} else if req.MaxConcurrentRuns == nil && prevConcMode == "serial" && proj.MaxConcurrentRuns <= 1 {
		proj.MaxConcurrentRuns = 50
	} else if proj.MaxConcurrentRuns <= 0 {
		proj.MaxConcurrentRuns = 50
	}
	if req.TechStack != nil && strings.TrimSpace(*req.TechStack) != "" {
		proj.TechStack = strings.TrimSpace(*req.TechStack)
	}
	if req.CodingRules != nil {
		proj.CodingRules = strings.TrimSpace(*req.CodingRules)
	}
	if req.DefaultWorkflowID != nil {
		proj.DefaultWorkflowID = *req.DefaultWorkflowID
	}

	effRepoMode := normalizeRepoMode(proj.RepoMode, 0)
	effSourceMode := normalizeSourceMode(proj.SourceMode, effRepoMode, proj.GitURL, 0)
	proj.RepoMode = effRepoMode
	proj.SourceMode = effSourceMode

	var scannedForImport []ScannedRepoInfo
	var autoInitMessage, autoInitWarning string
	var importedRepoCount int

	if touchedRepoCfg && effRepoMode == "multi" && effSourceMode == "local_only" {
		var existingRepoCnt int64
		h.db.Model(&model.ProjectRepo{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, proj.ID).Count(&existingRepoCnt)
		if existingRepoCnt == 0 {
			if strings.TrimSpace(proj.LocalWorkdir) == "" {
				httpx.BadRequest(c, "多独立仓库的纯本地模式必须填写「本地多仓库总父目录」（如 E:\\git\\rayall）")
				return
			}
			if h.OnScanParentDirMeta != nil || h.OnScanParentRepos != nil {
				scanAgent := h.resolveDefaultAgentID(p, proj.PreferredAgentID)
				meta, err := h.scanParentDirMeta(p.User.TenantID, proj.ID, proj.LocalWorkdir, scanAgent)
				if err != nil {
					if isOfflineAgentErr(err) {
						autoInitWarning = "配置已保存，但当前无在线执行节点，暂未校验多仓库父目录；节点上线后请在「工作区与仓库」执行扫描导入"
					} else {
						httpx.BadRequest(c, err.Error())
						return
					}
				} else if len(meta.Items) == 0 {
					httpx.BadRequest(c, buildMultiLocalValidationMsg(proj.LocalWorkdir, meta))
					return
				} else {
					scannedForImport = meta.Items
				}
			}
		}
	}

	if err := h.db.Save(&proj).Error; err != nil {
		httpx.InternalError(c, "保存项目失败")
		return
	}

	if len(scannedForImport) > 0 {
		createdCnt, updatedCnt := h.upsertProjectRepos(p.User.TenantID, proj.ID, scannedForImport)
		importedRepoCount = createdCnt + updatedCnt
		autoInitMessage = fmt.Sprintf("已自动校验目录并导入 %d 个独立 .git 子仓库", importedRepoCount)
	} else if touchedRepoCfg && effRepoMode == "single" && effSourceMode == "local_only" && strings.TrimSpace(proj.LocalWorkdir) != "" &&
		(prevRepoMode != "single" || prevSourceMode != "local_only" || prevWorkdir != strings.TrimSpace(proj.LocalWorkdir)) &&
		h.OnInitLocalRepo != nil {
		initAgent := h.resolveDefaultAgentID(p, proj.PreferredAgentID)
		if res, err := h.OnInitLocalRepo(p.User.TenantID, proj.ID, proj.LocalWorkdir, proj.DefaultBranch, proj.Name, proj.GitURL, initAgent); err == nil {
			if m, ok := res["message"].(string); ok && strings.TrimSpace(m) != "" {
				autoInitMessage = strings.TrimSpace(m)
			} else {
				autoInitMessage = "已在节点自动初始化本地 Git 仓库"
			}
		} else if isOfflineAgentErr(err) {
			autoInitWarning = "配置已保存，但当前无在线执行节点，暂未自动初始化 Git 仓库"
		} else {
			autoInitWarning = fmt.Sprintf("配置已保存，但本地 Git 自动初始化未完成：%v", err)
		}
	}

	h.audit.Record(c, "项目管理", "编辑项目", fmt.Sprintf("更新项目「%s」(#%d)配置", proj.Name, proj.ID), "")
	httpx.OK(c, projectActionResp{
		Project:           proj,
		AutoInitMessage:   autoInitMessage,
		AutoInitWarning:   autoInitWarning,
		ImportedRepoCount: importedRepoCount,
	})
}

func (h *Handler) DeployTestEnv(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	_, isMember, _ := h.authSvc.EffectiveProjectPerms(p, pid)
	if !isMember && !p.IsSystemAdmin && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "您不是该项目成员")
		return
	}
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
		Reason        string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	if h.OnDeployTestEnv == nil {
		httpx.InternalError(c, "测试环境部署服务未初始化")
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "手动触发启动/重启测试环境"
	}
	res, err := h.OnDeployTestEnv(p.User.TenantID, p.User.ID, p.User.Nickname, pid, body.RequirementID, reason)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "项目管理", "启动测试环境", fmt.Sprintf("项目「%s」(#%d) %s", proj.Name, proj.ID, reason), "")
	httpx.OK(c, res)
}

func (h *Handler) StopTestEnv(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
	}
	_ = c.ShouldBindJSON(&body)
	if h.OnStopTestEnv == nil {
		httpx.InternalError(c, "测试环境停止服务未初始化")
		return
	}
	res, err := h.OnStopTestEnv(p.User.TenantID, p.User.ID, p.User.Nickname, pid, body.RequirementID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "项目管理", "停止测试环境", fmt.Sprintf("项目「%s」(#%d) 停止测试环境", proj.Name, proj.ID), "")
	httpx.OK(c, res)
}

func (h *Handler) CheckTestHealth(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var body struct {
		RequirementID uint64 `json:"requirement_id"`
	}
	_ = c.ShouldBindJSON(&body)
	if h.OnCheckTestHealth == nil {
		httpx.InternalError(c, "健康探针服务未初始化")
		return
	}
	res, err := h.OnCheckTestHealth(p.User.TenantID, p.User.ID, pid, body.RequirementID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, res)
}

func (h *Handler) ArchiveProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectArchive) {
		httpx.Forbidden(c, "缺少归档项目权限")
		return
	}
	now := time.Now()
	res := h.db.Model(&model.Project{}).Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).
		Updates(map[string]any{"status": model.ProjectStatusArchived, "archived_at": &now})
	if res.RowsAffected == 0 {
		httpx.NotFound(c, "项目不存在")
		return
	}
	h.audit.Record(c, "项目管理", "归档项目", fmt.Sprintf("归档项目 #%d", pid), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UnarchiveProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectArchive) {
		httpx.Forbidden(c, "缺少恢复归档权限")
		return
	}
	_ = h.db.Model(&model.Project{}).Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).
		Updates(map[string]any{"status": model.ProjectStatusActive, "archived_at": nil}).Error
	h.audit.Record(c, "项目管理", "取消归档", fmt.Sprintf("恢复项目 #%d 为进行中", pid), "")
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) DeleteProject(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	force := c.Query("force") == "1" || strings.EqualFold(c.Query("force"), "true")
	var activeReqCnt int64
	h.db.Model(&model.Requirement{}).
		Where("tenant_id = ? AND project_id = ? AND status != ?", p.User.TenantID, pid, model.ReqStatusDeleted).
		Count(&activeReqCnt)
	if !force && activeReqCnt > 0 {
		httpx.BadRequest(c, fmt.Sprintf("该项目下仍有 %d 条有效需求记录；如需彻底删除请确认强制删除，或改为归档停用", activeReqCnt))
		return
	}

	var reqIDs []uint64
	_ = h.db.Model(&model.Requirement{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Pluck("id", &reqIDs).Error
	var docIDs []uint64
	_ = h.db.Model(&model.ProjectDoc{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Pluck("id", &docIDs).Error
	var runIDs []uint64
	_ = h.db.Model(&model.TestRun{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Pluck("id", &runIDs).Error
	var tempKeyIDs []uint64
	_ = h.db.Model(&model.WorkflowRun{}).
		Where("tenant_id = ? AND project_id = ? AND temp_mcp_key_id > 0", p.User.TenantID, pid).
		Pluck("temp_mcp_key_id", &tempKeyIDs).Error

	// Execute cascade cleanup across project-scoped platform tables (keeps TokenUsageRecord billing history and never touches disk/Git)
	_ = h.db.Transaction(func(tx *gorm.DB) error {
		if len(tempKeyIDs) > 0 {
			_ = tx.Model(&model.MCPKey{}).Where("id IN ?", tempKeyIDs).Update("enabled", false).Error
		}
		if len(reqIDs) > 0 {
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.RequirementModule{}).Error
			_ = tx.Where("requirement_id IN ? OR prereq_id IN ?", reqIDs, reqIDs).Delete(&model.RequirementPrereq{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.RequirementSupplement{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.RequirementAttachment{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.RequirementTagLink{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.RequirementTakeover{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.ComplexConfig{}).Error
			_ = tx.Where("requirement_id IN ?", reqIDs).Delete(&model.ComplexHandoff{}).Error
		}
		if len(docIDs) > 0 {
			_ = tx.Where("doc_id IN ?", docIDs).Delete(&model.ProjectDocRevision{}).Error
		}
		if len(runIDs) > 0 {
			_ = tx.Where("run_id IN ?", runIDs).Delete(&model.TestRunItem{}).Error
		}

		// Close any sessions tied to this project without wiping raw audit log records
		_ = tx.Model(&model.TermSession{}).
			Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).
			Updates(map[string]any{"status": "closed", "project_id": 0, "requirement_id": 0}).Error

		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.WorkflowRun{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.BypassAuthRequest{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.RequirementLog{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.RequirementTestReport{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.Requirement{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.TestRun{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.TestCase{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.TestSuite{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.TestFixture{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectDoc{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectEpic{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.DeploymentRecord{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectEnvironment{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectWorkspace{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectRepo{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectMember{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectFeatureCategory{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.ProjectFuncArea{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.SmartChatProject{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.SessionGroup{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.PresetItem{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.NodeEnvVar{}).Error
		_ = tx.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Delete(&model.AsyncJob{}).Error
		return tx.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).Delete(&model.Project{}).Error
	})

	detail := fmt.Sprintf("删除项目「%s」(#%d)", proj.Name, pid)
	if len(reqIDs) > 0 {
		detail = fmt.Sprintf("强制删除项目「%s」(#%d)，级联清理 %d 条需求及关联数据", proj.Name, pid, len(reqIDs))
	}
	h.audit.Record(c, "项目管理", "删除项目", detail, auth.SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true, "deleted_id": pid, "deleted_requirements": len(reqIDs)})
}

// ==================== Members & Project RBAC ====================

func (h *Handler) ListMembers(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !p.IsSystemAdmin && !h.authSvc.HasProjectPerm(p, pid, auth.PermReqView) && !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) {
		// Any member of the project can view members
		_, isMember, _ := h.authSvc.EffectiveProjectPerms(p, pid)
		if !isMember {
			httpx.Forbidden(c, "无权查看该项目成员")
			return
		}
	}
	var members []model.ProjectMember
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("id ASC").Find(&members).Error
	var users []model.User
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	userMap := map[uint64]model.User{}
	for _, u := range users {
		userMap[u.ID] = u
	}
	var roles []model.Role
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&roles).Error
	roleMap := map[uint64]string{}
	for _, r := range roles {
		roleMap[r.ID] = r.Name
	}

	type memberView struct {
		ID              uint64    `json:"id"`
		ProjectID       uint64    `json:"project_id"`
		UserID          uint64    `json:"user_id"`
		Username        string    `json:"username"`
		Nickname        string    `json:"nickname"`
		GlobalRoleName  string    `json:"global_role_name"`
		ProjectRoleID   uint64    `json:"project_role_id"`
		ProjectRoleName string    `json:"project_role_name"`
		ExtraPerms      []string  `json:"extra_perms"`
		JoinedAt        time.Time `json:"joined_at"`
	}
	res := make([]memberView, 0, len(members))
	for _, m := range members {
		u := userMap[m.UserID]
		res = append(res, memberView{
			ID:              m.ID,
			ProjectID:       m.ProjectID,
			UserID:          m.UserID,
			Username:        u.Username,
			Nickname:        u.Nickname,
			GlobalRoleName:  roleMap[u.RoleID],
			ProjectRoleID:   m.ProjectRoleID,
			ProjectRoleName: roleMap[m.ProjectRoleID],
			ExtraPerms:      auth.DecodeStringSlice(m.ExtraPermsJSON),
			JoinedAt:        m.JoinedAt,
		})
	}
	httpx.OK(c, res)
}

func (h *Handler) AssignableUsers(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectAssignMember) {
		httpx.Forbidden(c, "缺少分配成员权限")
		return
	}
	var existingIDs []uint64
	h.db.Model(&model.ProjectMember{}).Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Pluck("user_id", &existingIDs)
	existing := map[uint64]bool{}
	for _, id := range existingIDs {
		existing[id] = true
	}
	var users []model.User
	_ = h.db.Where("tenant_id = ? AND status = ?", p.User.TenantID, model.UserStatusActive).Order("id ASC").Find(&users).Error
	type candidate struct {
		ID       uint64 `json:"id"`
		Username string `json:"username"`
		Nickname string `json:"nickname"`
	}
	out := []candidate{}
	for _, u := range users {
		if !existing[u.ID] {
			out = append(out, candidate{ID: u.ID, Username: u.Username, Nickname: u.Nickname})
		}
	}
	httpx.OK(c, out)
}

func (h *Handler) AddMembers(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectAssignMember) {
		httpx.Forbidden(c, "缺少分配成员权限")
		return
	}
	var req struct {
		UserIDs       []uint64 `json:"user_ids"`
		ProjectRoleID uint64   `json:"project_role_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.UserIDs) == 0 {
		httpx.BadRequest(c, "请至少选择一名成员")
		return
	}
	if req.ProjectRoleID > 0 {
		var r model.Role
		if err := h.db.Where("tenant_id = ? AND id = ? AND scope = ?", p.User.TenantID, req.ProjectRoleID, model.RoleScopeProject).First(&r).Error; err != nil {
			httpx.BadRequest(c, "所选角色不是有效的项目角色")
			return
		}
	}
	added := 0
	for _, uid := range req.UserIDs {
		var exists int64
		h.db.Model(&model.ProjectMember{}).Where("project_id = ? AND user_id = ?", pid, uid).Count(&exists)
		if exists > 0 {
			continue
		}
		if err := h.db.Create(&model.ProjectMember{
			TenantID:      p.User.TenantID,
			ProjectID:     pid,
			UserID:        uid,
			ProjectRoleID: req.ProjectRoleID,
			JoinedAt:      time.Now(),
		}).Error; err == nil {
			added++
		}
	}
	h.audit.Record(c, "项目管理", "添加成员", fmt.Sprintf("向项目 #%d 添加 %d 名成员", pid, added), "")
	httpx.OK(c, gin.H{"added": added})
}

func (h *Handler) RemoveMember(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	uid, _ := strconv.ParseUint(c.Param("uid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectAssignMember) {
		httpx.Forbidden(c, "缺少移除成员权限")
		return
	}
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, pid, uid).Delete(&model.ProjectMember{}).Error
	h.audit.Record(c, "项目管理", "移除成员", fmt.Sprintf("将用户 #%d 移出项目 #%d", uid, pid), "")
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) SetMemberRole(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	uid, _ := strconv.ParseUint(c.Param("uid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectMemberRole) {
		httpx.Forbidden(c, "缺少配置成员角色权限")
		return
	}
	var req struct {
		RoleID uint64 `json:"role_id"` // 0 => clear and inherit global
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.RoleID > 0 {
		var r model.Role
		if err := h.db.Where("tenant_id = ? AND id = ? AND scope = ?", p.User.TenantID, req.RoleID, model.RoleScopeProject).First(&r).Error; err != nil {
			httpx.BadRequest(c, "所选角色不是项目角色")
			return
		}
	}
	res := h.db.Model(&model.ProjectMember{}).
		Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, pid, uid).
		Update("project_role_id", req.RoleID)
	if res.RowsAffected == 0 {
		httpx.NotFound(c, "成员不存在")
		return
	}
	h.audit.Record(c, "项目管理", "配置项目角色", fmt.Sprintf("项目 #%d 成员 #%d 项目角色设为 #%d", pid, uid, req.RoleID), auth.SensitiveRole)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) SetMemberExtraPerms(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	uid, _ := strconv.ParseUint(c.Param("uid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectMemberRole) {
		httpx.Forbidden(c, "缺少配置成员补充权限的权限")
		return
	}
	var req struct {
		Perms []string `json:"perms"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	projSet := auth.ProjectScopedPermissionSet()
	myPerms, _, _ := h.authSvc.EffectiveProjectPerms(p, pid)
	cleaned := make([]string, 0, len(req.Perms))
	seen := map[string]bool{}
	for _, k := range req.Perms {
		if !projSet[k] {
			httpx.BadRequest(c, fmt.Sprintf("权限 %s 不属于项目级补充权限范围", k))
			return
		}
		if !p.IsSystemAdmin && !myPerms[k] {
			httpx.Forbidden(c, fmt.Sprintf("无法授予您在本项目不具备的权限：%s", k))
			return
		}
		if !seen[k] {
			seen[k] = true
			cleaned = append(cleaned, k)
		}
	}
	res := h.db.Model(&model.ProjectMember{}).
		Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, pid, uid).
		Update("extra_perms_json", auth.EncodeStringSlice(cleaned))
	if res.RowsAffected == 0 {
		httpx.NotFound(c, "成员不存在")
		return
	}
	h.audit.Record(c, "项目管理", "配置补充权限", fmt.Sprintf("更新项目 #%d 成员 #%d 补充权限（%d 项）", pid, uid, len(cleaned)), auth.SensitiveRole)
	httpx.OK(c, gin.H{"perms": cleaned})
}

// ==================== Feature Categories & Func Areas ====================

func (h *Handler) ListFeatureCategories(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var list []model.ProjectFeatureCategory
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("sort ASC, id ASC").Find(&list).Error
	for i := range list {
		list[i].ReviewerIDs = auth.DecodeUint64Slice(list[i].ReviewerIDsJSON)
	}
	httpx.OK(c, list)
}

func (h *Handler) CreateFeatureCategory(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFeatureCategory) {
		httpx.Forbidden(c, "缺少配置功能分类权限")
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Sort        int      `json:"sort"`
		ReviewerIDs []uint64 `json:"reviewer_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "功能分类名称不能为空")
		return
	}
	fc := model.ProjectFeatureCategory{
		TenantID:        p.User.TenantID,
		ProjectID:       pid,
		Name:            strings.TrimSpace(req.Name),
		Sort:            req.Sort,
		ReviewerIDsJSON: auth.EncodeUint64Slice(req.ReviewerIDs),
		ReviewerIDs:     req.ReviewerIDs,
	}
	if err := h.db.Create(&fc).Error; err != nil {
		httpx.InternalError(c, "创建功能分类失败")
		return
	}
	httpx.OK(c, fc)
}

func (h *Handler) UpdateFeatureCategory(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cid, _ := strconv.ParseUint(c.Param("cid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFeatureCategory) {
		httpx.Forbidden(c, "缺少配置功能分类权限")
		return
	}
	var fc model.ProjectFeatureCategory
	if err := h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, cid).First(&fc).Error; err != nil {
		httpx.NotFound(c, "功能分类不存在")
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Sort        *int     `json:"sort"`
		ReviewerIDs []uint64 `json:"reviewer_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		fc.Name = strings.TrimSpace(req.Name)
	}
	if req.Sort != nil {
		fc.Sort = *req.Sort
	}
	if req.ReviewerIDs != nil {
		fc.ReviewerIDsJSON = auth.EncodeUint64Slice(req.ReviewerIDs)
		fc.ReviewerIDs = req.ReviewerIDs
	}
	_ = h.db.Save(&fc).Error
	httpx.OK(c, fc)
}

func (h *Handler) DeleteFeatureCategory(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	cid, _ := strconv.ParseUint(c.Param("cid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFeatureCategory) {
		httpx.Forbidden(c, "缺少配置功能分类权限")
		return
	}
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, cid).Delete(&model.ProjectFeatureCategory{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) ListFuncAreas(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var list []model.ProjectFuncArea
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("sort ASC, id ASC").Find(&list).Error
	httpx.OK(c, list)
}

func (h *Handler) CreateFuncArea(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFuncArea) {
		httpx.Forbidden(c, "缺少配置功能区权限")
		return
	}
	var req struct {
		Name string `json:"name"`
		Sort int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "功能区名称不能为空")
		return
	}
	fa := model.ProjectFuncArea{
		TenantID:  p.User.TenantID,
		ProjectID: pid,
		Name:      strings.TrimSpace(req.Name),
		Sort:      req.Sort,
	}
	if err := h.db.Create(&fa).Error; err != nil {
		httpx.InternalError(c, "创建功能区失败")
		return
	}
	httpx.OK(c, fa)
}

func (h *Handler) UpdateFuncArea(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	aid, _ := strconv.ParseUint(c.Param("aid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFuncArea) {
		httpx.Forbidden(c, "缺少配置功能区权限")
		return
	}
	var req struct {
		Name string `json:"name"`
		Sort *int   `json:"sort"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	updates := map[string]any{}
	if strings.TrimSpace(req.Name) != "" {
		updates["name"] = strings.TrimSpace(req.Name)
	}
	if req.Sort != nil {
		updates["sort"] = *req.Sort
	}
	_ = h.db.Model(&model.ProjectFuncArea{}).Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, aid).Updates(updates).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) DeleteFuncArea(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	aid, _ := strconv.ParseUint(c.Param("aid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectFuncArea) {
		httpx.Forbidden(c, "缺少配置功能区权限")
		return
	}
	var used int64
	h.db.Model(&model.Requirement{}).Where("project_id = ? AND func_area_id = ? AND status != ?", pid, aid, model.ReqStatusDeleted).Count(&used)
	if used > 0 {
		httpx.BadRequest(c, fmt.Sprintf("该功能区正被 %d 条需求引用，请先调整需求功能区后再删除", used))
		return
	}
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, aid).Delete(&model.ProjectFuncArea{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) CandidateOptions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var users []model.User
	_ = h.db.Select("id, username, nickname, role_id").
		Where("tenant_id = ? AND status = ?", p.User.TenantID, model.UserStatusActive).
		Order("id ASC").Find(&users).Error
	type userOpt struct {
		ID       uint64 `json:"id"`
		Username string `json:"username"`
		Nickname string `json:"nickname"`
	}
	uOpts := make([]userOpt, 0, len(users))
	for _, u := range users {
		uOpts = append(uOpts, userOpt{ID: u.ID, Username: u.Username, Nickname: u.Nickname})
	}

	var projRoles []model.Role
	_ = h.db.Select("id, name, code").
		Where("tenant_id = ? AND scope = ?", p.User.TenantID, model.RoleScopeProject).
		Order("priority ASC, id ASC").Find(&projRoles).Error

	var nodes []model.AgentNode
	nodeQ := h.db.Where("tenant_id = ? AND enabled = ?", p.User.TenantID, true)
	if !p.IsSystemAdmin {
		nodeQ = nodeQ.Where("owner_id = ? OR is_shared = ?", p.User.ID, true)
	}
	_ = nodeQ.Order("is_shared DESC, id ASC").Find(&nodes).Error
	userMap := make(map[uint64]model.User, len(users))
	for _, u := range users {
		userMap[u.ID] = u
	}
	type agentOpt struct {
		AgentID       string `json:"agent_id"`
		Name          string `json:"name"`
		Hostname      string `json:"hostname"`
		OS            string `json:"os"`
		OwnerID       uint64 `json:"owner_id"`
		OwnerUsername string `json:"owner_username"`
		OwnerNickname string `json:"owner_nickname"`
		Online        bool   `json:"online"`
		IsShared      bool   `json:"is_shared"`
		PublicHost    string `json:"public_host"`
	}
	aOpts := make([]agentOpt, 0, len(nodes))
	for _, n := range nodes {
		online := false
		if h.IsAgentOnline != nil {
			online = h.IsAgentOnline(n.AgentID)
		}
		ou := userMap[n.OwnerID]
		aOpts = append(aOpts, agentOpt{
			AgentID:       n.AgentID,
			Name:          n.Name,
			Hostname:      n.Hostname,
			OS:            n.OS,
			OwnerID:       n.OwnerID,
			OwnerUsername: ou.Username,
			OwnerNickname: ou.Nickname,
			Online:        online,
			IsShared:      n.IsShared,
			PublicHost:    strings.TrimSpace(n.PublicHost),
		})
	}

	httpx.OK(c, gin.H{
		"users":         uOpts,
		"project_roles": projRoles,
		"agents":        aOpts,
	})
}

func (h *Handler) InitLocalRepo(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if pid > 0 {
		if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) && !h.authSvc.HasProjectPerm(p, pid, auth.PermDevStart) {
			httpx.Forbidden(c, "无权限初始化该项目本地仓库")
			return
		}
	} else if !p.HasGlobalPerm(auth.PermProjectCreate) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "无权限初始化本地仓库")
		return
	}
	if h.OnInitLocalRepo == nil {
		httpx.InternalError(c, "本地仓库初始化服务未初始化")
		return
	}
	var body struct {
		LocalWorkdir     string `json:"local_workdir"`
		DefaultBranch    string `json:"default_branch"`
		ProjectName      string `json:"project_name"`
		GitURL           string `json:"git_url"`
		PreferredAgentID string `json:"preferred_agent_id"`
	}
	_ = c.ShouldBindJSON(&body)
	agentID := h.resolveDefaultAgentID(p, body.PreferredAgentID)
	res, err := h.OnInitLocalRepo(p.User.TenantID, pid, body.LocalWorkdir, body.DefaultBranch, body.ProjectName, body.GitURL, agentID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "项目管理", "初始化本地Git仓库", fmt.Sprintf("目录 %v 初始化完成（节点 %v）", res["repo_dir"], res["agent_id"]), "")
	httpx.OK(c, res)
}

func (h *Handler) loadUserNames(tenantID uint64) map[uint64]string {
	var users []model.User
	_ = h.db.Select("id, nickname").Where("tenant_id = ?", tenantID).Find(&users).Error
	m := make(map[uint64]string, len(users))
	for _, u := range users {
		m[u.ID] = u.Nickname
	}
	return m
}
