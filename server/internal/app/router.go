package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"ai-dev-platform/server/internal/asyncjob"
	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/complex"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/dashboard"
	"ai-dev-platform/server/internal/governance"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/im"
	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/mcp"
	"ai-dev-platform/server/internal/metering"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/planning"
	"ai-dev-platform/server/internal/project"
	"ai-dev-platform/server/internal/qa"
	"ai-dev-platform/server/internal/requirement"
	"ai-dev-platform/server/internal/smartchat"
	"ai-dev-platform/server/internal/store"
	"ai-dev-platform/server/internal/term"
	"ai-dev-platform/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Server struct {
	Engine    *gin.Engine
	DB        *gorm.DB
	Cfg       *config.Config
	AuthSvc   *auth.Service
	ReqSvc    *requirement.Service
	LLMSvc    *llm.Service
	SmartChat *smartchat.Service
	TermHub   *term.Hub
	Workflow  *workflow.Service
	MCP       *mcp.Server
	IMSvc     *im.Service
	Telemetry store.TelemetryStore
}

func NewServer(cfg *config.Config, db *gorm.DB) *Server {
	if cfg.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(corsMiddleware())

	authSvc := auth.NewService(db, cfg)
	audit := auth.NewAuditLogger(db)
	telemetry := store.NewTelemetryStore(cfg, db)

	// M1 Services & Handlers
	authHandler := auth.NewHandler(db, cfg, authSvc, audit)
	projHandler := project.NewHandler(db, authSvc, audit)
	reqHandler := requirement.NewHandler(db, cfg, authSvc, audit)
	dashHandler := dashboard.NewHandler(db, authSvc, telemetry)

	// M2 Services & Handlers (Model Access, LLM Proxy, SmartChat)
	llmSvc := llm.NewService(db, telemetry)
	llmHandler := llm.NewHandler(db, llmSvc, audit)
	scSvc := smartchat.NewService(db, authSvc, llmSvc)
	scHandler := smartchat.NewHandler(db, authSvc, reqHandler.Service(), scSvc, audit)

	// M3 Services & Handlers (Term WSS Hub, Workflows, Takeover, MCP 2025-06-18)
	termHub := term.NewHub(db, telemetry, llmSvc)
	termHandler := term.NewHandler(db, termHub, authSvc, audit, telemetry)
	termHandler.SetAgentBinDir(cfg.Server.AgentBinDir, cfg.Server.WebDistDir)
	wfSvc := workflow.NewService(db, termHub)
	wfSvc.SetLLMService(llmSvc)
	wfSvc.DBDriver = cfg.Database.Driver
	wfSvc.DBDSN = cfg.Database.DSN
	wfSvc.SecretKey = cfg.Auth.JWTSecret
	llmSvc.OnBudgetBlocked = wfSvc.HandleBudgetBlocked
	termHub.OnSessionClosed = wfSvc.OnTermSessionClosed
	termHub.OnSessionCLIState = wfSvc.OnTermCLIState
	wfSvc.StartWatchdog(context.Background())
	wfHandler := workflow.NewHandler(db, wfSvc, termHub, audit)
	jobMgr := asyncjob.NewManager(db)
	jobHandler := asyncjob.NewHandler(db, jobMgr)
	qaSvc := qa.NewService(db, cfg, termHub, llmSvc, wfSvc)
	qaSvc.SetJobManager(jobMgr)
	qaHandler := qa.NewHandler(db, qaSvc, jobMgr, authSvc, audit)
	wfSvc.OnTestEnvHealthy = qaSvc.RunAutoSmokeGate
	planSvc := planning.NewService(db, llmSvc, reqHandler.Service())
	planHandler := planning.NewHandler(db, planSvc, jobMgr, authSvc, audit)
	mcpSrv := mcp.NewServer(db, reqHandler.Service(), scSvc, termHub, telemetry)
	mcpHandler := mcp.NewHandler(db, mcpSrv, audit)

	// Wire project auto-workflow trigger into requirement transitions & SmartChat draft entry
	autoTrigger := func(tenantID, userID uint64, userName string, reqID uint64) {
		_, _ = wfSvc.AutoTriggerIfEnabled(tenantID, userID, userName, reqID)
	}
	reqHandler.OnRequirementReady = autoTrigger
	reqHandler.OnRequirementReadyForce = func(tenantID, userID uint64, userName string, reqID uint64, force bool) {
		_, _ = wfSvc.AutoTriggerForReq(tenantID, userID, userName, reqID, force)
	}
	startWorkflowDirect := func(tenantID, userID uint64, userName string, reqID uint64) error {
		_, _, err := wfSvc.StartRun(tenantID, userID, userName, reqID, 0, "", 1)
		return err
	}
	scHandler.OnRequirementCreated = autoTrigger
	scHandler.OnStartWorkflow = startWorkflowDirect
	planSvc.OnRequirementCreated = autoTrigger
	planSvc.OnStartWorkflow = startWorkflowDirect
	planSvc.OnDeployEnv = wfSvc.ExecuteEnvironmentActionWithMeta
	reqHandler.OnSyncPRD = func(tenantID, userID uint64, userName string, projectID, reqID uint64) {
		_, _ = jobMgr.Start(asyncjob.StartSpec{
			TenantID:      tenantID,
			ProjectID:     projectID,
			Kind:          asyncjob.KindPRDSync,
			Title:         fmt.Sprintf("验收反哺：需求 #%d 同步到全景 PRD", reqID),
			InitialMsg:    fmt.Sprintf("正在后台将已验收需求 #%d 合并进项目全景 PRD...", reqID),
			TargetPath:    fmt.Sprintf("/planning?project_id=%d", projectID),
			CreatedBy:     userID,
			CreatedByName: userName,
		}, func(report func(string)) (any, error) {
			report(fmt.Sprintf("大模型正在将需求 #%d 的新功能与接口规则增量融合至全景 PRD...", reqID))
			return planSvc.SyncRequirementToDoc(tenantID, userID, userName, projectID, 0, reqID)
		})
	}
	projHandler.OnProjectCreated = func(tenantID, projectID uint64, userName string) {
		_, _, _ = planSvc.InitStandardDocs(tenantID, projectID, userName)
	}

	reqHandler.OnPromoteQACases = func(tenantID, projectID, reqID uint64, addToSmoke bool) (int64, error) {
		return qaSvc.PromoteCases(tenantID, projectID, nil, reqID, addToSmoke)
	}
	reqHandler.OnGenQACases = func(tenantID, userID uint64, userName string, projectID, reqID uint64) {
		qaSvc.AutoGenerateAndVerifyForReq(tenantID, userID, userName, projectID, reqID)
	}

	// Wire project auto test-env deployment when requirements enter Testing or manual trigger
	autoDeployTest := func(tenantID, userID uint64, userName string, reqID uint64, reason string) {
		triggered, _ := wfSvc.AutoDeployTestEnvIfEnabled(tenantID, userID, userName, reqID, reason)
		// If auto_deploy_test didn't fire (so OnTestEnvHealthy won't run), still trigger AutoGenTestCases directly if enabled
		if triggered == nil && reqID > 0 {
			var r model.Requirement
			if db.Select("project_id").First(&r, reqID).Error == nil && r.ProjectID > 0 {
				var proj model.Project
				if db.Select("id, auto_gen_test_cases").First(&proj, r.ProjectID).Error == nil && proj.AutoGenTestCases {
					qaSvc.AutoGenerateAndVerifyForReq(tenantID, userID, userName, proj.ID, reqID)
				}
			}
		}
	}
	reqHandler.OnEnterTesting = autoDeployTest
	reqHandler.OnPrepareRelease = wfSvc.EnsureWorktreeMergedForTesting
	reqHandler.OnWorkflowSlotFreed = wfSvc.DispatchNextQueued
	reqHandler.OnWorkflowRunsCompleted = wfSvc.OnRunsCompleted
	reqHandler.OnRequirementAborted = wfSvc.AbortActiveRunsForRequirement
	reqHandler.OnPrereqSatisfied = wfSvc.WakeDownstreamRequirements
	reqHandler.IsAgentOnline = termHub.IsAgentOnline
	reqHandler.OnAutoCommit = func(tenantID, userID uint64, userName string, projectID, reqID uint64, message string, push bool, mergeTo string) (map[string]any, error) {
		if reqID > 0 {
			var cnt int64
			db.Model(&model.ProjectRepo{}).Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, projectID, true).Count(&cnt)
			if cnt > 0 {
				return wfSvc.CommitRequirementMultiRepo(tenantID, userID, userName, reqID, nil, message, push, mergeTo != "", "")
			}
		}
		return wfSvc.CommitProjectGit(tenantID, userID, userName, projectID, reqID, message, push, mergeTo)
	}
	reqHandler.OnCompleted = func(tenantID, userID uint64, userName string, projectID, reqID uint64) {
		wfSvc.AutoDeployEnvsForStatus(tenantID, userID, userName, projectID, reqID, model.ReqStatusCompleted)
	}
	mcpSrv.OnEnterTesting = autoDeployTest
	mcpSrv.OnWorkflowSlotFreed = wfSvc.DispatchNextQueued
	mcpSrv.OnWorkflowRunsCompleted = wfSvc.OnRunsCompleted
	mcpSrv.OnPrereqSatisfied = wfSvc.WakeDownstreamRequirements
	projHandler.OnDeployTestEnv = wfSvc.DeployTestEnv
	projHandler.OnStopTestEnv = wfSvc.StopTestEnv
	projHandler.OnCheckTestHealth = wfSvc.CheckTestEnvHealthForUser
	projHandler.OnInitLocalRepo = wfSvc.InitProjectLocalRepo
	projHandler.OnScanParentDirMeta = func(tenantID, projectID uint64, parentDir, preferredAgentID string) (*project.ParentDirScanMeta, error) {
		res, err := wfSvc.ScanParentDirWithMeta(tenantID, projectID, parentDir, preferredAgentID)
		if err != nil {
			if res != nil {
				return &project.ParentDirScanMeta{AgentID: res.AgentID}, err
			}
			return nil, err
		}
		out := make([]project.ScannedRepoInfo, 0, len(res.Items))
		for _, r := range res.Items {
			out = append(out, project.ScannedRepoInfo{
				Name:          r.Name,
				Code:          r.Code,
				GroupName:     r.GroupName,
				RoleTag:       r.RoleTag,
				GitURL:        r.GitURL,
				DefaultBranch: r.DefaultBranch,
				LocalWorkdir:  r.LocalWorkdir,
				TechStack:     r.TechStack,
				HasClaudeMD:   r.HasClaudeMD,
				HasTools:      r.HasTools,
			})
		}
		return &project.ParentDirScanMeta{
			ParentExists:    res.ParentExists,
			ParentIsGitRepo: res.ParentIsGitRepo,
			Items:           out,
			AgentID:         res.AgentID,
		}, nil
	}
	projHandler.OnScanParentRepos = func(tenantID, projectID uint64, parentDir, preferredAgentID string) ([]project.ScannedRepoInfo, string, error) {
		meta, err := projHandler.OnScanParentDirMeta(tenantID, projectID, parentDir, preferredAgentID)
		if err != nil {
			agentID := ""
			if meta != nil {
				agentID = meta.AgentID
			}
			return nil, agentID, err
		}
		return meta.Items, meta.AgentID, nil
	}
	projHandler.OnExecRepoCmd = wfSvc.ExecRepoCmd
	projHandler.OnSyncWorkspace = wfSvc.SyncUserWorkspace
	projHandler.IsAgentOnline = termHub.IsAgentOnline

	// Wire SmartChat CLI-mode dispatch into TermHub
	scSvc.OnCLIDispatch = func(chat *model.SmartChat, msg *model.SmartChatMessage) error {
		if chat.AgentID == "" || !termHub.IsAgentOnline(chat.AgentID) {
			return fmt.Errorf("agent offline")
		}
		sessName := chat.SessionName
		if sessName == "" {
			sessName = fmt.Sprintf("sc-%d", chat.ID)
			chat.SessionName = sessName
			_ = db.Model(chat).Update("session_name", sessName).Error
		}
		_, _ = termHub.EnsureSession(chat.TenantID, chat.CreatorID, 0, 0, chat.AgentID, sessName, "", "", nil)
		prompt := fmt.Sprintf("[SmartChat #%d] 请通过 smart_chat_fetch_messages 拉取最新问题并通过 smart_chat_submit_reply 回复：%s\r", chat.ID, msg.ContentMD)
		return termHub.SendPTYInput(chat.TenantID, chat.AgentID, sessName, prompt)
	}

	// M4 Services & Handlers (Complex Parallel, Governance, IM, Metering)
	complexHandler := complex.NewHandler(db, termHub, audit)
	govHandler := governance.NewHandler(db, termHub, audit)
	govHandler.SetSecretKey(cfg.Auth.JWTSecret)
	imSvc := im.NewService(db, scSvc)
	wfSvc.OnOperationalAlert = func(tenantID uint64, level, title, body string) {
		imSvc.BroadcastOperationalAlert(tenantID, level, title, body)
	}
	imHandler := im.NewHandler(db, imSvc, audit)
	meterHandler := metering.NewHandler(db, telemetry, audit)

	// Register Public & Protocol Routes
	apiV1 := r.Group("/api/v1")
	authHandler.RegisterPublicRoutes(apiV1)
	termHandler.RegisterPublicRoutes(apiV1)
	qaHandler.RegisterPublicRoutes(apiV1)
	mcpHandler.RegisterPublicRoutes(r, apiV1)
	llmHandler.RegisterProxyRoutes(r, authSvc)
	llmHandler.RegisterGatewayRoutes(apiV1)

	// Register Authenticated API Routes
	protected := apiV1.Group("")
	protected.Use(authSvc.Middleware())
	authHandler.RegisterProtectedRoutes(protected)
	projHandler.RegisterRoutes(protected)
	reqHandler.RegisterRoutes(protected)
	dashHandler.RegisterRoutes(protected)
	llmHandler.RegisterRoutes(protected)
	scHandler.RegisterRoutes(protected)
	termHandler.RegisterProtectedRoutes(protected)
	wfHandler.RegisterRoutes(protected)
	qaHandler.RegisterProtectedRoutes(protected)
	planHandler.RegisterRoutes(protected)
	jobHandler.RegisterRoutes(protected)
	mcpHandler.RegisterProtectedRoutes(protected)
	complexHandler.RegisterRoutes(protected)
	govHandler.RegisterRoutes(protected)
	imHandler.RegisterRoutes(protected)
	meterHandler.RegisterRoutes(protected)

	r.GET("/api/ping", func(c *gin.Context) {
		httpx.OK(c, gin.H{"pong": true, "version": config.BuildVersion})
	})

	// Serve SPA static files when web/dist exists
	mountSPA(r, cfg.Server.WebDistDir)

	return &Server{
		Engine:    r,
		DB:        db,
		Cfg:       cfg,
		AuthSvc:   authSvc,
		ReqSvc:    reqHandler.Service(),
		LLMSvc:    llmSvc,
		SmartChat: scSvc,
		TermHub:   termHub,
		Workflow:  wfSvc,
		MCP:       mcpSrv,
		IMSvc:     imSvc,
		Telemetry: telemetry,
	}
}

func mountSPA(r *gin.Engine, distDir string) {
	if distDir == "" {
		return
	}
	indexPath := filepath.Join(distDir, "index.html")
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") || strings.HasPrefix(c.Request.URL.Path, "/mcp/") || strings.HasPrefix(c.Request.URL.Path, "/proxy/") {
			httpx.NotFound(c, "接口不存在")
			return
		}
		if _, err := os.Stat(indexPath); err != nil {
			httpx.NotFound(c, "前端静态资源未构建，请先在 web/ 目录执行 pnpm build")
			return
		}
		reqPath := filepath.Clean(strings.TrimPrefix(c.Request.URL.Path, "/"))
		if reqPath != "" && reqPath != "." && !strings.Contains(reqPath, "..") {
			candidate := filepath.Join(distDir, reqPath)
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				c.File(candidate)
				return
			}
		}
		c.File(indexPath)
	})
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, x-api-key")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
