package gitops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := InitRepo(dir, "main", "test-proj", ""); err != nil {
		t.Fatalf("InitRepo failed: %v", err)
	}
	return dir
}

func TestWorktreeDiffCommitMergeAndCleanup(t *testing.T) {
	repoDir := setupTestRepo(t)
	wtDir := filepath.Join(repoDir, ".worktrees", "req-10")

	// 1. CreateWorktree + idempotent reuse
	res1, err := CreateWorktree(repoDir, wtDir, "feat/req-10", "main", false)
	if err != nil {
		t.Fatalf("CreateWorktree failed: %v", err)
	}
	if res1["branch"] != "feat/req-10" {
		t.Fatalf("unexpected branch: %v", res1["branch"])
	}
	resReuse, err := CreateWorktree(repoDir, wtDir, "feat/req-10", "main", false)
	if err != nil {
		t.Fatalf("CreateWorktree reuse failed: %v", err)
	}
	if resReuse["reused"] != true {
		t.Fatalf("expected reused=true, got %v", resReuse)
	}

	// 2. Write uncommitted code in worktree; StatusAndDiff must inspect worktree, not clean main
	featureFile := filepath.Join(wtDir, "feature10.txt")
	if err := os.WriteFile(featureFile, []byte("hello from req-10\n"), 0o644); err != nil {
		t.Fatalf("write feature file: %v", err)
	}
	diffRes, err := StatusAndDiff(repoDir, wtDir, "main", 64*1024)
	if err != nil {
		t.Fatalf("StatusAndDiff failed: %v", err)
	}
	if diffRes["branch"] != "feat/req-10" || diffRes["clean"] != false {
		t.Fatalf("expected dirty feat/req-10 diff, got branch=%v clean=%v", diffRes["branch"], diffRes["clean"])
	}
	if !strings.Contains(diffRes["diff"].(string), "hello from req-10") {
		t.Fatalf("diff missing worktree file content: %v", diffRes["diff"])
	}

	// 3. CommitAndPush on worktree -> commits in worktree, merges --no-ff to main, cleans up worktree
	cRes, err := CommitAndPush(repoDir, wtDir, "feat/req-10", "feat(req-10): add feature10", false, "main", true)
	if err != nil {
		t.Fatalf("CommitAndPush failed: %v", err)
	}
	if cRes["committed"] != true || cRes["merged"] != true || cRes["worktree_cleaned"] != true || cRes["branch"] != "main" {
		t.Fatalf("unexpected CommitAndPush result: %+v", cRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "feature10.txt")); err != nil {
		t.Fatalf("expected feature10.txt merged into main repo: %v", err)
	}
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree %s to be removed, stat err=%v", wtDir, err)
	}
}

func TestWorktreeAlreadyCommittedStillMerges(t *testing.T) {
	repoDir := setupTestRepo(t)
	wtDir := filepath.Join(repoDir, ".worktrees", "req-12")
	if _, err := CreateWorktree(repoDir, wtDir, "feat/req-12", "main", false); err != nil {
		t.Fatalf("CreateWorktree failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "e2e.go"), []byte("package e2e\n"), 0o644); err != nil {
		t.Fatalf("write e2e.go: %v", err)
	}
	if _, err := runGit(wtDir, "add", "-A"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := commitWithFallbackAuthor(wtDir, "feat(req-12): committed by AI CLI"); err != nil {
		t.Fatalf("git commit: %v", err)
	}

	// StatusAndDiff should surface unmerged commit even when working tree is clean
	diffRes, err := StatusAndDiff(repoDir, wtDir, "main", 64*1024)
	if err != nil {
		t.Fatalf("StatusAndDiff failed: %v", err)
	}
	if diffRes["clean"] != false || diffRes["unmerged_count"] != 1 {
		t.Fatalf("expected unmerged_count=1 and clean=false, got clean=%v unmerged=%v", diffRes["clean"], diffRes["unmerged_count"])
	}

	// CommitAndPush should merge the already-committed worktree branch cleanly into main
	cRes, err := CommitAndPush(repoDir, wtDir, "feat/req-12", "feat(req-12): merge e2e", false, "main", true)
	if err != nil {
		t.Fatalf("CommitAndPush failed: %v", err)
	}
	if cRes["committed"] != false || cRes["merged"] != true || cRes["worktree_cleaned"] != true {
		t.Fatalf("unexpected result for pre-committed worktree: %+v", cRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "e2e.go")); err != nil {
		t.Fatalf("expected e2e.go merged into main: %v", err)
	}
}

func TestWorktreeMergeConflictSafelyAborts(t *testing.T) {
	repoDir := setupTestRepo(t)
	wtDir := filepath.Join(repoDir, ".worktrees", "req-99")
	if _, err := CreateWorktree(repoDir, wtDir, "feat/req-99", "main", false); err != nil {
		t.Fatalf("CreateWorktree failed: %v", err)
	}

	// Conflicting edit on main
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("main change line\n"), 0o644); err != nil {
		t.Fatalf("write main README: %v", err)
	}
	_, _ = runGit(repoDir, "add", "-A")
	if _, err := commitWithFallbackAuthor(repoDir, "main edit README"); err != nil {
		t.Fatalf("commit main: %v", err)
	}

	// Conflicting edit on worktree
	if err := os.WriteFile(filepath.Join(wtDir, "README.md"), []byte("worktree conflicting line\n"), 0o644); err != nil {
		t.Fatalf("write wt README: %v", err)
	}

	_, err := CommitAndPush(repoDir, wtDir, "feat/req-99", "feat(req-99): conflict edit", false, "main", true)
	if err == nil {
		t.Fatalf("expected merge conflict error, got nil")
	}
	if !strings.Contains(err.Error(), "README.md") || !strings.Contains(err.Error(), "冲突") {
		t.Fatalf("expected clear conflict message mentioning README.md, got: %v", err)
	}
	// Verify main repo was cleanly aborted (not stuck in MERGING state)
	porcelain, _ := runGit(repoDir, "status", "--porcelain=v1")
	if strings.TrimSpace(porcelain) != "" {
		t.Fatalf("expected clean main repo after merge --abort, got status: %q", porcelain)
	}
}

func TestTwoDevelopersCloneFetchWorktreeAndSync(t *testing.T) {
	base := t.TempDir()
	remoteDir := filepath.Join(base, "origin.git")
	devADir := filepath.Join(base, "devA-repo")
	devBDir := filepath.Join(base, "devB-repo")

	// Initialize bare remote
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatalf("mkdir remote: %v", err)
	}
	if out, err := runGit(remoteDir, "init", "--bare", "-b", "main"); err != nil {
		if out2, err2 := runGit(remoteDir, "init", "--bare"); err2 != nil {
			t.Fatalf("git init --bare failed: %v %s / %v %s", err, out, err2, out2)
		}
	}

	// Dev A initializes and pushes initial commit to origin
	if _, err := InitRepo(devADir, "main", "team-proj", remoteDir); err != nil {
		t.Fatalf("Dev A InitRepo: %v", err)
	}
	if out, err := runGit(devADir, "push", "-u", "origin", "main"); err != nil {
		t.Fatalf("Dev A initial push: %v (%s)", err, out)
	}

	// Dev B clones into their own local directory using CloneOrSyncRepo
	cloneRes, err := CloneOrSyncRepo(devBDir, remoteDir, "main", true)
	if err != nil {
		t.Fatalf("Dev B CloneOrSyncRepo clone failed: %v", err)
	}
	if cloneRes["cloned"] != true || cloneRes["branch"] != "main" {
		t.Fatalf("unexpected clone result: %+v", cloneRes)
	}

	// Dev A adds a new file and pushes to origin/main
	if err := os.WriteFile(filepath.Join(devADir, "from_dev_a.txt"), []byte("v2 from dev A\n"), 0o644); err != nil {
		t.Fatalf("write devA file: %v", err)
	}
	_, _ = runGit(devADir, "add", "-A")
	if _, err := commitWithFallbackAuthor(devADir, "feat: change from dev A"); err != nil {
		t.Fatalf("devA commit: %v", err)
	}
	if out, err := runGit(devADir, "push", "origin", "main"); err != nil {
		t.Fatalf("devA push v2: %v (%s)", err, out)
	}

	// Dev B creates a worktree with fetchOrigin=true WITHOUT manually pulling local main first!
	// Worktree must automatically start from origin/main and contain from_dev_a.txt!
	wtB := filepath.Join(devBDir, ".worktrees", "req-20")
	wtRes, err := CreateWorktree(devBDir, wtB, "feat/req-20", "main", true)
	if err != nil {
		t.Fatalf("Dev B CreateWorktree with fetchOrigin failed: %v", err)
	}
	if wtRes["fetched"] != true || wtRes["base_ref"] != "origin/main" {
		t.Fatalf("expected fetched=true and base_ref=origin/main, got %+v", wtRes)
	}
	if _, err := os.Stat(filepath.Join(wtB, "from_dev_a.txt")); err != nil {
		t.Fatalf("expected Dev B worktree to include Dev A's remote commit from_dev_a.txt: %v", err)
	}

	// Dev B syncs their local main via CloneOrSyncRepo(autoPull=true) -> fast-forwards cleanly
	syncRes, err := CloneOrSyncRepo(devBDir, remoteDir, "main", true)
	if err != nil {
		t.Fatalf("Dev B CloneOrSyncRepo pull failed: %v", err)
	}
	if syncRes["cloned"] != false || syncRes["pulled"] != true {
		t.Fatalf("expected pulled=true, got %+v", syncRes)
	}
	if _, err := os.Stat(filepath.Join(devBDir, "from_dev_a.txt")); err != nil {
		t.Fatalf("expected Dev B main to have from_dev_a.txt after pull: %v", err)
	}
}
