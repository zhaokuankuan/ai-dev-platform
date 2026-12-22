package gitops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreMergeCheckRollbackAndSuccess(t *testing.T) {
	dir := t.TempDir()
	if _, err := InitRepo(dir, "main", "demo", ""); err != nil {
		t.Fatalf("init repo: %v", err)
	}
	baseHead, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}

	// Create a feature branch and commit a file
	if _, err := EnsureBranch(dir, "feat/req-1", "main", false); err != nil {
		t.Fatalf("ensure branch: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("v1\n"), 0o644)
	if _, err := CommitAndPush(dir, "", "feat/req-1", "add hello", false, "", false); err != nil {
		t.Fatalf("commit feature: %v", err)
	}

	// 1. Failing pre-merge check must reject merge AND rollback main cleanly!
	_, err = CommitAndPushWithOpts(dir, "", "feat/req-1", "merge hello", false, "main", false, nil, "exit 1")
	if err == nil || !strings.Contains(err.Error(), "已自动回滚主干") {
		t.Fatalf("expected pre-merge failure with rollback, got: %v", err)
	}
	afterFailHead, _ := runGit(dir, "rev-parse", "main")
	if afterFailHead != baseHead {
		t.Fatalf("main was not rolled back cleanly: got %s want %s", afterFailHead, baseHead)
	}

	// 2. Passing pre-merge check must merge cleanly into main!
	res, err := CommitAndPushWithOpts(dir, "", "feat/req-1", "merge hello", false, "main", false, nil, "echo PREMERGE_OK")
	if err != nil {
		t.Fatalf("expected merge success, got: %v", err)
	}
	if merged, _ := res["merged"].(bool); !merged {
		t.Fatalf("expected merged=true, got %+v", res)
	}
	if outStr, _ := res["pre_merge_check_output"].(string); !strings.Contains(outStr, "PREMERGE_OK") {
		t.Fatalf("expected pre_merge_check_output to contain PREMERGE_OK, got %q", outStr)
	}
}

func TestRedactOutput(t *testing.T) {
	cleaned := redactOutput("fatal: https://oauth2:ghp_secret123456@github.com/org/repo", []string{"ghp_secret123456"})
	if strings.Contains(cleaned, "ghp_secret123456") || !strings.Contains(cleaned, "***REDACTED***") {
		t.Fatalf("secret not redacted properly: %q", cleaned)
	}
}
