package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/term"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db        *gorm.DB
	termHub   *term.Hub
	audit     *auth.AuditLogger
	secretKey string
}

func NewHandler(db *gorm.DB, termHub *term.Hub, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, termHub: termHub, audit: audit}
}

func (h *Handler) SetSecretKey(key string) {
	h.secretKey = key
}

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	// Public-to-authenticated Skill Catalog & Project Skill Binding (for project managers & developers)
	api.GET("/skills/catalog", h.listSkillCatalog)
	api.GET("/projects/:id/skills", h.listProjectSkills)
	api.PUT("/projects/:id/skills", h.saveProjectSkills)
	api.DELETE("/projects/:id/skills/:skillId", h.unbindProjectSkill)

	gov := api.Group("", auth.RequireGlobalPerm(auth.PermNodeGovernance))
	// Global Rules (CLAUDE.md)
	gov.GET("/global-rules/overview", h.rulesOverview)
	gov.POST("/global-rules/center", h.publishRuleCenter)
	gov.GET("/global-rules/versions", h.listRuleVersions)
	gov.POST("/global-rules/adopt", h.adoptRuleVersion)
	gov.GET("/global-rules/matrix", h.rulesMatrix)
	gov.POST("/global-rules/nodes/:agentId/join", h.setNodeRuleJoin)
	gov.PUT("/global-rules/nodes/:agentId/local", h.updateNodeLocalRule)
	gov.POST("/global-rules/promote", h.promoteRuleLines)
	gov.POST("/global-rules/scan", h.scanAndSyncRules)

	// Skill Center
	gov.GET("/skills", h.listSkills)
	gov.POST("/skills", h.createSkill)
	gov.POST("/skills/import", h.importSkillMarkdown)
	gov.PUT("/skills/:id", h.updateSkill)
	gov.DELETE("/skills/:id", h.deleteSkill)
	gov.GET("/skills/:id/versions", h.listSkillVersions)
	gov.POST("/skills/:id/toggle", h.toggleSkill)
	gov.POST("/skills/:id/deploy", h.deploySkill)

	// Managed Node Env
	gov.GET("/node-env/overview", h.envOverview)
	gov.GET("/node-env/vars", h.listEnvVars)
	gov.POST("/node-env/vars", h.upsertEnvVar)
	gov.DELETE("/node-env/vars/:id", h.deleteEnvVar)
	gov.POST("/node-env/vars/:id/reveal", h.revealEnvVar)
	gov.POST("/node-env/sync", h.syncEnvToNodes)

	// Encrypted Private Git Credentials
	h.registerGitCredentialRoutes(api, gov)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}

// ==================== Global Rules ====================

func (h *Handler) rulesOverview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var cur model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error
	var nodes []model.AgentNode
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&nodes).Error
	var states []model.AgentRuleState
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&states).Error
	stMap := map[string]model.AgentRuleState{}
	for _, s := range states {
		stMap[s.AgentID] = s
	}
	type nodeRuleItem struct {
		AgentID        string     `json:"agent_id"`
		Name           string     `json:"name"`
		Online         bool       `json:"online"`
		Joined         bool       `json:"joined"`
		SyncStatus     string     `json:"sync_status"`
		CommonFP       string     `json:"common_fp"`
		LocalContent   string     `json:"local_content"`
		LoadedVerified bool       `json:"loaded_verified"`
		LastScannedAt  *time.Time `json:"last_scanned_at"`
	}
	rows := make([]nodeRuleItem, 0, len(nodes))
	for _, n := range nodes {
		st := stMap[n.AgentID]
		syncSt := st.SyncStatus
		if syncSt == "" {
			syncSt = "unjoined"
		}
		rows = append(rows, nodeRuleItem{
			AgentID:        n.AgentID,
			Name:           n.Name,
			Online:         h.termHub != nil && h.termHub.IsAgentOnline(n.AgentID),
			Joined:         st.Joined,
			SyncStatus:     syncSt,
			CommonFP:       st.CommonFP,
			LocalContent:   st.LocalContent,
			LoadedVerified: st.LoadedVerified,
			LastScannedAt:  st.LastScannedAt,
		})
	}
	httpx.OK(c, gin.H{"current": cur, "nodes": rows})
}

func (h *Handler) publishRuleCenter(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Content string `json:"content" binding:"required"`
		Note    string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "规则内容不能为空")
		return
	}
	var maxVer int
	h.db.Model(&model.GlobalRuleVersion{}).Where("tenant_id = ?", p.User.TenantID).Select("COALESCE(MAX(version_no), 0)").Scan(&maxVer)
	_ = h.db.Model(&model.GlobalRuleVersion{}).Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).Update("is_current", false).Error
	ver := &model.GlobalRuleVersion{
		TenantID:      p.User.TenantID,
		VersionNo:     maxVer + 1,
		Fingerprint:   sha256Hex(req.Content),
		Content:       req.Content,
		Source:        1,
		Note:          req.Note,
		CreatedByName: p.User.Nickname,
		IsCurrent:     true,
	}
	_ = h.db.Create(ver).Error
	// Mark joined nodes pending & push to online ones
	_ = h.db.Model(&model.AgentRuleState{}).Where("tenant_id = ? AND joined = ?", p.User.TenantID, true).Update("sync_status", "pending").Error
	h.pushRulesToOnlineNodes(p.User.TenantID, ver)
	h.audit.Record(c, "governance", "global_rule_publish", fmt.Sprintf("发布全局规则 v%d", ver.VersionNo), auth.SensitiveConfig)
	httpx.OK(c, ver)
}

func (h *Handler) listRuleVersions(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("version_no DESC").Limit(50).Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) adoptRuleVersion(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		VersionID uint64 `json:"version_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "请选择版本号")
		return
	}
	var target model.GlobalRuleVersion
	if err := h.db.First(&target, req.VersionID).Error; err != nil {
		httpx.NotFound(c, "版本不存在")
		return
	}
	_ = h.db.Model(&model.GlobalRuleVersion{}).Where("tenant_id = ?", p.User.TenantID).Update("is_current", false).Error
	target.IsCurrent = true
	_ = h.db.Save(&target).Error
	h.pushRulesToOnlineNodes(p.User.TenantID, &target)
	httpx.OK(c, target)
}

func (h *Handler) rulesMatrix(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var cur model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error
	var states []model.AgentRuleState
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&states).Error

	lineSet := map[string][]string{}
	addLines := func(src, txt string) {
		for _, ln := range strings.Split(txt, "\n") {
			t := strings.TrimSpace(ln)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			lineSet[t] = append(lineSet[t], src)
		}
	}
	addLines("center", cur.Content)
	for _, st := range states {
		addLines(st.AgentID, st.LocalContent)
	}
	type matrixRow struct {
		Line      string   `json:"line"`
		InCenter  bool     `json:"in_center"`
		PresentOn []string `json:"present_on"`
	}
	rows := make([]matrixRow, 0, len(lineSet))
	for ln, holders := range lineSet {
		inC := false
		var agents []string
		for _, x := range holders {
			if x == "center" {
				inC = true
			} else {
				agents = append(agents, x)
			}
		}
		rows = append(rows, matrixRow{Line: ln, InCenter: inC, PresentOn: agents})
	}
	httpx.OK(c, gin.H{"current_version": cur.VersionNo, "rows": rows})
}

func (h *Handler) setNodeRuleJoin(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	var req struct {
		Joined bool `json:"joined"`
	}
	_ = c.ShouldBindJSON(&req)
	var st model.AgentRuleState
	if err := h.db.Where("agent_id = ?", agentID).First(&st).Error; err != nil {
		st = model.AgentRuleState{TenantID: p.User.TenantID, AgentID: agentID}
	}
	st.Joined = req.Joined
	if req.Joined {
		st.SyncStatus = "pending"
	} else {
		st.SyncStatus = "unjoined"
	}
	_ = h.db.Save(&st).Error
	if req.Joined {
		var cur model.GlobalRuleVersion
		if err := h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error; err == nil {
			h.pushRuleToNode(agentID, &cur, st.LocalContent)
		}
	}
	httpx.OK(c, st)
}

func (h *Handler) updateNodeLocalRule(c *gin.Context) {
	p := auth.MustPrincipal(c)
	agentID := c.Param("agentId")
	var req struct {
		LocalContent string `json:"local_content"`
	}
	_ = c.ShouldBindJSON(&req)
	var st model.AgentRuleState
	if err := h.db.Where("agent_id = ?", agentID).First(&st).Error; err != nil {
		st = model.AgentRuleState{TenantID: p.User.TenantID, AgentID: agentID}
	}
	st.LocalContent = req.LocalContent
	_ = h.db.Save(&st).Error
	var cur model.GlobalRuleVersion
	if err := h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error; err == nil && st.Joined {
		h.pushRuleToNode(agentID, &cur, st.LocalContent)
	}
	httpx.OK(c, st)
}

func (h *Handler) promoteRuleLines(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Lines         []string `json:"lines" binding:"required"`
		SourceAgentID string   `json:"source_agent_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Lines) == 0 {
		httpx.BadRequest(c, "请选择需要提升为全局通用的规则行")
		return
	}
	var cur model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error
	newContent := strings.TrimRight(cur.Content, "\n") + "\n" + strings.Join(req.Lines, "\n") + "\n"
	var maxVer int
	h.db.Model(&model.GlobalRuleVersion{}).Where("tenant_id = ?", p.User.TenantID).Select("COALESCE(MAX(version_no), 0)").Scan(&maxVer)
	_ = h.db.Model(&model.GlobalRuleVersion{}).Where("tenant_id = ?", p.User.TenantID).Update("is_current", false).Error
	ver := &model.GlobalRuleVersion{
		TenantID:      p.User.TenantID,
		VersionNo:     maxVer + 1,
		Fingerprint:   sha256Hex(newContent),
		Content:       newContent,
		Source:        3,
		SourceAgentID: req.SourceAgentID,
		Note:          "由节点特化规则提升合并入全局通用规则",
		CreatedByName: p.User.Nickname,
		IsCurrent:     true,
	}
	_ = h.db.Create(ver).Error
	h.pushRulesToOnlineNodes(p.User.TenantID, ver)
	httpx.OK(c, ver)
}

func (h *Handler) scanAndSyncRules(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var cur model.GlobalRuleVersion
	_ = h.db.Where("tenant_id = ? AND is_current = ?", p.User.TenantID, true).First(&cur).Error
	pushed := h.pushRulesToOnlineNodes(p.User.TenantID, &cur)
	httpx.OK(c, gin.H{"pushed_nodes": pushed})
}

func (h *Handler) pushRulesToOnlineNodes(tenantID uint64, ver *model.GlobalRuleVersion) int {
	if h.termHub == nil || ver == nil || ver.ID == 0 {
		return 0
	}
	var states []model.AgentRuleState
	_ = h.db.Where("tenant_id = ? AND joined = ?", tenantID, true).Find(&states).Error
	pushed := 0
	for _, st := range states {
		if h.pushRuleToNode(st.AgentID, ver, st.LocalContent) {
			pushed++
		}
	}
	return pushed
}

func (h *Handler) pushRuleToNode(agentID string, ver *model.GlobalRuleVersion, localContent string) bool {
	if h.termHub == nil || !h.termHub.IsAgentOnline(agentID) {
		return false
	}
	err := h.termHub.SendFireAndForget(agentID, "sync_rules", "", map[string]any{
		"version_no":    ver.VersionNo,
		"fingerprint":   ver.Fingerprint,
		"common_md":     ver.Content,
		"local_md":      localContent,
	})
	if err == nil {
		now := time.Now()
		_ = h.db.Model(&model.AgentRuleState{}).Where("agent_id = ?", agentID).Updates(map[string]any{
			"sync_status": "synced", "common_fp": ver.Fingerprint, "last_scanned_at": &now,
		}).Error
		return true
	}
	return false
}

// ==================== Skill Center ====================

func hydrateSkill(sk *model.Skill) {
	sk.ScopeAgentIDs = auth.DecodeStringSlice(sk.ScopeAgentJSON)
	sk.Targets = auth.DecodeStringSlice(sk.TargetsJSON)
	sk.TechStacks = auth.DecodeStringSlice(sk.TechStacksJSON)
	if sk.Category == "" {
		sk.Category = "general"
	}
	if sk.LoadMode == "" {
		sk.LoadMode = "on_demand"
	}
}

func (h *Handler) listSkills(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.Skill
	_ = h.db.Where("tenant_id = ? AND deleted = ?", p.User.TenantID, false).Order("id DESC").Find(&items).Error
	type skillOut struct {
		model.Skill
		LatestMD       string `json:"latest_md"`
		ProjectCount   int64  `json:"project_count"`
		CurrentVersion int    `json:"current_version"`
	}
	out := make([]skillOut, 0, len(items))
	for i := range items {
		hydrateSkill(&items[i])
		var v model.SkillVersion
		if items[i].CurrentVersionID > 0 {
			_ = h.db.First(&v, items[i].CurrentVersionID).Error
		}
		var pcnt int64
		h.db.Model(&model.ProjectSkill{}).Where("tenant_id = ? AND skill_id = ? AND enabled = ?", p.User.TenantID, items[i].ID, true).Count(&pcnt)
		out = append(out, skillOut{Skill: items[i], LatestMD: v.SkillMD, ProjectCount: pcnt, CurrentVersion: v.VersionNo})
	}
	httpx.OK(c, gin.H{"items": out})
}

func (h *Handler) listSkillCatalog(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.Skill
	q := h.db.Where("tenant_id = ? AND deleted = ? AND enabled = ?", p.User.TenantID, false, true)
	if cat := strings.TrimSpace(c.Query("category")); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	_ = q.Order("usage_count DESC, id DESC").Find(&items).Error
	type catalogOut struct {
		model.Skill
		LatestMD       string `json:"latest_md"`
		CurrentVersion int    `json:"current_version"`
	}
	out := make([]catalogOut, 0, len(items))
	for i := range items {
		hydrateSkill(&items[i])
		var v model.SkillVersion
		if items[i].CurrentVersionID > 0 {
			_ = h.db.First(&v, items[i].CurrentVersionID).Error
		}
		out = append(out, catalogOut{Skill: items[i], LatestMD: v.SkillMD, CurrentVersion: v.VersionNo})
	}
	httpx.OK(c, gin.H{"items": out})
}

func (h *Handler) createSkill(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name          string   `json:"name" binding:"required"`
		Description   string   `json:"description"`
		Category      string   `json:"category"`
		TechStacks    []string `json:"tech_stacks"`
		TriggerHint   string   `json:"trigger_hint"`
		LoadMode      string   `json:"load_mode"`
		SkillMD       string   `json:"skill_md" binding:"required"`
		FilesJSON     string   `json:"files_json"`
		ScopeAll      bool     `json:"scope_all"`
		ScopeAgentIDs []string `json:"scope_agent_ids"`
		Targets       []string `json:"targets"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "Skill 名称与 SKILL.md 必填")
		return
	}
	if len(req.Targets) == 0 {
		req.Targets = []string{"claude", "codex"}
	}
	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "general"
	}
	loadMode := strings.TrimSpace(req.LoadMode)
	if loadMode != "always" {
		loadMode = "on_demand"
	}
	filesJSON := strings.TrimSpace(req.FilesJSON)
	if filesJSON == "" {
		filesJSON = "{}"
	}
	sk := &model.Skill{
		TenantID:       p.User.TenantID,
		Name:           strings.TrimSpace(req.Name),
		Description:    strings.TrimSpace(req.Description),
		Category:       cat,
		TechStacksJSON: auth.EncodeStringSlice(req.TechStacks),
		TriggerHint:    strings.TrimSpace(req.TriggerHint),
		LoadMode:       loadMode,
		Enabled:        true,
		ScopeAll:       req.ScopeAll,
		ScopeAgentJSON: auth.EncodeStringSlice(req.ScopeAgentIDs),
		TargetsJSON:    auth.EncodeStringSlice(req.Targets),
	}
	if err := h.db.Create(sk).Error; err != nil {
		httpx.BadRequest(c, "Skill 名称已存在或参数有误")
		return
	}
	ver := &model.SkillVersion{
		TenantID:      p.User.TenantID,
		SkillID:       sk.ID,
		VersionNo:     1,
		Fingerprint:   sha256Hex(req.SkillMD),
		SkillMD:       req.SkillMD,
		FilesJSON:     filesJSON,
		Source:        "web",
		CreatedByName: p.User.Nickname,
	}
	_ = h.db.Create(ver).Error
	sk.CurrentVersionID = ver.ID
	_ = h.db.Save(sk).Error
	hydrateSkill(sk)
	h.audit.Record(c, "governance", "skill_create", fmt.Sprintf("创建全局 Skill「%s」(%s / %s)", sk.Name, sk.Category, sk.LoadMode), auth.SensitiveConfig)
	httpx.OK(c, gin.H{"skill": sk, "version": ver})
}

// importSkillMarkdown parses a SKILL.md document with optional YAML frontmatter (--- ... ---) and creates or updates a Skill.
func (h *Handler) importSkillMarkdown(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name        string `json:"name"`
		RawMarkdown string `json:"raw_markdown" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.RawMarkdown) == "" {
		httpx.BadRequest(c, "请提供 SKILL.md 文档内容")
		return
	}
	meta, body := parseSkillFrontmatter(req.RawMarkdown)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(meta["name"])
	}
	if name == "" {
		httpx.BadRequest(c, "未能识别 Skill 名称，请在 YAML 头部包含 name: 或手动填写名称")
		return
	}
	desc := strings.TrimSpace(meta["description"])
	cat := strings.TrimSpace(meta["category"])
	if cat == "" {
		cat = "general"
	}
	triggerHint := strings.TrimSpace(meta["trigger_hint"])
	if triggerHint == "" {
		triggerHint = desc
	}
	loadMode := strings.TrimSpace(meta["load_mode"])
	if loadMode != "always" {
		loadMode = "on_demand"
	}
	var stacks []string
	if rawStacks := strings.TrimSpace(meta["tech_stacks"]); rawStacks != "" {
		rawStacks = strings.Trim(rawStacks, "[]")
		for _, part := range strings.Split(rawStacks, ",") {
			if s := strings.Trim(strings.TrimSpace(part), `"'`); s != "" {
				stacks = append(stacks, s)
			}
		}
	}

	var existing model.Skill
	if h.db.Where("tenant_id = ? AND name = ? AND deleted = ?", p.User.TenantID, name, false).First(&existing).Error == nil {
		if desc != "" {
			existing.Description = desc
		}
		if cat != "" {
			existing.Category = cat
		}
		if triggerHint != "" {
			existing.TriggerHint = triggerHint
		}
		if len(stacks) > 0 {
			existing.TechStacksJSON = auth.EncodeStringSlice(stacks)
		}
		existing.LoadMode = loadMode
		var maxV int
		h.db.Model(&model.SkillVersion{}).Where("skill_id = ?", existing.ID).Select("COALESCE(MAX(version_no), 0)").Scan(&maxV)
		ver := &model.SkillVersion{
			TenantID:      p.User.TenantID,
			SkillID:       existing.ID,
			VersionNo:     maxV + 1,
			Fingerprint:   sha256Hex(body),
			SkillMD:       body,
			FilesJSON:     "{}",
			Source:        "import_md",
			CreatedByName: p.User.Nickname,
		}
		_ = h.db.Create(ver).Error
		existing.CurrentVersionID = ver.ID
		_ = h.db.Save(&existing).Error
		hydrateSkill(&existing)
		httpx.OK(c, gin.H{"skill": existing, "version": ver, "updated": true})
		return
	}

	sk := &model.Skill{
		TenantID:       p.User.TenantID,
		Name:           name,
		Description:    desc,
		Category:       cat,
		TechStacksJSON: auth.EncodeStringSlice(stacks),
		TriggerHint:    triggerHint,
		LoadMode:       loadMode,
		Enabled:        true,
		ScopeAll:       true,
		ScopeAgentJSON: "[]",
		TargetsJSON:    auth.EncodeStringSlice([]string{"claude", "codex"}),
	}
	if err := h.db.Create(sk).Error; err != nil {
		httpx.BadRequest(c, "导入 Skill 失败："+err.Error())
		return
	}
	ver := &model.SkillVersion{
		TenantID:      p.User.TenantID,
		SkillID:       sk.ID,
		VersionNo:     1,
		Fingerprint:   sha256Hex(body),
		SkillMD:       body,
		FilesJSON:     "{}",
		Source:        "import_md",
		CreatedByName: p.User.Nickname,
	}
	_ = h.db.Create(ver).Error
	sk.CurrentVersionID = ver.ID
	_ = h.db.Save(sk).Error
	hydrateSkill(sk)
	httpx.OK(c, gin.H{"skill": sk, "version": ver, "updated": false})
}

func parseSkillFrontmatter(raw string) (map[string]string, string) {
	meta := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "---") {
		return meta, trimmed
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
		line := strings.TrimSpace(lines[i])
		if idx := strings.Index(line, ":"); idx > 0 {
			k := strings.ToLower(strings.TrimSpace(line[:idx]))
			v := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
			meta[k] = v
		}
	}
	if endIdx < 0 {
		return meta, trimmed
	}
	return meta, strings.TrimSpace(strings.Join(lines[endIdx+1:], "\n"))
}

func (h *Handler) updateSkill(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var sk model.Skill
	if err := h.db.First(&sk, id).Error; err != nil {
		httpx.NotFound(c, "Skill 不存在")
		return
	}
	var req struct {
		Description   *string  `json:"description"`
		Category      *string  `json:"category"`
		TechStacks    []string `json:"tech_stacks"`
		TriggerHint   *string  `json:"trigger_hint"`
		LoadMode      *string  `json:"load_mode"`
		SkillMD       *string  `json:"skill_md"`
		FilesJSON     *string  `json:"files_json"`
		ScopeAll      *bool    `json:"scope_all"`
		ScopeAgentIDs []string `json:"scope_agent_ids"`
		Targets       []string `json:"targets"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Description != nil {
		sk.Description = strings.TrimSpace(*req.Description)
	}
	if req.Category != nil && strings.TrimSpace(*req.Category) != "" {
		sk.Category = strings.TrimSpace(*req.Category)
	}
	if req.TechStacks != nil {
		sk.TechStacksJSON = auth.EncodeStringSlice(req.TechStacks)
	}
	if req.TriggerHint != nil {
		sk.TriggerHint = strings.TrimSpace(*req.TriggerHint)
	}
	if req.LoadMode != nil && (*req.LoadMode == "on_demand" || *req.LoadMode == "always") {
		sk.LoadMode = *req.LoadMode
	}
	if req.ScopeAll != nil {
		sk.ScopeAll = *req.ScopeAll
	}
	if req.ScopeAgentIDs != nil {
		sk.ScopeAgentJSON = auth.EncodeStringSlice(req.ScopeAgentIDs)
	}
	if req.Targets != nil {
		sk.TargetsJSON = auth.EncodeStringSlice(req.Targets)
	}
	if req.SkillMD != nil && *req.SkillMD != "" {
		var maxV int
		h.db.Model(&model.SkillVersion{}).Where("skill_id = ?", sk.ID).Select("COALESCE(MAX(version_no), 0)").Scan(&maxV)
		fJSON := "{}"
		if req.FilesJSON != nil && strings.TrimSpace(*req.FilesJSON) != "" {
			fJSON = strings.TrimSpace(*req.FilesJSON)
		}
		ver := &model.SkillVersion{
			TenantID:      p.User.TenantID,
			SkillID:       sk.ID,
			VersionNo:     maxV + 1,
			Fingerprint:   sha256Hex(*req.SkillMD),
			SkillMD:       *req.SkillMD,
			FilesJSON:     fJSON,
			Source:        "web",
			CreatedByName: p.User.Nickname,
		}
		_ = h.db.Create(ver).Error
		sk.CurrentVersionID = ver.ID
	}
	_ = h.db.Save(&sk).Error
	hydrateSkill(&sk)
	httpx.OK(c, sk)
}

func (h *Handler) listProjectSkills(c *gin.Context) {
	p := auth.MustPrincipal(c)
	projID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, projID).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var bindings []model.ProjectSkill
	_ = h.db.Where("tenant_id = ? AND project_id = ?", p.User.TenantID, projID).Order("id ASC").Find(&bindings).Error
	bindMap := map[uint64]model.ProjectSkill{}
	for _, b := range bindings {
		bindMap[b.SkillID] = b
	}
	var allSkills []model.Skill
	_ = h.db.Where("tenant_id = ? AND deleted = ? AND enabled = ?", p.User.TenantID, false, true).Order("usage_count DESC, id DESC").Find(&allSkills).Error

	projStack := strings.ToLower(strings.TrimSpace(proj.TechStack))
	type projSkillView struct {
		SkillID          uint64      `json:"skill_id"`
		Skill            model.Skill `json:"skill"`
		Bound            bool        `json:"bound"`
		Enabled          bool        `json:"enabled"`
		LoadModeOverride string      `json:"load_mode_override"`
		EffectiveMode    string      `json:"effective_mode"`
		PinnedVersionID  uint64      `json:"pinned_version_id"`
		CustomNote       string      `json:"custom_note"`
		Recommended      bool        `json:"recommended"`
		LatestMD         string      `json:"latest_md"`
	}
	out := make([]projSkillView, 0, len(allSkills))
	for i := range allSkills {
		sk := allSkills[i]
		hydrateSkill(&sk)
		b, bound := bindMap[sk.ID]
		effMode := sk.LoadMode
		if bound && (b.LoadModeOverride == "always" || b.LoadModeOverride == "on_demand") {
			effMode = b.LoadModeOverride
		}
		rec := false
		if projStack != "" && projStack != "custom" {
			for _, st := range sk.TechStacks {
				if strings.Contains(projStack, strings.ToLower(strings.TrimSpace(st))) ||
					strings.Contains(strings.ToLower(strings.TrimSpace(st)), projStack) {
					rec = true
					break
				}
			}
		}
		var v model.SkillVersion
		verID := sk.CurrentVersionID
		if bound && b.PinnedVersionID > 0 {
			verID = b.PinnedVersionID
		}
		if verID > 0 {
			_ = h.db.First(&v, verID).Error
		}
		out = append(out, projSkillView{
			SkillID:          sk.ID,
			Skill:            sk,
			Bound:            bound,
			Enabled:          bound && b.Enabled,
			LoadModeOverride: b.LoadModeOverride,
			EffectiveMode:    effMode,
			PinnedVersionID:  b.PinnedVersionID,
			CustomNote:       b.CustomNote,
			Recommended:      rec,
			LatestMD:         v.SkillMD,
		})
	}
	httpx.OK(c, gin.H{"project_id": projID, "project_tech_stack": proj.TechStack, "items": out})
}

func (h *Handler) saveProjectSkills(c *gin.Context) {
	p := auth.MustPrincipal(c)
	projID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var proj model.Project
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, projID).First(&proj).Error; err != nil {
		httpx.NotFound(c, "项目不存在")
		return
	}
	var req struct {
		Items []struct {
			SkillID          uint64 `json:"skill_id"`
			Enabled          bool   `json:"enabled"`
			LoadModeOverride string `json:"load_mode_override"`
			PinnedVersionID  uint64 `json:"pinned_version_id"`
			CustomNote       string `json:"custom_note"`
		} `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	enabledCount := 0
	for _, it := range req.Items {
		if it.SkillID == 0 {
			continue
		}
		ov := strings.TrimSpace(it.LoadModeOverride)
		if ov != "always" && ov != "on_demand" {
			ov = ""
		}
		var existing model.ProjectSkill
		err := h.db.Where("tenant_id = ? AND project_id = ? AND skill_id = ?", p.User.TenantID, projID, it.SkillID).First(&existing).Error
		if err != nil {
			if !it.Enabled && strings.TrimSpace(it.CustomNote) == "" && ov == "" {
				continue
			}
			existing = model.ProjectSkill{
				TenantID:         p.User.TenantID,
				ProjectID:        projID,
				SkillID:          it.SkillID,
				Enabled:          it.Enabled,
				LoadModeOverride: ov,
				PinnedVersionID:  it.PinnedVersionID,
				CustomNote:       strings.TrimSpace(it.CustomNote),
			}
			_ = h.db.Create(&existing).Error
		} else {
			existing.Enabled = it.Enabled
			existing.LoadModeOverride = ov
			existing.PinnedVersionID = it.PinnedVersionID
			existing.CustomNote = strings.TrimSpace(it.CustomNote)
			_ = h.db.Save(&existing).Error
		}
		if it.Enabled {
			enabledCount++
		}
	}
	h.audit.Record(c, "项目管理", "配置项目 AI Skills", fmt.Sprintf("更新项目「%s」(#%d) 绑定的 AI Skills，当前启用 %d 项", proj.Name, projID, enabledCount), auth.SensitiveConfig)
	httpx.OK(c, gin.H{"project_id": projID, "enabled_count": enabledCount})
}

func (h *Handler) unbindProjectSkill(c *gin.Context) {
	p := auth.MustPrincipal(c)
	projID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	skillID, _ := strconv.ParseUint(c.Param("skillId"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND project_id = ? AND skill_id = ?", p.User.TenantID, projID, skillID).Delete(&model.ProjectSkill{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) deleteSkill(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Model(&model.Skill{}).Where("id = ?", id).Update("deleted", true).Error
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) listSkillVersions(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var items []model.SkillVersion
	_ = h.db.Where("skill_id = ?", id).Order("version_no DESC").Find(&items).Error
	httpx.OK(c, gin.H{"items": items})
}

func (h *Handler) toggleSkill(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var sk model.Skill
	if err := h.db.First(&sk, id).Error; err != nil {
		httpx.NotFound(c, "Skill 不存在")
		return
	}
	sk.Enabled = !sk.Enabled
	_ = h.db.Save(&sk).Error
	httpx.OK(c, sk)
}

func (h *Handler) deploySkill(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var sk model.Skill
	if err := h.db.First(&sk, id).Error; err != nil {
		httpx.NotFound(c, "Skill 不存在")
		return
	}
	var ver model.SkillVersion
	_ = h.db.First(&ver, sk.CurrentVersionID).Error
	targets := auth.DecodeStringSlice(sk.TargetsJSON)
	agentIDs := auth.DecodeStringSlice(sk.ScopeAgentJSON)
	if sk.ScopeAll && h.termHub != nil {
		agentIDs = h.termHub.OnlineAgentIDs()
	}
	pushed := 0
	for _, aid := range agentIDs {
		if h.termHub != nil && h.termHub.IsAgentOnline(aid) {
			if h.termHub.SendFireAndForget(aid, "sync_skills", "", map[string]any{
				"name":     sk.Name,
				"skill_md": ver.SkillMD,
				"targets":  targets,
				"enabled":  sk.Enabled,
			}) == nil {
				pushed++
			}
		}
	}
	httpx.OK(c, gin.H{"skill": sk.Name, "pushed_nodes": pushed})
}

// ==================== Managed Node Env ====================

func (h *Handler) envOverview(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var states []model.AgentEnvState
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&states).Error
	var varCount int64
	h.db.Model(&model.NodeEnvVar{}).Where("tenant_id = ?", p.User.TenantID).Count(&varCount)
	httpx.OK(c, gin.H{"var_count": varCount, "nodes": states})
}

func (h *Handler) listEnvVars(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var items []model.NodeEnvVar
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("project_id ASC, name ASC").Find(&items).Error
	type envOut struct {
		model.NodeEnvVar
		MaskedValue string `json:"masked_value"`
	}
	out := make([]envOut, 0, len(items))
	for i := range items {
		items[i].NodeIDs = auth.DecodeStringSlice(items[i].NodeIDsJSON)
		mv := "******"
		if len(items[i].Value) > 6 {
			mv = items[i].Value[:2] + "****" + items[i].Value[len(items[i].Value)-2:]
		}
		out = append(out, envOut{NodeEnvVar: items[i], MaskedValue: mv})
	}
	httpx.OK(c, gin.H{"items": out})
}

func (h *Handler) upsertEnvVar(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		ProjectID   uint64            `json:"project_id"`
		Name        string            `json:"name" binding:"required"`
		Value       string            `json:"value" binding:"required"`
		Description string            `json:"description"`
		NodeScope   int               `json:"node_scope"`
		NodeIDs     []string          `json:"node_ids"`
		Overrides   map[string]string `json:"overrides"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "变量名与值必填")
		return
	}
	name := strings.ToUpper(strings.TrimSpace(req.Name))
	var existing model.NodeEnvVar
	err := h.db.Where("tenant_id = ? AND project_id = ? AND name = ?", p.User.TenantID, req.ProjectID, name).First(&existing).Error
	if err != nil {
		existing = model.NodeEnvVar{TenantID: p.User.TenantID, ProjectID: req.ProjectID, Name: name}
	}
	existing.Value = req.Value
	existing.Description = req.Description
	existing.NodeScope = req.NodeScope
	existing.NodeIDsJSON = auth.EncodeStringSlice(req.NodeIDs)
	ovB, _ := json.Marshal(req.Overrides)
	existing.OverridesJSON = string(ovB)
	existing.UpdatedBy = p.User.ID
	_ = h.db.Save(&existing).Error
	_ = h.db.Model(&model.AgentEnvState{}).Where("tenant_id = ?", p.User.TenantID).Update("sync_status", "pending").Error
	h.audit.Record(c, "governance", "env_upsert", fmt.Sprintf("配置托管环境变量 %s (project=%d)", name, req.ProjectID), auth.SensitiveConfig)
	httpx.OK(c, existing)
}

func (h *Handler) deleteEnvVar(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Delete(&model.NodeEnvVar{}, id).Error
	h.audit.Record(c, "governance", "env_delete", fmt.Sprintf("删除托管环境变量 #%d", id), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"deleted": id})
}

func (h *Handler) revealEnvVar(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var v model.NodeEnvVar
	if err := h.db.First(&v, id).Error; err != nil {
		httpx.NotFound(c, "变量不存在")
		return
	}
	h.audit.Record(c, "governance", "env_reveal", "查看托管环境变量明文: "+v.Name, auth.SensitiveAuth)
	httpx.OK(c, gin.H{"id": v.ID, "name": v.Name, "value": v.Value})
}

func (h *Handler) syncEnvToNodes(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var vars []model.NodeEnvVar
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&vars).Error
	if h.termHub == nil {
		httpx.OK(c, gin.H{"pushed_nodes": 0})
		return
	}
	online := h.termHub.OnlineAgentIDs()
	pushed := 0
	for _, aid := range online {
		// Group env files by project_id (0 -> global.env, N -> pN.env)
		files := map[string]map[string]string{}
		for _, v := range vars {
			if v.NodeScope == 1 {
				allowed := auth.DecodeStringSlice(v.NodeIDsJSON)
				found := false
				for _, x := range allowed {
					if x == aid {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			val := v.Value
			if v.OverridesJSON != "" {
				var ov map[string]string
				if json.Unmarshal([]byte(v.OverridesJSON), &ov) == nil {
					if o, ok := ov[aid]; ok && o != "" {
						val = o
					}
				}
			}
			fname := "global.env"
			if v.ProjectID > 0 {
				fname = fmt.Sprintf("p%d.env", v.ProjectID)
			}
			if files[fname] == nil {
				files[fname] = map[string]string{}
			}
			files[fname][v.Name] = val
		}
		if h.termHub.SendFireAndForget(aid, "sync_env", "", map[string]any{"files": files}) == nil {
			now := time.Now()
			_ = h.db.Model(&model.AgentEnvState{}).Where("agent_id = ?", aid).Updates(map[string]any{
				"sync_status": "synced", "drifted_vars_json": "[]", "last_scanned_at": &now,
			}).Error
			pushed++
		}
	}
	httpx.OK(c, gin.H{"pushed_nodes": pushed})
}
