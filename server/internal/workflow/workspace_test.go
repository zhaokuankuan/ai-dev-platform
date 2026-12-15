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
	if err := db.AutoMigrate(&model.Project{}, &model.ProjectRepo{}, &model.ProjectWorkspace{}, &model.Requirement{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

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

	// DevA target + sub-repo path (Windows separator)
	tA := svc.ResolveWorkspaceForUser(1, 102, &proj, &reqA, "")
	if !tA.FromUserWorkspace || tA.AgentID != "agent-win-a" || tA.Workdir != `D:\devA\rayall` || !tA.AutoPushGit {
		t.Fatalf("unexpected target for reqA (assigned to DevA): %+v", tA)
	}
	if dir := ResolveRepoDirForTarget(tA, &repoGW); dir != `D:\devA\rayall\rayone\gateway` {
		t.Fatalf("expected Windows joined sub-repo path, got %q", dir)
	}

	// DevB target + sub-repo path (POSIX separator)
	tB := svc.ResolveWorkspaceForUser(1, 101, &proj, &reqB, "")
	if !tB.FromUserWorkspace || tB.AgentID != "agent-mac-b" || tB.Workdir != "/Users/devb/rayall" || tB.AutoPushGit {
		t.Fatalf("unexpected target for reqB (assigned to DevB): %+v", tB)
	}
	if dir := ResolveRepoDirForTarget(tB, &repoGW); dir != "/Users/devb/rayall/rayone/gateway" {
		t.Fatalf("expected POSIX joined sub-repo path, got %q", dir)
	}

	// Unassigned req run by DevC (no workspace bound) -> falls back to shared project node & legacy repo.LocalWorkdir
	tFallback := svc.ResolveWorkspaceForUser(1, 103, &proj, &reqUnassigned, "")
	if tFallback.FromUserWorkspace || tFallback.AgentID != "shared-node" || tFallback.Workdir != `E:\shared\rayall` {
		t.Fatalf("expected fallback to project shared node/workdir, got %+v", tFallback)
	}
	if dir := ResolveRepoDirForTarget(tFallback, &repoGW); dir != `E:\shared\rayall\rayone\gateway` {
		t.Fatalf("expected fallback to repo.LocalWorkdir, got %q", dir)
	}
}
