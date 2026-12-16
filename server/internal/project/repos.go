package project

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

type ScannedRepoInfo struct {
	Name            string `json:"name"`
	Code            string `json:"code"`
	GroupName       string `json:"group_name"`
	RoleTag         string `json:"role_tag"`
	GitURL          string `json:"git_url"`
	DefaultBranch   string `json:"default_branch"`
	RelativePath    string `json:"relative_path"`
	LocalWorkdir    string `json:"local_workdir"`
	TechStack       string `json:"tech_stack"`
	HasClaudeMD     bool   `json:"has_claude_md"`
	HasTools        bool   `json:"has_tools"`
	AlreadyImported bool   `json:"already_imported"`
}

type ParentDirScanMeta struct {
	ParentExists    bool              `json:"parent_exists"`
	ParentIsGitRepo bool              `json:"parent_is_git_repo"`
	Items           []ScannedRepoInfo `json:"items"`
	AgentID         string            `json:"agent_id"`
}

func isOfflineAgentErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "无在线执行节点") || strings.Contains(msg, "终端调度中心未初始化")
}

func buildMultiLocalValidationMsg(parentDir string, meta *ParentDirScanMeta) string {
	dir := strings.TrimSpace(parentDir)
	if meta == nil {
		return fmt.Sprintf("目录「%s」下未发现任何带 .git 的子仓库（多仓模式要求第一层子文件夹内包含独立 .git，如 backend/.git、frontend/.git）", dir)
	}
	if !meta.ParentExists {
		return fmt.Sprintf("目录「%s」在执行节点上不存在，请先创建父目录并放入独立 .git 子仓库，或改选「单代码仓库」/「远端 Git 托管」", dir)
	}
	if meta.ParentIsGitRepo {
		return fmt.Sprintf("检测到目录「%s」本身是一个单 Git 仓库（目录下无独立 .git 子仓库），请切换为「单代码仓库」模式；若确需多独立仓库，请按「父目录/子仓/.git」结构放置各子仓", dir)
	}
	return fmt.Sprintf("目录「%s」下未发现任何带 .git 的独立子仓库（多仓模式要求第一层子文件夹内包含独立 .git，如 backend/.git、frontend/.git），请先初始化子仓或改用「单代码仓库」", dir)
}

func (h *Handler) scanParentDirMeta(tenantID, projectID uint64, parentDir, preferredAgentID string) (*ParentDirScanMeta, error) {
	if h.OnScanParentDirMeta != nil {
		return h.OnScanParentDirMeta(tenantID, projectID, parentDir, preferredAgentID)
	}
	if h.OnScanParentRepos != nil {
		items, agentID, err := h.OnScanParentRepos(tenantID, projectID, parentDir, preferredAgentID)
		if err != nil {
			return &ParentDirScanMeta{AgentID: agentID}, err
		}
		return &ParentDirScanMeta{
			ParentExists: len(items) > 0,
			Items:        items,
			AgentID:      agentID,
		}, nil
	}
	return nil, fmt.Errorf("当前环境未初始化节点扫描能力")
}

func (h *Handler) upsertProjectRepos(tenantID, pid uint64, repos []ScannedRepoInfo) (int, int) {
	var existing []model.ProjectRepo
	_ = h.db.Where("tenant_id = ? AND project_id = ?", tenantID, pid).Find(&existing).Error
	byCode := map[string]*model.ProjectRepo{}
	for i := range existing {
		byCode[strings.ToLower(strings.TrimSpace(existing[i].Code))] = &existing[i]
	}

	createdCnt, updatedCnt := 0, 0
	for idx, item := range repos {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		code := strings.TrimSpace(item.Code)
		if code == "" {
			code = name
		}
		branch := strings.TrimSpace(item.DefaultBranch)
		if branch == "" {
			branch = "main"
		}
		roleTag := strings.TrimSpace(item.RoleTag)
		if roleTag == "" {
			roleTag = "service"
		}
		relPath := inferRepoRelativePath(item.RelativePath, item.LocalWorkdir, code, name)
		if ex, ok := byCode[strings.ToLower(code)]; ok {
			ex.Name = name
			ex.GroupName = strings.TrimSpace(item.GroupName)
			ex.RoleTag = roleTag
			ex.GitURL = strings.TrimSpace(item.GitURL)
			ex.DefaultBranch = branch
			if relPath != "" {
				ex.RelativePath = relPath
			}
			ex.LocalWorkdir = strings.TrimSpace(item.LocalWorkdir)
			ex.TechStack = strings.TrimSpace(item.TechStack)
			ex.HasClaudeMD = item.HasClaudeMD
			ex.HasTools = item.HasTools
			ex.Enabled = true
			_ = h.db.Save(ex).Error
			updatedCnt++
		} else {
			rec := model.ProjectRepo{
				TenantID:      tenantID,
				ProjectID:     pid,
				Name:          name,
				Code:          code,
				GroupName:     strings.TrimSpace(item.GroupName),
				RoleTag:       roleTag,
				GitURL:        strings.TrimSpace(item.GitURL),
				DefaultBranch: branch,
				RelativePath:  relPath,
				LocalWorkdir:  strings.TrimSpace(item.LocalWorkdir),
				TechStack:     strings.TrimSpace(item.TechStack),
				HasClaudeMD:   item.HasClaudeMD,
				HasTools:      item.HasTools,
				Sort:          idx + 1,
				Enabled:       true,
			}
			if err := h.db.Create(&rec).Error; err == nil {
				byCode[strings.ToLower(code)] = &rec
				createdCnt++
			}
		}
	}
	return createdCnt, updatedCnt
}

func (h *Handler) ListRepos(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var repos []model.ProjectRepo
	q := h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid)
	if grp := strings.TrimSpace(c.Query("group")); grp != "" {
		q = q.Where("group_name = ?", grp)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR code LIKE ? OR git_url LIKE ? OR tech_stack LIKE ?", like, like, like, like)
	}
	_ = q.Order("group_name ASC, sort ASC, name ASC").Find(&repos).Error

	groupCounts := map[string]int{}
	for _, r := range repos {
		g := strings.TrimSpace(r.GroupName)
		if g == "" {
			g = "default"
		}
		groupCounts[g]++
	}
	type grpStat struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	groups := make([]grpStat, 0, len(groupCounts))
	for k, v := range groupCounts {
		groups = append(groups, grpStat{Name: k, Count: v})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })

	httpx.OK(c, gin.H{
		"project_id":   proj.ID,
		"repo_mode":    normalizeRepoMode(proj.RepoMode, len(repos)),
		"parent_dir":   proj.LocalWorkdir,
		"items":        repos,
		"total":        len(repos),
		"group_counts": groups,
	})
}

func (h *Handler) CreateRepo(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var body struct {
		Name          string `json:"name"`
		Code          string `json:"code"`
		GroupName     string `json:"group_name"`
		RoleTag       string `json:"role_tag"`
		GitURL        string `json:"git_url"`
		DefaultBranch string `json:"default_branch"`
		RelativePath  string `json:"relative_path"`
		LocalWorkdir  string `json:"local_workdir"`
		TechStack     string `json:"tech_stack"`
		BuildCmd      string `json:"build_cmd"`
		DeployCmd     string `json:"deploy_cmd"`
		RestartCmd    string `json:"restart_cmd"`
		CodingRules   string `json:"coding_rules"`
		HasClaudeMD   bool   `json:"has_claude_md"`
		HasTools      bool   `json:"has_tools"`
		Sort          int    `json:"sort"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		httpx.BadRequest(c, "仓库名称不能为空")
		return
	}
	code := strings.TrimSpace(body.Code)
	if code == "" {
		code = strings.TrimSpace(body.Name)
	}
	branch := strings.TrimSpace(body.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	roleTag := strings.TrimSpace(body.RoleTag)
	if roleTag == "" {
		roleTag = "service"
	}
	relPath := inferRepoRelativePath(body.RelativePath, body.LocalWorkdir, code, body.Name)
	repo := model.ProjectRepo{
		TenantID:      p.User.TenantID,
		ProjectID:     pid,
		Name:          strings.TrimSpace(body.Name),
		Code:          code,
		GroupName:     strings.TrimSpace(body.GroupName),
		RoleTag:       roleTag,
		GitURL:        strings.TrimSpace(body.GitURL),
		DefaultBranch: branch,
		RelativePath:  relPath,
		LocalWorkdir:  strings.TrimSpace(body.LocalWorkdir),
		TechStack:     strings.TrimSpace(body.TechStack),
		BuildCmd:      strings.TrimSpace(body.BuildCmd),
		DeployCmd:     strings.TrimSpace(body.DeployCmd),
		RestartCmd:    strings.TrimSpace(body.RestartCmd),
		CodingRules:   strings.TrimSpace(body.CodingRules),
		HasClaudeMD:   body.HasClaudeMD,
		HasTools:      body.HasTools,
		Sort:          body.Sort,
		Enabled:       true,
	}
	if err := h.db.Create(&repo).Error; err != nil {
		httpx.InternalError(c, "创建仓库失败")
		return
	}
	if proj.RepoMode != "multi" {
		_ = h.db.Model(&proj).Update("repo_mode", "multi").Error
	}
	h.audit.Record(c, "项目管理", "新增模块仓库", fmt.Sprintf("项目 #%d 新增子仓库「%s」(%s)", pid, repo.Name, repo.DefaultBranch), "")
	httpx.OK(c, repo)
}

func (h *Handler) UpdateRepo(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	rid, _ := strconv.ParseUint(c.Param("rid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	var repo model.ProjectRepo
	if err := h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, rid).First(&repo).Error; err != nil {
		httpx.NotFound(c, "代码仓库不存在")
		return
	}
	var body struct {
		Name          *string `json:"name"`
		Code          *string `json:"code"`
		GroupName     *string `json:"group_name"`
		RoleTag       *string `json:"role_tag"`
		GitURL        *string `json:"git_url"`
		DefaultBranch *string `json:"default_branch"`
		RelativePath  *string `json:"relative_path"`
		LocalWorkdir  *string `json:"local_workdir"`
		TechStack     *string `json:"tech_stack"`
		BuildCmd      *string `json:"build_cmd"`
		DeployCmd     *string `json:"deploy_cmd"`
		RestartCmd    *string `json:"restart_cmd"`
		CodingRules   *string `json:"coding_rules"`
		HasClaudeMD   *bool   `json:"has_claude_md"`
		HasTools      *bool   `json:"has_tools"`
		Sort          *int    `json:"sort"`
		Enabled       *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) != "" {
		repo.Name = strings.TrimSpace(*body.Name)
	}
	if body.Code != nil {
		repo.Code = strings.TrimSpace(*body.Code)
	}
	if body.GroupName != nil {
		repo.GroupName = strings.TrimSpace(*body.GroupName)
	}
	if body.RoleTag != nil && strings.TrimSpace(*body.RoleTag) != "" {
		repo.RoleTag = strings.TrimSpace(*body.RoleTag)
	}
	if body.GitURL != nil {
		repo.GitURL = strings.TrimSpace(*body.GitURL)
	}
	if body.DefaultBranch != nil && strings.TrimSpace(*body.DefaultBranch) != "" {
		repo.DefaultBranch = strings.TrimSpace(*body.DefaultBranch)
	}
	if body.RelativePath != nil {
		repo.RelativePath = strings.TrimSpace(*body.RelativePath)
	}
	if body.LocalWorkdir != nil {
		repo.LocalWorkdir = strings.TrimSpace(*body.LocalWorkdir)
		if repo.RelativePath == "" {
			repo.RelativePath = inferRepoRelativePath("", repo.LocalWorkdir, repo.Code, repo.Name)
		}
	}
	if body.TechStack != nil {
		repo.TechStack = strings.TrimSpace(*body.TechStack)
	}
	if body.BuildCmd != nil {
		repo.BuildCmd = strings.TrimSpace(*body.BuildCmd)
	}
	if body.DeployCmd != nil {
		repo.DeployCmd = strings.TrimSpace(*body.DeployCmd)
	}
	if body.RestartCmd != nil {
		repo.RestartCmd = strings.TrimSpace(*body.RestartCmd)
	}
	if body.CodingRules != nil {
		repo.CodingRules = strings.TrimSpace(*body.CodingRules)
	}
	if body.HasClaudeMD != nil {
		repo.HasClaudeMD = *body.HasClaudeMD
	}
	if body.HasTools != nil {
		repo.HasTools = *body.HasTools
	}
	if body.Sort != nil {
		repo.Sort = *body.Sort
	}
	if body.Enabled != nil {
		repo.Enabled = *body.Enabled
	}
	_ = h.db.Save(&repo).Error
	httpx.OK(c, repo)
}

func (h *Handler) DeleteRepo(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	rid, _ := strconv.ParseUint(c.Param("rid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	res := h.db.Where("tenant_id = ? AND project_id = ? AND id = ?", p.User.TenantID, pid, rid).Delete(&model.ProjectRepo{})
	if res.RowsAffected == 0 {
		httpx.NotFound(c, "代码仓库不存在")
		return
	}
	httpx.OK(c, gin.H{"deleted": true, "id": rid})
}

// ScanParentDirPreCreate validates and previews a multi-repo parent directory before creating or updating a project.
func (h *Handler) ScanParentDirPreCreate(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var body struct {
		ParentDir        string `json:"parent_dir"`
		PreferredAgentID string `json:"preferred_agent_id"`
		ProjectID        uint64 `json:"project_id"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.ProjectID > 0 {
		if !h.authSvc.HasProjectPerm(p, body.ProjectID, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
			httpx.Forbidden(c, "缺少编辑项目权限")
			return
		}
	} else if !p.HasGlobalPerm(auth.PermProjectCreate) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少创建或编辑项目权限")
		return
	}
	parentDir := strings.TrimSpace(body.ParentDir)
	if parentDir == "" {
		httpx.BadRequest(c, "请填写要校验的多仓库总父目录路径（如 E:\\git\\rayall）")
		return
	}
	agentID := h.resolveDefaultAgentID(p, body.PreferredAgentID)
	meta, err := h.scanParentDirMeta(p.User.TenantID, body.ProjectID, parentDir, agentID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	valid := len(meta.Items) > 0
	msg := ""
	if valid {
		msg = fmt.Sprintf("已识别 %d 个独立 .git 子仓库，保存项目时将自动导入", len(meta.Items))
	} else {
		msg = buildMultiLocalValidationMsg(parentDir, meta)
	}
	httpx.OK(c, gin.H{
		"parent_dir":        parentDir,
		"agent_id":          meta.AgentID,
		"parent_exists":     meta.ParentExists,
		"parent_is_git_repo": meta.ParentIsGitRepo,
		"items":             meta.Items,
		"total":             len(meta.Items),
		"valid":             valid,
		"message":           msg,
	})
}

func (h *Handler) ScanParentRepos(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	if h.OnScanParentDirMeta == nil && h.OnScanParentRepos == nil {
		httpx.BadRequest(c, "当前环境未初始化节点扫描能力")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var body struct {
		ParentDir        string `json:"parent_dir"`
		PreferredAgentID string `json:"preferred_agent_id"`
	}
	_ = c.ShouldBindJSON(&body)
	parentDir := strings.TrimSpace(body.ParentDir)
	if parentDir == "" {
		parentDir = strings.TrimSpace(proj.LocalWorkdir)
	}
	if parentDir == "" {
		httpx.BadRequest(c, "请填写要扫描的多仓库父目录路径（如 E:\\git\\rayall）")
		return
	}
	agentID := strings.TrimSpace(body.PreferredAgentID)
	if agentID == "" {
		agentID = proj.PreferredAgentID
	}
	agentID = h.resolveDefaultAgentID(p, agentID)
	meta, err := h.scanParentDirMeta(p.User.TenantID, pid, parentDir, agentID)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	scanned := meta.Items

	var existing []model.ProjectRepo
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Find(&existing).Error
	existsByCode := map[string]bool{}
	existsByDir := map[string]bool{}
	for _, ex := range existing {
		existsByCode[strings.ToLower(strings.TrimSpace(ex.Code))] = true
		existsByDir[strings.ToLower(strings.TrimSpace(ex.LocalWorkdir))] = true
	}
	for i := range scanned {
		if existsByCode[strings.ToLower(scanned[i].Code)] || existsByDir[strings.ToLower(scanned[i].LocalWorkdir)] {
			scanned[i].AlreadyImported = true
		}
	}
	valid := len(scanned) > 0
	msg := ""
	if valid {
		msg = fmt.Sprintf("已识别 %d 个独立 .git 子仓库", len(scanned))
	} else {
		msg = buildMultiLocalValidationMsg(parentDir, meta)
	}
	httpx.OK(c, gin.H{
		"parent_dir":        parentDir,
		"agent_id":          meta.AgentID,
		"parent_exists":     meta.ParentExists,
		"parent_is_git_repo": meta.ParentIsGitRepo,
		"items":             scanned,
		"total":             len(scanned),
		"valid":             valid,
		"message":           msg,
	})
}

func (h *Handler) BatchImportRepos(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少编辑项目权限")
		return
	}
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var body struct {
		ParentDir string            `json:"parent_dir"`
		Repos     []ScannedRepoInfo `json:"repos"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Repos) == 0 {
		httpx.BadRequest(c, "请至少勾选一个要导入的仓库")
		return
	}

	createdCnt, updatedCnt := h.upsertProjectRepos(p.User.TenantID, pid, body.Repos)

	updates := map[string]any{"repo_mode": "multi"}
	if strings.TrimSpace(body.ParentDir) != "" && strings.TrimSpace(proj.LocalWorkdir) == "" {
		updates["local_workdir"] = strings.TrimSpace(body.ParentDir)
	}
	_ = h.db.Model(&proj).Updates(updates).Error

	var finalList []model.ProjectRepo
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, pid).Order("group_name ASC, sort ASC, name ASC").Find(&finalList).Error
	h.audit.Record(c, "项目管理", "批量导入模块仓库", fmt.Sprintf("项目 #%d 批量导入多仓库：新增 %d，更新 %d，当前共 %d 仓", pid, createdCnt, updatedCnt, len(finalList)), "")
	httpx.OK(c, gin.H{
		"created": createdCnt,
		"updated": updatedCnt,
		"total":   len(finalList),
		"items":   finalList,
	})
}

func (h *Handler) ExecRepoCmd(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	rid, _ := strconv.ParseUint(c.Param("rid"), 10, 64)
	if !h.authSvc.HasProjectPerm(p, pid, auth.PermProjectEdit) && !p.HasGlobalPerm(auth.PermProjectEditAll) {
		httpx.Forbidden(c, "缺少操作该项目权限")
		return
	}
	if h.OnExecRepoCmd == nil {
		httpx.BadRequest(c, "执行引擎未就绪")
		return
	}
	var body struct {
		Action  string `json:"action"` // build | deploy | restart | custom
		Command string `json:"command"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.OnExecRepoCmd(p.User.TenantID, p.User.ID, p.User.Nickname, pid, rid, strings.TrimSpace(body.Action), strings.TrimSpace(body.Command))
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	httpx.OK(c, res)
}

func normalizeRepoMode(mode string, repoCount int) string {
	if strings.ToLower(strings.TrimSpace(mode)) == "multi" || repoCount > 0 {
		return "multi"
	}
	return "single"
}

func inferRepoRelativePath(explicit, localWorkdir, code, name string) string {
	if t := strings.Trim(strings.TrimSpace(explicit), `/\`); t != "" {
		return t
	}
	wd := strings.TrimRight(strings.TrimSpace(localWorkdir), `/\`)
	if wd != "" {
		idx := strings.LastIndexAny(wd, `/\`)
		if idx >= 0 && idx+1 < len(wd) {
			return wd[idx+1:]
		}
		return wd
	}
	if t := strings.TrimSpace(code); t != "" {
		return t
	}
	return strings.TrimSpace(name)
}
