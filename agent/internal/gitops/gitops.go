package gitops

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runGit(repoDir string, args ...string) (string, error) {
	if repoDir == "" {
		repoDir = "."
	}
	fullArgs := append([]string{"-c", "core.longpaths=true", "-C", repoDir}, args...)
	cmd := exec.Command("git", fullArgs...)
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\r\n"), err
}

func ensureWorktreeGitExcluded(repoDir string) {
	gitDir, err := runGit(repoDir, "rev-parse", "--git-common-dir")
	if err != nil || strings.TrimSpace(gitDir) == "" {
		return
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repoDir, gitDir)
	}
	excludePath := filepath.Join(gitDir, "info", "exclude")
	_ = os.MkdirAll(filepath.Dir(excludePath), 0o755)
	existing, _ := os.ReadFile(excludePath)
	content := string(existing)
	if !strings.Contains(content, ".worktrees/") {
		if len(content) > 0 && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += ".worktrees/\n"
		_ = os.WriteFile(excludePath, []byte(content), 0o644)
	}
}

func hasOriginRemote(repoDir string) bool {
	out, err := runGit(repoDir, "remote", "get-url", "origin")
	return err == nil && strings.TrimSpace(out) != ""
}

func remoteBranchExists(repoDir, branch string) bool {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false
	}
	_, err := runGit(repoDir, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+branch)
	return err == nil
}

func CreateWorktree(repoDir, worktreePath, branch, baseBranch string, fetchOrigin bool) (map[string]any, error) {
	return CreateWorktreeWithAuth(repoDir, worktreePath, branch, baseBranch, fetchOrigin, nil)
}

func CreateWorktreeWithAuth(repoDir, worktreePath, branch, baseBranch string, fetchOrigin bool, auth *GitAuth) (map[string]any, error) {
	if repoDir == "" {
		repoDir = "."
	}
	ensureWorktreeGitExcluded(repoDir)
	fullTarget := worktreePath
	if !filepath.IsAbs(fullTarget) {
		fullTarget = filepath.Join(repoDir, worktreePath)
	}
	fetched := false
	if fetchOrigin && hasOriginRemote(repoDir) {
		if _, err := runGitWithAuth(repoDir, auth, "fetch", "--prune", "origin"); err == nil {
			fetched = true
		}
	}
	// Ensure core.longpaths=true in repo config so deep Windows paths (e.g. >260 chars in worktrees) never fail checkout.
	_, _ = runGit(repoDir, "config", "core.longpaths", "true")
	// Reuse existing worktree cleanly on requirement rework instead of failing, only if HEAD is valid and not a half-checked-out dir.
	if st, err := os.Stat(fullTarget); err == nil && st.IsDir() {
		inside, err2 := runGit(fullTarget, "rev-parse", "--is-inside-work-tree")
		_, headErr := runGit(fullTarget, "rev-parse", "--verify", "HEAD")
		if err2 == nil && strings.TrimSpace(inside) == "true" && headErr == nil {
			curBr, _ := runGit(fullTarget, "rev-parse", "--abbrev-ref", "HEAD")
			if branch != "" && curBr != branch {
				_, _ = runGit(fullTarget, "checkout", "-B", branch)
			}
			return map[string]any{
				"worktree_path": fullTarget,
				"branch":        branch,
				"reused":        true,
				"fetched":       fetched,
				"output":        "reused existing worktree",
			}, nil
		}
		// Clean up incomplete leftover directory strictly under .worktrees from an interrupted prior checkout.
		normTarget := filepath.ToSlash(filepath.Clean(fullTarget))
		if strings.Contains(normTarget, "/.worktrees/") {
			_ = os.RemoveAll(fullTarget)
		}
	}
	// Prune stale/broken worktree metadata before creating so retries never fail on orphaned entries.
	_, _ = runGit(repoDir, "worktree", "prune")
	args := []string{"-c", "core.longpaths=true", "-C", repoDir, "worktree", "add", "-B", branch, fullTarget}
	startPoint := ""
	baseBranch = strings.TrimSpace(baseBranch)
	if baseBranch != "" {
		if fetchOrigin && remoteBranchExists(repoDir, baseBranch) {
			startPoint = "origin/" + baseBranch
		} else if branchExists(repoDir, baseBranch) {
			startPoint = baseBranch
		}
	}
	if startPoint != "" {
		args = append(args, startPoint)
	}
	cmd := exec.Command("git", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// Roll back partial broken directory on checkout error so subsequent retries do not hit "already exists".
		normTarget := filepath.ToSlash(filepath.Clean(fullTarget))
		if strings.Contains(normTarget, "/.worktrees/") {
			_ = os.RemoveAll(fullTarget)
			_, _ = runGit(repoDir, "worktree", "prune")
		}
		return nil, fmt.Errorf("git worktree add 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return map[string]any{
		"worktree_path": fullTarget,
		"branch":        branch,
		"base_ref":      startPoint,
		"fetched":       fetched,
		"output":        strings.TrimSpace(string(out)),
	}, nil
}

func RemoveWorktree(repoDir, worktreePath string) error {
	if repoDir == "" {
		repoDir = "."
	}
	cmd := exec.Command("git", "-c", "core.longpaths=true", "-C", repoDir, "worktree", "remove", "--force", worktreePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git worktree remove 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func EnsureBranch(repoDir, branch, baseBranch string, fetchOrigin bool) (map[string]any, error) {
	return EnsureBranchWithAuth(repoDir, branch, baseBranch, fetchOrigin, nil)
}

func EnsureBranchWithAuth(repoDir, branch, baseBranch string, fetchOrigin bool, auth *GitAuth) (map[string]any, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, fmt.Errorf("分支名不能为空")
	}
	fetched := false
	if fetchOrigin && hasOriginRemote(repoDir) {
		if _, err := runGitWithAuth(repoDir, auth, "fetch", "--prune", "origin"); err == nil {
			fetched = true
		}
	}
	out, err := runGit(repoDir, "checkout", branch)
	if err != nil {
		baseBranch = strings.TrimSpace(baseBranch)
		args := []string{"checkout", "-b", branch}
		if baseBranch != "" && fetchOrigin && remoteBranchExists(repoDir, baseBranch) {
			args = append(args, "origin/"+baseBranch)
		} else if baseBranch != "" && branchExists(repoDir, baseBranch) {
			args = append(args, baseBranch)
		}
		out2, err2 := runGit(repoDir, args...)
		if err2 != nil {
			return nil, fmt.Errorf("切换/创建分支 %s 失败: %v (%s)", branch, err2, out2)
		}
		out = out2
	}
	return map[string]any{"branch": branch, "fetched": fetched, "output": out}, nil
}

// CloneOrSyncRepo clones gitURL into repoDir if repoDir is missing/empty, or fetches (and safely fast-forward pulls)
// an existing local repository so multiple developers & shared test nodes stay in sync via remote Git.
func CloneOrSyncRepo(repoDir, gitURL, defaultBranch string, autoPull bool) (map[string]any, error) {
	return CloneOrSyncRepoWithAuth(repoDir, gitURL, defaultBranch, autoPull, nil)
}

func CloneOrSyncRepoWithAuth(repoDir, gitURL, defaultBranch string, autoPull bool, auth *GitAuth) (map[string]any, error) {
	repoDir = strings.TrimSpace(repoDir)
	gitURL = strings.TrimSpace(gitURL)
	defaultBranch = strings.TrimSpace(defaultBranch)
	if repoDir == "" {
		return nil, fmt.Errorf("本地代码目录不能为空")
	}

	// Case 1: Existing valid Git repo -> fetch (& optional ff-only pull on default branch)
	if isValidGitWorktree(repoDir) {
		if gitURL != "" && !hasOriginRemote(repoDir) {
			_, _ = runGit(repoDir, "remote", "add", "origin", gitURL)
		}
		remoteURL, _ := runGit(repoDir, "remote", "get-url", "origin")
		remoteURL = strings.TrimSpace(remoteURL)
		fetched := false
		pulled := false
		var notes []string

		if remoteURL != "" {
			if outFetch, errFetch := runGitWithAuth(repoDir, auth, "fetch", "--prune", "origin"); errFetch != nil {
				return nil, fmt.Errorf("拉取远端更新失败 (git fetch origin): %v (%s)", errFetch, outFetch)
			}
			fetched = true
			curBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
			if autoPull && curBranch != "" && curBranch != "HEAD" {
				targetBr := defaultBranch
				if targetBr == "" {
					targetBr = curBranch
				}
				if curBranch == targetBr && remoteBranchExists(repoDir, targetBr) {
					dirtyTracked, _ := runGit(repoDir, "status", "--porcelain=v1", "--untracked-files=no")
					if strings.TrimSpace(dirtyTracked) == "" {
						if outPull, errPull := runGitWithAuth(repoDir, auth, "pull", "--ff-only", "origin", targetBr); errPull == nil {
							pulled = true
							if strings.TrimSpace(outPull) != "" {
								notes = append(notes, strings.TrimSpace(outPull))
							}
						} else {
							notes = append(notes, fmt.Sprintf("已 fetch 远端，但本地 %s 存在分叉未自动 fast-forward (%s)", targetBr, strings.TrimSpace(outPull)))
						}
					} else {
						notes = append(notes, "已 fetch 远端，本地存在未提交改动，跳过自动 pull 以免覆盖")
					}
				}
			}
		} else {
			notes = append(notes, "本地仓库未配置 origin 远端，跳过远端拉取")
		}

		curBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
		headCommit, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
		porcelain, _ := runGit(repoDir, "status", "--porcelain=v1")
		msg := fmt.Sprintf("同步完成（分支 %s · Commit %s）", curBranch, headCommit)
		if pulled {
			msg = fmt.Sprintf("已拉取远端最新代码（分支 %s · Commit %s）", curBranch, headCommit)
		} else if len(notes) > 0 {
			msg += "：" + strings.Join(notes, "；")
		}
		return map[string]any{
			"repo_dir":    repoDir,
			"cloned":      false,
			"fetched":     fetched,
			"pulled":      pulled,
			"branch":      curBranch,
			"head_commit": headCommit,
			"remote_url":  remoteURL,
			"clean":       strings.TrimSpace(porcelain) == "",
			"message":     msg,
		}, nil
	}

	// Case 2: Not a git repo yet -> clone from gitURL
	if gitURL == "" {
		return nil, fmt.Errorf("目录 %s 尚非 Git 仓库且项目未配置远端 Git 地址，无法一键克隆", repoDir)
	}
	if st, err := os.Stat(repoDir); err == nil {
		if !st.IsDir() {
			return nil, fmt.Errorf("路径 %s 已存在且不是目录", repoDir)
		}
		entries, _ := os.ReadDir(repoDir)
		if len(entries) > 0 {
			return nil, fmt.Errorf("目录 %s 非空且不是 Git 仓库，请更换空目录或手动处理", repoDir)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(repoDir), 0o755); err != nil {
			return nil, fmt.Errorf("创建父目录失败: %v", err)
		}
	}

	var cloneOut string
	var cloneErr error
	if defaultBranch != "" {
		cloneOut, cloneErr = runGitCloneWithAuth(auth, "clone", "--branch", defaultBranch, gitURL, repoDir)
	}
	if defaultBranch == "" || cloneErr != nil {
		cloneOut, cloneErr = runGitCloneWithAuth(auth, "clone", gitURL, repoDir)
	}
	if cloneErr != nil {
		return nil, fmt.Errorf("git clone 失败: %v (%s)", cloneErr, strings.TrimSpace(cloneOut))
	}
	ensureWorktreeGitExcluded(repoDir)
	curBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	headCommit, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
	return map[string]any{
		"repo_dir":    repoDir,
		"cloned":      true,
		"fetched":     true,
		"pulled":      true,
		"branch":      curBranch,
		"head_commit": headCommit,
		"remote_url":  gitURL,
		"clean":       true,
		"message":     fmt.Sprintf("已从远端克隆完成（分支 %s · Commit %s）", curBranch, headCommit),
	}, nil
}

// InitRepo creates repoDir if missing, initializes a Git repository with defaultBranch,
// and ensures an initial commit exists so git worktree and branch isolation work immediately.
func InitRepo(repoDir, defaultBranch, projectName, gitURL string) (map[string]any, error) {
	repoDir = strings.TrimSpace(repoDir)
	if repoDir == "" {
		return nil, fmt.Errorf("本地代码目录不能为空")
	}
	defaultBranch = strings.TrimSpace(defaultBranch)
	if defaultBranch == "" {
		defaultBranch = "main"
	}

	createdDir := false
	if st, err := os.Stat(repoDir); err != nil {
		if err := os.MkdirAll(repoDir, 0o755); err != nil {
			return nil, fmt.Errorf("创建目录 %s 失败: %v", repoDir, err)
		}
		createdDir = true
	} else if !st.IsDir() {
		return nil, fmt.Errorf("路径 %s 已存在且不是目录", repoDir)
	}

	initializedGit := false
	if out, err := runGit(repoDir, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(out) != "true" {
		if _, err := runGit(repoDir, "init", "-b", defaultBranch); err != nil {
			if outInit, err2 := runGit(repoDir, "init"); err2 != nil {
				return nil, fmt.Errorf("git init 失败: %v (%s)", err2, outInit)
			}
			_, _ = runGit(repoDir, "checkout", "-B", defaultBranch)
		}
		initializedGit = true
	}

	createdCommit := false
	if _, err := runGit(repoDir, "rev-parse", "--verify", "HEAD"); err != nil {
		readmePath := filepath.Join(repoDir, "README.md")
		if _, err := os.Stat(readmePath); err != nil {
			title := strings.TrimSpace(projectName)
			if title == "" {
				title = filepath.Base(repoDir)
			}
			_ = os.WriteFile(readmePath, []byte(fmt.Sprintf("# %s\n\n由 AI自动化开发平台 自动初始化的本地 Git 仓库。\n", title)), 0o644)
		}
		ignorePath := filepath.Join(repoDir, ".gitignore")
		if _, err := os.Stat(ignorePath); err != nil {
			_ = os.WriteFile(ignorePath, []byte("node_modules/\n__pycache__/\n.env\n*.log\ndist/\n.aidev/\n.worktrees/\n*.db\n*.db-shm\n*.db-wal\n*.exe\n"), 0o644)
		}
		_, _ = runGit(repoDir, "add", "-A")
		if outC, errC := runGit(repoDir, "-c", "user.name=ai-dev-platform", "-c", "user.email=aidev@local", "commit", "-m", "chore: initialize repository via ai-dev-platform"); errC != nil {
			return nil, fmt.Errorf("创建初始提交失败: %v (%s)", errC, outC)
		}
		createdCommit = true
	}

	if gu := strings.TrimSpace(gitURL); gu != "" {
		if _, err := runGit(repoDir, "remote", "get-url", "origin"); err != nil {
			_, _ = runGit(repoDir, "remote", "add", "origin", gu)
		}
	}

	branch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	headCommit, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
	msg := fmt.Sprintf("仓库已就绪（分支 %s · Commit %s）", branch, headCommit)
	if initializedGit || createdDir {
		msg = fmt.Sprintf("已在节点自动创建并初始化 Git 仓库（分支 %s · Commit %s）", branch, headCommit)
	}
	return map[string]any{
		"repo_dir":               repoDir,
		"branch":                 branch,
		"head_commit":            headCommit,
		"created_dir":            createdDir,
		"initialized_git":        initializedGit,
		"created_initial_commit": createdCommit,
		"message":                msg,
	}, nil
}

func isValidGitWorktree(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	out, err := runGit(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func branchExists(repoDir, branch string) bool {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return false
	}
	_, err := runGit(repoDir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func commitsAheadCount(repoDir, baseBranch, headBranch string) int {
	if strings.TrimSpace(baseBranch) == "" || strings.TrimSpace(headBranch) == "" || baseBranch == headBranch {
		return 0
	}
	out, err := runGit(repoDir, "rev-list", "--count", baseBranch+".."+headBranch)
	if err != nil {
		return 0
	}
	var cnt int
	_, _ = fmt.Sscanf(strings.TrimSpace(out), "%d", &cnt)
	return cnt
}

func commitWithFallbackAuthor(dir, message string) (string, error) {
	out, err := runGit(dir, "commit", "-m", message)
	if err != nil && (strings.Contains(strings.ToLower(out), "author identity unknown") || strings.Contains(strings.ToLower(out), "please tell me who you are")) {
		out, err = runGit(dir, "-c", "user.name=ai-dev-platform", "-c", "user.email=aidev@local", "commit", "-m", message)
	}
	return out, err
}

func mergeBranchNoFF(repoDir, sourceBranch, targetBranch, commitMsg string) (string, error) {
	curBr, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	if curBr != targetBranch {
		if out, err := runGit(repoDir, "checkout", targetBranch); err != nil {
			return "", fmt.Errorf("切换到目标分支 %s 失败: %v (%s)", targetBranch, err, out)
		}
	}
	// Guard against dirty tracked changes on targetBranch before merging
	if dirtyTracked, err := runGit(repoDir, "status", "--porcelain=v1", "--untracked-files=no"); err == nil && strings.TrimSpace(dirtyTracked) != "" {
		return "", fmt.Errorf("主仓库分支 %s 存在未提交的已跟踪文件改动，请先清理或提交后再合并 %s:\n%s", targetBranch, sourceBranch, dirtyTracked)
	}
	mergeMsg := fmt.Sprintf("Merge %s into %s", sourceBranch, targetBranch)
	if strings.TrimSpace(commitMsg) != "" {
		mergeMsg = fmt.Sprintf("Merge %s: %s", sourceBranch, strings.TrimSpace(commitMsg))
	}
	out, err := runGit(repoDir, "merge", "--no-ff", sourceBranch, "-m", mergeMsg)
	if err != nil {
		conflicts, _ := runGit(repoDir, "diff", "--name-only", "--diff-filter=U")
		_, _ = runGit(repoDir, "merge", "--abort")
		conflictList := strings.TrimSpace(conflicts)
		if conflictList != "" {
			conflictList = strings.ReplaceAll(conflictList, "\n", "、")
			return "", fmt.Errorf("自动合并分支 %s 到 %s 存在代码冲突（已自动回滚，主分支未受影响），冲突文件：%s", sourceBranch, targetBranch, conflictList)
		}
		return "", fmt.Errorf("合并分支 %s 到 %s 失败（已回滚）: %v (%s)", sourceBranch, targetBranch, err, out)
	}
	return out, nil
}

func StatusAndDiff(repoDir, worktreeDir, defaultBranch string, maxDiffBytes int) (map[string]any, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, fmt.Errorf("项目未配置本地代码目录")
	}
	if _, err := os.Stat(repoDir); err != nil {
		return nil, fmt.Errorf("代码目录不存在: %s", repoDir)
	}
	if maxDiffBytes <= 0 {
		maxDiffBytes = 120 * 1024
	}
	inspectDir := repoDir
	usedWorktree := ""
	if isValidGitWorktree(worktreeDir) {
		inspectDir = worktreeDir
		usedWorktree = worktreeDir
	}

	branch, _ := runGit(inspectDir, "rev-parse", "--abbrev-ref", "HEAD")
	headCommit, _ := runGit(inspectDir, "rev-parse", "--short", "HEAD")
	porcelain, err := runGit(inspectDir, "status", "--porcelain=v1")
	if err != nil {
		return nil, fmt.Errorf("非 Git 仓库或 git status 失败: %v (%s)", err, porcelain)
	}
	type fileItem struct {
		Status string `json:"status"`
		Path   string `json:"path"`
	}
	files := make([]fileItem, 0)
	untracked := make([]string, 0)
	for _, line := range strings.Split(porcelain, "\n") {
		line = strings.TrimRight(line, "\r")
		if len(line) < 4 {
			continue
		}
		st := strings.TrimSpace(line[:2])
		p := strings.TrimSpace(line[3:])
		files = append(files, fileItem{Status: st, Path: p})
		if st == "??" {
			untracked = append(untracked, p)
		}
	}
	diffStat, _ := runGit(inspectDir, "diff", "--stat")
	cachedStat, _ := runGit(inspectDir, "diff", "--cached", "--stat")
	if cachedStat != "" {
		if diffStat != "" {
			diffStat = "[已暂存]\n" + cachedStat + "\n\n[未暂存]\n" + diffStat
		} else {
			diffStat = cachedStat
		}
	}

	diffText, _ := runGit(inspectDir, "diff")
	cachedDiff, _ := runGit(inspectDir, "diff", "--cached")
	var sb strings.Builder
	if cachedDiff != "" {
		sb.WriteString(cachedDiff)
		if !strings.HasSuffix(cachedDiff, "\n") {
			sb.WriteString("\n")
		}
	}
	if diffText != "" {
		sb.WriteString(diffText)
		if !strings.HasSuffix(diffText, "\n") {
			sb.WriteString("\n")
		}
	}
	// Include preview for small untracked text files
	for _, up := range untracked {
		if sb.Len() >= maxDiffBytes {
			break
		}
		full := filepath.Join(inspectDir, up)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() || info.Size() > 32*1024 {
			continue
		}
		b, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		// skip binary files containing NUL
		isBin := false
		for _, ch := range b {
			if ch == 0 {
				isBin = true
				break
			}
		}
		if isBin {
			continue
		}
		sb.WriteString(fmt.Sprintf("diff --git a/%s b/%s\nnew file\n--- /dev/null\n+++ b/%s\n", up, up, up))
		for _, ln := range strings.Split(string(b), "\n") {
			sb.WriteString("+" + strings.TrimRight(ln, "\r") + "\n")
		}
	}

	// If inspecting a feature worktree/branch, also surface committed-but-unmerged commits vs defaultBranch.
	baseBr := strings.TrimSpace(defaultBranch)
	if baseBr == "" {
		if branchExists(repoDir, "main") {
			baseBr = "main"
		} else if branchExists(repoDir, "master") {
			baseBr = "master"
		}
	}
	unmergedCount := 0
	unmergedCommits := ""
	if baseBr != "" && branch != "" && branch != "HEAD" && branch != baseBr && branchExists(repoDir, baseBr) {
		unmergedCount = commitsAheadCount(repoDir, baseBr, branch)
		if unmergedCount > 0 {
			unmergedCommits, _ = runGit(inspectDir, "log", "--oneline", baseBr+"..HEAD")
			if len(files) == 0 {
				branchStat, _ := runGit(inspectDir, "diff", "--stat", baseBr+"...HEAD")
				if branchStat != "" {
					diffStat = fmt.Sprintf("[分支 %s 领先 %s 共 %d 个未合并提交]\n%s", branch, baseBr, unmergedCount, branchStat)
				}
				branchDiff, _ := runGit(inspectDir, "diff", baseBr+"...HEAD")
				if branchDiff != "" {
					sb.WriteString(branchDiff)
				}
			}
		}
	}

	fullDiff := sb.String()
	truncated := false
	if len(fullDiff) > maxDiffBytes {
		fullDiff = fullDiff[:maxDiffBytes] + "\n... (Diff 内容过长，已截断显示) ...\n"
		truncated = true
	}
	recentLog, _ := runGit(inspectDir, "log", "-n", "5", "--oneline")

	return map[string]any{
		"repo_dir":         repoDir,
		"worktree_dir":     usedWorktree,
		"branch":           branch,
		"head_commit":      headCommit,
		"clean":            len(files) == 0 && unmergedCount == 0,
		"unmerged_count":   unmergedCount,
		"unmerged_commits": unmergedCommits,
		"files":            files,
		"diff_stat":        diffStat,
		"diff":             fullDiff,
		"truncated":        truncated,
		"recent_commits":   recentLog,
	}, nil
}

func CommitAndPush(repoDir, worktreeDir, sourceBranch, message string, push bool, mergeTo string, cleanupWorktree bool) (map[string]any, error) {
	return CommitAndPushWithOpts(repoDir, worktreeDir, sourceBranch, message, push, mergeTo, cleanupWorktree, nil, "")
}

func CommitAndPushWithOpts(repoDir, worktreeDir, sourceBranch, message string, push bool, mergeTo string, cleanupWorktree bool, auth *GitAuth, preMergeCheckCmd string) (map[string]any, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, fmt.Errorf("项目未配置本地代码目录")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "chore: update from ai-dev-platform"
	}
	mergeTo = strings.TrimSpace(mergeTo)
	sourceBranch = strings.TrimSpace(sourceBranch)
	preMergeCheckCmd = strings.TrimSpace(preMergeCheckCmd)

	var outputs []string
	preMergeCheckOut := ""
	committed := false
	merged := false
	alreadyMerged := false
	worktreeCleaned := false
	pushed := false

	// Case 1: Active requirement worktree directory exists -> commit inside worktree, merge back to main repo, run optional pre-merge check, optionally cleanup worktree.
	if isValidGitWorktree(worktreeDir) {
		wtBranch, _ := runGit(worktreeDir, "rev-parse", "--abbrev-ref", "HEAD")
		porcelain, err := runGit(worktreeDir, "status", "--porcelain=v1")
		if err != nil {
			return nil, fmt.Errorf("worktree git status 失败: %v (%s)", err, porcelain)
		}
		if strings.TrimSpace(porcelain) != "" {
			if out, err := runGit(worktreeDir, "add", "-A"); err != nil {
				return nil, fmt.Errorf("worktree git add 失败: %v (%s)", err, out)
			}
			out, err := commitWithFallbackAuthor(worktreeDir, message)
			if err != nil {
				return nil, fmt.Errorf("worktree git commit 失败: %v (%s)", err, out)
			}
			outputs = append(outputs, out)
			committed = true
		} else {
			outputs = append(outputs, "Worktree 工作区无未提交变更")
		}

		commitHash, _ := runGit(worktreeDir, "rev-parse", "--short", "HEAD")
		finalBranch := wtBranch

		if mergeTo != "" && wtBranch != "" && wtBranch != "HEAD" && mergeTo != wtBranch {
			ahead := commitsAheadCount(repoDir, mergeTo, wtBranch)
			if ahead > 0 {
				prevHead, _ := runGit(repoDir, "rev-parse", mergeTo)
				out, err := mergeBranchNoFF(repoDir, wtBranch, mergeTo, message)
				if err != nil {
					return nil, err
				}
				if preMergeCheckCmd != "" {
					chkOut, chkErr := runPreMergeCheck(repoDir, preMergeCheckCmd)
					preMergeCheckOut = chkOut
					if chkErr != nil {
						if strings.TrimSpace(prevHead) != "" {
							_, _ = runGit(repoDir, "reset", "--hard", strings.TrimSpace(prevHead))
						}
						return nil, fmt.Errorf("%v（已自动回滚主干 %s，未影响主分支）", chkErr, mergeTo)
					}
					outputs = append(outputs, "[合入前预检通过] "+preMergeCheckCmd)
				}
				outputs = append(outputs, out)
				merged = true
				commitHash, _ = runGit(repoDir, "rev-parse", "--short", "HEAD")
				finalBranch = mergeTo
			} else {
				alreadyMerged = true
				outputs = append(outputs, fmt.Sprintf("分支 %s 已包含于 %s，无需重复合并", wtBranch, mergeTo))
				finalBranch = mergeTo
				commitHash, _ = runGit(repoDir, "rev-parse", "--short", mergeTo)
			}

			if cleanupWorktree && (merged || alreadyMerged) {
				if err := RemoveWorktree(repoDir, worktreeDir); err == nil {
					_, _ = runGit(repoDir, "worktree", "prune")
					worktreeCleaned = true
					outputs = append(outputs, "已自动清理 Worktree 目录: "+worktreeDir)
				} else {
					outputs = append(outputs, "Worktree 清理提示（不影响已合并代码）: "+err.Error())
				}
			}
		}

		if push {
			pushDir := worktreeDir
			if merged || alreadyMerged || worktreeCleaned {
				pushDir = repoDir
			}
			curBranch, _ := runGit(pushDir, "rev-parse", "--abbrev-ref", "HEAD")
			out, err := runGitWithAuth(pushDir, auth, "push")
			if err != nil && curBranch != "" && curBranch != "HEAD" {
				out, err = runGitWithAuth(pushDir, auth, "push", "-u", "origin", curBranch)
			}
			if err != nil {
				return nil, fmt.Errorf("git push 失败: %v (%s)", err, out)
			}
			outputs = append(outputs, out)
			pushed = true
		}

		return map[string]any{
			"committed":              committed,
			"merged":                 merged,
			"already_merged":         alreadyMerged,
			"worktree_cleaned":       worktreeCleaned,
			"pushed":                 pushed,
			"branch":                 finalBranch,
			"source_branch":          wtBranch,
			"worktree_dir":           worktreeDir,
			"commit_hash":            commitHash,
			"pre_merge_check_output": preMergeCheckOut,
			"output":                 strings.Join(outputs, "\n"),
		}, nil
	}

	// Case 2: Worktree dir not present, but isolated feature branch (e.g. feat/req-N) still exists with unmerged commits -> merge it into mergeTo!
	if sourceBranch != "" && mergeTo != "" && sourceBranch != mergeTo && branchExists(repoDir, sourceBranch) && branchExists(repoDir, mergeTo) {
		ahead := commitsAheadCount(repoDir, mergeTo, sourceBranch)
		if ahead > 0 {
			prevHead, _ := runGit(repoDir, "rev-parse", mergeTo)
			out, err := mergeBranchNoFF(repoDir, sourceBranch, mergeTo, message)
			if err != nil {
				return nil, err
			}
			if preMergeCheckCmd != "" {
				chkOut, chkErr := runPreMergeCheck(repoDir, preMergeCheckCmd)
				preMergeCheckOut = chkOut
				if chkErr != nil {
					if strings.TrimSpace(prevHead) != "" {
						_, _ = runGit(repoDir, "reset", "--hard", strings.TrimSpace(prevHead))
					}
					return nil, fmt.Errorf("%v（已自动回滚主干 %s，未影响主分支）", chkErr, mergeTo)
				}
				outputs = append(outputs, "[合入前预检通过] "+preMergeCheckCmd)
			}
			outputs = append(outputs, out)
			merged = true
			commitHash, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
			if push {
				outPush, errPush := runGitWithAuth(repoDir, auth, "push")
				if errPush != nil {
					outPush, errPush = runGitWithAuth(repoDir, auth, "push", "-u", "origin", mergeTo)
				}
				if errPush != nil {
					return nil, fmt.Errorf("git push 失败: %v (%s)", errPush, outPush)
				}
				outputs = append(outputs, outPush)
				pushed = true
			}
			return map[string]any{
				"committed":              false,
				"merged":                 true,
				"already_merged":         false,
				"worktree_cleaned":       false,
				"pushed":                 pushed,
				"branch":                 mergeTo,
				"source_branch":          sourceBranch,
				"commit_hash":            commitHash,
				"pre_merge_check_output": preMergeCheckOut,
				"output":                 strings.Join(outputs, "\n"),
			}, nil
		}
	}

	// Case 3: Direct repository commit / merge / push (non-worktree project)
	origBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	porcelain, err := runGit(repoDir, "status", "--porcelain=v1")
	if err != nil {
		return nil, fmt.Errorf("git status 失败: %v (%s)", err, porcelain)
	}
	if strings.TrimSpace(porcelain) != "" {
		if out, err := runGit(repoDir, "add", "-A"); err != nil {
			return nil, fmt.Errorf("git add 失败: %v (%s)", err, out)
		}
		out, err := commitWithFallbackAuthor(repoDir, message)
		if err != nil {
			return nil, fmt.Errorf("git commit 失败: %v (%s)", err, out)
		}
		outputs = append(outputs, out)
		committed = true
	} else {
		outputs = append(outputs, "工作区无未提交变更")
	}

	commitHash, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
	if mergeTo != "" && origBranch != "" && mergeTo != origBranch && origBranch != "HEAD" {
		ahead := commitsAheadCount(repoDir, mergeTo, origBranch)
		if ahead > 0 {
			prevHead, _ := runGit(repoDir, "rev-parse", mergeTo)
			out, err := mergeBranchNoFF(repoDir, origBranch, mergeTo, message)
			if err != nil {
				return nil, err
			}
			if preMergeCheckCmd != "" {
				chkOut, chkErr := runPreMergeCheck(repoDir, preMergeCheckCmd)
				preMergeCheckOut = chkOut
				if chkErr != nil {
					if strings.TrimSpace(prevHead) != "" {
						_, _ = runGit(repoDir, "reset", "--hard", strings.TrimSpace(prevHead))
					}
					return nil, fmt.Errorf("%v（已自动回滚主干 %s，未影响主分支）", chkErr, mergeTo)
				}
				outputs = append(outputs, "[合入前预检通过] "+preMergeCheckCmd)
			}
			outputs = append(outputs, out)
			merged = true
			commitHash, _ = runGit(repoDir, "rev-parse", "--short", "HEAD")
		} else {
			alreadyMerged = true
		}
	}

	if push {
		curBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
		out, err := runGitWithAuth(repoDir, auth, "push")
		if err != nil && curBranch != "" && curBranch != "HEAD" {
			out, err = runGitWithAuth(repoDir, auth, "push", "-u", "origin", curBranch)
		}
		if err != nil {
			return nil, fmt.Errorf("git push 失败: %v (%s)", err, out)
		}
		outputs = append(outputs, out)
		pushed = true
	}

	finalBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	return map[string]any{
		"committed":        committed,
		"merged":           merged,
		"already_merged":   alreadyMerged,
		"worktree_cleaned": worktreeCleaned,
		"pushed":           pushed,
		"branch":           finalBranch,
		"source_branch":    origBranch,
		"commit_hash":            commitHash,
		"pre_merge_check_output": preMergeCheckOut,
		"output":                 strings.Join(outputs, "\n"),
	}, nil
}

func HealthCheck(urlStr string, timeoutSec int, workdir string) (map[string]any, error) {
	urlStr = strings.TrimSpace(urlStr)
	if urlStr == "" {
		return nil, fmt.Errorf("健康检查 URL 为空")
	}
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	client := &http.Client{
		Timeout: time.Duration(timeoutSec) * time.Second,
		Transport: &http.Transport{
			Proxy: nil, // bypass system proxy for local loopback services
		},
	}
	t0 := time.Now()
	resp, err := client.Get(urlStr)
	latencyMs := time.Since(t0).Milliseconds()
	res := map[string]any{
		"url":        urlStr,
		"latency_ms": latencyMs,
		"healthy":    false,
	}
	if err != nil {
		res["error"] = err.Error()
		res["error_tail"] = readErrorLogTail(workdir)
		return res, nil
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	res["status_code"] = resp.StatusCode
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		res["healthy"] = true
	} else {
		res["error"] = fmt.Sprintf("HTTP %d", resp.StatusCode)
		res["error_tail"] = readErrorLogTail(workdir)
	}
	return res, nil
}

func readErrorLogTail(workdir string) string {
	workdir = strings.TrimSpace(workdir)
	if workdir == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(workdir, "test_server.err.log"),
		filepath.Join(workdir, "test_server.log"),
		filepath.Join(workdir, "error.log"),
	}
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) > 35 {
			lines = lines[len(lines)-35:]
		}
		tail := strings.TrimSpace(strings.Join(lines, "\n"))
		if tail != "" {
			return filepath.Base(p) + ":\n" + tail
		}
	}
	return ""
}
