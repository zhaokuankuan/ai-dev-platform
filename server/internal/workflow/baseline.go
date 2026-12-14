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

func (h *Handler) runBaselineAgentCmd(tenantID uint64, proj *model.Project, cmd string) (string, bool) {
	if h.termHub == nil || strings.TrimSpace(proj.LocalWorkdir) == "" {
		return "", false
	}
	agentID, _, err := h.svc.ResolveOnlineAgentForProject(tenantID, proj, "", proj.TestSessionName)
	if err != nil || agentID == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := h.termHub.CallAgentRPC(ctx, agentID, "run_test_cmd", "", map[string]any{
		"workdir":     proj.LocalWorkdir,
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

func (h *Handler) getProjectBaseline(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}

	source := "coding_rules"
	content := strings.TrimSpace(proj.CodingRules)
	commits := make([]baselineCommit, 0)

	// 1. Try reading CLAUDE.md + git log from online Agent node
	if strings.TrimSpace(proj.LocalWorkdir) != "" {
		if out, ok := h.runBaselineAgentCmd(p.User.TenantID, &proj, `git show HEAD:CLAUDE.md`); ok && out != "" {
			content = out
			source = "repo_claude_md"
		} else if rawFile, err := os.ReadFile(filepath.Join(proj.LocalWorkdir, "CLAUDE.md")); err == nil && len(rawFile) > 0 {
			content = strings.TrimSpace(string(rawFile))
			source = "repo_claude_md"
		}

		if logOut, ok := h.runBaselineAgentCmd(p.User.TenantID, &proj, `git log -n 15 --pretty=format:%H|%h|%ad|%an|%s --date=short -- CLAUDE.md`); ok && logOut != "" {
			for _, line := range strings.Split(logOut, "\n") {
				parts := strings.SplitN(strings.TrimSpace(line), "|", 5)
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

	// Also surface GlobalRuleVersion history as fallback versions when repo has no CLAUDE.md git commits yet
	var ruleVersions []model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("version_no DESC").Limit(10).Find(&ruleVersions).Error

	httpx.OK(c, gin.H{
		"project_id":      proj.ID,
		"project_name":    proj.Name,
		"source":          source,
		"content_md":      content,
		"coding_rules":    proj.CodingRules,
		"commits":         commits,
		"global_versions": ruleVersions,
	})
}

func (h *Handler) getProjectBaselineDiff(c *gin.Context) {
	p := auth.MustPrincipal(c)
	pid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, pid).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	fromRef := strings.TrimSpace(c.Query("from"))
	toRef := strings.TrimSpace(c.Query("to"))
	if fromRef == "" || !reValidGitRef.MatchString(fromRef) {
		httpx.BadRequest(c, "无效的起始提交标识 (from)")
		return
	}
	if toRef != "" && !reValidGitRef.MatchString(toRef) {
		httpx.BadRequest(c, "无效的目标提交标识 (to)")
		return
	}
	cmd := fmt.Sprintf("git diff %s -- CLAUDE.md", fromRef)
	if toRef != "" {
		cmd = fmt.Sprintf("git diff %s %s -- CLAUDE.md", fromRef, toRef)
	}
	diffText, ok := h.runBaselineAgentCmd(p.User.TenantID, &proj, cmd)
	if !ok && diffText == "" {
		httpx.BadRequest(c, "无法从执行节点读取 CLAUDE.md 的 Git Diff（请确认节点在线且目录包含 CLAUDE.md 提交记录）")
		return
	}
	httpx.OK(c, gin.H{
		"from": fromRef,
		"to":   toRef,
		"diff": diffText,
	})
}
