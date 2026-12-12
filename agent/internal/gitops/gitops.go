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
	fullArgs := append([]string{"-C", repoDir}, args...)
	cmd := exec.Command("git", fullArgs...)
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\r\n"), err
}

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

func EnsureBranch(repoDir, branch string) (map[string]any, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, fmt.Errorf("分支名不能为空")
	}
	out, err := runGit(repoDir, "checkout", branch)
	if err != nil {
		out2, err2 := runGit(repoDir, "checkout", "-b", branch)
		if err2 != nil {
			return nil, fmt.Errorf("切换/创建分支 %s 失败: %v (%s)", branch, err2, out2)
		}
		out = out2
	}
	return map[string]any{"branch": branch, "output": out}, nil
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
			_ = os.WriteFile(ignorePath, []byte("node_modules/\n__pycache__/\n.env\n*.log\ndist/\n.aidev/\n"), 0o644)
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

func StatusAndDiff(repoDir string, maxDiffBytes int) (map[string]any, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, fmt.Errorf("项目未配置本地代码目录")
	}
	if _, err := os.Stat(repoDir); err != nil {
		return nil, fmt.Errorf("代码目录不存在: %s", repoDir)
	}
	if maxDiffBytes <= 0 {
		maxDiffBytes = 120 * 1024
	}
	branch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	headCommit, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
	porcelain, err := runGit(repoDir, "status", "--porcelain=v1")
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
	diffStat, _ := runGit(repoDir, "diff", "--stat")
	cachedStat, _ := runGit(repoDir, "diff", "--cached", "--stat")
	if cachedStat != "" {
		if diffStat != "" {
			diffStat = "[已暂存]\n" + cachedStat + "\n\n[未暂存]\n" + diffStat
		} else {
			diffStat = cachedStat
		}
	}

	diffText, _ := runGit(repoDir, "diff")
	cachedDiff, _ := runGit(repoDir, "diff", "--cached")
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
		full := filepath.Join(repoDir, up)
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
	fullDiff := sb.String()
	truncated := false
	if len(fullDiff) > maxDiffBytes {
		fullDiff = fullDiff[:maxDiffBytes] + "\n... (Diff 内容过长，已截断显示) ...\n"
		truncated = true
	}
	recentLog, _ := runGit(repoDir, "log", "-n", "5", "--oneline")

	return map[string]any{
		"repo_dir":       repoDir,
		"branch":         branch,
		"head_commit":    headCommit,
		"clean":          len(files) == 0,
		"files":          files,
		"diff_stat":      diffStat,
		"diff":           fullDiff,
		"truncated":      truncated,
		"recent_commits": recentLog,
	}, nil
}

func CommitAndPush(repoDir, message string, push bool, mergeTo string) (map[string]any, error) {
	if strings.TrimSpace(repoDir) == "" {
		return nil, fmt.Errorf("项目未配置本地代码目录")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "chore: update from ai-dev-platform"
	}
	origBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	porcelain, err := runGit(repoDir, "status", "--porcelain=v1")
	if err != nil {
		return nil, fmt.Errorf("git status 失败: %v (%s)", err, porcelain)
	}
	var outputs []string
	committed := false
	if strings.TrimSpace(porcelain) != "" {
		if out, err := runGit(repoDir, "add", "-A"); err != nil {
			return nil, fmt.Errorf("git add 失败: %v (%s)", err, out)
		}
		out, err := runGit(repoDir, "commit", "-m", message)
		if err != nil {
			return nil, fmt.Errorf("git commit 失败: %v (%s)", err, out)
		}
		outputs = append(outputs, out)
		committed = true
	} else {
		outputs = append(outputs, "工作区无未提交变更")
	}

	commitHash, _ := runGit(repoDir, "rev-parse", "--short", "HEAD")
	merged := false
	mergeTo = strings.TrimSpace(mergeTo)
	if mergeTo != "" && origBranch != "" && mergeTo != origBranch && origBranch != "HEAD" {
		if out, err := runGit(repoDir, "checkout", mergeTo); err != nil {
			return nil, fmt.Errorf("切换到目标分支 %s 失败: %v (%s)", mergeTo, err, out)
		}
		out, err := runGit(repoDir, "merge", "--no-ff", origBranch, "-m", "merge: "+origBranch+" -> "+mergeTo)
		if err != nil {
			return nil, fmt.Errorf("合并分支 %s 到 %s 失败: %v (%s)", origBranch, mergeTo, err, out)
		}
		outputs = append(outputs, out)
		merged = true
		commitHash, _ = runGit(repoDir, "rev-parse", "--short", "HEAD")
	}

	pushed := false
	if push {
		curBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
		out, err := runGit(repoDir, "push")
		if err != nil && curBranch != "" && curBranch != "HEAD" {
			out, err = runGit(repoDir, "push", "-u", "origin", curBranch)
		}
		if err != nil {
			return nil, fmt.Errorf("git push 失败: %v (%s)", err, out)
		}
		outputs = append(outputs, out)
		pushed = true
	}

	finalBranch, _ := runGit(repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	return map[string]any{
		"committed":   committed,
		"merged":      merged,
		"pushed":      pushed,
		"branch":      finalBranch,
		"commit_hash": commitHash,
		"output":      strings.Join(outputs, "\n"),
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
