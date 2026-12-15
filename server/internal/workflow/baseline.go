package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

type baselineCommit struct {
	SHA     string `json:"sha"`
	Short   string `json:"short"`
	Date    string `json:"date"`
	Author  string `json:"author"`
	Subject string `json:"subject"`
}

var reValidGitRef = regexp.MustCompile(`^[A-Za-z0-9._/^~-]{1,64}$`)

func (h *Handler) runBaselineAgentCmdInDir(tenantID, userID uint64, proj *model.Project, workdir, cmd string) (string, bool) {
	if h.termHub == nil || strings.TrimSpace(workdir) == "" {
		return "", false
	}
	target, _, err := h.svc.ResolveOnlineTargetForUser(tenantID, userID, proj, nil, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := h.termHub.CallAgentRPC(ctx, target.AgentID, "run_test_cmd", "", map[string]any{
		"workdir":     workdir,
		"command":     cmd,
		"timeout_sec": 12,
	})
	if err != nil {
		return "", false
	}
	var res struct {
		ExitCode  int    `json:"exit_code"`
		OutputLog string `json:"output_log"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return "", false
	}
	return strings.TrimSpace(res.OutputLog), res.ExitCode == 0
}

func (h *Handler) resolveBaselineTarget(tenantID, userID uint64, proj *model.Project, reqRepoID uint64) (string, *model.ProjectRepo, []model.ProjectRepo, ExecTarget) {
	target := h.svc.ResolveWorkspaceForUser(tenantID, userID, proj, nil, "")
	var repos []model.ProjectRepo
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).
		Order("has_claude_md DESC, group_name ASC, sort ASC, name ASC").Find(&repos).Error
	if len(repos) == 0 {
		return strings.TrimSpace(target.Workdir), nil, repos, target
	}
	if reqRepoID > 0 {
		for i := range repos {
			if repos[i].ID == reqRepoID {
				return ResolveRepoDirForTarget(target, &repos[i]), &repos[i], repos, target
			}
		}
	}
	return ResolveRepoDirForTarget(target, &repos[0]), &repos[0], repos, target
}

func (h *Handler) getProjectBaseline(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	repoID, _ := strconv.ParseUint(c.Query("repo_id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}

	targetDir, activeRepo, allRepos, _ := h.resolveBaselineTarget(p.User.TenantID, p.User.ID, &proj, repoID)
	source := "coding_rules"
	content := strings.TrimSpace(proj.CodingRules)
	if activeRepo != nil && strings.TrimSpace(activeRepo.CodingRules) != "" {
		content = strings.TrimSpace(activeRepo.CodingRules)
	}
	commits := make([]baselineCommit, 0)

	// 1. Try reading CLAUDE.md + git log from online Agent node
	if targetDir != "" {
		if target, _, err := h.svc.ResolveOnlineTargetForUser(p.User.TenantID, p.User.ID, &proj, nil, "", proj.TestSessionName); err == nil && target.AgentID != "" {
			sep := "/"
			if strings.Contains(targetDir, "\\") {
				sep = "\\"
			}
			if fileTxt := h.svc.ReadAgentFileText(target.AgentID, strings.TrimRight(targetDir, `/\`)+sep+"CLAUDE.md"); fileTxt != "" {
				content = fileTxt
				source = "repo_claude_md"
			}
		}
		if source != "repo_claude_md" {
			if out, ok := h.runBaselineAgentCmdInDir(p.User.TenantID, p.User.ID, &proj, targetDir, `git show HEAD:CLAUDE.md`); ok && out != "" {
				content = out
				source = "repo_claude_md"
			} else if rawFile, err := os.ReadFile(filepath.Join(targetDir, "CLAUDE.md")); err == nil && len(rawFile) > 0 {
				content = strings.TrimSpace(string(rawFile))
				source = "repo_claude_md"
			}
		}

		if logOut, ok := h.runBaselineAgentCmdInDir(p.User.TenantID, p.User.ID, &proj, targetDir, `git log -n 15 --pretty=format:%H%x09%h%x09%ad%x09%an%x09%s --date=short -- CLAUDE.md`); ok && logOut != "" {
			for _, line := range strings.Split(logOut, "\n") {
				parts := strings.SplitN(strings.TrimSpace(line), "\t", 5)
				if len(parts) == 5 && parts[0] != "" {
					commits = append(commits, baselineCommit{
						SHA:     parts[0],
						Short:   parts[1],
						Date:    parts[2],
						Author:  parts[3],
						Subject: parts[4],
					})
				}
			}
		}
	}

	var ruleVersions []model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("version_no DESC").Limit(10).Find(&ruleVersions).Error

	var activeRepoID uint64
	activeRepoName := ""
	if activeRepo != nil {
		activeRepoID = activeRepo.ID
		activeRepoName = activeRepo.Name
	}

	httpx.OK(c, gin.H{
		"project_id":       proj.ID,
		"project_name":     proj.Name,
		"active_repo_id":   activeRepoID,
		"active_repo_name": activeRepoName,
		"repos":            allRepos,
		"source":           source,
		"content_md":       content,
		"coding_rules":     proj.CodingRules,
		"commits":          commits,
		"global_versions":  ruleVersions,
	})
}

func (h *Handler) getProjectBaselineDiff(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	repoID, _ := strconv.ParseUint(c.Query("repo_id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	fromRef := strings.TrimSpace(c.Query("from"))
	toRef := strings.TrimSpace(c.Query("to"))
	if fromRef == "" {
		httpx.BadRequest(c, "请提供 from 提交号")
		return
	}
	if !reValidGitRef.MatchString(fromRef) || (toRef != "" && !reValidGitRef.MatchString(toRef)) {
		httpx.BadRequest(c, "非法 Git 引用格式")
		return
	}
	targetDir, _, _, _ := h.resolveBaselineTarget(p.User.TenantID, p.User.ID, &proj, repoID)
	cmd := fmt.Sprintf("git diff %s -- CLAUDE.md", fromRef)
	if toRef != "" {
		cmd = fmt.Sprintf("git diff %s %s -- CLAUDE.md", fromRef, toRef)
	}
	diffOut, ok := h.runBaselineAgentCmdInDir(p.User.TenantID, p.User.ID, &proj, targetDir, cmd)
	if !ok {
		httpx.BadRequest(c, "无法从在线节点获取 CLAUDE.md Diff，请确认节点在线且仓库已提交 CLAUDE.md")
		return
	}
	httpx.OK(c, gin.H{
		"from": fromRef,
		"to":   toRef,
		"diff": diffOut,
	})
}
