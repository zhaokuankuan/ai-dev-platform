package project

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type WorkspaceView struct {
	ID           uint64     `json:"id"`
	ProjectID    uint64     `json:"project_id"`
	UserID       uint64     `json:"user_id"`
	Username     string     `json:"username"`
	Nickname     string     `json:"nickname"`
	AgentID      string     `json:"agent_id"`
	AgentName    string     `json:"agent_name"`
	AgentOS      string     `json:"agent_os"`
	AgentOnline  bool       `json:"agent_online"`
	LocalWorkdir string     `json:"local_workdir"`
	AutoSyncGit  bool       `json:"auto_sync_git"`
	AutoPushGit  bool       `json:"auto_push_git"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	LastSyncMsg  string     `json:"last_sync_msg"`
	IsMine       bool       `json:"is_mine"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (h *Handler) canAccessProjectWorkspaces(p *auth.Principal, pid uint64) bool {
	if p.IsSystemAdmin || p.HasGlobalPerm(auth.PermProjectEditAll) {
		return true
	}
	_, isMember, _ := h.authSvc.EffectiveProjectPerms(p, pid)
	return isMember
}

func (h *Handler) ListWorkspaces(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.canAccessProjectWorkspaces(p, pid) {
		httpx.Forbidden(c, "无权访问该项目工作区")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}

	var wsList []model.ProjectWorkspace
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("updated_at DESC, id ASC").Find(&wsList).Error

	var users []model.User
	_ = h.db.Select("id, username, nickname").Where("tenant_id = ?", p.User.TenantID).Find(&users).Error
	userMap := make(map[uint64]model.User, len(users))
	for _, u := range users {
		userMap[u.ID] = u
	}

	var nodes []model.AgentNode
	nodeQ := h.db.Where("tenant_id = ? AND enabled = ?", p.User.TenantID, true)
	_ = nodeQ.Order("id ASC").Find(&nodes).Error
	nodeMap := make(map[string]model.AgentNode, len(nodes))
	type agentOpt struct {
		AgentID       string `json:"agent_id"`
		Name          string `json:"name"`
		Hostname      string `json:"hostname"`
		OS            string `json:"os"`
		OwnerID       uint64 `json:"owner_id"`
		OwnerUsername string `json:"owner_username"`
		OwnerNickname string `json:"owner_nickname"`
		IsMine        bool   `json:"is_mine"`
		Online        bool   `json:"online"`
	}
	availAgents := make([]agentOpt, 0, len(nodes))
	for _, n := range nodes {
		nodeMap[n.AgentID] = n
		// Regular users can ONLY see/pick their own enrolled terminals (1..N); admin sees all.
		if !p.IsSystemAdmin && n.OwnerID != p.User.ID {
			continue
		}
		online := n.Online
		if h.IsAgentOnline != nil {
			online = h.IsAgentOnline(n.AgentID)
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = strings.TrimSpace(n.Hostname)
		}
		if name == "" {
			name = n.AgentID
		}
		ownerU := userMap[n.OwnerID]
		availAgents = append(availAgents, agentOpt{
			AgentID:       n.AgentID,
			Name:          name,
			Hostname:      n.Hostname,
			OS:            n.OS,
			OwnerID:       n.OwnerID,
			OwnerUsername: ownerU.Username,
			OwnerNickname: ownerU.Nickname,
			IsMine:        n.OwnerID == p.User.ID,
			Online:        online,
		})
	}
	sort.SliceStable(availAgents, func(i, j int) bool {
		if availAgents[i].IsMine != availAgents[j].IsMine {
			return availAgents[i].IsMine
		}
		if availAgents[i].Online != availAgents[j].Online {
			return availAgents[i].Online
		}
		return availAgents[i].Name < availAgents[j].Name
	})

	views := make([]WorkspaceView, 0, len(wsList))
	var mine *WorkspaceView
	for _, w := range wsList {
		u := userMap[w.UserID]
		nd, hasNode := nodeMap[w.AgentID]
		aName := w.AgentID
		aOS := ""
		aOnline := false
		if hasNode {
			if strings.TrimSpace(nd.Name) != "" {
				aName = nd.Name
			} else if strings.TrimSpace(nd.Hostname) != "" {
				aName = nd.Hostname
			}
			aOS = nd.OS
			aOnline = nd.Online
		}
		if h.IsAgentOnline != nil && w.AgentID != "" {
			aOnline = h.IsAgentOnline(w.AgentID)
		}
		v := WorkspaceView{
			ID:           w.ID,
			ProjectID:    w.ProjectID,
			UserID:       w.UserID,
			Username:     u.Username,
			Nickname:     u.Nickname,
			AgentID:      w.AgentID,
			AgentName:    aName,
			AgentOS:      aOS,
			AgentOnline:  aOnline,
			LocalWorkdir: w.LocalWorkdir,
			AutoSyncGit:  w.AutoSyncGit,
			AutoPushGit:  w.AutoPushGit,
			LastSyncedAt: w.LastSyncedAt,
			LastSyncMsg:  w.LastSyncMsg,
			IsMine:       w.UserID == p.User.ID,
			UpdatedAt:    w.UpdatedAt,
		}
		views = append(views, v)
		if w.UserID == p.User.ID {
			cp := v
			mine = &cp
		}
	}

	var repos []model.ProjectRepo
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", p.User.TenantID, pid, true).
		Order("group_name ASC, sort ASC, name ASC").Find(&repos).Error
	for i := range repos {
		if strings.TrimSpace(repos[i].RelativePath) == "" {
			repos[i].RelativePath = inferRepoRelativePath("", repos[i].LocalWorkdir, repos[i].Code, repos[i].Name)
		}
	}

	repoMode := normalizeRepoMode(proj.RepoMode, len(repos))
	httpx.OK(c, gin.H{
		"project_id":       proj.ID,
		"project_name":     proj.Name,
		"repo_mode":        repoMode,
		"source_mode":      normalizeSourceMode(proj.SourceMode, repoMode, proj.GitURL, int64(len(repos))),
		"git_url":          proj.GitURL,
		"default_branch":   proj.DefaultBranch,
		"default_agent_id": proj.PreferredAgentID,
		"default_workdir":  proj.LocalWorkdir,
		"my_workspace":     mine,
		"workspaces":       views,
		"available_agents": availAgents,
		"repos":            repos,
		"repo_count":       len(repos),
	})
}

func (h *Handler) UpsertMyWorkspace(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.canAccessProjectWorkspaces(p, pid) {
		httpx.Forbidden(c, "无权配置该项目工作区（请先加入项目）")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var req struct {
		AgentID      string `json:"agent_id"`
		LocalWorkdir string `json:"local_workdir"`
		AutoSyncGit  *bool  `json:"auto_sync_git"`
		AutoPushGit  *bool  `json:"auto_push_git"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	agentID := strings.TrimSpace(req.AgentID)
	workdir := strings.TrimSpace(req.LocalWorkdir)
	if agentID == "" {
		httpx.BadRequest(c, "请选择执行节点")
		return
	}
	if workdir == "" {
		httpx.BadRequest(c, "请填写本机代码目录路径")
		return
	}
	var node model.AgentNode
	if err := h.db.Where("tenant_id = ? AND agent_id = ?", p.User.TenantID, agentID).First(&node).Error; err != nil {
		httpx.BadRequest(c, "所选执行节点不存在")
		return
	}
	if !p.IsSystemAdmin && node.OwnerID != p.User.ID {
		httpx.Forbidden(c, "只能绑定自己名下的执行节点，不可选择他人的终端")
		return
	}

	autoSync := true
	if req.AutoSyncGit != nil {
		autoSync = *req.AutoSyncGit
	}
	autoPush := false
	if req.AutoPushGit != nil {
		autoPush = *req.AutoPushGit
	}

	var ws model.ProjectWorkspace
	err := h.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, pid, p.User.ID).First(&ws).Error
	if err == gorm.ErrRecordNotFound {
		ws = model.ProjectWorkspace{
			TenantID:     p.User.TenantID,
			ProjectID:    pid,
			UserID:       p.User.ID,
			AgentID:      agentID,
			LocalWorkdir: workdir,
			AutoSyncGit:  autoSync,
			AutoPushGit:  autoPush,
		}
		if err := h.db.Create(&ws).Error; err != nil {
			httpx.InternalError(c, "保存个人工作区失败")
			return
		}
	} else if err != nil {
		httpx.InternalError(c, "查询工作区失败")
		return
	} else {
		ws.AgentID = agentID
		ws.LocalWorkdir = workdir
		ws.AutoSyncGit = autoSync
		ws.AutoPushGit = autoPush
		if err := h.db.Save(&ws).Error; err != nil {
			httpx.InternalError(c, "更新个人工作区失败")
			return
		}
	}

	h.audit.Record(c, "项目管理", "绑定个人工作区", fmt.Sprintf("用户 %s 为项目「%s」绑定节点 %s · 目录 %s", p.User.Nickname, proj.Name, agentID, workdir), "")
	httpx.OK(c, ws)
}

func (h *Handler) DeleteMyWorkspace(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.canAccessProjectWorkspaces(p, pid) {
		httpx.Forbidden(c, "无权操作该项目工作区")
		return
	}
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND user_id = ?", p.User.TenantID, pid, p.User.ID).Delete(&model.ProjectWorkspace{}).Error
	h.audit.Record(c, "项目管理", "解绑个人工作区", fmt.Sprintf("用户 %s 清除项目 #%d 个人工作区绑定", p.User.Nickname, pid), "")
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) SyncMyWorkspace(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.canAccessProjectWorkspaces(p, pid) {
		httpx.Forbidden(c, "无权同步该项目工作区")
		return
	}
	if h.OnSyncWorkspace == nil {
		httpx.BadRequest(c, "工作区代码同步服务未就绪")
		return
	}
	var body struct {
		AgentID      string   `json:"agent_id"`
		LocalWorkdir string   `json:"local_workdir"`
		AutoPull     *bool    `json:"auto_pull"`
		RepoIDs      []uint64 `json:"repo_ids"`
	}
	_ = c.ShouldBindJSON(&body)
	autoPull := true
	if body.AutoPull != nil {
		autoPull = *body.AutoPull
	}
	res, err := h.OnSyncWorkspace(p.User.TenantID, p.User.ID, p.User.Nickname, pid, strings.TrimSpace(body.AgentID), strings.TrimSpace(body.LocalWorkdir), autoPull, body.RepoIDs)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	h.audit.Record(c, "项目管理", "同步工作区代码", fmt.Sprintf("项目 #%d 同步/克隆本地代码完成：%v", pid, res["message"]), "")
	httpx.OK(c, res)
}
