package workflow

import (
	"strings"
	"testing"
	"time"

	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/term"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupWatchdogTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	err = db.AutoMigrate(
		&model.SystemSetting{},
		&model.User{},
		&model.Role{},
		&model.Project{},
		&model.ProjectWorkspace{},
		&model.ProjectRepo{},
		&model.Requirement{},
		&model.RequirementPrereq{},
		&model.RequirementLog{},
		&model.Workflow{},
		&model.WorkflowRun{},
		&model.MCPKey{},
		&model.AgentNode{},
		&model.TermSession{},
		&model.TermLogRecord{},
		&model.TokenUsageRecord{},
	)
	if err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestDefaultParallelLimitAndPerNodeIsolation(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)

	// 1. Default parallel concurrency limit is 50; serial is 1
	pWorktree := model.Project{TenantID: 1, Name: "WT", ConcurrencyMode: "worktree", MaxConcurrentRuns: 0}
	if mode, lim := svc.projectConcurrencyLimit(&pWorktree); mode != "worktree" || lim != 50 {
		t.Fatalf("expected worktree default limit=50, got mode=%s limit=%d", mode, lim)
	}
	pSerial := model.Project{TenantID: 1, Name: "SER", ConcurrencyMode: "serial", MaxConcurrentRuns: 50}
	if mode, lim := svc.projectConcurrencyLimit(&pSerial); mode != "serial" || lim != 1 {
		t.Fatalf("expected serial limit=1, got mode=%s limit=%d", mode, lim)
	}

	// 2. Per-node isolation in DispatchNextQueued:
	// Project has serial limit=1. Node B has an active run, Node A has 0 active runs and 1 queued run -> Node A's queued run MUST dispatch!
	proj := model.Project{TenantID: 1, Name: "LIZI", Code: "lizi", ConcurrencyMode: "serial", MaxConcurrentRuns: 1}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "Codex", Kind: "general", Enabled: true, IsDefault: true}
	db.Create(&wf)

	// Admin user (so pickEligibleAgentForUser doesn't require live websocket in unit test)
	admin := model.User{TenantID: 1, Username: "admin", Nickname: "Admin", IsSeedAdmin: true}
	db.Create(&admin)

	nodeA := model.AgentNode{TenantID: 1, AgentID: "ag-node-a", OwnerID: admin.ID, Name: "A", Online: true}
	nodeB := model.AgentNode{TenantID: 1, AgentID: "ag-node-b", OwnerID: admin.ID, Name: "B", Online: true}
	db.Create(&nodeA)
	db.Create(&nodeB)

	reqB := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Req on B", Status: model.ReqStatusInDev, DeveloperID: admin.ID}
	reqA := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Queued on A", Status: model.ReqStatusInDev, DeveloperID: admin.ID}
	db.Create(&reqB)
	db.Create(&reqA)

	now := time.Now()
	db.Create(&model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqB.ID,
		AgentID: "ag-node-b", SessionName: "wf-r1-l1", Status: model.WfRunRunning, StartedAt: &now,
	})
	queuedA := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqA.ID,
		AgentID: "ag-node-a", SessionName: "wf-r2-l1", Status: model.WfRunPending, LaneNo: 1,
	}
	db.Create(&queuedA)

	svc.DispatchNextQueued(1, proj.ID)

	var reloadedQ model.WorkflowRun
	db.First(&reloadedQ, queuedA.ID)
	if reloadedQ.Status != model.WfRunReset {
		t.Fatalf("expected queuedA on node A to be dequeued despite node B busy, got status=%d", reloadedQ.Status)
	}
	var startedA model.WorkflowRun
	if err := db.Where("requirement_id = ? AND status IN ?", reqA.ID, []int{model.WfRunStarting, model.WfRunRunning}).First(&startedA).Error; err != nil {
		t.Fatalf("expected new active run started for reqA: %v", err)
	}
}

func TestWatchdog15MinSilentTimeoutAndSessionCloseRelease(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)
	svc.StaleOutputTimeout = 15 * time.Minute
	svc.ClosedSessionGrace = 10 * time.Second

	proj := model.Project{TenantID: 1, Name: "6CLOUD", Code: "6cloud", ConcurrencyMode: "serial", MaxConcurrentRuns: 1}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "Codex", Kind: "general", Enabled: true, IsDefault: true}
	db.Create(&wf)

	admin := model.User{TenantID: 1, Username: "admin", Nickname: "Admin", IsSeedAdmin: true}
	db.Create(&admin)

	reqStuck := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Stuck Req", Status: model.ReqStatusInDev, AILocked: true, DeveloperID: admin.ID}
	reqActive := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Healthy Req", Status: model.ReqStatusInDev, AILocked: true, DeveloperID: admin.ID}
	reqQueued := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Queued Req", Status: model.ReqStatusInDev, DeveloperID: admin.ID}
	db.Create(&reqStuck)
	db.Create(&reqActive)
	db.Create(&reqQueued)

	now := time.Now()
	twentyMinAgo := now.Add(-20 * time.Minute)
	fiveMinAgo := now.Add(-5 * time.Minute)

	keyStuck := model.MCPKey{TenantID: 1, KeyHash: "h_stuck", KeyPrefix: "mk_s", Enabled: true}
	db.Create(&keyStuck)

	// Stuck run: started 20 min ago, last output 16 min ago -> MUST be released AND close its active TermSession!
	runStuck := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqStuck.ID,
		AgentID: "ag-1", SessionName: "wf-stuck", Status: model.WfRunRunning,
		TempMCPKeyID: keyStuck.ID, StartedAt: &twentyMinAgo,
	}
	db.Create(&runStuck)
	sessStuck := model.TermSession{
		TenantID: 1, ProjectID: proj.ID, RequirementID: reqStuck.ID,
		AgentID: "ag-1", Name: "wf-stuck", Status: "active", CLIState: "idle",
	}
	db.Create(&sessStuck)
	db.Create(&model.TermLogRecord{
		TenantID: 1, AgentID: "ag-1", SessionName: "wf-stuck", Direction: "out",
		Content: "last line", RecordedAt: now.Add(-16 * time.Minute),
	})

	// Healthy run on another node: started 20 min ago, but had terminal output 5 min ago -> MUST STAY RUNNING!
	runHealthy := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqActive.ID,
		AgentID: "ag-2", SessionName: "wf-healthy", Status: model.WfRunRunning,
		StartedAt: &twentyMinAgo,
	}
	db.Create(&runHealthy)
	db.Create(&model.TermLogRecord{
		TenantID: 1, AgentID: "ag-2", SessionName: "wf-healthy", Direction: "out",
		Content: "still working", RecordedAt: fiveMinAgo,
	})

	// Queued run waiting behind ag-1
	runQueued := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqQueued.ID,
		AgentID: "ag-1", SessionName: "wf-queued", Status: model.WfRunPending, LaneNo: 1,
	}
	db.Create(&runQueued)

	released := svc.CheckAndReleaseStaleRuns(now)
	if released != 1 {
		t.Fatalf("expected exactly 1 stale run released, got %d", released)
	}

	var rStuck model.WorkflowRun
	db.First(&rStuck, runStuck.ID)
	if rStuck.Status != model.WfRunAttention || rStuck.EndedAt == nil {
		t.Fatalf("expected runStuck transitioned to Attention, got status=%d reason=%q", rStuck.Status, rStuck.BlockReason)
	}
	var kStuck model.MCPKey
	db.First(&kStuck, keyStuck.ID)
	if kStuck.Enabled {
		t.Fatalf("expected temp MCP key disabled after stale timeout")
	}
	var rqStuck model.Requirement
	db.First(&rqStuck, reqStuck.ID)
	if rqStuck.AILocked {
		t.Fatalf("expected reqStuck ai_locked unlocked after stale timeout")
	}
	var sStuck model.TermSession
	db.First(&sStuck, sessStuck.ID)
	if sStuck.Status != "closed" {
		t.Fatalf("expected stale timeout to close zombie active TermSession, got status=%q", sStuck.Status)
	}

	// Healthy run must remain running
	var rHealthy model.WorkflowRun
	db.First(&rHealthy, runHealthy.ID)
	if rHealthy.Status != model.WfRunRunning {
		t.Fatalf("expected healthy run with recent output to stay running, got status=%d", rHealthy.Status)
	}

	// Queued run on ag-1 must have been dispatched!
	var rQueued model.WorkflowRun
	db.First(&rQueued, runQueued.ID)
	if rQueued.Status != model.WfRunReset {
		t.Fatalf("expected queued run on ag-1 to be dequeued after stale release, got status=%d", rQueued.Status)
	}

	// Also verify OnTermSessionClosed immediately releases runHealthy
	svc.OnTermSessionClosed("ag-2", "wf-healthy", "用户手动关闭终端会话")
	var rHealthyAfter model.WorkflowRun
	db.First(&rHealthyAfter, runHealthy.ID)
	if rHealthyAfter.Status != model.WfRunAttention {
		t.Fatalf("expected OnTermSessionClosed to transition runHealthy to Attention, got status=%d", rHealthyAfter.Status)
	}
}

func TestForceStartQueuedRun(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)

	proj := model.Project{TenantID: 1, Name: "P", Code: "p", ConcurrencyMode: "serial", MaxConcurrentRuns: 1}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "Codex", Kind: "general", Enabled: true, IsDefault: true}
	db.Create(&wf)

	admin := model.User{TenantID: 1, Username: "admin", Nickname: "Admin", IsSeedAdmin: true}
	db.Create(&admin)

	req1 := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "R1", Status: model.ReqStatusInDev}
	req2 := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "R2", Status: model.ReqStatusInDev}
	db.Create(&req1)
	db.Create(&req2)

	now := time.Now()
	db.Create(&model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: req1.ID,
		SessionName: "wf-r1-l1", Status: model.WfRunRunning, StartedAt: &now,
	})
	queued, _, err := svc.StartRun(1, admin.ID, "Admin", req2.ID, wf.ID, "", 1)
	if err != nil || queued.Status != model.WfRunPending {
		t.Fatalf("expected req2 to be queued under serial=1, got err=%v run=%+v", err, queued)
	}

	forced, _, err := svc.ForceStartQueuedRun(1, admin.ID, "Admin", queued.ID)
	if err != nil {
		t.Fatalf("ForceStartQueuedRun failed: %v", err)
	}
	if forced.Status == model.WfRunPending {
		t.Fatalf("expected forced run to bypass queue, got status=%d", forced.Status)
	}
}

func TestOnTermCLIStateDoneRaceProtection(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)
	svc.ExitedProcessGrace = 80 * time.Millisecond

	proj := model.Project{TenantID: 1, Name: "LIZI", Code: "lizi", ConcurrencyMode: "worktree"}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "Codex", Kind: "general", Enabled: true, IsDefault: true}
	db.Create(&wf)
	req := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Req 19", Status: model.ReqStatusInDev, AILocked: true}
	db.Create(&req)

	// 场景 1：旧进程退出上报 done 后，同名会话已恢复 working（被新 Run 替代），绝不能误杀新 Run 及其 TempMCPKey
	keyNew := model.MCPKey{TenantID: 1, KeyHash: "h_new", KeyPrefix: "mk_n", Enabled: true}
	db.Create(&keyNew)
	now := time.Now()
	runNew := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: req.ID,
		AgentID: "ag-win", SessionName: "wf-r19-l1", Status: model.WfRunRunning,
		TempMCPKeyID: keyNew.ID, StartedAt: &now,
	}
	db.Create(&runNew)
	db.Create(&model.TermSession{
		TenantID: 1, AgentID: "ag-win", Name: "wf-r19-l1", Status: "active",
		CLIState: "working", CLIStateSince: &now,
	})

	svc.OnTermCLIState("ag-win", "wf-r19-l1", "done")

	var gotNew model.WorkflowRun
	db.First(&gotNew, runNew.ID)
	if gotNew.Status != model.WfRunRunning {
		t.Fatalf("expected restarted running run to survive stale done event, got status=%d reason=%q", gotNew.Status, gotNew.BlockReason)
	}
	var gotKeyNew model.MCPKey
	db.First(&gotKeyNew, keyNew.ID)
	if !gotKeyNew.Enabled {
		t.Fatalf("expected restarted run's TempMCPKey to stay enabled")
	}

	// 场景 2：终端确实退出（cli_state 保持 done 且宽限期内无新输出），仍应正常释放为待介入并吊销临时 Key
	db.Model(&model.TermSession{}).Where("agent_id = ? AND name = ?", "ag-win", "wf-r19-l1").
		Updates(map[string]any{"cli_state": "done", "cli_state_since": time.Now()})

	svc.OnTermCLIState("ag-win", "wf-r19-l1", "done")

	db.First(&gotNew, runNew.ID)
	if gotNew.Status != model.WfRunAttention {
		t.Fatalf("expected genuinely exited run to transition to Attention, got status=%d", gotNew.Status)
	}
	db.First(&gotKeyNew, keyNew.ID)
	if gotKeyNew.Enabled {
		t.Fatalf("expected genuinely exited run's TempMCPKey to be disabled")
	}
}

func TestStartRunAdminAutoPickUsesNodeWorkspaceAndRevokesSupersededKey(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)

	admin := model.User{TenantID: 1, Username: "admin", Nickname: "Admin", IsSeedAdmin: true}
	dev := model.User{TenantID: 1, Username: "dev", Nickname: "Dev"}
	db.Create(&admin)
	db.Create(&dev)

	proj := model.Project{
		TenantID: 1, Name: "LIZI", Code: "lizi",
		LocalWorkdir: `E:\git\LIZI`, ConcurrencyMode: "worktree",
	}
	db.Create(&proj)
	node := model.AgentNode{
		TenantID: 1, AgentID: "ag-colleague", OwnerID: dev.ID,
		Name: "LAPTOP", OS: "windows", Online: true, Enabled: true,
	}
	db.Create(&node)
	db.Create(&model.ProjectWorkspace{
		TenantID: 1, ProjectID: proj.ID, UserID: dev.ID,
		AgentID: node.AgentID, LocalWorkdir: `D:\漏扫代码`, AutoSyncGit: true,
	})
	wf := model.Workflow{
		TenantID: 1, Name: "Codex", Kind: "general", CLITool: "codex",
		PromptTemplate: "WORKDIR={{workdir}}", Enabled: true, IsDefault: true,
	}
	db.Create(&wf)
	req := model.Requirement{
		TenantID: 1, ProjectID: proj.ID, Title: "Req 19",
		Status: model.ReqStatusInDev, DeveloperID: dev.ID,
	}
	db.Create(&req)

	// 第一次启动：admin 未指定节点，自动选到 ag-colleague 后必须命中其 ProjectWorkspace 目录 D:\漏扫代码
	run1, prompt1, err := svc.StartRun(1, admin.ID, "Admin", req.ID, wf.ID, "", 1)
	if err != nil {
		t.Fatalf("first StartRun failed: %v", err)
	}
	if run1.AgentID != node.AgentID {
		t.Fatalf("expected auto-picked agent %s, got %s", node.AgentID, run1.AgentID)
	}
	if prompt1 != `WORKDIR=D:\漏扫代码` {
		t.Fatalf("expected target node workspace dir D:\\漏扫代码, got %q", prompt1)
	}

	// 第二次启动替代 run1：run1 的旧 TempMCPKey 应被吊销，run2 的新 TempMCPKey 保持启用
	run2, _, err := svc.StartRun(1, admin.ID, "Admin", req.ID, wf.ID, "", 1)
	if err != nil {
		t.Fatalf("second StartRun failed: %v", err)
	}
	var key1, key2 model.MCPKey
	db.First(&key1, run1.TempMCPKeyID)
	db.First(&key2, run2.TempMCPKeyID)
	if key1.Enabled {
		t.Fatalf("expected superseded run1 TempMCPKey #%d to be disabled", key1.ID)
	}
	if !key2.Enabled {
		t.Fatalf("expected active run2 TempMCPKey #%d to remain enabled", key2.ID)
	}
}

func TestWatchdogGatewayTokenHeartbeatPreventsFalseTimeout(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)
	svc.StaleOutputTimeout = 15 * time.Minute

	proj := model.Project{TenantID: 1, Name: "LIZI", Code: "lizi", ConcurrencyMode: "worktree"}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "[Gemini] 通用研发交付工作流", Kind: "general", CLITool: "claude", Enabled: true, IsDefault: true}
	db.Create(&wf)

	reqAlive := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Silent CLI but active gateway", Status: model.ReqStatusInDev, AILocked: true}
	reqDead := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Both silent", Status: model.ReqStatusInDev, AILocked: true}
	db.Create(&reqAlive)
	db.Create(&reqDead)

	now := time.Now()
	twentyMinAgo := now.Add(-20 * time.Minute)
	eighteenMinAgo := now.Add(-18 * time.Minute)
	twoMinAgo := now.Add(-2 * time.Minute)

	// Run 1: terminal silent for 18 min, BUT LLM gateway recorded token usage 2 min ago -> MUST STAY RUNNING
	runAlive := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqAlive.ID,
		AgentID: "ag-1", SessionName: "wf-r-alive", Status: model.WfRunRunning, StartedAt: &twentyMinAgo,
	}
	db.Create(&runAlive)
	db.Create(&model.TermSession{TenantID: 1, ProjectID: proj.ID, RequirementID: reqAlive.ID, AgentID: "ag-1", Name: "wf-r-alive", Status: "active"})
	db.Create(&model.TermLogRecord{TenantID: 1, AgentID: "ag-1", SessionName: "wf-r-alive", Direction: "out", Content: "prompt>", RecordedAt: eighteenMinAgo})
	db.Create(&model.TokenUsageRecord{TenantID: 1, ProjectID: proj.ID, RequirementID: reqAlive.ID, Source: "cli_gateway", ModelName: "gemini-4-neon", InputTokens: 5000, OutputTokens: 300, RecordedAt: twoMinAgo})

	// Run 2: terminal silent for 18 min, AND last gateway token usage was 17 min ago -> MUST BE RELEASED
	runDead := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: reqDead.ID,
		AgentID: "ag-2", SessionName: "wf-r-dead", Status: model.WfRunRunning, StartedAt: &twentyMinAgo,
	}
	db.Create(&runDead)
	sessDead := model.TermSession{TenantID: 1, ProjectID: proj.ID, RequirementID: reqDead.ID, AgentID: "ag-2", Name: "wf-r-dead", Status: "active"}
	db.Create(&sessDead)
	db.Create(&model.TermLogRecord{TenantID: 1, AgentID: "ag-2", SessionName: "wf-r-dead", Direction: "out", Content: "prompt>", RecordedAt: eighteenMinAgo})
	db.Create(&model.TokenUsageRecord{TenantID: 1, ProjectID: proj.ID, RequirementID: reqDead.ID, Source: "cli_gateway", ModelName: "gemini-4-neon", InputTokens: 5000, OutputTokens: 300, RecordedAt: now.Add(-17 * time.Minute)})

	released := svc.CheckAndReleaseStaleRuns(now)
	if released != 1 {
		t.Fatalf("expected exactly 1 dead run released while gateway-active run survives, got %d", released)
	}

	var gotAlive, gotDead model.WorkflowRun
	db.First(&gotAlive, runAlive.ID)
	db.First(&gotDead, runDead.ID)
	if gotAlive.Status != model.WfRunRunning {
		t.Fatalf("expected runAlive with recent gateway token heartbeat to stay running, got status=%d reason=%q", gotAlive.Status, gotAlive.BlockReason)
	}
	if gotDead.Status != model.WfRunAttention {
		t.Fatalf("expected runDead with stale terminal & stale gateway tokens to be Attention, got status=%d", gotDead.Status)
	}
	var gotSessDead model.TermSession
	db.First(&gotSessDead, sessDead.ID)
	if gotSessDead.Status != "closed" {
		t.Fatalf("expected runDead session closed, got status=%q", gotSessDead.Status)
	}
}

func TestWatchdogDoesNotKillStartingRunOnPriorClosedSession(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)
	svc.ClosedSessionGrace = 10 * time.Second

	proj := model.Project{TenantID: 1, Name: "LIZI", Code: "lizi", ConcurrencyMode: "worktree"}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "[Gemini] 通用研发交付工作流", Kind: "general", CLITool: "claude", Enabled: true, IsDefault: true}
	db.Create(&wf)
	req := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Req 22", Status: model.ReqStatusInDev, AILocked: true}
	db.Create(&req)

	now := time.Now()
	priorClosedAt := now.Add(-40 * time.Second)
	runStartedAt := now.Add(-25 * time.Second)

	// Session was closed by a PRIOR run 40s ago
	sess := model.TermSession{
		TenantID: 1, ProjectID: proj.ID, RequirementID: req.ID,
		AgentID: "ag-1", Name: "wf-r22-l1", Status: "closed",
	}
	db.Create(&sess)
	db.Model(&sess).UpdateColumn("updated_at", priorClosedAt)

	key := model.MCPKey{TenantID: 1, KeyHash: "h_start", KeyPrefix: "mk_st", Enabled: true}
	db.Create(&key)

	// New run started 25s ago, still preparing Worktree (WfRunStarting)
	runStarting := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: req.ID,
		AgentID: "ag-1", SessionName: "wf-r22-l1", Status: model.WfRunStarting,
		TempMCPKeyID: key.ID, StartedAt: &runStartedAt,
	}
	db.Create(&runStarting)

	if rel := svc.CheckAndReleaseStaleRuns(now); rel != 0 {
		t.Fatalf("expected starting run not to be killed by prior closed session, got released=%d", rel)
	}
	var gotRun model.WorkflowRun
	db.First(&gotRun, runStarting.ID)
	if gotRun.Status != model.WfRunStarting {
		t.Fatalf("expected runStarting to remain WfRunStarting, got status=%d reason=%q", gotRun.Status, gotRun.BlockReason)
	}
	var gotKey model.MCPKey
	db.First(&gotKey, key.ID)
	if !gotKey.Enabled {
		t.Fatalf("expected runStarting TempMCPKey to stay enabled")
	}

	// Even if already WfRunRunning, a closed session whose updated_at predates runStartedAt must NOT kill the new run
	db.Model(&runStarting).Update("status", model.WfRunRunning)
	if rel := svc.CheckAndReleaseStaleRuns(now); rel != 0 {
		t.Fatalf("expected running run not to be killed by stale closed session older than StartedAt, got released=%d", rel)
	}

	// Once the session is actually closed AFTER runStartedAt, Watchdog MUST release it
	db.Model(&sess).UpdateColumn("updated_at", now.Add(-5*time.Second))
	if rel := svc.CheckAndReleaseStaleRuns(now); rel != 1 {
		t.Fatalf("expected running run to be released when session closed after StartedAt, got released=%d", rel)
	}
}

func TestSplitHealthURLsAndReconcileOfflineTestEnv(t *testing.T) {
	urls := splitHealthURLs("http://127.0.0.1:5173/, http://127.0.0.1:8000/health;\nhttp://127.0.0.1:5173/")
	if len(urls) != 2 || urls[0] != "http://127.0.0.1:5173/" || urls[1] != "http://127.0.0.1:8000/health" {
		t.Fatalf("unexpected splitHealthURLs: %+v", urls)
	}

	db := setupWatchdogTestDB(t)
	hub := term.NewHub(db, nil, nil)
	svc := NewService(db, hub)

	now := time.Now()
	db.Create(&model.AgentNode{
		TenantID: 1, AgentID: "ag-offline-test", Name: "LAPTOP-TEST", OS: "windows", Online: false, Enabled: true,
	})
	proj := model.Project{
		TenantID:      1,
		Name:          "LIZI",
		Code:          "lizi",
		Status:        model.ProjectStatusActive,
		TestAgentID:   "ag-offline-test",
		TestEnvURL:    "http://127.0.0.1:5173/",
		TestHealthURL: "http://127.0.0.1:5173/",
		TestStatus:    "healthy",
		TestCheckedAt: &now,
	}
	db.Create(&proj)

	// Hosting node is offline in termHub -> ReconcileTestEnvHealth must immediately downgrade healthy -> offline
	if n := svc.ReconcileTestEnvHealth(now.Add(time.Minute)); n != 1 {
		t.Fatalf("expected 1 project transitioned to offline, got %d", n)
	}
	var got model.Project
	db.First(&got, proj.ID)
	if got.TestStatus != "offline" {
		t.Fatalf("expected test_status=offline, got %q (msg=%q)", got.TestStatus, got.TestStatusMsg)
	}
	if !strings.Contains(got.TestStatusMsg, "LAPTOP-TEST") {
		t.Fatalf("expected offline msg to mention node name, got %q", got.TestStatusMsg)
	}
}

func TestWatchdogFastReleasesOnOOMAndBillingExit(t *testing.T) {
	db := setupWatchdogTestDB(t)
	svc := NewService(db, nil)
	svc.StaleOutputTimeout = 15 * time.Minute
	svc.TerminalExitGrace = 10 * time.Second

	proj := model.Project{TenantID: 1, Name: "LIZI", Code: "lizi", ConcurrencyMode: "worktree"}
	db.Create(&proj)
	wf := model.Workflow{TenantID: 1, Name: "[Gemini] 通用研发交付工作流", Kind: "general", CLITool: "claude", Enabled: true, IsDefault: true}
	db.Create(&wf)

	now := time.Now()
	startedAt := now.Add(-60 * time.Second)
	lastOutAt := now.Add(-25 * time.Second) // quiet for 25s (> 10s TerminalExitGrace, well below 15m StaleOutputTimeout)

	mkRun := func(title, sessName, logContent string) model.WorkflowRun {
		req := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: title, Status: model.ReqStatusInDev, AILocked: true}
		db.Create(&req)
		sess := model.TermSession{TenantID: 1, ProjectID: proj.ID, RequirementID: req.ID, AgentID: "ag-win", Name: sessName, Status: "active", CLIState: "working"}
		db.Create(&sess)
		run := model.WorkflowRun{
			TenantID: 1, WorkflowID: wf.ID, ProjectID: proj.ID, RequirementID: req.ID,
			AgentID: "ag-win", SessionName: sessName, Status: model.WfRunRunning, StartedAt: &startedAt,
		}
		db.Create(&run)
		db.Create(&model.TermLogRecord{
			TenantID: 1, AgentID: "ag-win", SessionName: sessName, Direction: "out",
			Content: logContent, RecordedAt: lastOutAt,
		})
		return run
	}

	runOOM := mkRun("OOM Task", "wf-r31-l1", "at ModuleLoader.load (node:internal/modules/esm/loader:762:26) { code: 'ERR_MEMORY_ALLOCATION_FAILED' }\nNode.js v24.15.0\nD:\\漏扫代码>")
	runBilling := mkRun("Billing Task", "wf-r26-l1", "[AI] Failed to authenticate. API Error: 403 Insufficient account balance\n[DONE] status=error turns=1 duration=2.8s tokens=in:0/out:0\n[AIDEV_WF_EXIT code=1]\nD:\\漏扫代码>")
	runHealthy := mkRun("Healthy Task", "wf-r32-l1", "[TOOL] Read vas-backend/internal/engine/credential.go\n  [OK] Read (314 行, 12702 字符)\n")

	rel := svc.CheckAndReleaseStaleRuns(now)
	if rel != 2 {
		t.Fatalf("expected 2 crashed runs fast-released, got %d", rel)
	}

	var gotOOM, gotBilling, gotHealthy model.WorkflowRun
	db.First(&gotOOM, runOOM.ID)
	db.First(&gotBilling, runBilling.ID)
	db.First(&gotHealthy, runHealthy.ID)

	if gotOOM.Status != model.WfRunAttention || !strings.Contains(gotOOM.BlockReason, "ERR_MEMORY_ALLOCATION_FAILED") {
		t.Fatalf("expected runOOM Attention with OOM reason, got status=%d reason=%q", gotOOM.Status, gotOOM.BlockReason)
	}
	if gotBilling.Status != model.WfRunAttention || !strings.Contains(gotBilling.BlockReason, "余额不足") {
		t.Fatalf("expected runBilling Attention with billing reason, got status=%d reason=%q", gotBilling.Status, gotBilling.BlockReason)
	}
	if gotHealthy.Status != model.WfRunRunning {
		t.Fatalf("expected runHealthy to remain running, got status=%d reason=%q", gotHealthy.Status, gotHealthy.BlockReason)
	}
}
