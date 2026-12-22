package auth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type Handler struct {
	db    *gorm.DB
	cfg   *config.Config
	svc   *Service
	audit *AuditLogger
}

func NewHandler(db *gorm.DB, cfg *config.Config, svc *Service, audit *AuditLogger) *Handler {
	return &Handler{db: db, cfg: cfg, svc: svc, audit: audit}
}

func (h *Handler) RegisterPublicRoutes(rg *gin.RouterGroup) {
	rg.GET("/version", h.Version)
	rg.GET("/auth/login-config", h.LoginConfig)
	rg.POST("/auth/login", h.Login)
	rg.POST("/auth/register", h.Register)
	rg.GET("/auth/oauth/:provider/authorize", h.OAuthAuthorize)
	rg.POST("/auth/oauth/:provider/callback", h.OAuthCallback)
}

func (h *Handler) RegisterProtectedRoutes(rg *gin.RouterGroup) {
	rg.POST("/auth/logout", h.Logout)
	rg.GET("/auth/current-user", h.CurrentUser)
	rg.PUT("/auth/me/nickname", h.UpdateMyNickname)
	rg.PUT("/auth/me/avatar", h.UpdateMyAvatar)
	rg.PUT("/auth/me/profile", h.UpdateMyProfile)
	rg.PUT("/auth/me/password", h.UpdateMyPassword)

	// Users
	rg.GET("/users", RequireGlobalPerm(PermUserView), h.ListUsers)
	rg.POST("/users", RequireGlobalPerm(PermUserManage), h.CreateUser)
	rg.PUT("/users/:id/role", RequireGlobalPerm(PermUserManage), h.UpdateUserRole)
	rg.PUT("/users/:id/status", RequireGlobalPerm(PermUserManage), h.UpdateUserStatus)
	rg.PUT("/users/:id/nickname", RequireGlobalPerm(PermUserManage), h.UpdateUserNickname)
	rg.PUT("/users/:id/remark", RequireGlobalPerm(PermUserManage), h.UpdateUserRemark)
	rg.PUT("/users/:id/projects", RequireGlobalPerm(PermUserManage), h.SetUserProjects)
	rg.POST("/users/:id/reset-password", RequireGlobalPerm(PermUserManage), h.ResetUserPassword)

	// Roles
	rg.GET("/roles/permission-tree", h.GetPermissionTree)
	rg.GET("/roles/options", h.ListRoleOptions)
	rg.GET("/roles", RequireGlobalPerm(PermRoleView), h.ListRoles)
	rg.POST("/roles", RequireGlobalPerm(PermRoleManage), h.CreateRole)
	rg.PUT("/roles/:id", RequireGlobalPerm(PermRoleManage), h.UpdateRole)
	rg.DELETE("/roles/:id", RequireGlobalPerm(PermRoleManage), h.DeleteRole)

	// OpLogs
	rg.GET("/oplogs", RequireGlobalPerm(PermLogView), h.ListOpLogs)
	rg.GET("/oplogs/filters", RequireGlobalPerm(PermLogView), h.OpLogFilters)

	// System Brand & OAuth settings
	rg.GET("/system-settings/brand", h.GetBrandSettings)
	rg.PUT("/admin/system-settings/brand", RequireGlobalPerm(PermSystemSettings), h.SaveBrandSettings)
	rg.GET("/admin/system-settings/oauth", RequireGlobalPerm(PermSystemSettings), h.GetOAuthSettings)
	rg.PUT("/admin/system-settings/oauth", RequireGlobalPerm(PermSystemSettings), h.SaveOAuthSettings)
}

func (h *Handler) Version(c *gin.Context) {
	httpx.OK(c, gin.H{
		"version":       config.BuildVersion,
		"platform_name": h.loadPlatformName(),
	})
}

type BrandConfig struct {
	PlatformName     string `json:"platform_name"`
	Subtitle         string `json:"subtitle"`
	SiderTagline     string `json:"sider_tagline"`
	Logo             string `json:"logo"`
	VersionLabel     string `json:"version_label"`
	FooterText       string `json:"footer_text"`
	RegisterEnabled  *bool  `json:"register_enabled,omitempty"`
	WatermarkEnabled bool   `json:"watermark_enabled"`
}

func (h *Handler) loadBrandConfig() BrandConfig {
	defName := h.cfg.Server.PlatformName
	if defName == "" {
		defName = config.DefaultPlatformName
	}
	regEnabled := h.cfg.Auth.RegisterEnabled
	out := BrandConfig{
		PlatformName:    defName,
		Subtitle:        "智能项目研发与自动化交付平台",
		SiderTagline:    "研发自动化中枢",
		Logo:            "preset:orbit",
		VersionLabel:    "v1.0",
		FooterText:      "",
		RegisterEnabled: &regEnabled,
	}
	var s model.SystemSetting
	if err := h.db.Where("key = ? AND tenant_id = ?", "brand", model.DefaultTenantID).First(&s).Error; err == nil {
		var saved BrandConfig
		if json.Unmarshal([]byte(s.ValueJSON), &saved) == nil {
			if strings.TrimSpace(saved.PlatformName) != "" {
				out.PlatformName = strings.TrimSpace(saved.PlatformName)
			}
			if strings.TrimSpace(saved.Subtitle) != "" {
				out.Subtitle = strings.TrimSpace(saved.Subtitle)
			}
			if strings.TrimSpace(saved.SiderTagline) != "" {
				out.SiderTagline = strings.TrimSpace(saved.SiderTagline)
			}
			if strings.TrimSpace(saved.Logo) != "" {
				out.Logo = strings.TrimSpace(saved.Logo)
			}
			if strings.TrimSpace(saved.VersionLabel) != "" {
				out.VersionLabel = strings.TrimSpace(saved.VersionLabel)
			}
			out.FooterText = strings.TrimSpace(saved.FooterText)
			if saved.RegisterEnabled != nil {
				v := *saved.RegisterEnabled
				out.RegisterEnabled = &v
			}
		}
	}
	return out
}

func (h *Handler) loadPlatformName() string {
	return h.loadBrandConfig().PlatformName
}

func (h *Handler) loadOAuthSettings() config.OAuthConfig {
	out := h.cfg.OAuth
	var s model.SystemSetting
	if err := h.db.Where("key = ? AND tenant_id = ?", "oauth", model.DefaultTenantID).First(&s).Error; err == nil {
		_ = json.Unmarshal([]byte(s.ValueJSON), &out)
	}
	return out
}

func (h *Handler) LoginConfig(c *gin.Context) {
	oauth := h.loadOAuthSettings()
	brand := h.loadBrandConfig()
	regEnabled := h.cfg.Auth.RegisterEnabled
	if brand.RegisterEnabled != nil {
		regEnabled = *brand.RegisterEnabled
	}
	httpx.OK(c, gin.H{
		"platform_name":          brand.PlatformName,
		"subtitle":               brand.Subtitle,
		"sider_tagline":          brand.SiderTagline,
		"logo":                   brand.Logo,
		"version_label":          brand.VersionLabel,
		"footer_text":            brand.FooterText,
		"password_login_enabled": true,
		"register_enabled":       regEnabled,
		"feishu_oauth_enabled":   oauth.Feishu.Enabled && oauth.Feishu.AppID != "",
		"dingtalk_oauth_enabled": oauth.DingTalk.Enabled && oauth.DingTalk.AppID != "",
		"version":                config.BuildVersion,
	})
}

func (h *Handler) OAuthAuthorize(c *gin.Context) {
	provider := c.Param("provider")
	oauth := h.loadOAuthSettings()
	switch provider {
	case "feishu":
		if !oauth.Feishu.Enabled || oauth.Feishu.AppID == "" {
			httpx.BadRequest(c, "飞书 OAuth 尚未启用或未配置 AppID，请在系统设置中配置")
			return
		}
		url := fmt.Sprintf("https://open.feishu.cn/open-apis/authen/v1/authorize?app_id=%s&redirect_uri=%s&state=feishu",
			oauth.Feishu.AppID, oauth.Feishu.RedirectURI)
		httpx.OK(c, gin.H{"authorize_url": url})
	case "dingtalk":
		if !oauth.DingTalk.Enabled || oauth.DingTalk.AppID == "" {
			httpx.BadRequest(c, "钉钉 OAuth 尚未启用或未配置 AppID，请在系统设置中配置")
			return
		}
		url := fmt.Sprintf("https://login.dingtalk.com/oauth2/auth?client_id=%s&redirect_uri=%s&response_type=code&scope=openid&state=dingtalk",
			oauth.DingTalk.AppID, oauth.DingTalk.RedirectURI)
		httpx.OK(c, gin.H{"authorize_url": url})
	default:
		httpx.BadRequest(c, "不支持的 OAuth 平台")
	}
}

func (h *Handler) OAuthCallback(c *gin.Context) {
	provider := c.Param("provider")
	if provider != "feishu" && provider != "dingtalk" {
		httpx.BadRequest(c, "不支持的 OAuth 平台")
		return
	}
	var req struct {
		Code       string `json:"code"`
		ExternalID string `json:"external_id"`
		Nickname   string `json:"nickname"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		httpx.BadRequest(c, "缺少授权 code")
		return
	}
	oauth := h.loadOAuthSettings()
	var appCfg config.OAuthAppConfig
	if provider == "feishu" {
		appCfg = oauth.Feishu
	} else {
		appCfg = oauth.DingTalk
	}
	if !appCfg.Enabled || appCfg.AppID == "" {
		httpx.BadRequest(c, "该企业 OAuth 登录未启用")
		return
	}
	extID := strings.TrimSpace(req.ExternalID)
	if extID == "" {
		extID = provider + "_" + strings.TrimSpace(req.Code)
	}
	nick := strings.TrimSpace(req.Nickname)
	if nick == "" {
		nick = provider + "用户"
	}

	var user model.User
	err := h.db.Where("tenant_id = ? AND source = ? AND external_id = ?", model.DefaultTenantID, provider, extID).First(&user).Error
	if err == gorm.ErrRecordNotFound {
		var rdRole model.Role
		_ = h.db.Where("tenant_id = ? AND code = ?", model.DefaultTenantID, "rd_member").First(&rdRole).Error
		hash, _ := HashPassword(fmt.Sprintf("%d-%s", time.Now().UnixNano(), extID))
		user = model.User{
			TenantID:     model.DefaultTenantID,
			Username:     extID,
			Nickname:     nick,
			PasswordHash: hash,
			Source:       provider,
			ExternalID:   extID,
			RoleID:       rdRole.ID,
			Status:       model.UserStatusActive,
		}
		if err := h.db.Create(&user).Error; err != nil {
			httpx.InternalError(c, "OAuth 创建账号失败")
			return
		}
	} else if err != nil {
		httpx.InternalError(c, "查询 OAuth 用户失败")
		return
	}
	now := time.Now()
	_ = h.db.Model(&user).Update("last_login_at", now).Error
	token, err := h.svc.IssueToken(&user)
	if err != nil {
		httpx.InternalError(c, "签发令牌失败")
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(CookieName, token, h.cfg.Auth.TokenExpireHrs*3600, "/", "", h.cfg.Auth.CookieSecure, true)
	h.audit.RecordAs(user.TenantID, user.ID, user.Nickname, c.ClientIP(), "认证", "OAuth登录", fmt.Sprintf("经 %s 登录成功", provider), SensitiveAuth)
	p, _ := h.svc.LoadPrincipal(user.ID)
	httpx.OK(c, gin.H{"token": token, "user": h.buildUserView(p)})
}

func (h *Handler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Username) == "" || req.Password == "" {
		httpx.BadRequest(c, "请输入用户名和密码")
		return
	}
	user, err := h.svc.AuthenticatePassword(req.Username, req.Password)
	if err != nil {
		httpx.Fail(c, http.StatusUnauthorized, err.Error())
		return
	}
	token, err := h.svc.IssueToken(user)
	if err != nil {
		httpx.InternalError(c, "签发登录令牌失败")
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(CookieName, token, h.cfg.Auth.TokenExpireHrs*3600, "/", "", h.cfg.Auth.CookieSecure, true)
	h.audit.RecordAs(user.TenantID, user.ID, user.Nickname, c.ClientIP(), "认证", "登录", fmt.Sprintf("用户 %s 密码登录成功", user.Username), SensitiveAuth)

	p, _ := h.svc.LoadPrincipal(user.ID)
	httpx.OK(c, gin.H{
		"token": token,
		"user":  h.buildUserView(p),
	})
}

func (h *Handler) Register(c *gin.Context) {
	brand := h.loadBrandConfig()
	regEnabled := h.cfg.Auth.RegisterEnabled
	if brand.RegisterEnabled != nil {
		regEnabled = *brand.RegisterEnabled
	}
	if !regEnabled {
		httpx.Forbidden(c, "当前未开启自助注册，请联系管理员创建账号")
		return
	}
	var req struct {
		Username string `json:"username"`
		Nickname string `json:"nickname"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if len(req.Username) < 3 || len(req.Username) > 32 {
		httpx.BadRequest(c, "登录名长度需为 3~32 位")
		return
	}
	if len(req.Password) < 6 {
		httpx.BadRequest(c, "密码长度至少 6 位")
		return
	}
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	var count int64
	h.db.Model(&model.User{}).Where("tenant_id = ? AND username = ?", model.DefaultTenantID, req.Username).Count(&count)
	if count > 0 {
		httpx.BadRequest(c, "该登录名已存在")
		return
	}
	var defaultRole model.Role
	if err := h.db.Where("tenant_id = ? AND code = ?", model.DefaultTenantID, "rd_member").First(&defaultRole).Error; err != nil {
		httpx.InternalError(c, "未找到默认角色")
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httpx.InternalError(c, "密码加密失败")
		return
	}
	u := model.User{
		TenantID:     model.DefaultTenantID,
		Username:     req.Username,
		Nickname:     req.Nickname,
		PasswordHash: hash,
		Source:       "password",
		RoleID:       defaultRole.ID,
		Status:       model.UserStatusActive,
	}
	if err := h.db.Create(&u).Error; err != nil {
		httpx.InternalError(c, "注册失败")
		return
	}
	h.audit.RecordAs(u.TenantID, u.ID, u.Nickname, c.ClientIP(), "认证", "注册", fmt.Sprintf("新用户 %s 自助注册", u.Username), SensitiveAuth)
	httpx.OK(c, gin.H{"id": u.ID, "username": u.Username, "nickname": u.Nickname})
}

func (h *Handler) Logout(c *gin.Context) {
	h.audit.Record(c, "认证", "退出登录", "用户主动退出登录", SensitiveAuth)
	c.SetCookie(CookieName, "", -1, "/", "", h.cfg.Auth.CookieSecure, true)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) CurrentUser(c *gin.Context) {
	p := MustPrincipal(c)
	httpx.OK(c, h.buildUserView(p))
}

func (h *Handler) buildUserView(p *Principal) gin.H {
	if p == nil {
		return gin.H{}
	}
	var projCount int64
	if p.IsSystemAdmin {
		h.db.Model(&model.Project{}).Where("tenant_id = ?", p.User.TenantID).Count(&projCount)
	} else {
		h.db.Model(&model.ProjectMember{}).Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Count(&projCount)
	}
	globalPerms := p.Role.Permissions
	var perms []string
	if p.IsSystemAdmin {
		perms = AllPermissionKeys()
		globalPerms = perms
	} else {
		// Merge project-scoped permissions granted via project_members (project_role_id / extra_perms)
		// so users with a low global role (e.g. readonly) who hold proj_owner/proj_dev on a project
		// can see corresponding navigation entries & project-scoped UI controls without ever escalating
		// global/system-only permissions (like model:manage, user:manage, system:settings).
		permSet := make(map[string]bool, len(globalPerms)+16)
		for _, k := range globalPerms {
			permSet[k] = true
		}
		projScoped := ProjectScopedPermissionSet()
		var memberships []model.ProjectMember
		if h.db.Where("tenant_id = ? AND user_id = ?", p.User.TenantID, p.User.ID).Find(&memberships).Error == nil && len(memberships) > 0 {
			roleIDs := make([]uint64, 0, len(memberships))
			for _, m := range memberships {
				if m.ProjectRoleID > 0 {
					roleIDs = append(roleIDs, m.ProjectRoleID)
				}
				for _, k := range DecodeStringSlice(m.ExtraPermsJSON) {
					if projScoped[k] {
						permSet[k] = true
					}
				}
			}
			if len(roleIDs) > 0 {
				var proles []model.Role
				if h.db.Where("id IN ?", roleIDs).Find(&proles).Error == nil {
					for _, pr := range proles {
						for _, k := range DecodeStringSlice(pr.PermissionsJSON) {
							if projScoped[k] {
								permSet[k] = true
							}
						}
					}
				}
			}
		}
		perms = make([]string, 0, len(permSet))
		for k := range permSet {
			perms = append(perms, k)
		}
	}
	brand := h.loadBrandConfig()
	return gin.H{
		"id":                 p.User.ID,
		"tenant_id":          p.User.TenantID,
		"username":           p.User.Username,
		"nickname":           p.User.Nickname,
		"avatar":             p.User.Avatar,
		"source":             p.User.Source,
		"status":             p.User.Status,
		"role_id":            p.Role.ID,
		"role_name":          p.Role.Name,
		"role_code":          p.Role.Code,
		"is_system_admin":    p.IsSystemAdmin,
		"permissions":        perms,
		"global_permissions": globalPerms,
		"project_count":      projCount,
		"platform_name":   brand.PlatformName,
		"brand":           brand,
		"last_login_at":   p.User.LastLoginAt,
	}
}

func (h *Handler) UpdateMyNickname(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		Nickname string `json:"nickname"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Nickname) == "" {
		httpx.BadRequest(c, "昵称不能为空")
		return
	}
	req.Nickname = strings.TrimSpace(req.Nickname)
	if len([]rune(req.Nickname)) > 32 {
		httpx.BadRequest(c, "昵称最长 32 个字符")
		return
	}
	_ = h.db.Model(&model.User{}).Where("id = ?", p.User.ID).Update("nickname", req.Nickname).Error
	h.audit.Record(c, "个人设置", "修改昵称", fmt.Sprintf("昵称变更为 %s", req.Nickname), "")
	httpx.OK(c, gin.H{"nickname": req.Nickname})
}

func (h *Handler) UpdateMyAvatar(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		Avatar string `json:"avatar"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	av := strings.TrimSpace(req.Avatar)
	if len(av) > 200*1024 {
		httpx.BadRequest(c, "头像数据过大，请选择内置头像或不超过 150KB 的图片")
		return
	}
	_ = h.db.Model(&model.User{}).Where("id = ?", p.User.ID).Update("avatar", av).Error
	h.audit.Record(c, "个人设置", "修改头像", "更新个人头像", "")
	httpx.OK(c, gin.H{"avatar": av})
}

func (h *Handler) UpdateMyProfile(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		Nickname *string `json:"nickname"`
		Avatar   *string `json:"avatar"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	updates := map[string]any{}
	if req.Nickname != nil {
		nick := strings.TrimSpace(*req.Nickname)
		if nick == "" {
			httpx.BadRequest(c, "昵称不能为空")
			return
		}
		if len([]rune(nick)) > 32 {
			httpx.BadRequest(c, "昵称最长 32 个字符")
			return
		}
		updates["nickname"] = nick
	}
	if req.Avatar != nil {
		av := strings.TrimSpace(*req.Avatar)
		if len(av) > 200*1024 {
			httpx.BadRequest(c, "头像数据过大，请选择内置头像或不超过 150KB 的图片")
			return
		}
		updates["avatar"] = av
	}
	if len(updates) > 0 {
		_ = h.db.Model(&model.User{}).Where("id = ?", p.User.ID).Updates(updates).Error
		h.audit.Record(c, "个人设置", "更新资料", "更新个人头像或昵称", "")
	}
	var u model.User
	_ = h.db.First(&u, p.User.ID).Error
	httpx.OK(c, gin.H{"nickname": u.Nickname, "avatar": u.Avatar})
}

func (h *Handler) UpdateMyPassword(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.NewPassword) < 6 {
		httpx.BadRequest(c, "新密码长度至少 6 位")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(p.User.PasswordHash), []byte(req.OldPassword)); err != nil {
		httpx.BadRequest(c, "原密码不正确")
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		httpx.InternalError(c, "加密失败")
		return
	}
	_ = h.db.Model(&model.User{}).Where("id = ?", p.User.ID).Update("password_hash", hash).Error
	h.audit.Record(c, "个人设置", "修改密码", "修改个人登录密码", SensitiveAuth)
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Users ====================

type userProjectBinding struct {
	ProjectID       uint64 `json:"project_id"`
	ProjectName     string `json:"project_name"`
	ProjectCode     string `json:"project_code"`
	ProjectStatus   int    `json:"project_status"`
	ProjectRoleID   uint64 `json:"project_role_id"`
	ProjectRoleName string `json:"project_role_name"`
}

type userProjectBindingInput struct {
	ProjectID     uint64 `json:"project_id"`
	ProjectRoleID uint64 `json:"project_role_id"`
}

func (h *Handler) loadUserProjectBindingsMap(tenantID uint64, roleNameMap map[uint64]string) map[uint64][]userProjectBinding {
	var projects []model.Project
	_ = h.db.Select("id, name, code, status").Where("tenant_id = ?", tenantID).Find(&projects).Error
	projMap := make(map[uint64]model.Project, len(projects))
	for _, pr := range projects {
		projMap[pr.ID] = pr
	}
	var memberships []model.ProjectMember
	_ = h.db.Where("tenant_id = ?", tenantID).Order("project_id ASC, id ASC").Find(&memberships).Error
	res := make(map[uint64][]userProjectBinding)
	for _, m := range memberships {
		pr, ok := projMap[m.ProjectID]
		if !ok {
			continue
		}
		res[m.UserID] = append(res[m.UserID], userProjectBinding{
			ProjectID:       m.ProjectID,
			ProjectName:     pr.Name,
			ProjectCode:     pr.Code,
			ProjectStatus:   pr.Status,
			ProjectRoleID:   m.ProjectRoleID,
			ProjectRoleName: roleNameMap[m.ProjectRoleID],
		})
	}
	return res
}

func (h *Handler) validateProjectBindings(p *Principal, raw []userProjectBindingInput) ([]userProjectBindingInput, map[uint64]string, error) {
	if len(raw) == 0 {
		return nil, map[uint64]string{}, nil
	}
	var projects []model.Project
	_ = h.db.Select("id, name").Where("tenant_id = ?", p.User.TenantID).Find(&projects).Error
	projNameMap := make(map[uint64]string, len(projects))
	for _, pr := range projects {
		projNameMap[pr.ID] = pr.Name
	}
	var projRoles []model.Role
	_ = h.db.Select("id, name").Where("tenant_id = ? AND scope = ?", p.User.TenantID, model.RoleScopeProject).Find(&projRoles).Error
	validProjRole := make(map[uint64]bool, len(projRoles))
	for _, r := range projRoles {
		validProjRole[r.ID] = true
	}

	seen := make(map[uint64]bool, len(raw))
	cleaned := make([]userProjectBindingInput, 0, len(raw))
	for _, item := range raw {
		if item.ProjectID == 0 || seen[item.ProjectID] {
			continue
		}
		if _, ok := projNameMap[item.ProjectID]; !ok {
			return nil, nil, fmt.Errorf("项目 #%d 不存在", item.ProjectID)
		}
		if !p.IsSystemAdmin && !h.svc.HasProjectPerm(p, item.ProjectID, PermProjectAssignMember) {
			return nil, nil, fmt.Errorf("缺少项目「%s」的成员分配权限", projNameMap[item.ProjectID])
		}
		if item.ProjectRoleID > 0 && !validProjRole[item.ProjectRoleID] {
			return nil, nil, fmt.Errorf("角色 #%d 不是有效的项目角色", item.ProjectRoleID)
		}
		seen[item.ProjectID] = true
		cleaned = append(cleaned, item)
	}
	return cleaned, projNameMap, nil
}

func (h *Handler) ListUsers(c *gin.Context) {
	p := MustPrincipal(c)
	keyword := strings.TrimSpace(c.Query("keyword"))
	statusStr := c.Query("status")
	roleIDStr := c.Query("role_id")

	q := h.db.Model(&model.User{}).Where("tenant_id = ?", p.User.TenantID)
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("username LIKE ? OR nickname LIKE ? OR remark LIKE ?", like, like, like)
	}
	if statusStr != "" {
		if st, err := strconv.Atoi(statusStr); err == nil {
			q = q.Where("status = ?", st)
		}
	}
	if roleIDStr != "" {
		if rid, err := strconv.ParseUint(roleIDStr, 10, 64); err == nil {
			q = q.Where("role_id = ?", rid)
		}
	}
	var users []model.User
	if err := q.Order("id ASC").Find(&users).Error; err != nil {
		httpx.InternalError(c, "查询用户失败")
		return
	}
	var roles []model.Role
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&roles).Error
	roleNameMap := map[uint64]string{}
	for _, r := range roles {
		roleNameMap[r.ID] = r.Name
	}
	projBindingsMap := h.loadUserProjectBindingsMap(p.User.TenantID, roleNameMap)

	type userRow struct {
		model.User
		RoleName     string               `json:"role_name"`
		Projects     []userProjectBinding `json:"projects"`
		ProjectCount int                  `json:"project_count"`
	}
	items := make([]userRow, 0, len(users))
	for _, u := range users {
		projs := projBindingsMap[u.ID]
		if projs == nil {
			projs = []userProjectBinding{}
		}
		items = append(items, userRow{
			User:         u,
			RoleName:     roleNameMap[u.RoleID],
			Projects:     projs,
			ProjectCount: len(projs),
		})
	}
	httpx.OK(c, gin.H{"items": items, "total": len(items)})
}

func (h *Handler) CreateUser(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		Username        string                    `json:"username"`
		Nickname        string                    `json:"nickname"`
		Password        string                    `json:"password"`
		RoleID          uint64                    `json:"role_id"`
		Remark          string                    `json:"remark"`
		ProjectBindings []userProjectBindingInput `json:"project_bindings"`
		ProjectIDs      []uint64                  `json:"project_ids"`
		ProjectRoleID   uint64                    `json:"project_role_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if len(req.Username) < 3 || len(req.Password) < 6 {
		httpx.BadRequest(c, "用户名至少 3 位、密码至少 6 位")
		return
	}
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	var role model.Role
	if err := h.db.Where("tenant_id = ? AND id = ? AND scope = ?", p.User.TenantID, req.RoleID, model.RoleScopeGlobal).First(&role).Error; err != nil {
		httpx.BadRequest(c, "请选择有效的全局角色")
		return
	}
	if err := h.checkCanAssignRole(p, &role); err != nil {
		httpx.Forbidden(c, err.Error())
		return
	}
	var cnt int64
	h.db.Model(&model.User{}).Where("tenant_id = ? AND username = ?", p.User.TenantID, req.Username).Count(&cnt)
	if cnt > 0 {
		httpx.BadRequest(c, "用户名已存在")
		return
	}

	rawBindings := req.ProjectBindings
	if len(rawBindings) == 0 && len(req.ProjectIDs) > 0 {
		for _, pid := range req.ProjectIDs {
			rawBindings = append(rawBindings, userProjectBindingInput{
				ProjectID:     pid,
				ProjectRoleID: req.ProjectRoleID,
			})
		}
	}
	bindings, projNameMap, err := h.validateProjectBindings(p, rawBindings)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}

	hash, err := HashPassword(req.Password)
	if err != nil {
		httpx.InternalError(c, "加密失败")
		return
	}
	u := model.User{
		TenantID:     p.User.TenantID,
		Username:     req.Username,
		Nickname:     req.Nickname,
		PasswordHash: hash,
		Source:       "password",
		RoleID:       role.ID,
		Status:       model.UserStatusActive,
		Remark:       strings.TrimSpace(req.Remark),
	}
	now := time.Now()
	if err := h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&u).Error; err != nil {
			return err
		}
		for _, b := range bindings {
			if err := tx.Create(&model.ProjectMember{
				TenantID:      p.User.TenantID,
				ProjectID:     b.ProjectID,
				UserID:        u.ID,
				ProjectRoleID: b.ProjectRoleID,
				JoinedAt:      now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		httpx.InternalError(c, "创建用户失败")
		return
	}
	auditNote := fmt.Sprintf("创建用户 %s(%s)，全局角色：%s", u.Username, u.Nickname, role.Name)
	if len(bindings) > 0 {
		names := make([]string, 0, len(bindings))
		for _, b := range bindings {
			names = append(names, projNameMap[b.ProjectID])
		}
		auditNote += fmt.Sprintf("，同步加入项目：%s", strings.Join(names, "、"))
	}
	h.audit.Record(c, "用户管理", "创建用户", auditNote, SensitiveUser)
	httpx.OK(c, u)
}

func (h *Handler) SetUserProjects(c *gin.Context) {
	p := MustPrincipal(c)
	uid, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpx.BadRequest(c, "无效用户 ID")
		return
	}
	var target model.User
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).First(&target).Error; err != nil {
		httpx.NotFound(c, "用户不存在")
		return
	}
	var req struct {
		Bindings []userProjectBindingInput `json:"bindings"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	cleaned, projNameMap, err := h.validateProjectBindings(p, req.Bindings)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}

	var existing []model.ProjectMember
	_ = h.db.Where("tenant_id = ? AND user_id = ?", p.User.TenantID, target.ID).Find(&existing).Error
	existingMap := make(map[uint64]model.ProjectMember, len(existing))
	for _, em := range existing {
		existingMap[em.ProjectID] = em
	}
	wantedMap := make(map[uint64]userProjectBindingInput, len(cleaned))
	for _, b := range cleaned {
		wantedMap[b.ProjectID] = b
	}

	// Ensure caller also has permission to remove memberships being dropped
	for pid := range existingMap {
		if _, keep := wantedMap[pid]; !keep {
			if !p.IsSystemAdmin && !h.svc.HasProjectPerm(p, pid, PermProjectAssignMember) {
				httpx.Forbidden(c, fmt.Sprintf("缺少移除项目 #%d 成员的权限", pid))
				return
			}
		}
	}

	now := time.Now()
	if err := h.db.Transaction(func(tx *gorm.DB) error {
		// Remove dropped memberships
		for pid, em := range existingMap {
			if _, keep := wantedMap[pid]; !keep {
				if err := tx.Delete(&em).Error; err != nil {
					return err
				}
			}
		}
		// Add new or update project_role_id (preserving extra_perms_json & joined_at)
		for _, b := range cleaned {
			if em, ok := existingMap[b.ProjectID]; ok {
				if em.ProjectRoleID != b.ProjectRoleID {
					if err := tx.Model(&model.ProjectMember{}).Where("id = ?", em.ID).Update("project_role_id", b.ProjectRoleID).Error; err != nil {
						return err
					}
				}
			} else {
				if err := tx.Create(&model.ProjectMember{
					TenantID:      p.User.TenantID,
					ProjectID:     b.ProjectID,
					UserID:        target.ID,
					ProjectRoleID: b.ProjectRoleID,
					JoinedAt:      now,
				}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		httpx.InternalError(c, "保存项目绑定失败")
		return
	}

	var roles []model.Role
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Find(&roles).Error
	roleNameMap := map[uint64]string{}
	for _, r := range roles {
		roleNameMap[r.ID] = r.Name
	}
	updated := h.loadUserProjectBindingsMap(p.User.TenantID, roleNameMap)[target.ID]
	if updated == nil {
		updated = []userProjectBinding{}
	}
	names := make([]string, 0, len(cleaned))
	for _, b := range cleaned {
		names = append(names, projNameMap[b.ProjectID])
	}
	summary := "已清空项目归属"
	if len(names) > 0 {
		summary = fmt.Sprintf("所属项目更新为：%s（共 %d 个）", strings.Join(names, "、"), len(names))
	}
	h.audit.Record(c, "用户管理", "分配项目", fmt.Sprintf("用户 %s(%s) %s", target.Username, target.Nickname, summary), SensitiveRole)
	httpx.OK(c, gin.H{"projects": updated, "project_count": len(updated)})
}

func (h *Handler) checkCanAssignRole(p *Principal, role *model.Role) error {
	if p.IsSystemAdmin {
		return nil
	}
	if role.Code == "sys_admin" {
		return fmt.Errorf("只有系统管理员可以分配系统管理员角色")
	}
	for _, perm := range DecodeStringSlice(role.PermissionsJSON) {
		if !p.HasGlobalPerm(perm) {
			return fmt.Errorf("无法分配包含超出自身权限（%s）的角色", perm)
		}
	}
	return nil
}

func (h *Handler) UpdateUserRole(c *gin.Context) {
	p := MustPrincipal(c)
	uid, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpx.BadRequest(c, "无效用户 ID")
		return
	}
	var req struct {
		RoleID uint64 `json:"role_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	var target model.User
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).First(&target).Error; err != nil {
		httpx.NotFound(c, "用户不存在")
		return
	}
	if target.IsSeedAdmin {
		httpx.Forbidden(c, "种子系统管理员角色不可修改")
		return
	}
	var role model.Role
	if err := h.db.Where("tenant_id = ? AND id = ? AND scope = ?", p.User.TenantID, req.RoleID, model.RoleScopeGlobal).First(&role).Error; err != nil {
		httpx.BadRequest(c, "无效的全局角色")
		return
	}
	if err := h.checkCanAssignRole(p, &role); err != nil {
		httpx.Forbidden(c, err.Error())
		return
	}
	_ = h.db.Model(&target).Update("role_id", role.ID).Error
	h.audit.Record(c, "用户管理", "修改角色", fmt.Sprintf("将用户 %s(%d) 角色修改为 %s", target.Nickname, target.ID, role.Name), SensitiveRole)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateUserStatus(c *gin.Context) {
	p := MustPrincipal(c)
	uid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req struct {
		Status int `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Status != model.UserStatusActive && req.Status != model.UserStatusDisabled) {
		httpx.BadRequest(c, "状态值非法")
		return
	}
	var target model.User
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).First(&target).Error; err != nil {
		httpx.NotFound(c, "用户不存在")
		return
	}
	if target.IsSeedAdmin || target.ID == p.User.ID {
		httpx.Forbidden(c, "不能禁用种子管理员或当前登录账号")
		return
	}
	_ = h.db.Model(&target).Update("status", req.Status).Error
	h.audit.Record(c, "用户管理", "切换状态", fmt.Sprintf("将用户 %s 状态改为 %d", target.Nickname, req.Status), SensitiveUser)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateUserNickname(c *gin.Context) {
	p := MustPrincipal(c)
	uid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req struct {
		Nickname string `json:"nickname"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Nickname) == "" {
		httpx.BadRequest(c, "昵称不能为空")
		return
	}
	_ = h.db.Model(&model.User{}).Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).Update("nickname", strings.TrimSpace(req.Nickname)).Error
	h.audit.Record(c, "用户管理", "修改昵称", fmt.Sprintf("修改用户 #%d 昵称为 %s", uid, req.Nickname), "")
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) UpdateUserRemark(c *gin.Context) {
	p := MustPrincipal(c)
	uid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req struct {
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	_ = h.db.Model(&model.User{}).Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).Update("remark", strings.TrimSpace(req.Remark)).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) ResetUserPassword(c *gin.Context) {
	p := MustPrincipal(c)
	uid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var req struct {
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Password) < 6 {
		httpx.BadRequest(c, "新密码至少 6 位")
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		httpx.InternalError(c, "加密失败")
		return
	}
	res := h.db.Model(&model.User{}).Where("tenant_id = ? AND id = ?", p.User.TenantID, uid).Update("password_hash", hash)
	if res.RowsAffected == 0 {
		httpx.NotFound(c, "用户不存在")
		return
	}
	h.audit.Record(c, "用户管理", "重置密码", fmt.Sprintf("重置用户 #%d 密码", uid), SensitiveUser)
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Roles ====================

func (h *Handler) GetPermissionTree(c *gin.Context) {
	httpx.OK(c, PermissionTree())
}

func (h *Handler) ListRoleOptions(c *gin.Context) {
	p := MustPrincipal(c)
	q := h.db.Model(&model.Role{}).Where("tenant_id = ?", p.User.TenantID)
	if scopeStr := c.Query("scope"); scopeStr != "" {
		if sc, err := strconv.Atoi(scopeStr); err == nil {
			q = q.Where("scope = ?", sc)
		}
	}
	var roles []model.Role
	_ = q.Order("scope ASC, priority ASC, id ASC").Find(&roles).Error
	type opt struct {
		ID    uint64 `json:"id"`
		Name  string `json:"name"`
		Scope int    `json:"scope"`
	}
	res := make([]opt, 0, len(roles))
	for _, r := range roles {
		res = append(res, opt{ID: r.ID, Name: r.Name, Scope: r.Scope})
	}
	httpx.OK(c, res)
}

func (h *Handler) ListRoles(c *gin.Context) {
	p := MustPrincipal(c)
	q := h.db.Model(&model.Role{}).Where("tenant_id = ?", p.User.TenantID)
	if scopeStr := c.Query("scope"); scopeStr != "" {
		if sc, err := strconv.Atoi(scopeStr); err == nil {
			q = q.Where("scope = ?", sc)
		}
	}
	var roles []model.Role
	if err := q.Order("scope ASC, priority ASC, id ASC").Find(&roles).Error; err != nil {
		httpx.InternalError(c, "查询角色失败")
		return
	}
	type roleRow struct {
		model.Role
		UserCount int64 `json:"user_count"`
	}
	items := make([]roleRow, 0, len(roles))
	for _, r := range roles {
		r.Permissions = DecodeStringSlice(r.PermissionsJSON)
		var cnt int64
		if r.Scope == model.RoleScopeGlobal {
			h.db.Model(&model.User{}).Where("tenant_id = ? AND role_id = ?", p.User.TenantID, r.ID).Count(&cnt)
		} else {
			h.db.Model(&model.ProjectMember{}).Where("tenant_id = ? AND project_role_id = ?", p.User.TenantID, r.ID).Count(&cnt)
		}
		items = append(items, roleRow{Role: r, UserCount: cnt})
	}
	httpx.OK(c, gin.H{"items": items, "total": len(items)})
}

func (h *Handler) validateRolePermissions(p *Principal, scope int, perms []string) ([]string, error) {
	validAll := ValidPermissionSet()
	validProj := ProjectScopedPermissionSet()
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(perms))
	for _, k := range perms {
		if !validAll[k] {
			return nil, fmt.Errorf("无效权限键: %s", k)
		}
		if scope == model.RoleScopeProject && !validProj[k] {
			return nil, fmt.Errorf("项目角色不可授予全局级权限: %s", k)
		}
		if !p.IsSystemAdmin && !p.HasGlobalPerm(k) {
			return nil, fmt.Errorf("不能授予自身不具备的权限: %s", k)
		}
		if !seen[k] {
			seen[k] = true
			cleaned = append(cleaned, k)
		}
	}
	if len(cleaned) == 0 {
		return nil, fmt.Errorf("请至少选择一个权限")
	}
	return cleaned, nil
}

func (h *Handler) CreateRole(c *gin.Context) {
	p := MustPrincipal(c)
	var req struct {
		Name        string   `json:"name"`
		Scope       int      `json:"scope"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
		Priority    int      `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数格式错误")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 32 {
		httpx.BadRequest(c, "角色名称需为 1~32 个字符")
		return
	}
	if req.Scope == 0 {
		req.Scope = model.RoleScopeGlobal
	}
	if req.Scope != model.RoleScopeGlobal && req.Scope != model.RoleScopeProject {
		httpx.BadRequest(c, "适用范围非法")
		return
	}
	cleaned, err := h.validateRolePermissions(p, req.Scope, req.Permissions)
	if err != nil {
		httpx.BadRequest(c, err.Error())
		return
	}
	if req.Priority == 0 {
		req.Priority = 50
	}
	role := model.Role{
		TenantID:        p.User.TenantID,
		Name:            req.Name,
		Scope:           req.Scope,
		Description:     strings.TrimSpace(req.Description),
		PermissionsJSON: EncodeStringSlice(cleaned),
		Permissions:     cleaned,
		Priority:        req.Priority,
	}
	if err := h.db.Create(&role).Error; err != nil {
		httpx.BadRequest(c, "角色名称已存在或创建失败")
		return
	}
	h.audit.Record(c, "角色权限", "创建角色", fmt.Sprintf("创建角色 %s（范围 %d，共 %d 项权限）", role.Name, role.Scope, len(cleaned)), SensitiveRole)
	httpx.OK(c, role)
}

func (h *Handler) UpdateRole(c *gin.Context) {
	p := MustPrincipal(c)
	rid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var role model.Role
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, rid).First(&role).Error; err != nil {
		httpx.NotFound(c, "角色不存在")
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
		Priority    *int     `json:"priority"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if !role.IsBuiltin && strings.TrimSpace(req.Name) != "" {
		role.Name = strings.TrimSpace(req.Name)
	}
	role.Description = strings.TrimSpace(req.Description)
	if req.Priority != nil {
		role.Priority = *req.Priority
	}

	// Anti-escalation: cannot modify own role's permissions
	if req.Permissions != nil {
		if role.ID == p.Role.ID {
			httpx.Forbidden(c, "不能修改自己当前所用角色的权限，防止提权或锁死账号")
			return
		}
		if role.IsBuiltin && !p.IsSystemAdmin {
			httpx.Forbidden(c, "内置角色的权限仅系统管理员可调整")
			return
		}
		cleaned, err := h.validateRolePermissions(p, role.Scope, req.Permissions)
		if err != nil {
			httpx.BadRequest(c, err.Error())
			return
		}
		role.PermissionsJSON = EncodeStringSlice(cleaned)
		role.Permissions = cleaned
	} else {
		role.Permissions = DecodeStringSlice(role.PermissionsJSON)
	}
	if err := h.db.Save(&role).Error; err != nil {
		httpx.InternalError(c, "保存角色失败")
		return
	}
	h.audit.Record(c, "角色权限", "编辑角色", fmt.Sprintf("编辑角色 %s(#%d)", role.Name, role.ID), SensitiveRole)
	httpx.OK(c, role)
}

func (h *Handler) DeleteRole(c *gin.Context) {
	p := MustPrincipal(c)
	rid, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var role model.Role
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, rid).First(&role).Error; err != nil {
		httpx.NotFound(c, "角色不存在")
		return
	}
	if role.IsBuiltin {
		httpx.Forbidden(c, "内置角色不可删除")
		return
	}
	var cnt int64
	if role.Scope == model.RoleScopeGlobal {
		h.db.Model(&model.User{}).Where("tenant_id = ? AND role_id = ?", p.User.TenantID, role.ID).Count(&cnt)
	} else {
		h.db.Model(&model.ProjectMember{}).Where("tenant_id = ? AND project_role_id = ?", p.User.TenantID, role.ID).Count(&cnt)
	}
	if cnt > 0 {
		httpx.BadRequest(c, fmt.Sprintf("该角色仍被 %d 名成员使用，请先调整成员角色", cnt))
		return
	}
	_ = h.db.Delete(&role).Error
	h.audit.Record(c, "角色权限", "删除角色", fmt.Sprintf("删除角色 %s(#%d)", role.Name, role.ID), SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true})
}

// ==================== Operation Logs ====================

func (h *Handler) ListOpLogs(c *gin.Context) {
	p := MustPrincipal(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 30
	}
	q := h.db.Model(&model.OperationLog{}).Where("tenant_id = ?", p.User.TenantID)
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("action LIKE ? OR content LIKE ? OR operator_name LIKE ?", like, like, like)
	}
	if mod := strings.TrimSpace(c.Query("module")); mod != "" {
		q = q.Where("module = ?", mod)
	}
	if sens := strings.TrimSpace(c.Query("sensitive_category")); sens != "" {
		q = q.Where("sensitive_category = ?", sens)
	}
	if c.Query("sensitive_only") == "1" {
		q = q.Where("sensitive_category != ''")
	}

	var total int64
	q.Count(&total)

	order := "created_at DESC, id DESC"
	if strings.EqualFold(c.Query("sort_dir"), "asc") {
		order = "created_at ASC, id ASC"
	}
	var items []model.OperationLog
	_ = q.Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	httpx.OK(c, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func (h *Handler) OpLogFilters(c *gin.Context) {
	p := MustPrincipal(c)
	var modules []string
	h.db.Model(&model.OperationLog{}).Where("tenant_id = ?", p.User.TenantID).Distinct("module").Pluck("module", &modules)
	httpx.OK(c, gin.H{
		"modules": modules,
		"sensitive_categories": []gin.H{
			{"key": SensitiveAuth, "label": "身份认证"},
			{"key": SensitiveRole, "label": "角色权限变更"},
			{"key": SensitiveUser, "label": "账号管理"},
			{"key": SensitiveDelete, "label": "删除/销毁操作"},
			{"key": SensitiveConfig, "label": "系统配置修改"},
		},
	})
}

// ==================== System Settings (Brand & OAuth) ====================

func (h *Handler) GetBrandSettings(c *gin.Context) {
	httpx.OK(c, h.loadBrandConfig())
}

func (h *Handler) SaveBrandSettings(c *gin.Context) {
	p := MustPrincipal(c)
	var req BrandConfig
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlatformName) == "" {
		httpx.BadRequest(c, "平台名称不能为空")
		return
	}
	req.PlatformName = strings.TrimSpace(req.PlatformName)
	req.Subtitle = strings.TrimSpace(req.Subtitle)
	req.SiderTagline = strings.TrimSpace(req.SiderTagline)
	req.Logo = strings.TrimSpace(req.Logo)
	req.VersionLabel = strings.TrimSpace(req.VersionLabel)
	req.FooterText = strings.TrimSpace(req.FooterText)

	if len([]rune(req.PlatformName)) > 48 {
		httpx.BadRequest(c, "平台名称最长 48 个字符")
		return
	}
	if len(req.Logo) > 380*1024 {
		httpx.BadRequest(c, "自定义图标体积过大，请上传小于 256KB 的 PNG/SVG/WEBP 图片")
		return
	}
	if req.Logo == "" {
		req.Logo = "preset:orbit"
	}
	if req.Subtitle == "" {
		req.Subtitle = "智能项目研发与自动化交付平台"
	}
	if req.SiderTagline == "" {
		req.SiderTagline = "研发自动化中枢"
	}
	if req.VersionLabel == "" {
		req.VersionLabel = "v1.0"
	}
	if req.RegisterEnabled == nil {
		cur := h.loadBrandConfig()
		req.RegisterEnabled = cur.RegisterEnabled
	}

	b, _ := json.Marshal(req)
	setting := model.SystemSetting{
		Key:       "brand",
		TenantID:  p.User.TenantID,
		ValueJSON: string(b),
		UpdatedBy: p.User.ID,
		UpdatedAt: time.Now(),
	}
	_ = h.db.Save(&setting).Error
	h.audit.Record(c, "系统设置", "修改平台信息与品牌", fmt.Sprintf("平台名称：%s · 标语：%s · 图标：%s", req.PlatformName, req.SiderTagline, truncateLogoLabel(req.Logo)), SensitiveConfig)
	httpx.OK(c, req)
}

func truncateLogoLabel(logo string) string {
	if strings.HasPrefix(logo, "data:image/") {
		return "自定义上传图片"
	}
	if len(logo) > 48 {
		return logo[:48] + "..."
	}
	return logo
}

func (h *Handler) GetOAuthSettings(c *gin.Context) {
	oauth := h.loadOAuthSettings()
	mask := func(s string) string {
		if len(s) <= 4 {
			if s == "" {
				return ""
			}
			return "****"
		}
		return "****" + s[len(s)-4:]
	}
	httpx.OK(c, gin.H{
		"feishu": gin.H{
			"enabled":       oauth.Feishu.Enabled,
			"app_id":        oauth.Feishu.AppID,
			"secret_set":    oauth.Feishu.AppSecret != "",
			"secret_mask":   mask(oauth.Feishu.AppSecret),
			"redirect_uri":  oauth.Feishu.RedirectURI,
		},
		"dingtalk": gin.H{
			"enabled":       oauth.DingTalk.Enabled,
			"app_id":        oauth.DingTalk.AppID,
			"secret_set":    oauth.DingTalk.AppSecret != "",
			"secret_mask":   mask(oauth.DingTalk.AppSecret),
			"redirect_uri":  oauth.DingTalk.RedirectURI,
		},
	})
}

func (h *Handler) SaveOAuthSettings(c *gin.Context) {
	p := MustPrincipal(c)
	cur := h.loadOAuthSettings()
	var req struct {
		Feishu   config.OAuthAppConfig `json:"feishu"`
		DingTalk config.OAuthAppConfig `json:"dingtalk"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.Feishu.AppSecret == "" {
		req.Feishu.AppSecret = cur.Feishu.AppSecret
	}
	if req.DingTalk.AppSecret == "" {
		req.DingTalk.AppSecret = cur.DingTalk.AppSecret
	}
	merged := config.OAuthConfig{Feishu: req.Feishu, DingTalk: req.DingTalk}
	b, _ := json.Marshal(merged)
	_ = h.db.Save(&model.SystemSetting{
		Key:       "oauth",
		TenantID:  p.User.TenantID,
		ValueJSON: string(b),
		UpdatedBy: p.User.ID,
		UpdatedAt: time.Now(),
	}).Error
	h.audit.Record(c, "系统设置", "修改OAuth登录配置", "更新飞书/钉钉 OAuth 接入配置", SensitiveConfig)
	httpx.OK(c, gin.H{"ok": true})
}
