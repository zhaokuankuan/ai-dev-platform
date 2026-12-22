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
// for a specific user/requirement on a project (Plan A distributed workspace with per-user node isolation).
type ExecTarget struct {
	AgentID           string
	Workdir           string
	FromUserWorkspace bool
	WorkspaceUserID   uint64
	OwnerUserID       uint64
	AllowAnyNode      bool
	AutoSyncGit       bool
	AutoPushGit       bool
}

// isUserSystemAdmin returns true if userID is a system admin (or 0 for internal system triggers).
func (s *Service) isUserSystemAdmin(tenantID, userID uint64) bool {
	if userID == 0 {
		return true
	}
	var u model.User
	if err := s.db.Select("id, role_id, is_seed_admin").Where("tenant_id = ? AND id = ?", tenantID, userID).First(&u).Error; err != nil {
		return false
	}
	if u.IsSeedAdmin {
		return true
	}
	if u.RoleID == 0 {
		return false
	}
	var r model.Role
	if err := s.db.Select("id, code").First(&r, u.RoleID).Error; err != nil {
		return false
	}
	return r.Code == "sys_admin"
}

// IsAgentOwnedBy checks whether agentID belongs to userID within tenantID.
func (s *Service) IsAgentOwnedBy(tenantID, userID uint64, agentID string) bool {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || userID == 0 {
		return false
	}
	var cnt int64
	_ = s.db.Model(&model.AgentNode{}).
		Where("tenant_id = ? AND agent_id = ? AND owner_id = ?", tenantID, agentID, userID).
		Count(&cnt).Error
	return cnt > 0
}

// pickEligibleAgentForUser selects an eligible AgentNode respecting per-user ownership isolation.
// Non-admin users can ONLY execute on their own enrolled terminals (supporting multiple terminals per user).
func (s *Service) pickEligibleAgentForUser(tenantID, userID uint64, allowAny bool, preferAgentID string) (*model.AgentNode, error) {
	preferAgentID = strings.TrimSpace(preferAgentID)
	if preferAgentID != "" {
		var node model.AgentNode
		if err := s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, preferAgentID).First(&node).Error; err != nil {
			return nil, errors.New("指定的执行节点不存在")
		}
		if !allowAny && userID > 0 && node.OwnerID != userID {
			return nil, errors.New("只能选择自己名下的执行节点，禁止使用他人的终端节点")
		}
		return &node, nil
	}

	var nodes []model.AgentNode
	q := s.db.Where("tenant_id = ? AND enabled = ? AND remote_only = ?", tenantID, true, false)
	if !allowAny && userID > 0 {
		q = q.Where("owner_id = ?", userID)
	}
	_ = q.Order("pty_count ASC, cpu_percent ASC, id ASC").Find(&nodes).Error

	if !allowAny && userID > 0 {
		// Regular user: strictly pick from their own 1..N terminals
		if len(nodes) == 0 {
			return nil, errors.New("您名下尚未接入可用的执行节点（工作流仅允许在您本人的终端执行），请先前往「执行节点」下载客户端并使用本人对接码上线")
		}
		// Pass 1: online & within concurrency/memory capacity
		for i := range nodes {
			n := &nodes[i]
			if s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
				if n.PTYCount < n.MaxConcurrency && (n.MemFreeGB == 0 || n.MemFreeGB >= n.MinFreeMemGB) {
					return n, nil
				}
			}
		}
		// Pass 2: any online node owned by user
		for i := range nodes {
			n := &nodes[i]
			if s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
				return n, nil
			}
		}
		return nil, errors.New("您名下的执行节点当前均处于离线状态，请先启动您的 aidev-agent 客户端（禁止调度至他人终端）")
	}

	// Admin / system call: prefer actor's own online terminals first, then any online tenant node
	if userID > 0 {
		for i := range nodes {
			n := &nodes[i]
			if n.OwnerID == userID && s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
				if n.PTYCount < n.MaxConcurrency && (n.MemFreeGB == 0 || n.MemFreeGB >= n.MinFreeMemGB) {
					return n, nil
				}
			}
		}
	}
	for i := range nodes {
		n := &nodes[i]
		if s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
			if n.PTYCount < n.MaxConcurrency && (n.MemFreeGB == 0 || n.MemFreeGB >= n.MinFreeMemGB) {
				return n, nil
			}
		}
	}
	for i := range nodes {
		n := &nodes[i]
		if s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID) {
			return n, nil
		}
	}
	if len(nodes) > 0 {
		return &nodes[0], nil
	}
	return nil, nil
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

// ResolveWorkspaceForUser picks the best (AgentID, LocalWorkdir, sync policy) for an operation,
// strictly honoring per-user node ownership isolation:
//  1. Effective actor user is actorUserID (or req.DeveloperID only for background triggers with actorUserID==0).
//  2. Non-admin users ONLY ever resolve to their own enrolled terminals (never another user's node or admin's node).
//  3. Explicit preferAgentID -> adopt actor's workspace dir (if any), else proj.LocalWorkdir; ownership verified by caller.
//  4. Actor's personal ProjectWorkspace (if bound to an owned node).
//  5. For non-admin without personal workspace: only keep proj.PreferredAgentID if actor owns it, else leave AgentID="" for own-node auto-pick.
//  6. For admin without personal workspace: fall back to proj.PreferredAgentID + proj.LocalWorkdir.
func (s *Service) ResolveWorkspaceForUser(tenantID, actorUserID uint64, proj *model.Project, req *model.Requirement, preferAgentID string) ExecTarget {
	effectiveUID := actorUserID
	if effectiveUID == 0 && req != nil && req.DeveloperID > 0 {
		effectiveUID = req.DeveloperID
	}
	isAdmin := s.isUserSystemAdmin(tenantID, effectiveUID)
	target := ExecTarget{
		OwnerUserID:  effectiveUID,
		AllowAnyNode: isAdmin,
		AutoSyncGit:  proj != nil && strings.TrimSpace(proj.GitURL) != "",
	}
	if proj == nil {
		target.AgentID = strings.TrimSpace(preferAgentID)
		return target
	}

	preferAgentID = strings.TrimSpace(preferAgentID)
	if preferAgentID != "" {
		target.AgentID = preferAgentID
		target.Workdir = strings.TrimSpace(proj.LocalWorkdir)
		// If actor has a personal workspace mapped to this agent (or this project), adopt its local_workdir & sync flags
		var ws model.ProjectWorkspace
		if effectiveUID > 0 && s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ? AND agent_id = ?", tenantID, proj.ID, effectiveUID, preferAgentID).First(&ws).Error == nil {
			target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
			target.FromUserWorkspace = true
			target.WorkspaceUserID = ws.UserID
			target.AutoSyncGit = ws.AutoSyncGit
			target.AutoPushGit = ws.AutoPushGit
			return target
		}
		if effectiveUID > 0 && s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", tenantID, proj.ID, effectiveUID).First(&ws).Error == nil && strings.TrimSpace(ws.LocalWorkdir) != "" {
			target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
			target.FromUserWorkspace = true
			target.WorkspaceUserID = ws.UserID
			target.AutoSyncGit = ws.AutoSyncGit
			target.AutoPushGit = ws.AutoPushGit
			return target
		}
		if isAdmin && s.db.Where("tenant_id = ? AND project_id = ? AND agent_id = ?", tenantID, proj.ID, preferAgentID).Order("updated_at DESC").First(&ws).Error == nil {
			target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
			target.FromUserWorkspace = true
			target.WorkspaceUserID = ws.UserID
			target.AutoSyncGit = ws.AutoSyncGit
			target.AutoPushGit = ws.AutoPushGit
		}
		return target
	}

	// Look up effective user's own personal workspace first
	if effectiveUID > 0 {
		var ws model.ProjectWorkspace
		if s.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", tenantID, proj.ID, effectiveUID).First(&ws).Error == nil {
			if strings.TrimSpace(ws.LocalWorkdir) != "" {
				target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
				target.FromUserWorkspace = true
				target.WorkspaceUserID = ws.UserID
				target.AutoSyncGit = ws.AutoSyncGit
				target.AutoPushGit = ws.AutoPushGit
			}
			wsAgent := strings.TrimSpace(ws.AgentID)
			if wsAgent != "" && (isAdmin || s.IsAgentOwnedBy(tenantID, effectiveUID, wsAgent)) {
				target.AgentID = wsAgent
				return target
			}
			if target.FromUserWorkspace {
				// Personal workdir exists, leave AgentID empty so own-node selector picks user's own terminal
				return target
			}
		}
	}

	target.Workdir = strings.TrimSpace(proj.LocalWorkdir)
	pref := strings.TrimSpace(proj.PreferredAgentID)
	// 若项目绑定的是公共共享测试专用节点（is_shared / remote_only），AI 编码开发不落到该测试机，仍走开发者本机在线节点
	if pref != "" && !s.isSharedTestOnlyNode(tenantID, pref) {
		if isAdmin {
			target.AgentID = pref
		} else if s.IsAgentOwnedBy(tenantID, effectiveUID, pref) {
			target.AgentID = pref
		}
	}
	return target
}

// isSharedTestOnlyNode 判断节点是否为团队共享测试专用机（is_shared 或 remote_only），
// 此类节点专用于共享测试部署，不应被 AI 编码工作流自动占用。
func (s *Service) isSharedTestOnlyNode(tenantID uint64, agentID string) bool {
	agentID = strings.TrimSpace(agentID)
	if s == nil || s.db == nil || agentID == "" {
		return false
	}
	var node model.AgentNode
	if s.db.Select("is_shared, remote_only").Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).First(&node).Error != nil {
		return false
	}
	return node.IsShared || node.RemoteOnly
}

func looksLikeWindowsDrivePath(p string) bool {
	p = strings.TrimSpace(p)
	return len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':'
}

// resolveTestWorkdirForAgent 解析共享测试机/指定节点上的测试部署目录：
// 1) 优先使用项目显式配置的 TestWorkdir；
// 2) 其次反查 project_workspaces 中该节点绑定的专属目录；
// 3) 若目标节点是 Linux/macOS 且项目默认目录为空或为 Windows 盘符路径，自动分配隔离测试目录避免跨系统路径冲突；
// 4) 兜底回退项目 LocalWorkdir。
func (s *Service) resolveTestWorkdirForAgent(tenantID uint64, proj *model.Project, agentID string) string {
	if proj == nil {
		return ""
	}
	if tw := strings.TrimSpace(proj.TestWorkdir); tw != "" {
		return tw
	}
	fallback := strings.TrimSpace(proj.LocalWorkdir)
	agentID = strings.TrimSpace(agentID)
	if s != nil && s.db != nil && agentID != "" {
		var ws model.ProjectWorkspace
		if s.db.Where("tenant_id = ? AND project_id = ? AND agent_id = ?", tenantID, proj.ID, agentID).
			Order("updated_at DESC").First(&ws).Error == nil && strings.TrimSpace(ws.LocalWorkdir) != "" {
			return strings.TrimSpace(ws.LocalWorkdir)
		}
		agentOS := strings.ToLower(strings.TrimSpace(s.lookupAgentOS(tenantID, agentID)))
		if isUnixAgentOS(agentOS) && (fallback == "" || looksLikeWindowsDrivePath(fallback)) {
			slug := sanitizeDirSlug(proj.Code)
			if slug == "" {
				slug = fmt.Sprintf("p%d", proj.ID)
			} else {
				slug = fmt.Sprintf("p%d-%s", proj.ID, slug)
			}
			if agentOS == "darwin" || agentOS == "macos" {
				return "/tmp/aidev-test-workspaces/" + slug
			}
			return "/opt/ai-dev-platform/test-workspaces/" + slug
		}
	}
	return fallback
}

func sanitizeDirSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else if c == ' ' || c == '/' || c == '\\' {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-_")
	if len(res) > 36 {
		res = res[:36]
	}
	return res
}

// resolveWorkdirForAgent 按指定执行节点反查其已绑定的项目工作区目录，
// 当项目配置了固定测试/执行节点时优先使用该节点专属目录，避免跨机器误用全局默认目录。
func (s *Service) resolveWorkdirForAgent(tenantID uint64, proj *model.Project, agentID string) string {
	return s.resolveTestWorkdirForAgent(tenantID, proj, agentID)
}

// applyNodeWorkspaceFallback 在管理员自动选定执行节点后，按目标节点反查其已绑定的项目工作区目录，
// 避免将项目全局默认目录（可能属于另一台机器）误下发到已配置个人目录的执行节点。
func (s *Service) applyNodeWorkspaceFallback(tenantID uint64, proj *model.Project, target *ExecTarget) {
	if s == nil || s.db == nil || proj == nil || target == nil {
		return
	}
	agentID := strings.TrimSpace(target.AgentID)
	if target.FromUserWorkspace || !target.AllowAnyNode || agentID == "" {
		return
	}
	var ws model.ProjectWorkspace
	if s.db.Where("tenant_id = ? AND project_id = ? AND agent_id = ?", tenantID, proj.ID, agentID).
		Order("updated_at DESC").First(&ws).Error == nil && strings.TrimSpace(ws.LocalWorkdir) != "" {
		target.Workdir = strings.TrimSpace(ws.LocalWorkdir)
		target.FromUserWorkspace = true
		target.WorkspaceUserID = ws.UserID
		target.AutoSyncGit = ws.AutoSyncGit
		target.AutoPushGit = ws.AutoPushGit
	}
}

// ResolveOnlineTargetForUser resolves the ExecTarget AND verifies an online, owner-authorized Agent node is available.
func (s *Service) ResolveOnlineTargetForUser(tenantID, actorUserID uint64, proj *model.Project, req *model.Requirement, preferAgentID, preferSessName string) (ExecTarget, *model.TermSession, error) {
	target := s.ResolveWorkspaceForUser(tenantID, actorUserID, proj, req, preferAgentID)
	if s.termHub == nil {
		return target, nil, errors.New("终端调度中心未初始化")
	}

	// Enforce ownership whenever a specific agent_id is targeted by a non-admin
	if target.AgentID != "" {
		if !target.AllowAnyNode && target.OwnerUserID > 0 && !s.IsAgentOwnedBy(tenantID, target.OwnerUserID, target.AgentID) {
			return target, nil, errors.New("只能使用自己名下的执行节点，禁止访问或调度至他人终端")
		}
		agentID, sess, err := s.ResolveOnlineAgentForProject(tenantID, proj, target.AgentID, preferSessName)
		if err != nil {
			if target.FromUserWorkspace {
				return target, nil, fmt.Errorf("个人工作区绑定节点不可用：%w", err)
			}
			return target, nil, err
		}
		target.AgentID = agentID
		s.applyNodeWorkspaceFallback(tenantID, proj, &target)
		return target, sess, nil
	}

	// Auto-pick strictly within user's own online terminals (for non-admin) or any online terminal (for admin)
	node, err := s.pickEligibleAgentForUser(tenantID, target.OwnerUserID, target.AllowAnyNode, "")
	if err != nil {
		return target, nil, err
	}
	if node == nil || !s.termHub.IsAgentOnline(node.AgentID) {
		if !target.AllowAnyNode && target.OwnerUserID > 0 {
			return target, nil, errors.New("您名下当前无在线执行节点，请先启动您的 aidev-agent 客户端")
		}
		return target, nil, errors.New("当前无在线执行节点")
	}
	target.AgentID = node.AgentID
	s.applyNodeWorkspaceFallback(tenantID, proj, &target)
	var existingSess *model.TermSession
	if strings.TrimSpace(preferSessName) != "" {
		var es model.TermSession
		if s.db.Where("tenant_id = ? AND agent_id = ? AND name = ?", tenantID, node.AgentID, strings.TrimSpace(preferSessName)).Order("id DESC").First(&es).Error == nil {
			existingSess = &es
		}
	}
	return target, existingSess, nil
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

	isAdmin := s.isUserSystemAdmin(tenantID, userID)
	agentID := strings.TrimSpace(overrideAgentID)
	workdir := strings.TrimSpace(overrideWorkdir)
	if agentID == "" && hasSavedWS {
		agentID = strings.TrimSpace(savedWS.AgentID)
	}
	if workdir == "" && hasSavedWS {
		workdir = strings.TrimSpace(savedWS.LocalWorkdir)
	}
	if agentID == "" && isAdmin {
		agentID = strings.TrimSpace(proj.PreferredAgentID)
	}
	if workdir == "" {
		workdir = strings.TrimSpace(proj.LocalWorkdir)
	}
	if workdir == "" {
		return nil, errors.New("请先填写您的本机代码目录")
	}

	var resolvedAgent string
	if agentID != "" {
		if !isAdmin && !s.IsAgentOwnedBy(tenantID, userID, agentID) {
			return nil, errors.New("只能同步代码到自己名下的执行节点，禁止操作他人终端")
		}
		aid, _, err := s.ResolveOnlineAgentForProject(tenantID, &proj, agentID, "")
		if err != nil || aid == "" {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("当前无在线执行节点，无法克隆或同步代码")
		}
		resolvedAgent = aid
	} else {
		node, err := s.pickEligibleAgentForUser(tenantID, userID, isAdmin, "")
		if err != nil {
			return nil, err
		}
		if node == nil || s.termHub == nil || !s.termHub.IsAgentOnline(node.AgentID) {
			return nil, errors.New("您名下当前无在线执行节点，无法克隆或同步代码")
		}
		resolvedAgent = node.AgentID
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
				syncPayload := map[string]any{
					"repo_dir":       targetDir,
					"git_url":        r.GitURL,
					"default_branch": r.DefaultBranch,
					"auto_pull":      autoPull,
				}
				credID := r.GitCredentialID
				if credID == 0 {
					credID = proj.GitCredentialID
				}
				if authPayload := s.ResolveGitAuth(tenantID, credID, r.GitURL); authPayload != nil {
					syncPayload["git_auth"] = authPayload
				}
				raw, rpcErr := s.termHub.CallAgentRPC(ctx, resolvedAgent, "git_clone_or_sync", "", syncPayload)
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
	singlePayload := map[string]any{
		"repo_dir":       workdir,
		"git_url":        proj.GitURL,
		"default_branch": proj.DefaultBranch,
		"auto_pull":      autoPull,
	}
	if authPayload := s.ResolveGitAuth(tenantID, proj.GitCredentialID, proj.GitURL); authPayload != nil {
		singlePayload["git_auth"] = authPayload
	}
	raw, err := s.termHub.CallAgentRPC(ctx, resolvedAgent, "git_clone_or_sync", "", singlePayload)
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
