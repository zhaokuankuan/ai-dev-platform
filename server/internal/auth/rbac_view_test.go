package auth

import (
	"encoding/json"
	"testing"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestBuildUserViewMergesProjectScopedPermsWithoutEscalatingGlobalPerms(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Role{}, &model.Project{}, &model.ProjectMember{}, &model.SystemSetting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	roPerms, _ := json.Marshal([]string{PermDashboardView, PermProjectView})
	roRole := model.Role{TenantID: 1, Name: "只读", Code: "readonly", Scope: model.RoleScopeGlobal, PermissionsJSON: string(roPerms)}
	_ = db.Create(&roRole).Error

	// Even if a project role mistakenly includes a global-only permission like system:settings,
	// buildUserView must ONLY merge project-scoped permissions.
	poPerms, _ := json.Marshal([]string{PermReqSmartChat, PermProjectEdit, PermWorkflowRun, PermSystemSettings})
	poRole := model.Role{TenantID: 1, Name: "项目负责人", Code: "proj_owner", Scope: model.RoleScopeProject, PermissionsJSON: string(poPerms)}
	_ = db.Create(&poRole).Error

	user := model.User{TenantID: 1, Username: "alice", Nickname: "Alice", RoleID: roRole.ID, Status: model.UserStatusActive}
	_ = db.Create(&user).Error
	proj := model.Project{TenantID: 1, Name: "Demo", Status: model.ProjectStatusActive}
	_ = db.Create(&proj).Error
	extraPerms, _ := json.Marshal([]string{PermMCPUse, PermModelAccess})
	_ = db.Create(&model.ProjectMember{TenantID: 1, ProjectID: proj.ID, UserID: user.ID, ProjectRoleID: poRole.ID, ExtraPermsJSON: string(extraPerms)}).Error

	cfg := &config.Config{}
	svc := NewService(db, cfg)
	h := NewHandler(db, cfg, svc, NewAuditLogger(db))
	p, err := svc.LoadPrincipal(user.ID)
	if err != nil {
		t.Fatalf("load principal: %v", err)
	}
	view := h.buildUserView(p)
	merged, _ := view["permissions"].([]string)
	permSet := map[string]bool{}
	for _, k := range merged {
		permSet[k] = true
	}

	for _, want := range []string{PermDashboardView, PermProjectView, PermReqSmartChat, PermProjectEdit, PermWorkflowRun, PermMCPUse} {
		if !permSet[want] {
			t.Fatalf("expected merged permissions to include %s, got %v", want, merged)
		}
	}
	for _, forbid := range []string{PermSystemSettings, PermModelAccess} {
		if permSet[forbid] {
			t.Fatalf("global-only permission %s must NOT be escalated via project membership!", forbid)
		}
	}
}
