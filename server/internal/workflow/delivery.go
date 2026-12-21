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
	"ai-dev-platform/server/internal/project"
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
	if err != nil && strings.TrimSpace(mergeTo) != "" && isAutoResolvableMergeErr(err) {
		return s.AutoMergeWithConflictResolution(
			tenantID, userID, userName, &proj, reqPtr,
			target.AgentID, target.Workdir, wtDir, wtBranch, mergeTo, message, effectivePush,
		)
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
	// When a separate shared test node is configured alongside a remote Git repo, always push merged commits
	// to origin so the shared test node pulls the latest code cleanly on restart.
	shouldPush := target.AutoPushGit && strings.TrimSpace(proj.GitURL) != ""
	if !shouldPush && strings.TrimSpace(proj.GitURL) != "" &&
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
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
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
	return s.CheckTestEnvHealthForUser(tenantID, 0, projectID, reqID)
}

func (s *Service) CheckTestEnvHealthForUser(tenantID, userID, projectID, reqID uint64) (map[string]any, error) {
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
	var reqPtr *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&r).Error == nil {
			reqPtr = &r
		}
	}
	probeWorkdir := strings.TrimSpace(proj.LocalWorkdir)
	var agentID string
	var err error
	if strings.TrimSpace(proj.PreferredAgentID) != "" {
		agentID, _, err = s.ResolveOnlineAgentForProject(tenantID, &proj, "", proj.TestSessionName)
		if err == nil && agentID != "" {
			probeWorkdir = s.resolveWorkdirForAgent(tenantID, &proj, agentID)
		}
	} else if userID > 0 || reqPtr != nil {
		var target ExecTarget
		target, _, err = s.ResolveOnlineTargetForUser(tenantID, userID, &proj, reqPtr, "", proj.TestSessionName)
		agentID = target.AgentID
		if strings.TrimSpace(target.Workdir) != "" {
			probeWorkdir = strings.TrimSpace(target.Workdir)
		}
	} else {
		agentID, _, err = s.ResolveOnlineAgentForProject(tenantID, &proj, "", proj.TestSessionName)
		if err == nil && agentID != "" {
			probeWorkdir = s.resolveWorkdirForAgent(tenantID, &proj, agentID)
		}
	}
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
		"workdir":     probeWorkdir,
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

func (s *Service) probeTestEnvAsync(tenantID, userID, projectID, reqID uint64) {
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
		res, err := s.CheckTestEnvHealthForUser(tenantID, userID, projectID, logReqID)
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
	var reqPtr *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&r).Error == nil {
			reqPtr = &r
		}
	}
	var agentID string
	var existingSess *model.TermSession
	var err error
	testWorkdir := strings.TrimSpace(proj.LocalWorkdir)
	if strings.TrimSpace(proj.PreferredAgentID) != "" {
		agentID, existingSess, err = s.ResolveOnlineAgentForProject(tenantID, &proj, "", sessName)
		if err == nil && agentID != "" {
			testWorkdir = s.resolveWorkdirForAgent(tenantID, &proj, agentID)
		}
	} else {
		var target ExecTarget
		target, existingSess, err = s.ResolveOnlineTargetForUser(tenantID, userID, &proj, reqPtr, "", sessName)
		agentID = target.AgentID
		if strings.TrimSpace(target.Workdir) != "" {
			testWorkdir = strings.TrimSpace(target.Workdir)
		}
	}
	if err != nil || agentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法停止测试环境")
	}
	if existingSess == nil || existingSess.Status != "active" {
		if _, err := s.termHub.EnsureSession(tenantID, userID, proj.ID, 0, agentID, sessName, testWorkdir, "", nil); err != nil {
			return nil, err
		}
		time.Sleep(350 * time.Millisecond)
	}
	s.termHub.AppendOutput(tenantID, agentID, sessName, "\r\n[AI自动化开发平台] 执行停止测试环境命令\r\n")
	cmd = ResolveTestCmdForAgent("stop", cmd, s.lookupAgentOS(tenantID, agentID), testWorkdir, proj.TestEnvURL, proj.TestHealthURL)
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
		limit = DefaultParallelMaxConcurrentRuns
	}
	return mode, limit
}

// DispatchNextQueued starts eligible queued workflow runs for projectID whenever per-node slots become free.
func (s *Service) DispatchNextQueued(tenantID, projectID uint64) {
	if projectID == 0 {
		return
	}
	s.cleanupOrphanedActiveRuns(tenantID, projectID)
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return
	}
	concMode, limit := s.projectConcurrencyLimit(&proj)

	var activeRuns []model.WorkflowRun
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND status IN ?", tenantID, projectID, []int{model.WfRunStarting, model.WfRunRunning}).
		Find(&activeRuns).Error

	var queuedList []model.WorkflowRun
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND status = ?", tenantID, projectID, model.WfRunPending).
		Order("id ASC").Find(&queuedList).Error; err != nil || len(queuedList) == 0 {
		return
	}

	// Track active runs per node (empty agent_id counts as shared/unknown node)
	activeForNode := func(targetAgent string) []model.WorkflowRun {
		ta := strings.TrimSpace(targetAgent)
		out := make([]model.WorkflowRun, 0, len(activeRuns))
		for _, act := range activeRuns {
			aa := strings.TrimSpace(act.AgentID)
			if ta != "" && aa != "" && aa != ta {
				continue
			}
			out = append(out, act)
		}
		return out
	}

	for i := range queuedList {
		q := queuedList[i]
		var qReq model.Requirement
		if err := s.db.Select("id, status, developer_id, repo_ids_json").Where("tenant_id = ? AND id = ?", tenantID, q.RequirementID).First(&qReq).Error; err != nil ||
			(qReq.Status != model.ReqStatusDevPending && qReq.Status != model.ReqStatusInDev) {
			nowSkip := time.Now()
			_ = s.db.Model(&q).Updates(map[string]any{
				"status":       model.WfRunReset,
				"block_reason": "需求状态已变更或已删除，自动移出等待队列",
				"ended_at":     &nowSkip,
			}).Error
			continue
		}
		if len(s.GetUnmetPrereqs(q.RequirementID)) > 0 {
			continue
		}

		targetAgent := strings.TrimSpace(q.AgentID)
		if targetAgent == "" && qReq.DeveloperID > 0 {
			target := s.ResolveWorkspaceForUser(tenantID, qReq.DeveloperID, &proj, &qReq, "")
			targetAgent = strings.TrimSpace(target.AgentID)
		}

		nodeActive := activeForNode(targetAgent)
		blocked := false
		qRepoIDs := ParseRepoIDs(qReq.RepoIDsJSON)
		if proj.RepoMode == "multi" && len(qRepoIDs) > 0 && concMode == "serial" {
			qSet := map[uint64]bool{}
			for _, rid := range qRepoIDs {
				qSet[rid] = true
			}
			for _, act := range nodeActive {
				actIDs := ParseRepoIDs(act.RepoIDsJSON)
				if len(actIDs) == 0 {
					blocked = true
					break
				}
				for _, aid := range actIDs {
					if qSet[aid] {
						blocked = true
						break
					}
				}
				if blocked {
					break
				}
			}
		} else if len(nodeActive) >= limit {
			blocked = true
		}
		if blocked {
			continue
		}

		// Mark this queued placeholder as superseded and start a fresh active run for that requirement
		now := time.Now()
		_ = s.db.Model(&q).Updates(map[string]any{
			"status":       model.WfRunReset,
			"block_reason": "排队轮到执行，已自动出队启动",
			"ended_at":     &now,
		}).Error

		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: q.RequirementID,
			ProjectID:     projectID,
			Action:        "workflow_dequeued",
			Note:          fmt.Sprintf("并发槽位已释放且前置依赖已满足，需求 #%d 自动出队启动工作流", q.RequirementID),
			CreatedByName: "并发调度器",
			CreatedAt:     now,
		}).Error

		newRun, _, err := s.StartRun(tenantID, qReq.DeveloperID, "并发调度器", q.RequirementID, q.WorkflowID, targetAgent, q.LaneNo)
		if err == nil && newRun != nil && (newRun.Status == model.WfRunStarting || newRun.Status == model.WfRunRunning) {
			activeRuns = append(activeRuns, *newRun)
		}
	}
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

type ProjectStackTemplate = project.StackTemplate

func ProjectStackTemplates() []ProjectStackTemplate {
	return project.BuildStackTemplates(9000, 5173)
}
