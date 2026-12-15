package workflow

import (
	"testing"

	"ai-dev-platform/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestResolveWorkspaceForUserAndMultiRepoRelativePaths(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Role{}, &model.User{}, &model.AgentNode{},
		&model.Project{}, &model.ProjectRepo{}, &model.ProjectWorkspace{}, &model.Requirement{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	adminRole := model.Role{ID: 1, TenantID: 1, Code: "sys_admin", Name: "系统管理员"}
	rdRole := model.Role{ID: 2, TenantID: 1, Code: "rd_member", Name: "研发成员"}
	db.Create(&adminRole)
	db.Create(&rdRole)

	db.Create(&model.User{ID: 1, TenantID: 1, Username: "admin", Nickname: "Admin", RoleID: 1, IsSeedAdmin: true})
	db.Create(&model.User{ID: 101, TenantID: 1, Username: "deva", Nickname: "DevA", RoleID: 2})
	db.Create(&model.User{ID: 102, TenantID: 1, Username: "devb", Nickname: "DevB", RoleID: 2})
	db.Create(&model.User{ID: 103, TenantID: 1, Username: "devc", Nickname: "DevC", RoleID: 2})

	db.Create(&model.AgentNode{TenantID: 1, AgentID: "shared-node", Name: "AdminServer", OwnerID: 1, Enabled: true})
	db.Create(&model.AgentNode{TenantID: 1, AgentID: "agent-win-a", Name: "DevA-Win", OwnerID: 101, Enabled: true})
	db.Create(&model.AgentNode{TenantID: 1, AgentID: "agent-win-a2", Name: "DevA-Laptop", OwnerID: 101, Enabled: true})
	db.Create(&model.AgentNode{TenantID: 1, AgentID: "agent-mac-b", Name: "DevB-Mac", OwnerID: 102, Enabled: true})

	svc := NewService(db, nil)
	proj := model.Project{
		ID:               10,
		TenantID:         1,
		Name:             "Tianshu",
		RepoMode:         "multi",
		GitURL:           "https://github.com/example/tianshu.git",
		DefaultBranch:    "main",
		PreferredAgentID: "shared-node",
		LocalWorkdir:     `E:\shared\rayall`,
	}
	db.Create(&proj)

	repoGW := model.ProjectRepo{
		ID:           1,
		TenantID:     1,
		ProjectID:    10,
		Name:         "gateway",
		Code:         "gateway",
		RelativePath: "rayone/gateway",
		LocalWorkdir: `E:\shared\rayall\rayone\gateway`,
		Enabled:      true,
	}
	db.Create(&repoGW)

	// Bind two developers: DevA on Windows, DevB on macOS
	db.Create(&model.ProjectWorkspace{
		TenantID: 1, ProjectID: 10, UserID: 101,
		AgentID: "agent-win-a", LocalWorkdir: `D:\devA\rayall`, AutoSyncGit: true, AutoPushGit: true,
	})
	db.Create(&model.ProjectWorkspace{
		TenantID: 1, ProjectID: 10, UserID: 102,
		AgentID: "agent-mac-b", LocalWorkdir: "/Users/devb/rayall", AutoSyncGit: true, AutoPushGit: false,
	})

	reqA := model.Requirement{ID: 50, TenantID: 1, ProjectID: 10, DeveloperID: 101}
	reqB := model.Requirement{ID: 51, TenantID: 1, ProjectID: 10, DeveloperID: 102}
	reqUnassigned := model.Requirement{ID: 52, TenantID: 1, ProjectID: 10, DeveloperID: 0}

	// DevA acting on reqA -> DevA's own Windows workspace & path
	tA := svc.ResolveWorkspaceForUser(1, 101, &proj, &reqA, "")
	if !tA.FromUserWorkspace || tA.AgentID != "agent-win-a" || tA.Workdir != `D:\devA\rayall` || !tA.AutoPushGit || tA.AllowAnyNode {
		t.Fatalf("unexpected target for DevA: %+v", tA)
	}
	if dir := ResolveRepoDirForTarget(tA, &repoGW); dir != `D:\devA\rayall\rayone\gateway` {
		t.Fatalf("expected Windows joined sub-repo path, got %q", dir)
	}

	// DevA explicitly picking their SECOND terminal (agent-win-a2) -> allowed & keeps DevA's workdir!
	nodeA2, err := svc.pickEligibleAgentForUser(1, 101, false, "agent-win-a2")
	if err != nil || nodeA2 == nil || nodeA2.AgentID != "agent-win-a2" {
		t.Fatalf("expected DevA to pick their second terminal, got node=%+v err=%v", nodeA2, err)
	}
	// DevA trying to pick DevB's terminal -> strictly rejected!
	if _, err := svc.pickEligibleAgentForUser(1, 101, false, "agent-mac-b"); err == nil {
		t.Fatal("expected DevA picking DevB's node to be rejected")
	}

	// DevB acting on reqA (even though reqA.DeveloperID=101) -> strictly resolves to DevB's OWN node, never DevA's!
	tB := svc.ResolveWorkspaceForUser(1, 102, &proj, &reqA, "")
	if !tB.FromUserWorkspace || tB.AgentID != "agent-mac-b" || tB.Workdir != "/Users/devb/rayall" || tB.AutoPushGit {
		t.Fatalf("unexpected target for DevB acting on reqA: %+v", tB)
	}
	if dir := ResolveRepoDirForTarget(tB, &repoGW); dir != "/Users/devb/rayall/rayone/gateway" {
		t.Fatalf("expected POSIX joined sub-repo path, got %q", dir)
	}

	// DevC (non-admin, no personal workspace, no owned nodes) -> must NOT inherit admin's shared-node!
	tC := svc.ResolveWorkspaceForUser(1, 103, &proj, &reqB, "")
	if tC.AgentID != "" || tC.AllowAnyNode {
		t.Fatalf("expected DevC NOT to inherit admin's shared-node, got %+v", tC)
	}
	if _, err := svc.pickEligibleAgentForUser(1, 103, false, ""); err == nil {
		t.Fatal("expected DevC with 0 owned nodes to fail pickEligibleAgentForUser")
	}

	// Admin (id=1, sys_admin) without personal workspace -> falls back cleanly to project shared-node & legacy repo.LocalWorkdir
	tAdmin := svc.ResolveWorkspaceForUser(1, 1, &proj, &reqUnassigned, "")
	if tAdmin.FromUserWorkspace || !tAdmin.AllowAnyNode || tAdmin.AgentID != "shared-node" || tAdmin.Workdir != `E:\shared\rayall` {
		t.Fatalf("expected admin fallback to project shared node/workdir, got %+v", tAdmin)
	}
	if dir := ResolveRepoDirForTarget(tAdmin, &repoGW); dir != `E:\shared\rayall\rayone\gateway` {
		t.Fatalf("expected fallback to repo.LocalWorkdir, got %q", dir)
	}
}
