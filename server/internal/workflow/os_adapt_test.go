package workflow

import (
	"strings"
	"testing"
	"time"

	"ai-dev-platform/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestResolveLaunchCmdForAgent(t *testing.T) {
	winCodex := DefaultLaunchCmdForTool("codex")
	winClaude := DefaultLaunchCmdForTool("claude")

	// Windows node keeps Windows PowerShell template and bypasses Windows sandbox downgrade
	if got := ResolveLaunchCmdForAgent("codex", winCodex, "windows"); got != winCodex {
		t.Fatalf("expected windows node to keep original powershell command, got: %s", got)
	}
	if !strings.Contains(winCodex, "--dangerously-bypass-approvals-and-sandbox") || strings.Contains(winCodex, "workspace-write") {
		t.Fatalf("expected windows codex command to use --dangerously-bypass-approvals-and-sandbox without workspace-write, got: %s", winCodex)
	}

	// macOS (darwin) node translates Windows PowerShell Codex template to POSIX bash
	macCodex := ResolveLaunchCmdForAgent("codex", winCodex, "darwin")
	if !strings.HasPrefix(macCodex, "bash -lc ") {
		t.Fatalf("expected darwin codex command to start with bash -lc, got: %s", macCodex)
	}
	for _, want := range []string{"CODEX_HOME=", "AIDEV_PROMPT_B64", "base64 -D", "AIDEV_BASE_URL", "AIDEV_API_KEY", "codex", "--dangerously-bypass-approvals-and-sandbox"} {
		if !strings.Contains(macCodex, want) {
			t.Fatalf("darwin codex command missing %q: %s", want, macCodex)
		}
	}
	if strings.Contains(macCodex, "workspace-write") {
		t.Fatalf("darwin codex command must not contain workspace-write: %s", macCodex)
	}
	if strings.Contains(strings.ToLower(macCodex), "powershell") || strings.Contains(macCodex, "codex.cmd") {
		t.Fatalf("darwin codex command must not contain powershell/codex.cmd: %s", macCodex)
	}

	// Linux node translates Windows PowerShell Claude/Gemini template to POSIX bash with real-time stream-json output
	for _, want := range []string{"--verbose", "--output-format", "stream-json", "[TOOL]"} {
		if !strings.Contains(winClaude, want) {
			t.Fatalf("windows claude command missing %q: %s", want, winClaude)
		}
	}
	linuxClaude := ResolveLaunchCmdForAgent("claude", winClaude, "linux")
	if !strings.HasPrefix(linuxClaude, "bash -lc ") {
		t.Fatalf("expected linux claude command to start with bash -lc, got: %s", linuxClaude)
	}
	for _, want := range []string{"CLAUDE_CONFIG_DIR=", "ANTHROPIC_BASE_URL=", "ANTHROPIC_AUTH_TOKEN=", "gemini", "--system-prompt", "--verbose", "--output-format", "stream-json"} {
		if !strings.Contains(linuxClaude, want) {
			t.Fatalf("linux claude command missing %q: %s", want, linuxClaude)
		}
	}

	// Custom POSIX command on darwin is preserved verbatim
	customPOSIX := `bash -lc 'echo custom-runner'`
	if got := ResolveLaunchCmdForAgent("codex", customPOSIX, "darwin"); got != customPOSIX {
		t.Fatalf("expected custom POSIX launch_cmd to be preserved, got: %s", got)
	}
}

func TestResolveTestCmdForAgent(t *testing.T) {
	winStart := `powershell -NoProfile -Command "$port=9001; Get-NetTCPConnection -LocalPort $port; Start-Process java"`
	winStop := `powershell -NoProfile -Command "$port=9001; Get-NetTCPConnection -LocalPort $port"`

	// Windows node keeps PowerShell command with {{workdir}} replaced
	if got := ResolveTestCmdForAgent("start", winStart, "windows", `E:\git\app`, "http://127.0.0.1:9001", ""); !strings.Contains(got, "powershell") {
		t.Fatalf("expected windows test start cmd to remain powershell, got: %s", got)
	}

	// macOS node auto-adapts Windows PowerShell start/stop commands to POSIX lsof/nohup with extracted port
	macStart := ResolveTestCmdForAgent("start", winStart, "darwin", "/Users/dev/6cloud", "http://127.0.0.1:9002", "")
	if !strings.HasPrefix(macStart, "bash -lc ") || !strings.Contains(macStart, "PORT=9002") || !strings.Contains(macStart, "/Users/dev/6cloud") || !strings.Contains(macStart, "lsof -tiTCP:$PORT") {
		t.Fatalf("unexpected darwin test start cmd: %s", macStart)
	}

	macStop := ResolveTestCmdForAgent("stop", winStop, "darwin", "/Users/dev/6cloud", "http://127.0.0.1:9002", "")
	if !strings.HasPrefix(macStop, "bash -lc ") || !strings.Contains(macStop, "lsof -tiTCP:9002") || !strings.Contains(macStop, "kill -9") {
		t.Fatalf("unexpected darwin test stop cmd: %s", macStop)
	}
}

func TestAbortAndCleanupZombieRuns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.Project{}, &model.Requirement{}, &model.WorkflowRun{}, &model.MCPKey{}, &model.AgentNode{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	svc := NewService(db, nil)
	proj := model.Project{TenantID: 1, Name: "6CLOUD", Code: "6cloud", ConcurrencyMode: "serial"}
	db.Create(&proj)

	// 1. Deleted requirement with zombie running WorkflowRun + enabled temp MCP key
	delReq := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "Deleted Req", Status: model.ReqStatusInDev, AILocked: true}
	db.Create(&delReq)
	// Explicit update to ReqStatusDeleted (0) because Status has gorm default:6
	db.Model(&delReq).Update("status", model.ReqStatusDeleted)
	key1 := model.MCPKey{TenantID: 1, KeyHash: "hash1", KeyPrefix: "mk_1", Enabled: true}
	db.Create(&key1)
	now := time.Now()
	zombieRun := model.WorkflowRun{
		TenantID:      1,
		ProjectID:     proj.ID,
		RequirementID: delReq.ID,
		Status:        model.WfRunRunning,
		TempMCPKeyID:  key1.ID,
		StartedAt:     &now,
	}
	db.Create(&zombieRun)

	cleaned := svc.cleanupOrphanedActiveRuns(1, proj.ID)
	if cleaned != 1 {
		t.Fatalf("expected 1 orphaned run cleaned, got %d", cleaned)
	}
	var reloadedRun model.WorkflowRun
	db.First(&reloadedRun, zombieRun.ID)
	if reloadedRun.Status != model.WfRunReset || reloadedRun.EndedAt == nil {
		t.Fatalf("expected zombie run reset with ended_at, got status=%d ended_at=%v", reloadedRun.Status, reloadedRun.EndedAt)
	}
	var reloadedKey model.MCPKey
	db.First(&reloadedKey, key1.ID)
	if reloadedKey.Enabled {
		t.Fatalf("expected temp MCP key disabled after orphan cleanup")
	}

	// 2. Active requirement aborted via AbortActiveRunsForRequirement (e.g. DevBack / Delete)
	activeReq := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "InDev Req", Status: model.ReqStatusInDev, AILocked: true}
	db.Create(&activeReq)
	key2 := model.MCPKey{TenantID: 1, KeyHash: "hash2", KeyPrefix: "mk_2", Enabled: true}
	db.Create(&key2)
	run2 := model.WorkflowRun{
		TenantID:      1,
		ProjectID:     proj.ID,
		RequirementID: activeReq.ID,
		Status:        model.WfRunRunning,
		TempMCPKeyID:  key2.ID,
		StartedAt:     &now,
	}
	db.Create(&run2)

	svc.AbortActiveRunsForRequirement(1, activeReq.ID, "退回开发待审")

	var reloadedRun2 model.WorkflowRun
	db.First(&reloadedRun2, run2.ID)
	if reloadedRun2.Status != model.WfRunReset || reloadedRun2.BlockReason != "退回开发待审" {
		t.Fatalf("expected run2 reset with reason, got status=%d reason=%q", reloadedRun2.Status, reloadedRun2.BlockReason)
	}
	var reloadedKey2 model.MCPKey
	db.First(&reloadedKey2, key2.ID)
	if reloadedKey2.Enabled {
		t.Fatalf("expected key2 disabled after abort")
	}
	var reloadedReq model.Requirement
	db.First(&reloadedReq, activeReq.ID)
	if reloadedReq.AILocked {
		t.Fatalf("expected activeReq.AILocked to be false after abort")
	}
}
