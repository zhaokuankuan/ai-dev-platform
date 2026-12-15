package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/server/internal/model"
)

// ExecTarget describes the resolved execution node, local code root, and Git sync policy
// for a specific user/requirement on a project (Plan A distributed workspace with Plan B fallback).
type ExecTarget struct {
	AgentID           string
	Workdir           string
	FromUserWorkspace bool
	WorkspaceUserID   uint64
	AutoSyncGit       bool
	AutoPushGit       bool
}

func effectiveRepoRelativePath(repo *model.ProjectRepo) string {
	if repo == nil {
		return ""
	}
	if t := strings.Trim(strings.TrimSpace(repo.RelativePath), `/\`); t != "" {
		return t
	}
	wd := strings.TrimRight(strings.TrimSpace(repo.LocalWorkdir), `/\`)
	if wd != "" {
		idx := strings.LastIndexAny(wd, `/\`)
		if idx >= 0 && idx+1 < len(wd) {
			return wd[idx+1:]
		}
		return wd
	}
	if t := strings.TrimSpace(repo.Code); t != "" {
		return t
	}
	return strings.TrimSpace(repo.Name)
}

// ResolveRepoDirForTarget resolves a sub-repo's local path on the chosen execution node.
// For a developer's personal workspace, it joins their personal parent directory with the repo's relative path;
// otherwise it falls back to the repo's configured LocalWorkdir (preserving legacy/shared setups).
func ResolveRepoDirForTarget(target ExecTarget, repo *model.ProjectRepo) string {
	if repo == nil {
		return strings.TrimSpace(target.Workdir)
	}
	rel := effectiveRepoRelativePath(repo)
	if target.FromUserWorkspace && strings.TrimSpace(target.Workdir) != "" {
		if rel != "" {
			return joinRemotePath(target.Workdir, rel)
		}
		return strings.TrimSpace(target.Workdir)
	}
	if strings.TrimSpace(repo.LocalWorkdir) != "" {
		return strings.TrimSpace(repo.LocalWorkdir)
	}
	if strings.TrimSpace(target.Workdir) != "" && rel != "" {
		return joinRemotePath(target.Workdir, rel)
	}
	return strings.TrimSpace(target.Workdir)
}

// ResolveWorkspaceForUser picks the best (AgentID, LocalWorkdir, sync policy) for an operation:
//  1. Explicit preferAgentID -> match workspace bound to that agent (if any), else proj.LocalWorkdir
//  2. Requirement assigned developer's ProjectWorkspace -> Actor user's ProjectWorkspace
//  3. Project default PreferredAgentID + LocalWorkdir (Plan B / shared node fallback)
func (s *Service) ResolveWorkspaceForUser(tenantID, actorUserID uint64, proj *model.Project, req *model.Requirement, preferAgentID string) ExecTarget {
	target := ExecTarget{
		AutoSyncGit: proj != nil && strings.TrimSpace(proj.GitURL) != "",
	}
	if proj == nil {
		target.AgentID = strings.TrimSpace(preferAgentID)
		return target
	}

	preferAgentID = strings.TrimSpace(preferAgentID)
	if preferAgentID != "" {
		target.AgentID = preferAgentID
		target.Workdir = strings.TrimSpace(proj.LocalWorkdir)
		// If a personal workspace is mapped to this exact agent, adopt its local_workdir & sync flags
		var ws model.ProjectWorkspace
		if actorUserID > 0 && s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ? AND agent_id = ?", tenantID, proj.ID, actorUserID, preferAgentID).First(&ws).Error == nil {
			target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
			target.FromUserWorkspace = true
			target.WorkspaceUserID = ws.UserID
			target.AutoSyncGit = ws.AutoSyncGit
			target.AutoPushGit = ws.AutoPushGit
			return target
		}
		if s.db.Where("tenant_id = ? AND project_id = ? AND agent_id = ?", tenantID, proj.ID, preferAgentID).Order("updated_at DESC").First(&ws).Error == nil {
			target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
			target.FromUserWorkspace = true
			target.WorkspaceUserID = ws.UserID
			target.AutoSyncGit = ws.AutoSyncGit
			target.AutoPushGit = ws.AutoPushGit
		}
		return target
	}

	// Candidate user lookup order: requirement's developer first (when set), then current actor
	candUserIDs := make([]uint64, 0, 2)
	if req != nil && req.DeveloperID > 0 {
		candUserIDs = append(candUserIDs, req.DeveloperID)
	}
	if actorUserID > 0 && (len(candUserIDs) == 0 || candUserIDs[0] != actorUserID) {
		candUserIDs = append(candUserIDs, actorUserID)
	}
	for _, uid := range candUserIDs {
		var ws model.ProjectWorkspace
		if s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", tenantID, proj.ID, uid).First(&ws).Error == nil {
			if strings.TrimSpace(ws.AgentID) != "" && strings.TrimSpace(ws.LocalWorkdir) != "" {
				target.AgentID = strings.TrimSpace(ws.AgentID)
				target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
				target.FromUserWorkspace = true
				target.WorkspaceUserID = ws.UserID
				target.AutoSyncGit = ws.AutoSyncGit
				target.AutoPushGit = ws.AutoPushGit
				return target
			}
		}
	}

	// Fallback to project-level shared node / default workdir
	target.AgentID = strings.TrimSpace(proj.PreferredAgentID)
	target.Workdir = strings.TrimSpace(proj.LocalWorkdir)
	return target
}

// ResolveOnlineTargetForUser resolves the ExecTarget AND verifies an online Agent node is available.
func (s *Service) ResolveOnlineTargetForUser(tenantID, actorUserID uint64, proj *model.Project, req *model.Requirement, preferAgentID, preferSessName string) (ExecTarget, *model.TermSession, error) {
	target := s.ResolveWorkspaceForUser(tenantID, actorUserID, proj, req, preferAgentID)
	if target.FromUserWorkspace && target.AgentID != "" {
		agentID, sess, err := s.ResolveOnlineAgentForProject(tenantID, proj, target.AgentID, preferSessName)
		if err != nil {
			return target, nil, fmt.Errorf("个人工作区绑定节点不可用：%w", err)
		}
		target.AgentID = agentID
		return target, sess, nil
	}
	agentID, sess, err := s.ResolveOnlineAgentForProject(tenantID, proj, target.AgentID, preferSessName)
	if err != nil {
		return target, nil, err
	}
	target.AgentID = agentID
	return target, sess, nil
}

// SyncUserWorkspace clones or fetches/pulls remote Git repository(ies) into a developer's local workspace
// on their bound Agent node. Supports both single-repo projects and multi-repo parent directories.
func (s *Service) SyncUserWorkspace(tenantID, userID uint64, userName string, projectID uint64, overrideAgentID, overrideWorkdir string, autoPull bool, repoIDs []uint64) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	var savedWS model.ProjectWorkspace
	hasSavedWS := s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", tenantID, projectID, userID).First(&savedWS).Error == nil

	agentID := strings.TrimSpace(overrideAgentID)
	workdir := strings.TrimSpace(overrideWorkdir)
	if agentID == "" && hasSavedWS {
		agentID = strings.TrimSpace(savedWS.AgentID)
	}
	if workdir == "" && hasSavedWS {
		workdir = strings.TrimSpace(savedWS.LocalWorkdir)
	}
	if agentID == "" {
		agentID = strings.TrimSpace(proj.PreferredAgentID)
	}
	if workdir == "" {
		workdir = strings.TrimSpace(proj.LocalWorkdir)
	}
	if workdir == "" {
		return nil, errors.New("请先填写您的本机代码目录")
	}

	resolvedAgent, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, agentID, "")
	if err != nil || resolvedAgent == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法克隆或同步代码")
	}

	var repos []model.ProjectRepo
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).
		Order("group_name ASC, sort ASC, name ASC").Find(&repos).Error

	now := time.Now()
	// Multi-repo parent directory batch clone/sync
	if len(repos) > 0 || proj.RepoMode == "multi" {
		if len(repos) == 0 {
			return nil, errors.New("该项目为多仓库模式，尚未配置任何子仓库，请先在「治理与发布 → 多仓库」添加")
		}
		filterSet := map[uint64]bool{}
		for _, id := range repoIDs {
			filterSet[id] = true
		}
		targets := make([]model.ProjectRepo, 0, len(repos))
		for _, rp := range repos {
			if len(filterSet) == 0 || filterSet[rp.ID] {
				targets = append(targets, rp)
			}
		}

		type repoSyncItem struct {
			RepoID     uint64 `json:"repo_id"`
			RepoName   string `json:"repo_name"`
			RepoDir    string `json:"repo_dir"`
			Branch     string `json:"branch"`
			HeadCommit string `json:"head_commit"`
			Cloned     bool   `json:"cloned"`
			Pulled     bool   `json:"pulled"`
			Message    string `json:"message"`
			Error      string `json:"error,omitempty"`
		}

		results := make([]repoSyncItem, len(targets))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for idx, rp := range targets {
			wg.Add(1)
			go func(i int, r model.ProjectRepo) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				rel := effectiveRepoRelativePath(&r)
				targetDir := joinRemotePath(workdir, rel)
				item := repoSyncItem{
					RepoID:   r.ID,
					RepoName: r.Name,
					RepoDir:  targetDir,
					Branch:   r.DefaultBranch,
				}
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				raw, rpcErr := s.termHub.CallAgentRPC(ctx, resolvedAgent, "git_clone_or_sync", "", map[string]any{
					"repo_dir":       targetDir,
					"git_url":        r.GitURL,
					"default_branch": r.DefaultBranch,
					"auto_pull":      autoPull,
				})
				if rpcErr != nil {
					item.Error = rpcErr.Error()
					results[i] = item
					return
				}
				var out map[string]any
				if json.Unmarshal(raw, &out) == nil {
					item.Cloned, _ = out["cloned"].(bool)
					item.Pulled, _ = out["pulled"].(bool)
					if br, ok := out["branch"].(string); ok && br != "" {
						item.Branch = br
					}
					item.HeadCommit, _ = out["head_commit"].(string)
					item.Message, _ = out["message"].(string)
				}
				results[i] = item
			}(idx, rp)
		}
		wg.Wait()

		clonedCnt, syncedCnt, failedCnt := 0, 0, 0
		for _, r := range results {
			if r.Error != "" {
				failedCnt++
			} else if r.Cloned {
				clonedCnt++
			} else {
				syncedCnt++
			}
		}
		msg := fmt.Sprintf("多仓库同步完成：新克隆 %d 个，已同步 %d 个，失败 %d 个（共 %d 个）", clonedCnt, syncedCnt, failedCnt, len(results))
		if hasSavedWS {
			_ = s.db.Model(&savedWS).Updates(map[string]any{
				"last_synced_at": &now,
				"last_sync_msg":  msg,
			}).Error
		}
		return map[string]any{
			"multi_repo":   true,
			"agent_id":     resolvedAgent,
			"workdir":      workdir,
			"cloned_count": clonedCnt,
			"synced_count": syncedCnt,
			"failed_count": failedCnt,
			"results":      results,
			"message":      msg,
		}, nil
	}

	// Single-repo clone/sync
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, resolvedAgent, "git_clone_or_sync", "", map[string]any{
		"repo_dir":       workdir,
		"git_url":        proj.GitURL,
		"default_branch": proj.DefaultBranch,
		"auto_pull":      autoPull,
	})
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	out["multi_repo"] = false
	out["agent_id"] = resolvedAgent
	msg, _ := out["message"].(string)
	if hasSavedWS {
		_ = s.db.Model(&savedWS).Updates(map[string]any{
			"last_synced_at": &now,
			"last_sync_msg":  msg,
		}).Error
	}
	return out, nil
}
