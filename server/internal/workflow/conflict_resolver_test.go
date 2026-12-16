package workflow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func localScriptExecutor(ctx context.Context, repoDir string, isWin bool, scriptContent, cfgJSON string) (string, error) {
	scriptName := ".aidev_merge.py"
	if runtime.GOOS == "windows" {
		scriptName = ".aidev_merge.ps1"
	}
	scriptPath := filepath.Join(repoDir, ".git", scriptName)
	cfgPath := filepath.Join(repoDir, ".git", ".aidev_merge_cfg.json")
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(scriptPath, []byte(scriptContent), 0o644); err != nil {
		return "", err
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// Mirror agent/internal/testrunner/runner.go exactly (cmd.exe /c chcp 65001 >nul && ...)
		cmd = exec.CommandContext(ctx, "cmd.exe", "/c", `chcp 65001 >nul && powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File .git\.aidev_merge.ps1 .git\.aidev_merge_cfg.json`)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", `python3 .git/.aidev_merge.py .git/.aidev_merge_cfg.json`)
	}
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestAutoMergeCleansRuntimeLogAndResolvesRealGitConflicts(t *testing.T) {
	// --- Scenario 1: Tracked dirty test_server.log on main blocks merge ---
	repo1 := t.TempDir()
	runTestGit(t, repo1, "init", "-b", "main")
	runTestGit(t, repo1, "config", "user.name", "tester")
	runTestGit(t, repo1, "config", "user.email", "tester@local")
	_ = os.WriteFile(filepath.Join(repo1, "README.md"), []byte("# Demo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo1, "test_server.log"), []byte("boot 1\n"), 0o644)
	runTestGit(t, repo1, "add", "-A")
	runTestGit(t, repo1, "commit", "-m", "init")

	wt6 := filepath.Join(repo1, ".worktrees", "req-6")
	runTestGit(t, repo1, "worktree", "add", "-b", "feat/req-6", wt6, "main")
	_ = os.WriteFile(filepath.Join(wt6, "acceptance.txt"), []byte("all green\n"), 0o644)
	runTestGit(t, wt6, "add", "-A")
	runTestGit(t, wt6, "commit", "-m", "feat(req-6): acceptance")

	// Simulate live Java server appending to tracked test_server.log on main
	_ = os.WriteFile(filepath.Join(repo1, "test_server.log"), []byte("boot 1\nboot 2 live\n"), 0o644)

	svc := &Service{execLocalScriptFn: localScriptExecutor}
	proj := &model.Project{ID: 1, Name: "Demo", DefaultBranch: "main"}
	req6 := &model.Requirement{ID: 6, Title: "验收测试"}

	res1, err := svc.AutoMergeWithConflictResolution(1, 1, "tester", proj, req6, "ag-local", repo1, wt6, "feat/req-6", "main", "feat(req-6): acceptance", false)
	if err != nil {
		t.Fatalf("scenario 1 failed: %v", err)
	}
	if res1["merged"] != true {
		t.Fatalf("expected merged=true, got %+v", res1)
	}
	if _, err := os.Stat(filepath.Join(repo1, "acceptance.txt")); err != nil {
		t.Fatalf("expected acceptance.txt merged into main: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo1, "test_server.log")); err != nil {
		t.Fatalf("runtime test_server.log must stay intact on disk: %v", err)
	}
	giBytes, _ := os.ReadFile(filepath.Join(repo1, ".gitignore"))
	if !strings.Contains(string(giBytes), "test_server.log") {
		t.Fatalf("expected test_server.log added to .gitignore, got %q", string(giBytes))
	}

	// --- Scenario 2: Real 3-way content conflict on README.md resolved via AI ---
	repo2 := t.TempDir()
	runTestGit(t, repo2, "init", "-b", "main")
	runTestGit(t, repo2, "config", "user.name", "tester")
	runTestGit(t, repo2, "config", "user.email", "tester@local")
	_ = os.WriteFile(filepath.Join(repo2, ".gitignore"), []byte(".worktrees/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo2, "README.md"), []byte("# App\n\nBase intro.\n"), 0o644)
	runTestGit(t, repo2, "add", "-A")
	runTestGit(t, repo2, "commit", "-m", "base")

	wt3 := filepath.Join(repo2, ".worktrees", "req-3")
	runTestGit(t, repo2, "worktree", "add", "-b", "feat/req-3", wt3, "main")
	_ = os.WriteFile(filepath.Join(wt3, "README.md"), []byte("# App\n\nBase intro + Req3 Admin API.\n"), 0o644)
	runTestGit(t, wt3, "add", "-A")
	runTestGit(t, wt3, "commit", "-m", "feat(req-3): admin api")

	// Diverging edit on main touching the exact same line -> real conflict!
	_ = os.WriteFile(filepath.Join(repo2, "README.md"), []byte("# App\n\nBase intro + Req4 Frontend UI.\n"), 0o644)
	runTestGit(t, repo2, "add", "-A")
	runTestGit(t, repo2, "commit", "-m", "feat(req-4): frontend ui")

	aiCalls := 0
	svc2 := &Service{
		execLocalScriptFn: localScriptExecutor,
		aiResolveConflictFn: func(ctx context.Context, filePath, conflictedContent, targetBranch, sourceBranch string) (string, error) {
			aiCalls++
			if !hasGitConflictMarkers(conflictedContent) {
				t.Fatalf("expected conflict markers passed to AI resolver, got:\n%s", conflictedContent)
			}
			return "# App\n\nBase intro + Req3 Admin API + Req4 Frontend UI.\n", nil
		},
	}
	req3 := &model.Requirement{ID: 3, Title: "管理员接口"}
	res2, err := svc2.AutoMergeWithConflictResolution(1, 1, "tester", proj, req3, "ag-local", repo2, wt3, "feat/req-3", "main", "feat(req-3): admin api", false)
	if err != nil {
		t.Fatalf("scenario 2 AI conflict resolution failed: %v", err)
	}
	if aiCalls != 1 || res2["merged"] != true || res2["auto_resolved"] != true {
		t.Fatalf("expected 1 AI call & auto_resolved merge, got calls=%d res=%+v", aiCalls, res2)
	}
	finalReadme, _ := os.ReadFile(filepath.Join(repo2, "README.md"))
	if !strings.Contains(string(finalReadme), "Req3 Admin API") || !strings.Contains(string(finalReadme), "Req4 Frontend UI") {
		t.Fatalf("expected merged README to preserve both sides, got:\n%s", string(finalReadme))
	}
	if st := runTestGit(t, repo2, "status", "--porcelain=v1"); st != "" {
		t.Fatalf("expected clean main after AI conflict resolution, got: %q", st)
	}

	// --- Scenario 3: AI outputs leftover conflict markers -> safe rollback (git merge --abort) ---
	wt9 := filepath.Join(repo2, ".worktrees", "req-9")
	runTestGit(t, repo2, "worktree", "add", "-b", "feat/req-9", wt9, "main")
	_ = os.WriteFile(filepath.Join(wt9, "README.md"), []byte("# App\n\nReq9 edit.\n"), 0o644)
	runTestGit(t, wt9, "add", "-A")
	runTestGit(t, wt9, "commit", "-m", "feat(req-9)")

	_ = os.WriteFile(filepath.Join(repo2, "README.md"), []byte("# App\n\nMain competing edit.\n"), 0o644)
	runTestGit(t, repo2, "add", "-A")
	runTestGit(t, repo2, "commit", "-m", "main competing")

	svc3 := &Service{
		execLocalScriptFn: localScriptExecutor,
		aiResolveConflictFn: func(ctx context.Context, filePath, conflictedContent, targetBranch, sourceBranch string) (string, error) {
			return validateHelperBadAI(filePath, conflictedContent)
		},
	}
	req9 := &model.Requirement{ID: 9, Title: "回滚保护测试"}
	if _, err := svc3.AutoMergeWithConflictResolution(1, 1, "tester", proj, req9, "ag-local", repo2, wt9, "feat/req-9", "main", "feat(req-9)", false); err == nil {
		t.Fatalf("expected error when AI output still has conflict markers")
	}
	if _, err := os.Stat(filepath.Join(repo2, ".git", "MERGE_HEAD")); err == nil {
		t.Fatalf("MERGE_HEAD must be aborted and cleaned up on failure!")
	}
	if st := runTestGit(t, repo2, "status", "--porcelain=v1"); st != "" {
		t.Fatalf("expected clean rolled-back main after abort, got: %q", st)
	}
}

func validateHelperBadAI(filePath, conflicted string) (string, error) {
	bad := "<<<<<<< HEAD\nfoo\n=======\nbar\n>>>>>>> feat/req-9\n"
	if err := validateResolvedFile(filePath, conflicted, bad); err != nil {
		return "", err
	}
	return bad, nil
}
