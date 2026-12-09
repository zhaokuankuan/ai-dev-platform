package gitops

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

func CreateWorktree(repoDir, worktreePath, branch string) (map[string]any, error) {
	if repoDir == "" {
		repoDir = "."
	}
	fullTarget := worktreePath
	if !filepath.IsAbs(fullTarget) {
		fullTarget = filepath.Join(repoDir, worktreePath)
	}
	cmd := exec.Command("git", "-C", repoDir, "worktree", "add", "-B", branch, fullTarget)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git worktree add 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return map[string]any{
		"worktree_path": fullTarget,
		"branch":        branch,
		"output":        strings.TrimSpace(string(out)),
	}, nil
}

func RemoveWorktree(repoDir, worktreePath string) error {
	if repoDir == "" {
		repoDir = "."
	}
	cmd := exec.Command("git", "-C", repoDir, "worktree", "remove", "--force", worktreePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git worktree remove 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
