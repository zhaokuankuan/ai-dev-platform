package workflow

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendWorktreeGuardInstructions(t *testing.T) {
	base := "Implement feature X"
	// Same dir -> noop
	if got := AppendWorktreeGuardInstructions(base, `D:\漏扫代码`, `D:\漏扫代码`, "main"); got != base {
		t.Fatalf("expected noop when worktree equals main repo, got: %s", got)
	}
	// Worktree dir -> injects explicit isolation rules
	got := AppendWorktreeGuardInstructions(base, `D:\漏扫代码\.worktrees\req-26`, `D:\漏扫代码`, "feat/req-26")
	for _, want := range []string{"Git Worktree 物理隔离约束", `D:\漏扫代码\.worktrees\req-26`, `D:\漏扫代码`, "feat/req-26", "PreToolUse"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected guard prompt to contain %q, got:\n%s", want, got)
		}
	}
}

func TestWorktreeGuardHookScriptExecution(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed in test environment")
	}
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "wt-guard.cjs")
	if err := os.WriteFile(scriptPath, []byte(WorktreeGuardHookJS), 0o600); err != nil {
		t.Fatalf("write guard script: %v", err)
	}

	runHook := func(toolName string, toolInput map[string]any) (int, string) {
		payload, _ := json.Marshal(map[string]any{
			"tool_name":  toolName,
			"tool_input": toolInput,
		})
		cmd := exec.Command(nodePath, scriptPath)
		cmd.Stdin = bytes.NewReader(payload)
		cmd.Env = append(os.Environ(),
			`AIDEV_WORKTREE_DIR=D:\漏扫代码\.worktrees\req-26`,
			`AIDEV_MAIN_REPO_DIR=D:\漏扫代码`,
		)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("unexpected exec error: %v", err)
			}
		}
		return code, stderr.String()
	}

	// 1. Escape Edit into main repo (Windows path) -> MUST block (exit 2) and suggest worktree path
	if code, msg := runHook("Edit", map[string]any{"file_path": `D:\漏扫代码\vas-backend\internal\engine\zap.go`}); code != 2 || !strings.Contains(msg, `D:\漏扫代码\.worktrees\req-26\vas-backend\internal\engine\zap.go`) {
		t.Fatalf("expected exit 2 with worktree suggestion for main repo Edit, got code=%d msg=%q", code, msg)
	}

	// 2. Escape Read via Git Bash MSYS path /d/漏扫代码/... -> MUST block (exit 2)
	if code, msg := runHook("Read", map[string]any{"file_path": `/d/漏扫代码/vas-backend/internal/scheduler/scheduler.go`}); code != 2 || !strings.Contains(msg, "Worktree 隔离拦截") {
		t.Fatalf("expected exit 2 for MSYS main repo Read, got code=%d msg=%q", code, msg)
	}

	// 3. Allowed Write inside isolated worktree -> MUST allow (exit 0)
	if code, msg := runHook("Write", map[string]any{"file_path": `D:\漏扫代码\.worktrees\req-26\vas-backend\internal\engine\zap.go`}); code != 0 {
		t.Fatalf("expected exit 0 for worktree Write, got code=%d msg=%q", code, msg)
	}

	// 4. Allowed Read of main/.git worktree metadata -> MUST allow (exit 0)
	if code, msg := runHook("Read", map[string]any{"file_path": `D:\漏扫代码\.git\worktrees\req-26\HEAD`}); code != 0 {
		t.Fatalf("expected exit 0 for .git metadata Read, got code=%d msg=%q", code, msg)
	}

	// 5. Escape Bash command targeting main repo -> MUST block (exit 2)
	if code, msg := runHook("Bash", map[string]any{"command": `cd "D:/漏扫代码/vas-backend" && go test ./...`}); code != 2 || !strings.Contains(msg, "Worktree 隔离拦截") {
		t.Fatalf("expected exit 2 for main repo Bash cd, got code=%d msg=%q", code, msg)
	}

	// 6. Allowed Bash command inside worktree -> MUST allow (exit 0)
	if code, msg := runHook("Bash", map[string]any{"command": `cd "D:/漏扫代码/.worktrees/req-26/vas-backend" && go test ./...`}); code != 0 {
		t.Fatalf("expected exit 0 for worktree Bash command, got code=%d msg=%q", code, msg)
	}

	// 7. Allowed relative Bash command -> MUST allow (exit 0)
	if code, msg := runHook("Bash", map[string]any{"command": `git status -s && cd vas-backend && go test ./...`}); code != 0 {
		t.Fatalf("expected exit 0 for relative Bash command, got code=%d msg=%q", code, msg)
	}
}

func TestClaudeLaunchCmdContainsWorktreeGuardAndCwdPinning(t *testing.T) {
	winCmd := DefaultLaunchCmdForTool("claude")
	for _, want := range []string{"AIDEV_EXEC_WORKDIR", "Set-Location", "AIDEV_WT_GUARD_B64", "wt-guard.cjs", "PreToolUse", "[AIDEV_WF_EXIT"} {
		if !strings.Contains(winCmd, want) {
			t.Fatalf("expected Windows claude launch cmd to contain %q", want)
		}
	}
	posixCmd := DefaultPOSIXLaunchCmdForTool("claude")
	for _, want := range []string{"AIDEV_EXEC_WORKDIR", "AIDEV_WT_GUARD_B64", "wt-guard.cjs", "PreToolUse", "[AIDEV_WF_EXIT"} {
		if !strings.Contains(posixCmd, want) {
			t.Fatalf("expected POSIX claude launch cmd to contain %q", want)
		}
	}
}
