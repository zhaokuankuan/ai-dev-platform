package workflow

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"ai-dev-platform/server/internal/model"
)

type ScannedRepo struct {
	Name          string `json:"name"`
	Code          string `json:"code"`
	GroupName     string `json:"group_name"`
	RoleTag       string `json:"role_tag"`
	GitURL        string `json:"git_url"`
	DefaultBranch string `json:"default_branch"`
	LocalWorkdir  string `json:"local_workdir"`
	TechStack     string `json:"tech_stack"`
	HasClaudeMD   bool   `json:"has_claude_md"`
	HasTools      bool   `json:"has_tools"`
}

func encodePSUTF16Base64(script string) string {
	u16 := utf16.Encode([]rune(script))
	b := make([]byte, len(u16)*2)
	for i, v := range u16 {
		b[i*2] = byte(v)
		b[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func inferGroupFromGitURL(gitURL string) string {
	u := strings.TrimSpace(gitURL)
	if u == "" {
		return "default"
	}
	// Support both SSH (git@host:group/subgroup/repo.git) and HTTPS (https://host/group/subgroup/repo.git)
	u = strings.TrimSuffix(u, ".git")
	pathPart := ""
	if idx := strings.Index(u, "://"); idx >= 0 {
		rest := u[idx+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			pathPart = rest[slash+1:]
		}
	} else if colon := strings.Index(u, ":"); colon >= 0 {
		pathPart = u[colon+1:]
	}
	segs := make([]string, 0)
	for _, s := range strings.Split(pathPart, "/") {
		if t := strings.TrimSpace(s); t != "" {
			segs = append(segs, t)
		}
	}
	if len(segs) >= 3 {
		return segs[len(segs)-2]
	}
	if len(segs) == 2 {
		return segs[0]
	}
	return "default"
}

func inferRoleTag(name, techStack string) string {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(low, "webapp") || strings.Contains(low, "gateway") || strings.Contains(low, "proxy") || strings.Contains(low, "route") || low == "algbe" {
		return "gateway"
	}
	if strings.Contains(low, "frontend") || strings.Contains(low, "web-ui") || strings.Contains(low, "console") || strings.Contains(strings.ToLower(techStack), "node") {
		return "frontend"
	}
	if strings.Contains(low, "sdk") || strings.Contains(low, "fabric") || strings.Contains(low, "core") || strings.Contains(low, "common") {
		return "sdk"
	}
	if strings.Contains(low, "config") || strings.Contains(low, "auth") || strings.Contains(low, "system") || strings.Contains(low, "user") || strings.Contains(low, "sched") {
		return "infra"
	}
	return "service"
}

type ParentDirScanResult struct {
	ParentExists    bool          `json:"parent_exists"`
	ParentIsGitRepo bool          `json:"parent_is_git_repo"`
	Items           []ScannedRepo `json:"items"`
	AgentID         string        `json:"agent_id"`
}

func unmarshalScannedRepoItems(raw json.RawMessage) ([]ScannedRepo, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return []ScannedRepo{}, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []ScannedRepo
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var single ScannedRepo
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, err
		}
		if strings.TrimSpace(single.Name) == "" {
			return []ScannedRepo{}, nil
		}
		return []ScannedRepo{single}, nil
	}
	return []ScannedRepo{}, nil
}

// ScanParentDirWithMeta scans parentDir on an online Agent node, reporting whether
// parentDir exists, whether parentDir itself is a single Git repo (.git inside parentDir),
// and all immediate subdirectories containing .git.
func (s *Service) ScanParentDirWithMeta(tenantID, projectID uint64, parentDir, preferredAgentID string) (*ParentDirScanResult, error) {
	parentDir = strings.TrimSpace(parentDir)
	if parentDir == "" {
		return nil, errors.New("请提供要扫描的多仓库父目录路径")
	}
	var proj *model.Project
	if projectID > 0 {
		var found model.Project
		if s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&found).Error == nil {
			proj = &found
		}
	}
	agentID, _, err := s.ResolveOnlineAgentForProject(tenantID, proj, preferredAgentID, "")
	if err != nil || agentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法扫描本地父目录")
	}

	var node model.AgentNode
	_ = s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).First(&node).Error
	isWin := strings.Contains(strings.ToLower(node.OS), "win") || (len(parentDir) >= 2 && parentDir[1] == ':')

	var scanCmd string
	if isWin {
		escapedDir := strings.ReplaceAll(parentDir, "'", "''")
		psScript := fmt.Sprintf(`
$ErrorActionPreference = 'SilentlyContinue'
$root = '%s'
$parentExists = Test-Path -LiteralPath $root -PathType Container
$parentIsGit = $false
$list = @()
if ($parentExists) {
  $parentIsGit = Test-Path -LiteralPath (Join-Path $root '.git')
  Get-ChildItem -LiteralPath $root -Directory | ForEach-Object {
    $d = $_.FullName
    if (-not (Test-Path -LiteralPath (Join-Path $d '.git'))) { return }
    $br = (git -C $d rev-parse --abbrev-ref HEAD 2>$null)
    if (-not $br -or $br -eq 'HEAD') { $br = 'main' }
    $rm = (git -C $d remote get-url origin 2>$null)
    $hasGo = (Get-ChildItem -LiteralPath $d -Recurse -Depth 2 -Filter 'go.mod' -ErrorAction SilentlyContinue | Select-Object -First 1) -ne $null
    $hasJava = (Get-ChildItem -LiteralPath $d -Recurse -Depth 2 -Filter 'pom.xml' -ErrorAction SilentlyContinue | Select-Object -First 1) -ne $null
    $hasPy = (Get-ChildItem -LiteralPath $d -Recurse -Depth 2 -Filter '*.py' -ErrorAction SilentlyContinue | Select-Object -First 1) -ne $null
    $hasNode = (Get-ChildItem -LiteralPath $d -Recurse -Depth 2 -Filter 'package.json' -ErrorAction SilentlyContinue | Select-Object -First 1) -ne $null
    $st = @()
    if ($hasGo) { $st += 'Go' }
    if ($hasJava) { $st += 'Java' }
    if ($hasPy) { $st += 'Python' }
    if ($hasNode) { $st += 'Node' }
    if ($st.Count -eq 0) { $st += 'Other' }
    $list += [PSCustomObject]@{
      name = $_.Name
      local_workdir = $d
      git_url = [string]$rm
      default_branch = ([string]$br).Trim()
      tech_stack = ($st -join '+')
      has_claude_md = (Test-Path -LiteralPath (Join-Path $d 'CLAUDE.md'))
      has_tools = ((Test-Path -LiteralPath (Join-Path $d '.tools')) -or (Test-Path -LiteralPath (Join-Path $d 'tools')))
    }
  }
}
$res = [PSCustomObject]@{
  parent_exists = [bool]$parentExists
  parent_is_git_repo = [bool]$parentIsGit
  items = @($list)
}
ConvertTo-Json -InputObject $res -Compress -Depth 5
`, escapedDir)
		scanCmd = "powershell -NoProfile -NonInteractive -EncodedCommand " + encodePSUTF16Base64(psScript)
	} else {
		pyScript := `import json, os, subprocess, sys
root = sys.argv[1]
parent_exists = os.path.isdir(root)
parent_is_git = parent_exists and os.path.exists(os.path.join(root, ".git"))
out = []
if parent_exists:
    for entry in sorted(os.listdir(root)):
        d = os.path.join(root, entry)
        if not os.path.isdir(d) or not os.path.exists(os.path.join(d, ".git")):
            continue
        def run(args):
            try:
                return subprocess.check_output(args, cwd=d, stderr=subprocess.DEVNULL, timeout=5).decode("utf-8", "ignore").strip()
            except Exception:
                return ""
        br = run(["git", "rev-parse", "--abbrev-ref", "HEAD"]) or "main"
        if br == "HEAD": br = "main"
        rm = run(["git", "remote", "get-url", "origin"])
        has_go = has_java = has_py = has_node = False
        for r, dirs, files in os.walk(d):
            rel = os.path.relpath(r, d)
            if rel.count(os.sep) >= 2:
                dirs[:] = []
            dirs[:] = [x for x in dirs if x not in (".git", "node_modules", "target", "dist", "build", "__pycache__")]
            if "go.mod" in files: has_go = True
            if "pom.xml" in files: has_java = True
            if "package.json" in files: has_node = True
            if any(f.endswith(".py") for f in files): has_py = True
        st = [x for ok, x in [(has_go,"Go"),(has_java,"Java"),(has_py,"Python"),(has_node,"Node")] if ok] or ["Other"]
        out.append({
            "name": entry,
            "local_workdir": d,
            "git_url": rm,
            "default_branch": br,
            "tech_stack": "+".join(st),
            "has_claude_md": os.path.isfile(os.path.join(d, "CLAUDE.md")),
            "has_tools": os.path.isdir(os.path.join(d, ".tools")) or os.path.isdir(os.path.join(d, "tools")),
        })
print(json.dumps({"parent_exists": parent_exists, "parent_is_git_repo": parent_is_git, "items": out}, ensure_ascii=False))`
		scanCmd = fmt.Sprintf("python3 -c %q %q", pyScript, parentDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	// Leave workdir empty so non-existent parentDir still executes the probe cleanly
	// and reports parent_exists=false instead of failing cmd.Dir chdir.
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "run_test_cmd", "", map[string]any{
		"workdir":     "",
		"command":     scanCmd,
		"timeout_sec": 30,
	})
	if err != nil {
		return &ParentDirScanResult{AgentID: agentID}, fmt.Errorf("节点扫描失败：%v", err)
	}
	var rpcRes struct {
		ExitCode  int    `json:"exit_code"`
		OutputLog string `json:"output_log"`
	}
	if err := json.Unmarshal(raw, &rpcRes); err != nil {
		return &ParentDirScanResult{AgentID: agentID}, errors.New("解析节点扫描输出失败")
	}
	outStr := strings.TrimSpace(rpcRes.OutputLog)
	result := &ParentDirScanResult{
		Items:   []ScannedRepo{},
		AgentID: agentID,
	}

	var rawItems []ScannedRepo
	objStart := strings.Index(outStr, "{")
	objEnd := strings.LastIndex(outStr, "}")
	parsedObj := false
	if objStart >= 0 && objEnd > objStart {
		var env struct {
			ParentExists    bool            `json:"parent_exists"`
			ParentIsGitRepo bool            `json:"parent_is_git_repo"`
			Items           json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal([]byte(outStr[objStart:objEnd+1]), &env); err == nil {
			parsedObj = true
			result.ParentExists = env.ParentExists
			result.ParentIsGitRepo = env.ParentIsGitRepo
			items, itemErr := unmarshalScannedRepoItems(env.Items)
			if itemErr != nil {
				return result, fmt.Errorf("解析扫描结果列表失败：%v", itemErr)
			}
			rawItems = items
		}
	}
	if !parsedObj {
		arrStart := strings.Index(outStr, "[")
		arrEnd := strings.LastIndex(outStr, "]")
		if arrStart < 0 || arrEnd < arrStart {
			return result, nil
		}
		if err := json.Unmarshal([]byte(outStr[arrStart:arrEnd+1]), &rawItems); err != nil {
			return result, fmt.Errorf("解析扫描结果 JSON 失败：%v", err)
		}
		if len(rawItems) > 0 {
			result.ParentExists = true
		}
	}

	for i := range rawItems {
		if strings.TrimSpace(rawItems[i].Code) == "" {
			rawItems[i].Code = rawItems[i].Name
		}
		if strings.TrimSpace(rawItems[i].DefaultBranch) == "" {
			rawItems[i].DefaultBranch = "main"
		}
		rawItems[i].GroupName = inferGroupFromGitURL(rawItems[i].GitURL)
		rawItems[i].RoleTag = inferRoleTag(rawItems[i].Name, rawItems[i].TechStack)
	}
	sort.Slice(rawItems, func(i, j int) bool {
		if rawItems[i].GroupName != rawItems[j].GroupName {
			return rawItems[i].GroupName < rawItems[j].GroupName
		}
		return rawItems[i].Name < rawItems[j].Name
	})
	result.Items = rawItems
	return result, nil
}

// ScanParentDirRepos scans immediate subdirectories of parentDir on an online Agent node
// to discover all Git repositories with branch, remote, tech stack, CLAUDE.md and .tools metadata.
func (s *Service) ScanParentDirRepos(tenantID, projectID uint64, parentDir, preferredAgentID string) ([]ScannedRepo, string, error) {
	res, err := s.ScanParentDirWithMeta(tenantID, projectID, parentDir, preferredAgentID)
	if err != nil {
		agentID := ""
		if res != nil {
			agentID = res.AgentID
		}
		return nil, agentID, err
	}
	return res.Items, res.AgentID, nil
}

// ExecRepoCmd executes a repo's configured build/deploy/restart command on the project's bound/online agent.
func (s *Service) ExecRepoCmd(tenantID, userID uint64, userName string, projectID, repoID uint64, action, customCmd string) (map[string]any, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	var repo model.ProjectRepo
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND id = ?", tenantID, projectID, repoID).First(&repo).Error; err != nil {
		return nil, errors.New("代码仓库不存在")
	}
	cmd := strings.TrimSpace(customCmd)
	if cmd == "" {
		switch strings.ToLower(strings.TrimSpace(action)) {
		case "build":
			cmd = strings.TrimSpace(repo.BuildCmd)
		case "deploy":
			cmd = strings.TrimSpace(repo.DeployCmd)
		case "restart":
			cmd = strings.TrimSpace(repo.RestartCmd)
		}
	}
	if cmd == "" {
		return nil, fmt.Errorf("仓库「%s」尚未配置 %s 命令", repo.Name, action)
	}
	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, nil, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点")
	}
	repoDir := ResolveRepoDirForTarget(target, &repo)
	cmd = strings.ReplaceAll(cmd, "{{workdir}}", repoDir)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, target.AgentID, "run_test_cmd", "", map[string]any{
		"workdir":     repoDir,
		"command":     cmd,
		"timeout_sec": 110,
	})
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	res["repo_id"] = repo.ID
	res["repo_name"] = repo.Name
	res["action"] = action
	res["command"] = cmd
	res["agent_id"] = target.AgentID
	return res, nil
}

// ParseRepoIDs parses a JSON array of repo IDs cleanly.
func ParseRepoIDs(raw string) []uint64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var ids []uint64
	if json.Unmarshal([]byte(raw), &ids) != nil {
		return nil
	}
	return ids
}

// ResolveRequirementRepos returns enabled ProjectRepo rows bound to the given requirement.
func (s *Service) ResolveRequirementRepos(tenantID uint64, req *model.Requirement) []model.ProjectRepo {
	if req == nil {
		return nil
	}
	ids := ParseRepoIDs(req.RepoIDsJSON)
	if len(ids) == 0 {
		return nil
	}
	var repos []model.ProjectRepo
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND id IN ? AND enabled = ?", tenantID, req.ProjectID, ids, true).
		Order("sort ASC, name ASC").Find(&repos).Error
	return repos
}

// ReadAgentFileText reads a file from an online Agent via fs_read RPC.
func (s *Service) ReadAgentFileText(agentID, filePath string) string {
	if s.termHub == nil || agentID == "" || strings.TrimSpace(filePath) == "" || !s.termHub.IsAgentOnline(agentID) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "fs_read", "", map[string]any{
		"path": filePath,
	})
	if err != nil {
		return ""
	}
	var out struct {
		Content string `json:"content"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return ""
	}
	return strings.TrimSpace(out.Content)
}

func (s *Service) EnsureDirBranch(agentID, repoDir, branch string) error {
	return s.EnsureDirBranchWithBase(agentID, repoDir, branch, "", false)
}

func (s *Service) EnsureDirBranchWithBase(agentID, repoDir, branch, baseBranch string, fetchOrigin bool) error {
	if s.termHub == nil || agentID == "" || strings.TrimSpace(repoDir) == "" || strings.TrimSpace(branch) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := s.termHub.CallAgentRPC(ctx, agentID, "git_ensure_branch", "", map[string]any{
		"repo_dir":     repoDir,
		"branch":       branch,
		"base_branch":  baseBranch,
		"fetch_origin": fetchOrigin,
	})
	return err
}

// GetRequirementGitDiff supports both single-repo projects (legacy shape) and multi-repo projects (grouped per-repo diff).
func (s *Service) GetRequirementGitDiff(tenantID, userID, reqID, filterRepoID uint64, maxBytes int) (map[string]any, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	var allRepos []model.ProjectRepo
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).
		Order("group_name ASC, sort ASC, name ASC").Find(&allRepos).Error

	// Single-repo backwards compatibility
	if len(allRepos) == 0 && proj.RepoMode != "multi" {
		return s.GetProjectGitDiffForReqUser(tenantID, userID, proj.ID, reqID, maxBytes)
	}
	if len(allRepos) == 0 {
		return map[string]any{
			"multi_repo": true,
			"repos":      []any{},
			"message":    "项目已设为多仓库模式，尚未导入任何子仓库，请先在「项目管理 → 治理与发布 → 代码仓库」一键扫描导入",
		}, nil
	}

	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, &req, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法读取代码变更")
	}
	agentID := target.AgentID

	boundIDs := ParseRepoIDs(req.RepoIDsJSON)
	boundSet := map[uint64]bool{}
	for _, id := range boundIDs {
		boundSet[id] = true
	}

	targetRepos := make([]model.ProjectRepo, 0)
	if filterRepoID > 0 {
		for _, r := range allRepos {
			if r.ID == filterRepoID {
				targetRepos = append(targetRepos, r)
				break
			}
		}
	} else if len(boundIDs) > 0 {
		for _, r := range allRepos {
			if boundSet[r.ID] {
				targetRepos = append(targetRepos, r)
			}
		}
	} else {
		targetRepos = allRepos
	}

	perRepoMax := maxBytes
	if len(targetRepos) > 1 {
		perRepoMax = maxBytes / len(targetRepos)
		if perRepoMax < 16*1024 {
			perRepoMax = 16 * 1024
		}
	}

	type repoDiffItem struct {
		RepoID        uint64 `json:"repo_id"`
		RepoName      string `json:"repo_name"`
		GroupName     string `json:"group_name"`
		RoleTag       string `json:"role_tag"`
		DefaultBranch string `json:"default_branch"`
		RepoDir       string `json:"repo_dir"`
		Branch        string `json:"branch"`
		HeadCommit    string `json:"head_commit"`
		Clean         bool   `json:"clean"`
		Files         any    `json:"files"`
		DiffStat      string `json:"diff_stat"`
		Diff          string `json:"diff"`
		Truncated     bool   `json:"truncated"`
		RecentCommits string `json:"recent_commits"`
		Error         string `json:"error,omitempty"`
	}

	results := make([]repoDiffItem, len(targetRepos))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for idx, repo := range targetRepos {
		wg.Add(1)
		go func(i int, rp model.ProjectRepo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			resolvedDir := ResolveRepoDirForTarget(target, &rp)
			item := repoDiffItem{
				RepoID:        rp.ID,
				RepoName:      rp.Name,
				GroupName:     rp.GroupName,
				RoleTag:       rp.RoleTag,
				DefaultBranch: rp.DefaultBranch,
				RepoDir:       resolvedDir,
				Clean:         true,
				Files:         []any{},
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			rpcPayload := map[string]any{
				"repo_dir":       resolvedDir,
				"default_branch": rp.DefaultBranch,
				"max_diff_bytes": perRepoMax,
			}
			if reqID > 0 && strings.TrimSpace(proj.ConcurrencyMode) == "worktree" {
				rpcPayload["worktree_dir"] = joinRemotePath(resolvedDir, ".worktrees", fmt.Sprintf("req-%d", reqID))
			}
			raw, rpcErr := s.termHub.CallAgentRPC(ctx, agentID, "git_status_diff", "", rpcPayload)
			if rpcErr != nil {
				item.Error = rpcErr.Error()
				results[i] = item
				return
			}
			var out map[string]any
			if json.Unmarshal(raw, &out) == nil {
				item.Branch, _ = out["branch"].(string)
				item.HeadCommit, _ = out["head_commit"].(string)
				item.Clean, _ = out["clean"].(bool)
				if out["files"] != nil {
					item.Files = out["files"]
				}
				item.DiffStat, _ = out["diff_stat"].(string)
				item.Diff, _ = out["diff"].(string)
				item.Truncated, _ = out["truncated"].(bool)
				item.RecentCommits, _ = out["recent_commits"].(string)
			}
			results[i] = item
		}(idx, repo)
	}
	wg.Wait()

	// Sort dirty repos to the top for immediate visibility
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Clean != results[j].Clean {
			return !results[i].Clean
		}
		return results[i].RepoName < results[j].RepoName
	})

	dirtyCount := 0
	for _, r := range results {
		if !r.Clean {
			dirtyCount++
		}
	}

	return map[string]any{
		"multi_repo":     true,
		"agent_id":       agentID,
		"bound_repo_ids": boundIDs,
		"total_repos":    len(allRepos),
		"dirty_count":    dirtyCount,
		"clean":          dirtyCount == 0,
		"repos":          results,
	}, nil
}

// CommitRequirementMultiRepo commits changes across one or multiple repos cleanly (auto-merging each to its own default branch when requested).
func (s *Service) CommitRequirementMultiRepo(tenantID, userID uint64, userName string, reqID uint64, repoIDs []uint64, message string, push, mergeToDefault bool, mergeTo string) (map[string]any, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}

	var allRepos []model.ProjectRepo
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Find(&allRepos).Error
	if len(allRepos) == 0 && proj.RepoMode != "multi" {
		targetBranch := strings.TrimSpace(mergeTo)
		if mergeToDefault && targetBranch == "" {
			targetBranch = proj.DefaultBranch
		}
		return s.CommitProjectGit(tenantID, userID, userName, proj.ID, req.ID, message, push, targetBranch)
	}

	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, &req, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法提交代码")
	}
	agentID := target.AgentID

	chosenSet := map[uint64]bool{}
	if len(repoIDs) > 0 {
		for _, id := range repoIDs {
			chosenSet[id] = true
		}
	} else {
		for _, id := range ParseRepoIDs(req.RepoIDsJSON) {
			chosenSet[id] = true
		}
	}

	targets := make([]model.ProjectRepo, 0)
	for _, rp := range allRepos {
		if len(chosenSet) == 0 || chosenSet[rp.ID] {
			targets = append(targets, rp)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("未找到要提交的目标仓库")
	}

	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("feat(req-%d): %s", req.ID, req.Title)
	}

	type commitRes struct {
		RepoID     uint64 `json:"repo_id"`
		RepoName   string `json:"repo_name"`
		Branch     string `json:"branch"`
		CommitHash string `json:"commit_hash"`
		Merged     bool   `json:"merged"`
		MergeTo    string `json:"merge_to,omitempty"`
		Pushed     bool   `json:"pushed"`
		Skipped    bool   `json:"skipped"`
		Error      string `json:"error,omitempty"`
	}

	results := make([]commitRes, 0, len(targets))
	committedSummary := make([]string, 0)
	for _, rp := range targets {
		targetBranch := strings.TrimSpace(mergeTo)
		if mergeToDefault && targetBranch == "" {
			targetBranch = rp.DefaultBranch
			if targetBranch == "" {
				targetBranch = "main"
			}
		}
		resolvedDir := ResolveRepoDirForTarget(target, &rp)
		hasRepoRemote := strings.TrimSpace(rp.GitURL) != "" || strings.EqualFold(strings.TrimSpace(proj.SourceMode), "remote_git")
		effectivePush := (push || target.AutoPushGit) && hasRepoRemote
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		commitPayload := map[string]any{
			"repo_dir": resolvedDir,
			"message":  message,
			"push":     effectivePush,
			"merge_to": targetBranch,
		}
		if reqID > 0 && (strings.TrimSpace(proj.ConcurrencyMode) == "worktree" || proj.GitBranchIsolate) {
			commitPayload["source_branch"] = fmt.Sprintf("feat/req-%d", reqID)
			if strings.TrimSpace(proj.ConcurrencyMode) == "worktree" {
				commitPayload["worktree_dir"] = joinRemotePath(resolvedDir, ".worktrees", fmt.Sprintf("req-%d", reqID))
				commitPayload["cleanup_worktree"] = targetBranch != ""
			}
		}
		raw, rpcErr := s.termHub.CallAgentRPC(ctx, agentID, "git_commit_push", "", commitPayload)
		cancel()
		cr := commitRes{RepoID: rp.ID, RepoName: rp.Name, MergeTo: targetBranch}
		if rpcErr != nil {
			if targetBranch != "" && isAutoResolvableMergeErr(rpcErr) {
				wtDirSub := ""
				srcBrSub := ""
				if reqID > 0 && (strings.TrimSpace(proj.ConcurrencyMode) == "worktree" || proj.GitBranchIsolate) {
					srcBrSub = fmt.Sprintf("feat/req-%d", reqID)
					if strings.TrimSpace(proj.ConcurrencyMode) == "worktree" {
						wtDirSub = joinRemotePath(resolvedDir, ".worktrees", fmt.Sprintf("req-%d", reqID))
					}
				}
				if resolvedRes, resErr := s.AutoMergeWithConflictResolution(
					tenantID, userID, userName, &proj, &req,
					agentID, resolvedDir, wtDirSub, srcBrSub, targetBranch, message, effectivePush,
				); resErr == nil {
					cr.Merged, _ = resolvedRes["merged"].(bool)
					cr.Pushed, _ = resolvedRes["pushed"].(bool)
					cr.Branch, _ = resolvedRes["branch"].(string)
					cr.CommitHash, _ = resolvedRes["commit_hash"].(string)
					committedSummary = append(committedSummary, fmt.Sprintf("%s(%s@%s,AI自动合并)", rp.Name, cr.Branch, cr.CommitHash))
					results = append(results, cr)
					continue
				} else {
					cr.Error = resErr.Error()
					results = append(results, cr)
					continue
				}
			}
			if strings.Contains(strings.ToLower(rpcErr.Error()), "nothing to commit") || strings.Contains(rpcErr.Error(), "无变更") {
				cr.Skipped = true
			} else {
				cr.Error = rpcErr.Error()
			}
			results = append(results, cr)
			continue
		}
		var out map[string]any
		if json.Unmarshal(raw, &out) == nil {
			cr.Branch, _ = out["branch"].(string)
			cr.CommitHash, _ = out["commit_hash"].(string)
			cr.Merged, _ = out["merged"].(bool)
			cr.Pushed, _ = out["pushed"].(bool)
		}
		committedSummary = append(committedSummary, fmt.Sprintf("%s(%s@%s)", rp.Name, cr.Branch, cr.CommitHash))
		results = append(results, cr)
	}

	if len(committedSummary) > 0 {
		note := fmt.Sprintf("多仓库联动 Git 提交完成：%s", strings.Join(committedSummary, "、"))
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.ID,
			ProjectID:     proj.ID,
			Action:        "git_commit",
			Note:          note,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     time.Now(),
		}).Error
	}

	return map[string]any{
		"multi_repo":      true,
		"committed_count": len(committedSummary),
		"results":         results,
	}, nil
}
