package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"golang.org/x/crypto/ssh"
)

func (s *Service) pickOnlineAgentForProject(tenantID uint64, preferSessName string) (string, *model.TermSession) {
	if s.termHub == nil {
		return "", nil
	}
	if strings.TrimSpace(preferSessName) != "" {
		var sess model.TermSession
		if err := s.db.Where("tenant_id = ? AND name = ?", tenantID, strings.TrimSpace(preferSessName)).Order("id DESC").First(&sess).Error; err == nil {
			if s.termHub.IsAgentOnline(sess.AgentID) {
				return sess.AgentID, &sess
			}
		}
	}
	node, err := s.pickEligibleAgent(tenantID, "")
	if err == nil && node != nil && s.termHub.IsAgentOnline(node.AgentID) {
		return node.AgentID, nil
	}
	return "", nil
}

// ==================== Item 1: Git Diff, Commit, Push & Branch Isolation ====================

// joinRemotePath joins path elements using the path separator of the remote Agent OS
// (Windows backslash if base looks like a Windows path, otherwise POSIX slash).
func joinRemotePath(base string, elems ...string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	isWin := strings.Contains(base, `\`) || (len(base) >= 2 && base[1] == ':')
	sep := "/"
	if isWin {
		sep = `\`
	}
	res := strings.TrimRight(base, `/\`)
	for _, el := range elems {
		el = strings.Trim(strings.TrimSpace(el), `/\`)
		if el == "" {
			continue
		}
		if isWin {
			el = strings.ReplaceAll(el, "/", `\`)
		} else {
			el = strings.ReplaceAll(el, `\`, "/")
		}
		res += sep + el
	}
	return res
}

// resolveReqWorktree returns the expected isolated worktree directory and branch name for reqID
// when the project uses worktree concurrency or branch isolation.
func resolveReqWorktree(proj *model.Project, reqID uint64) (worktreeDir string, sourceBranch string) {
	if proj == nil {
		return "", ""
	}
	return resolveReqWorktreeForDir(proj, proj.LocalWorkdir, reqID)
}

func resolveReqWorktreeForDir(proj *model.Project, baseWorkdir string, reqID uint64) (worktreeDir string, sourceBranch string) {
	if proj == nil || reqID == 0 {
		return "", ""
	}
	concMode := strings.TrimSpace(proj.ConcurrencyMode)
	if concMode != "worktree" && !proj.GitBranchIsolate {
		return "", ""
	}
	sourceBranch = fmt.Sprintf("feat/req-%d", reqID)
	if concMode == "worktree" && strings.TrimSpace(baseWorkdir) != "" {
		worktreeDir = joinRemotePath(baseWorkdir, ".worktrees", fmt.Sprintf("req-%d", reqID))
	}
	return worktreeDir, sourceBranch
}

func isNotGitRepoErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "not a git repository") ||
		strings.Contains(low, "不是 git 仓库") ||
		strings.Contains(low, "不是有效的 git 仓库")
}

func canAutoInitLocalRepo(proj *model.Project) bool {
	if proj == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(proj.SourceMode), "local_only") {
		return true
	}
	return strings.TrimSpace(proj.GitURL) == ""
}

func (s *Service) autoInitLocalGitDir(proj *model.Project, agentID, repoDir string) error {
	if s.termHub == nil || agentID == "" || strings.TrimSpace(repoDir) == "" {
		return errors.New("缺少执行节点或本地目录")
	}
	defBr := "main"
	projName := ""
	if proj != nil {
		if strings.TrimSpace(proj.DefaultBranch) != "" {
			defBr = strings.TrimSpace(proj.DefaultBranch)
		}
		projName = proj.Name
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := s.termHub.CallAgentRPC(ctx, agentID, "git_init_repo", "", map[string]any{
		"repo_dir":       strings.TrimSpace(repoDir),
		"default_branch": defBr,
		"project_name":   projName,
		"git_url":        "",
	})
	return err
}

func (s *Service) GetProjectGitDiff(tenantID, projectID uint64, maxBytes int) (map[string]any, error) {
	return s.GetProjectGitDiffForReqUser(tenantID, 0, projectID, 0, maxBytes)
}

func (s *Service) GetProjectGitDiffForReq(tenantID, projectID, reqID uint64, maxBytes int) (map[string]any, error) {
	return s.GetProjectGitDiffForReqUser(tenantID, 0, projectID, reqID, maxBytes)
}

func (s *Service) GetProjectGitDiffForReqUser(tenantID, userID, projectID, reqID uint64, maxBytes int) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var reqPtr *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&r).Error == nil {
			reqPtr = &r
		}
	}
	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, reqPtr, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法读取代码变更")
	}
	if strings.TrimSpace(target.Workdir) == "" {
		return nil, errors.New("尚未配置本机代码目录（请在「项目管理 → 工作区」绑定您的本机目录，或配置项目默认目录）")
	}
	wtDir, _ := resolveReqWorktreeForDir(&proj, target.Workdir, reqID)
	payload := map[string]any{
		"repo_dir":       target.Workdir,
		"default_branch": proj.DefaultBranch,
		"max_diff_bytes": maxBytes,
	}
	if wtDir != "" {
		payload["worktree_dir"] = wtDir
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, target.AgentID, "git_status_diff", "", payload)
	if err != nil {
		if isNotGitRepoErr(err) {
			if canAutoInitLocalRepo(&proj) {
				return nil, fmt.Errorf("目录 %s 尚未初始化 Git 仓库；开工或发布上线时会自动初始化，也可在项目配置中一键初始化", target.Workdir)
			}
			return nil, fmt.Errorf("目录 %s 不是 Git 仓库，请先前往「我的工作区」点击「一键克隆 / 同步远端代码」拉取仓库", target.Workdir)
		}
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["agent_id"] = target.AgentID
	out["default_branch"] = proj.DefaultBranch
	out["from_user_workspace"] = target.FromUserWorkspace
	return out, nil
}

// InitProjectLocalRepo creates the local workdir (if missing) and initializes a Git repository
// with an initial commit on the project's bound/online Agent node.
func (s *Service) InitProjectLocalRepo(tenantID uint64, projectID uint64, repoDir, defaultBranch, projectName, gitURL, preferredAgentID string) (map[string]any, error) {
	var proj *model.Project
	if projectID > 0 {
		var found model.Project
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&found).Error; err == nil {
			proj = &found
			if strings.TrimSpace(repoDir) == "" {
				repoDir = found.LocalWorkdir
			}
			if strings.TrimSpace(defaultBranch) == "" {
				defaultBranch = found.DefaultBranch
			}
			if strings.TrimSpace(projectName) == "" {
				projectName = found.Name
			}
			if strings.TrimSpace(gitURL) == "" {
				gitURL = found.GitURL
			}
			if strings.TrimSpace(preferredAgentID) == "" {
				preferredAgentID = found.PreferredAgentID
			}
		}
	}
	repoDir = strings.TrimSpace(repoDir)
	if repoDir == "" {
		return nil, errors.New("请先填写「节点默认代码目录」")
	}
	if strings.TrimSpace(defaultBranch) == "" {
		defaultBranch = "main"
	}
	agentID, _, err := s.ResolveOnlineAgentForProject(tenantID, proj, preferredAgentID, "")
	if err != nil || agentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法初始化本地目录")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "git_init_repo", "", map[string]any{
		"repo_dir":       repoDir,
		"default_branch": defaultBranch,
		"project_name":   projectName,
		"git_url":        gitURL,
	})
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["agent_id"] = agentID
	return out, nil
}

func (s *Service) CommitProjectGit(tenantID, userID uint64, userName string, projectID, reqID uint64, message string, push bool, mergeTo string) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var reqPtr *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.First(&r, reqID).Error == nil {
			reqPtr = &r
		}
	}
	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, reqPtr, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法提交代码")
	}
	if strings.TrimSpace(target.Workdir) == "" {
		return nil, errors.New("尚未配置本机代码目录（请在「项目管理 → 工作区」绑定您的本机目录，或配置项目默认目录）")
	}
	if strings.TrimSpace(message) == "" {
		if reqPtr != nil {
			message = fmt.Sprintf("feat(req-%d): %s", reqPtr.ID, reqPtr.Title)
		}
		if strings.TrimSpace(message) == "" {
			message = fmt.Sprintf("chore(%s): update via ai-dev-platform", proj.Name)
		}
	}
	hasRemoteGit := strings.TrimSpace(proj.GitURL) != "" || strings.EqualFold(strings.TrimSpace(proj.SourceMode), "remote_git")
	skippedPushLocalOnly := false
	effectivePush := push || (target.AutoPushGit && hasRemoteGit)
	if effectivePush && !hasRemoteGit {
		effectivePush = false
		skippedPushLocalOnly = true
	}
	wtDir, wtBranch := resolveReqWorktreeForDir(&proj, target.Workdir, reqID)
	payload := map[string]any{
		"repo_dir": target.Workdir,
		"message":  message,
		"push":     effectivePush,
		"merge_to": mergeTo,
	}
	if wtDir != "" {
		payload["worktree_dir"] = wtDir
		payload["cleanup_worktree"] = strings.TrimSpace(mergeTo) != ""
	}
	if wtBranch != "" {
		payload["source_branch"] = wtBranch
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, target.AgentID, "git_commit_push", "", payload)
	autoInitialized := false
	if err != nil && isNotGitRepoErr(err) {
		if canAutoInitLocalRepo(&proj) {
			if initErr := s.autoInitLocalGitDir(&proj, target.AgentID, target.Workdir); initErr == nil {
				autoInitialized = true
				ctx2, cancel2 := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel2()
				raw, err = s.termHub.CallAgentRPC(ctx2, target.AgentID, "git_commit_push", "", payload)
			}
		} else {
			return nil, fmt.Errorf("目录 %s 不是 Git 仓库，请先前往「我的工作区」点击「一键克隆 / 同步远端代码」拉取远端仓库", target.Workdir)
		}
	}
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if autoInitialized {
		out["auto_initialized"] = true
	}
	if skippedPushLocalOnly {
		out["push_skipped_local_only"] = true
	}
	if reqID > 0 {
		committed, _ := out["committed"].(bool)
		merged, _ := out["merged"].(bool)
		cleaned, _ := out["worktree_cleaned"].(bool)
		pushed, _ := out["pushed"].(bool)
		if committed || merged || cleaned || pushed || autoInitialized {
			note := fmt.Sprintf("Git 交付完成（分支 %v · Commit %v）", out["branch"], out["commit_hash"])
			if autoInitialized && !committed {
				note = fmt.Sprintf("检测到本地目录尚未初始化 Git，已自动初始化仓库（分支 %v）并完成初始基线提交", out["branch"])
			}
			if sb, ok := out["source_branch"].(string); ok && sb != "" && merged {
				note += fmt.Sprintf("，已将 %s 合并至 %s", sb, mergeTo)
			} else if merged {
				note += fmt.Sprintf("，已合并至 %s", mergeTo)
			}
			if cleaned {
				note += "，已自动清理隔离 Worktree"
			}
			if pushed {
				note += "，已推送远端"
			}
			_ = s.db.Create(&model.RequirementLog{
				TenantID:      tenantID,
				RequirementID: reqID,
				ProjectID:     proj.ID,
				Action:        "git_commit",
				Note:          note,
				CreatedBy:     userID,
				CreatedByName: userName,
				CreatedAt:     time.Now(),
			}).Error
		}
	}
	return out, nil
}

// EnsureWorktreeMergedForTesting commits any pending changes inside a requirement's isolated worktree/branch
// and merges them cleanly (--no-ff) back into the project's default branch before testing deployment.
// Returns nil without error if the project does not use worktree/branch isolation or has nothing to merge.
func (s *Service) EnsureWorktreeMergedForTesting(tenantID, userID uint64, userName string, projectID, reqID uint64) (map[string]any, error) {
	if reqID == 0 || projectID == 0 {
		return nil, nil
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, nil
	}
	if strings.TrimSpace(proj.ConcurrencyMode) != "worktree" && !proj.GitBranchIsolate {
		return nil, nil
	}
	defaultBranch := strings.TrimSpace(proj.DefaultBranch)
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	var req model.Requirement
	var reqPtr *model.Requirement
	msg := fmt.Sprintf("feat(req-%d): auto-merge for testing", reqID)
	if s.db.First(&req, reqID).Error == nil {
		reqPtr = &req
		if strings.TrimSpace(req.Title) != "" {
			msg = fmt.Sprintf("feat(req-%d): %s", req.ID, req.Title)
		}
	}
	target := s.ResolveWorkspaceForUser(tenantID, userID, &proj, reqPtr, "")
	// When developer works on their own distributed workspace while a separate shared test node exists,
	// push to remote origin so the test node can pull the merged code cleanly.
	shouldPush := target.AutoPushGit && strings.TrimSpace(proj.GitURL) != ""
	if !shouldPush && target.FromUserWorkspace && strings.TrimSpace(proj.GitURL) != "" &&
		strings.TrimSpace(proj.PreferredAgentID) != "" && target.AgentID != strings.TrimSpace(proj.PreferredAgentID) {
		shouldPush = true
	}

	var repoCnt int64
	s.db.Model(&model.ProjectRepo{}).Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Count(&repoCnt)
	if repoCnt > 0 {
		res, err := s.CommitRequirementMultiRepo(tenantID, userID, userName, reqID, nil, msg, shouldPush, true, "")
		if err != nil {
			return nil, err
		}
		// Check if any sub-repo reported a merge conflict error
		if items, ok := res["results"]; ok {
			b, _ := json.Marshal(items)
			var parsed []struct {
				RepoName string `json:"repo_name"`
				Error    string `json:"error"`
			}
			if json.Unmarshal(b, &parsed) == nil {
				var errs []string
				for _, it := range parsed {
					if strings.TrimSpace(it.Error) != "" {
						errs = append(errs, fmt.Sprintf("[%s] %s", it.RepoName, it.Error))
					}
				}
				if len(errs) > 0 {
					return res, errors.New(strings.Join(errs, "；"))
				}
			}
		}
		return res, nil
	}

	if strings.TrimSpace(target.Workdir) == "" {
		return nil, nil
	}
	return s.CommitProjectGit(tenantID, userID, userName, proj.ID, reqID, msg, shouldPush, defaultBranch)
}

func (s *Service) EnsureReqBranch(tenantID uint64, proj *model.Project, reqID uint64, agentID string) (string, error) {
	if proj == nil {
		return "", nil
	}
	return s.EnsureReqBranchWithDir(proj, proj.LocalWorkdir, reqID, agentID, strings.TrimSpace(proj.GitURL) != "")
}

func (s *Service) EnsureReqBranchWithDir(proj *model.Project, repoDir string, reqID uint64, agentID string, fetchOrigin bool) (string, error) {
	if proj == nil || strings.TrimSpace(repoDir) == "" || s.termHub == nil || agentID == "" {
		return "", nil
	}
	branch := fmt.Sprintf("feat/req-%d", reqID)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := s.termHub.CallAgentRPC(ctx, agentID, "git_ensure_branch", "", map[string]any{
		"repo_dir":     repoDir,
		"branch":       branch,
		"base_branch":  proj.DefaultBranch,
		"fetch_origin": fetchOrigin,
	})
	if err != nil && isNotGitRepoErr(err) {
		if canAutoInitLocalRepo(proj) {
			if initErr := s.autoInitLocalGitDir(proj, agentID, repoDir); initErr == nil {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel2()
				_, err = s.termHub.CallAgentRPC(ctx2, agentID, "git_ensure_branch", "", map[string]any{
					"repo_dir":     repoDir,
					"branch":       branch,
					"base_branch":  proj.DefaultBranch,
					"fetch_origin": false,
				})
			}
		} else {
			return "", fmt.Errorf("目录 %s 不是 Git 仓库，请先前往「我的工作区」一键克隆远端代码", repoDir)
		}
	}
	if err != nil {
		return "", err
	}
	return branch, nil
}

func (s *Service) PrepareWorktree(tenantID uint64, proj *model.Project, reqID uint64, agentID string) (string, string, error) {
	if proj == nil {
		return "", "", errors.New("项目不存在")
	}
	return s.PrepareWorktreeWithDir(proj, proj.LocalWorkdir, reqID, agentID, strings.TrimSpace(proj.GitURL) != "")
}

func (s *Service) PrepareWorktreeWithDir(proj *model.Project, repoDir string, reqID uint64, agentID string, fetchOrigin bool) (string, string, error) {
	if proj == nil || strings.TrimSpace(repoDir) == "" || s.termHub == nil || agentID == "" {
		return "", "", errors.New("缺少本地代码目录或在线节点")
	}
	branch := fmt.Sprintf("feat/req-%d", reqID)
	wtPath := joinRemotePath(repoDir, ".worktrees", fmt.Sprintf("req-%d", reqID))
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "worktree_create", "", map[string]any{
		"repo_dir":      repoDir,
		"worktree_path": wtPath,
		"branch":        branch,
		"base_branch":   proj.DefaultBranch,
		"fetch_origin":  fetchOrigin,
	})
	if err != nil && isNotGitRepoErr(err) {
		if canAutoInitLocalRepo(proj) {
			if initErr := s.autoInitLocalGitDir(proj, agentID, repoDir); initErr == nil {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 25*time.Second)
				defer cancel2()
				raw, err = s.termHub.CallAgentRPC(ctx2, agentID, "worktree_create", "", map[string]any{
					"repo_dir":      repoDir,
					"worktree_path": wtPath,
					"branch":        branch,
					"base_branch":   proj.DefaultBranch,
					"fetch_origin":  false,
				})
			}
		} else {
			return "", "", fmt.Errorf("目录 %s 不是 Git 仓库，请先前往「我的工作区」一键克隆远端代码", repoDir)
		}
	}
	if err != nil {
		return "", "", err
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) == nil {
		if p, ok := out["worktree_path"].(string); ok && p != "" {
			wtPath = p
		}
	}
	return wtPath, branch, nil
}

// ==================== Item 2: Test Env Health Check, Stop & Auto-Fix ====================

func (s *Service) CheckTestEnvHealth(tenantID, projectID, reqID uint64) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	healthURL := strings.TrimSpace(proj.TestHealthURL)
	if healthURL == "" {
		healthURL = strings.TrimSpace(proj.TestEnvURL)
	}
	if healthURL == "" {
		return nil, errors.New("项目尚未配置测试环境访问地址或健康检查地址")
	}
	agentID, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, "", proj.TestSessionName)
	if err != nil || agentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法探测测试环境状态")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "http_health_check", "", map[string]any{
		"url":         healthURL,
		"timeout_sec": 5,
		"workdir":     proj.LocalWorkdir,
	})
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}

	now := time.Now()
	healthy, _ := res["healthy"].(bool)
	status := "unhealthy"
	msg := ""
	if healthy {
		status = "healthy"
		msg = fmt.Sprintf("HTTP %v · 响应 %vms (%s)", res["status_code"], res["latency_ms"], healthURL)
	} else {
		errStr, _ := res["error"].(string)
		tailStr, _ := res["error_tail"].(string)
		msg = fmt.Sprintf("探测失败(%s): %s", healthURL, errStr)
		if tailStr != "" {
			if len(tailStr) > 1500 {
				tailStr = tailStr[len(tailStr)-1500:]
			}
			msg += "\n" + tailStr
		}
	}

	_ = s.db.Model(&model.Project{}).Where("id = ?", proj.ID).Updates(map[string]any{
		"test_status":     status,
		"test_status_msg": msg,
		"test_checked_at": &now,
	}).Error

	if reqID > 0 {
		act := "test_env_healthy"
		if !healthy {
			act = "test_env_unhealthy"
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: reqID,
			ProjectID:     proj.ID,
			Action:        act,
			FromStatus:    model.ReqStatusTesting,
			ToStatus:      model.ReqStatusTesting,
			Note:          msg,
			CreatedByName: "健康探针",
			CreatedAt:     now,
		}).Error
	}

	res["test_status"] = status
	res["test_status_msg"] = msg
	res["checked_at"] = now
	return res, nil
}

func normalizePTYCommand(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "powershell") || strings.HasPrefix(low, "pwsh") || strings.HasPrefix(low, "chcp ") || strings.HasPrefix(low, "cmd ") {
		parts := strings.Split(s, "\n")
		cleaned := make([]string, 0, len(parts))
		for _, p := range parts {
			t := strings.TrimSpace(p)
			if t != "" {
				cleaned = append(cleaned, t)
			}
		}
		return strings.Join(cleaned, " ")
	}
	return s
}

func (s *Service) probeTestEnvAsync(tenantID, projectID, reqID uint64) {
	waits := []time.Duration{
		3 * time.Second,
		4 * time.Second,
		5 * time.Second,
		6 * time.Second,
		8 * time.Second,
		10 * time.Second,
	}
	for idx, d := range waits {
		time.Sleep(d)
		isLast := idx == len(waits)-1
		logReqID := uint64(0)
		if isLast {
			logReqID = reqID
		}
		res, err := s.CheckTestEnvHealth(tenantID, projectID, logReqID)
		if err == nil {
			if ok, _ := res["healthy"].(bool); ok {
				if !isLast && reqID > 0 {
					msg, _ := res["test_status_msg"].(string)
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      tenantID,
						RequirementID: reqID,
						ProjectID:     projectID,
						Action:        "test_env_healthy",
						FromStatus:    model.ReqStatusTesting,
						ToStatus:      model.ReqStatusTesting,
						Note:          "测试环境健康检查通过：" + msg,
						CreatedByName: "健康探针",
						CreatedAt:     time.Now(),
					}).Error
				}
				if s.OnTestEnvHealthy != nil {
					go s.OnTestEnvHealthy(tenantID, projectID, reqID)
				}
				return
			}
		}
	}
}

func (s *Service) StopTestEnv(tenantID, userID uint64, userName string, projectID, reqID uint64) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	cmd := strings.TrimSpace(proj.TestStopCmd)
	if cmd == "" {
		return nil, errors.New("项目尚未配置「测试环境停止命令」")
	}
	sessName := strings.TrimSpace(proj.TestSessionName)
	if sessName == "" {
		slug := strings.TrimSpace(proj.Code)
		if slug == "" {
			slug = fmt.Sprintf("p%d", proj.ID)
		}
		sessName = slug + "-test"
	}
	agentID, existingSess, err := s.ResolveOnlineAgentForProject(tenantID, &proj, "", sessName)
	if err != nil || agentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法停止测试环境")
	}
	if existingSess == nil || existingSess.Status != "active" {
		if _, err := s.termHub.EnsureSession(tenantID, userID, proj.ID, 0, agentID, sessName, proj.LocalWorkdir, "", nil); err != nil {
			return nil, err
		}
		time.Sleep(350 * time.Millisecond)
	}
	s.termHub.AppendOutput(tenantID, agentID, sessName, "\r\n[AI自动化开发平台] 执行停止测试环境命令\r\n")
	cmd = normalizePTYCommand(strings.ReplaceAll(cmd, "{{workdir}}", proj.LocalWorkdir))
	if !strings.HasSuffix(cmd, "\r") && !strings.HasSuffix(cmd, "\n") {
		cmd += "\r"
	}
	if err := s.termHub.SendPTYInput(tenantID, agentID, sessName, cmd); err != nil {
		return nil, err
	}
	now := time.Now()
	_ = s.db.Model(&model.Project{}).Where("id = ?", proj.ID).Updates(map[string]any{
		"test_status":     "stopped",
		"test_status_msg": "已手动停止测试环境",
		"test_checked_at": &now,
	}).Error
	if reqID > 0 {
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: reqID,
			ProjectID:     proj.ID,
			Action:        "test_env_stop",
			Note:          fmt.Sprintf("已下发停止测试环境命令（会话 %s）", sessName),
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     now,
		}).Error
	}
	return map[string]any{"stopped": true, "agent_id": agentID, "session_name": sessName, "test_status": "stopped"}, nil
}

// TriggerFixTestError feeds the test-env startup error back into the requirement and re-launches AI workflow automatically.
func (s *Service) TriggerFixTestError(tenantID, userID uint64, userName string, reqID uint64, extraNote string) (map[string]any, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.First(&proj, req.ProjectID).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	errMsg := strings.TrimSpace(proj.TestStatusMsg)
	if errMsg == "" {
		errMsg = "测试环境启动失败或健康检查未通过，请排查服务启动日志与最新改动。"
	}
	if strings.TrimSpace(extraNote) != "" {
		errMsg = strings.TrimSpace(extraNote) + "\n\n" + errMsg
	}

	now := time.Now()
	from := req.Status
	suppContent := fmt.Sprintf("【测试环境启动报错 · 自动回传修复】\n```\n%s\n```", errMsg)
	_ = s.db.Create(&model.RequirementSupplement{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ContentMD:     suppContent,
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	req.Status = model.ReqStatusInDev
	req.BackCount++
	req.Progress = 50
	req.StatusChangedAt = now
	_ = s.db.Save(&req).Error

	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: req.ID,
		ProjectID:     req.ProjectID,
		Action:        "test_back",
		FromStatus:    from,
		ToStatus:      model.ReqStatusInDev,
		Note:          "测试环境启动报错，一键回传 AI 自动修复：" + firstLine(errMsg, 180),
		CreatedBy:     userID,
		CreatedByName: userName,
		CreatedAt:     now,
	}).Error

	run, _, err := s.StartRun(tenantID, userID, userName, req.ID, 0, "", 1)
	if err != nil {
		return map[string]any{"requirement": req, "workflow_error": err.Error()}, nil
	}
	return map[string]any{"requirement": req, "run": run}, nil
}

func firstLine(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexAny(s, "\r\n"); idx > 0 {
		s = s[:idx]
	}
	r := []rune(s)
	if len(r) > maxLen {
		return string(r[:maxLen]) + "..."
	}
	return s
}

// ==================== Item 3: Rework Context & Quick Diff Summary ====================

func (s *Service) BuildReworkHistory(reqID uint64) string {
	var logs []model.RequirementLog
	_ = s.db.Where("requirement_id = ? AND action IN ?", reqID, []string{"test_back", "review_reject", "dev_back", "test_env_unhealthy"}).
		Order("id DESC").Limit(8).Find(&logs).Error
	if len(logs) == 0 {
		return "无返工记录"
	}
	var lines []string
	for i := len(logs) - 1; i >= 0; i-- {
		l := logs[i]
		lines = append(lines, fmt.Sprintf("- [%s | %s | %s] %s", l.CreatedAt.Format("01-02 15:04"), l.Action, l.CreatedByName, strings.TrimSpace(l.Note)))
	}
	return strings.Join(lines, "\n")
}

func (s *Service) FetchQuickDiffSummary(tenantID, projectID uint64) string {
	var proj model.Project
	if err := s.db.First(&proj, projectID).Error; err != nil || strings.TrimSpace(proj.LocalWorkdir) == "" {
		return ""
	}
	agentID, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, "", proj.TestSessionName)
	if err != nil || agentID == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "git_status_diff", "", map[string]any{
		"repo_dir":       proj.LocalWorkdir,
		"max_diff_bytes": 4096,
	})
	if err != nil {
		return ""
	}
	var out struct {
		Branch   string `json:"branch"`
		DiffStat string `json:"diff_stat"`
		Files    []struct {
			Status string `json:"status"`
			Path   string `json:"path"`
		} `json:"files"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return ""
	}
	if len(out.Files) == 0 {
		return fmt.Sprintf("当前分支 %s，工作区干净", out.Branch)
	}
	var fl []string
	for i, f := range out.Files {
		if i >= 20 {
			fl = append(fl, fmt.Sprintf("... 等共 %d 个文件", len(out.Files)))
			break
		}
		fl = append(fl, fmt.Sprintf("%s %s", f.Status, f.Path))
	}
	res := fmt.Sprintf("当前分支：%s\n变更文件：\n%s", out.Branch, strings.Join(fl, "\n"))
	if strings.TrimSpace(out.DiffStat) != "" {
		res += "\n变更统计：\n" + strings.TrimSpace(out.DiffStat)
	}
	return res
}

// ==================== Item 5: Serial Queue Dispatcher ====================

func (s *Service) projectConcurrencyLimit(proj *model.Project) (mode string, limit int) {
	mode = strings.TrimSpace(proj.ConcurrencyMode)
	if mode == "" {
		mode = "serial"
	}
	limit = proj.MaxConcurrentRuns
	if mode == "serial" {
		return "serial", 1
	}
	if limit <= 0 {
		limit = 3
	}
	return mode, limit
}

// DispatchNextQueued starts the oldest queued workflow run for projectID once a slot becomes free.
func (s *Service) DispatchNextQueued(tenantID, projectID uint64) {
	if projectID == 0 {
		return
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return
	}
	_, limit := s.projectConcurrencyLimit(&proj)
	var runningCnt int64
	s.db.Model(&model.WorkflowRun{}).
		Where("tenant_id = ? AND project_id = ? AND status IN ?", tenantID, projectID, []int{model.WfRunStarting, model.WfRunRunning}).
		Count(&runningCnt)
	if int(runningCnt) >= limit {
		return
	}

	var queuedList []model.WorkflowRun
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND status = ?", tenantID, projectID, model.WfRunPending).
		Order("id ASC").Find(&queuedList).Error; err != nil || len(queuedList) == 0 {
		return
	}

	var chosen *model.WorkflowRun
	for i := range queuedList {
		q := &queuedList[i]
		if len(s.GetUnmetPrereqs(q.RequirementID)) == 0 {
			chosen = q
			break
		}
	}
	if chosen == nil {
		return
	}
	queued := *chosen

	// Mark this queued placeholder as superseded and start a fresh active run for that requirement
	now := time.Now()
	_ = s.db.Model(&queued).Updates(map[string]any{
		"status":       model.WfRunReset,
		"block_reason": "排队轮到执行，已自动出队启动",
		"ended_at":     &now,
	}).Error

	_ = s.db.Create(&model.RequirementLog{
		TenantID:      tenantID,
		RequirementID: queued.RequirementID,
		ProjectID:     projectID,
		Action:        "workflow_dequeued",
		Note:          fmt.Sprintf("前序需求已释放并发槽位且前置依赖已满足，需求 #%d 自动出队启动工作流", queued.RequirementID),
		CreatedByName: "串行调度器",
		CreatedAt:     now,
	}).Error

	_, _, _ = s.StartRun(tenantID, 0, "串行调度器", queued.RequirementID, queued.WorkflowID, queued.AgentID, queued.LaneNo)
}

// ==================== Item 6: Multi-Environment Deploy & Rollback ====================

func (s *Service) ExecuteEnvironmentAction(tenantID, userID uint64, userName string, envID, reqID uint64, action string) (*model.DeploymentRecord, error) {
	return s.ExecuteEnvironmentActionWithMeta(tenantID, userID, userName, envID, reqID, 0, "", "", action)
}

func (s *Service) ExecuteEnvironmentActionWithMeta(tenantID, userID uint64, userName string, envID, reqID, epicID uint64, versionTag, releaseNoteMD, action string) (*model.DeploymentRecord, error) {
	if action == "" {
		action = "deploy"
	}
	var env model.ProjectEnvironment
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, envID).First(&env).Error; err != nil {
		return nil, errors.New("目标环境不存在")
	}
	var proj model.Project
	if err := s.db.First(&proj, env.ProjectID).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	var cmd string
	switch action {
	case "deploy":
		cmd = strings.TrimSpace(env.DeployCmd)
	case "rollback":
		cmd = strings.TrimSpace(env.RollbackCmd)
	case "stop":
		cmd = strings.TrimSpace(env.StopCmd)
	default:
		return nil, errors.New("不支持的操作类型")
	}
	if env.DeployMode != "webhook" && cmd == "" {
		return nil, fmt.Errorf("环境「%s」尚未配置 %s 命令", env.Name, action)
	}

	now := time.Now()
	rec := &model.DeploymentRecord{
		TenantID:        tenantID,
		ProjectID:       proj.ID,
		EnvID:           env.ID,
		EnvName:         env.Name,
		EnvType:         env.EnvType,
		RequirementID:   reqID,
		EpicID:          epicID,
		VersionTag:      strings.TrimSpace(versionTag),
		ReleaseNoteMD:   strings.TrimSpace(releaseNoteMD),
		Action:          action,
		Status:          "running",
		TriggeredByName: userName,
		StartedAt:       now,
	}
	_ = s.db.Create(rec).Error
	_ = s.db.Model(&env).Updates(map[string]any{"last_status": "deploying", "last_message": "正在执行 " + action}).Error

	var outLog string
	var runErr error

	switch env.DeployMode {
	case "ssh_cmd":
		outLog, runErr = runSSHCommand(env.SSHHost, env.SSHPort, env.SSHUser, env.SSHPassword, cmd)
	case "webhook":
		outLog, runErr = callDeployWebhook(env.WebhookURL, map[string]any{
			"project_id":     proj.ID,
			"project_name":   proj.Name,
			"env_id":         env.ID,
			"env_name":       env.Name,
			"env_type":       env.EnvType,
			"requirement_id": reqID,
			"action":         action,
			"triggered_by":   userName,
			"timestamp":      now.Format(time.RFC3339),
		})
	default: // agent_cmd
		sessName := strings.TrimSpace(env.SessionName)
		if sessName == "" {
			slug := strings.TrimSpace(proj.Code)
			if slug == "" {
				slug = fmt.Sprintf("p%d", proj.ID)
			}
			sessName = fmt.Sprintf("%s-%s", slug, env.EnvType)
		}
		agentID, existingSess, resolveErr := s.ResolveOnlineAgentForProject(tenantID, &proj, env.AgentID, sessName)
		if resolveErr != nil || agentID == "" {
			if resolveErr != nil {
				runErr = resolveErr
			} else {
				runErr = errors.New("当前无在线执行节点，无法下发部署命令")
			}
		} else {
			if existingSess == nil || existingSess.Status != "active" {
				_, runErr = s.termHub.EnsureSession(tenantID, userID, proj.ID, 0, agentID, sessName, proj.LocalWorkdir, "", nil)
				if runErr == nil {
					time.Sleep(350 * time.Millisecond)
				}
			}
			if runErr == nil {
				s.termHub.AppendOutput(tenantID, agentID, sessName, fmt.Sprintf("\r\n[发布流水线] 环境「%s」执行 %s\r\n", env.Name, action))
				sendCmd := cmd
				if !strings.HasSuffix(sendCmd, "\r") && !strings.HasSuffix(sendCmd, "\n") {
					sendCmd += "\r"
				}
				runErr = s.termHub.SendPTYInput(tenantID, agentID, sessName, sendCmd)
				outLog = fmt.Sprintf("已通过节点 %s 会话 %s 下发 %s 命令", agentID, sessName, action)
			}
		}
	}

	ended := time.Now()
	envStatus := "healthy"
	envMsg := outLog
	if runErr != nil {
		rec.Status = "failed"
		rec.OutputLog = outLog + "\nERROR: " + runErr.Error()
		envStatus = "failed"
		envMsg = runErr.Error()
	} else {
		rec.Status = "success"
		rec.OutputLog = outLog
		if action == "stop" {
			envStatus = "stopped"
		}
	}
	rec.EndedAt = &ended
	_ = s.db.Save(rec).Error
	_ = s.db.Model(&env).Updates(map[string]any{
		"last_status":      envStatus,
		"last_message":     firstLine(envMsg, 300),
		"last_deployed_at": &ended,
	}).Error

	if reqID > 0 {
		note := fmt.Sprintf("环境「%s(%s)」%s %s", env.Name, env.EnvType, action, rec.Status)
		if env.AccessURL != "" && rec.Status == "success" {
			note += " · 访问地址：" + env.AccessURL
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: reqID,
			ProjectID:     proj.ID,
			Action:        "env_" + action,
			Note:          note,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     ended,
		}).Error
	}

	return rec, runErr
}

func (s *Service) AutoDeployEnvsForStatus(tenantID, userID uint64, userName string, projectID, reqID uint64, targetStatus int) {
	var envs []model.ProjectEnvironment
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND auto_deploy_on_status = ?", tenantID, projectID, targetStatus).
		Order("sort ASC, id ASC").Find(&envs).Error
	for _, env := range envs {
		_, _ = s.ExecuteEnvironmentAction(tenantID, userID, userName, env.ID, reqID, "deploy")
	}
}

func runSSHCommand(host string, port int, user, password, cmd string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", errors.New("SSH 主机地址不能为空")
	}
	if port <= 0 {
		port = 22
	}
	if user == "" {
		user = "root"
	}
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         15 * time.Second,
	}
	client, err := ssh.Dial("tcp", fmt.Sprintf("%s:%d", host, port), cfg)
	if err != nil {
		return "", fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer sess.Close()
	var buf bytes.Buffer
	sess.Stdout = &buf
	sess.Stderr = &buf
	if err := sess.Run(cmd); err != nil {
		return buf.String(), fmt.Errorf("远端命令执行失败: %w", err)
	}
	return buf.String(), nil
}

func callDeployWebhook(urlStr string, payload map[string]any) (string, error) {
	urlStr = strings.TrimSpace(urlStr)
	if urlStr == "" {
		return "", errors.New("Webhook URL 不能为空")
	}
	b, _ := json.Marshal(payload)
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Post(urlStr, "application/json", bytes.NewReader(b))
	if err != nil {
		return "", fmt.Errorf("调用 Webhook 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return string(body), fmt.Errorf("Webhook 返回 HTTP %d", resp.StatusCode)
	}
	return fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))), nil
}

// ==================== Item 7: Project Stack Templates ====================

type ProjectStackTemplate struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	TestStartCmd    string `json:"test_start_cmd"`
	TestStopCmd     string `json:"test_stop_cmd"`
	TestEnvURL      string `json:"test_env_url"`
	TestHealthURL   string `json:"test_health_url"`
	ConcurrencyMode string `json:"concurrency_mode"`
	CodingRules     string `json:"coding_rules"`
}

func ProjectStackTemplates() []ProjectStackTemplate {
	return []ProjectStackTemplate{
		{
			Key:             "python",
			Name:            "Python Web / API（FastAPI / Flask / Stdlib）",
			Description:     "适用于 Python 后端/全栈服务，默认 9000 端口后台启动并执行 unittest/pytest 自测",
			TestStartCmd:    `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 9000 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $proc=Start-Process -FilePath python -ArgumentList '-u','server.py','--host','0.0.0.0','--port','9000' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Started PID=' + $proc.Id)"`,
			TestStopCmd:     `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 9000 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force; Write-Host ('[OK] Stopped PID=' + ($p -join ','))} else {Write-Host '[INFO] Port 9000 not running'}"`,
			TestEnvURL:      "http://127.0.0.1:9000/",
			TestHealthURL:   "http://127.0.0.1:9000/",
			ConcurrencyMode: "serial",
			CodingRules:     "1. 遵循 PEP8 规范与模块化拆分；\n2. 每次改动必须补充/更新单元测试并执行 `python -m unittest -v` 或 `pytest` 确保 100% 通过；\n3. 避免在主线程阻塞或硬编码敏感密钥；\n4. 完成后通过 MCP `submit_test_report` 提交测试报告再调用 `update_requirement_progress(100)`。",
		},
		{
			Key:             "node_react",
			Name:            "Node.js / React / Vite 全栈项目",
			Description:     "适用于前端或 Node BFF 项目，默认 5173 端口后台运行并执行 npm run build / test 校验",
			TestStartCmd:    `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 5173 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c','npm run dev -- --host 0.0.0.0 --port 5173' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 3; Write-Host ('[OK] Vite PID=' + $proc.Id)"`,
			TestStopCmd:     `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 5173 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force; Write-Host ('[OK] Stopped PID=' + ($p -join ','))} else {Write-Host '[INFO] Port 5173 not running'}"`,
			TestEnvURL:      "http://127.0.0.1:5173/",
			TestHealthURL:   "http://127.0.0.1:5173/",
			ConcurrencyMode: "serial",
			CodingRules:     "1. 使用 TypeScript 严格类型校验，禁止新增未处理的 any；\n2. 修改后必须执行 `npm run build` 确保编译零报错；\n3. 组件保持职责单一，界面风格与现有设计体系一致；\n4. 完成后通过 MCP `submit_test_report` 提交构建与测试报告。",
		},
		{
			Key:             "go",
			Name:            "Go 后端微服务（Gin / Echo / Stdlib）",
			Description:     "适用于 Go 服务项目，自动识别 ./cmd/server 或根目录入口，默认 9000 端口后台编译运行并执行 go test ./...",
			TestStartCmd:    `chcp 65001 >nul && powershell -NoProfile -Command "$env:PORT='9000'; $p=Get-NetTCPConnection -LocalPort 9000 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; Set-Location '{{workdir}}'; $pkg='.'; if(Test-Path '.\cmd\server\main.go'){$pkg='./cmd/server'} elseif(Test-Path '.\cmd'){$m=Get-ChildItem '.\cmd' -Recurse -Filter main.go -ErrorAction SilentlyContinue | Select-Object -First 1; if($m){$pkg='./'+(Resolve-Path -Relative $m.DirectoryName).Replace('\','/').TrimStart('./')}}; Write-Host ('[BUILD] go build -o test_server.exe ' + $pkg); go build -o test_server.exe $pkg; if($LASTEXITCODE -ne 0){Write-Error '[ERR] go build failed'; exit $LASTEXITCODE}; $proc=Start-Process -FilePath '{{workdir}}\test_server.exe' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Go PID=' + $proc.Id + ' PORT=9000')"`,
			TestStopCmd:     `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 9000 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force; Write-Host ('[OK] Stopped PID=' + ($p -join ','))} else {Write-Host '[INFO] Port 9000 not running'}"`,
			TestEnvURL:      "http://127.0.0.1:9000/",
			TestHealthURL:   "http://127.0.0.1:9000/api/ping",
			ConcurrencyMode: "serial",
			CodingRules:     "1. 遵循 Go idiomatic 规范，所有 error 必须显式处理；\n2. 每次提交前必须执行 `go test ./...` 全部通过；\n3. 新增数据库字段需兼容 AutoMigrate 且不影响历史数据；\n4. 完成后调用 MCP `submit_test_report` 与 `update_requirement_progress(100)`。",
		},
		{
			Key:             "java",
			Name:            "Java Spring Boot 后端服务",
			Description:     "适用于 Maven/Gradle Spring Boot 项目，默认 8080 端口启动并执行 mvn test",
			TestStartCmd:    `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c','mvn spring-boot:run' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 5; Write-Host ('[OK] SpringBoot PID=' + $proc.Id)"`,
			TestStopCmd:     `chcp 65001 >nul && powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force; Write-Host ('[OK] Stopped PID=' + ($p -join ','))} else {Write-Host '[INFO] Port 8080 not running'}"`,
			TestEnvURL:      "http://127.0.0.1:8080/",
			TestHealthURL:   "http://127.0.0.1:8080/actuator/health",
			ConcurrencyMode: "serial",
			CodingRules:     "1. 严格分层（Controller / Service / Repository / DTO）；\n2. 变更后必须运行 `mvn test` 确保所有单测通过；\n3. 接口保持向后兼容，异常统一通过全局异常处理器返回；\n4. 完成后通过 MCP `submit_test_report` 上报结果。",
		},
	}
}
