package store

import (
	"strings"
	"testing"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSeedMigratesLegacyCodexSandboxWorkflows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(
		&model.SystemSetting{},
		&model.Role{},
		&model.User{},
		&model.ModelPrice{},
		&model.Workflow{},
		&model.WorkflowRevision{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	// 预置两条存量旧版 Codex 工作流（Windows PowerShell 模板与 POSIX 模板）以及一条非 Codex 工作流
	winLegacy := model.Workflow{
		TenantID:  model.DefaultTenantID,
		Name:      "[Codex] 通用研发交付工作流",
		Kind:      "general",
		CLITool:   "codex",
		LaunchCmd: `powershell -NoProfile -Command "$a=@('exec','-s','workspace-write','-c','approval_policy=never','--skip-git-repo-check'); & codex.cmd @a"`,
		Enabled:   true,
	}
	posixLegacy := model.Workflow{
		TenantID:  model.DefaultTenantID,
		Name:      "[Codex] POSIX 工作流",
		Kind:      "complex",
		CLITool:   "codex",
		LaunchCmd: `bash -lc 'args=(exec -s workspace-write -c approval_policy=never --skip-git-repo-check); codex "${args[@]}"'`,
		Enabled:   true,
	}
	claudeWf := model.Workflow{
		TenantID:  model.DefaultTenantID,
		Name:      "[Gemini] 通用研发交付工作流",
		Kind:      "general",
		CLITool:   "claude",
		LaunchCmd: `powershell -NoProfile -Command "claude -p --permission-mode bypassPermissions"`,
		Enabled:   true,
	}
	for _, w := range []*model.Workflow{&winLegacy, &posixLegacy, &claudeWf} {
		if err := db.Create(w).Error; err != nil {
			t.Fatalf("seed legacy workflow: %v", err)
		}
	}

	cfg := &config.Config{}
	if err := Seed(db, cfg); err != nil {
		t.Fatalf("Seed failed: %v", err)
	}

	var gotWin, gotPosix, gotClaude model.Workflow
	db.First(&gotWin, winLegacy.ID)
	db.First(&gotPosix, posixLegacy.ID)
	db.First(&gotClaude, claudeWf.ID)

	if !strings.Contains(gotWin.LaunchCmd, `'--dangerously-bypass-approvals-and-sandbox'`) || strings.Contains(gotWin.LaunchCmd, "workspace-write") {
		t.Fatalf("expected Windows legacy codex workflow migrated, got: %s", gotWin.LaunchCmd)
	}
	if !strings.Contains(gotPosix.LaunchCmd, `--dangerously-bypass-approvals-and-sandbox`) || strings.Contains(gotPosix.LaunchCmd, "workspace-write") {
		t.Fatalf("expected POSIX legacy codex workflow migrated, got: %s", gotPosix.LaunchCmd)
	}
	if gotClaude.LaunchCmd != claudeWf.LaunchCmd {
		t.Fatalf("expected non-codex custom workflow unchanged, got: %s", gotClaude.LaunchCmd)
	}

	// 验证标准静默版 claude.cmd 模板会被 migration_claude_stream_output_v1 升级为实时 stream-json
	silentClaude := model.Workflow{
		TenantID:  model.DefaultTenantID,
		Name:      "[Gemini] 旧静默模板",
		Kind:      "general",
		CLITool:   "claude",
		LaunchCmd: `powershell -NoProfile -Command "$f=$env:AIDEV_PROMPT_B64; claude.cmd -p --permission-mode bypassPermissions"`,
		Enabled:   true,
	}
	db.Create(&silentClaude)
	// 重置迁移标记以模拟老库首次启动迁移（覆盖 v1 与 v2）
	db.Where("key IN ?", []string{"migration_claude_stream_output_v1", "migration_claude_stream_output_v2"}).Delete(&model.SystemSetting{})
	if err := Seed(db, cfg); err != nil {
		t.Fatalf("Seed stream migration failed: %v", err)
	}
	var gotSilent model.Workflow
	db.First(&gotSilent, silentClaude.ID)
	for _, want := range []string{"chcp 65001", "stream-json", "--verbose", "[THINK]", "[OUT]"} {
		if !strings.Contains(gotSilent.LaunchCmd, want) {
			t.Fatalf("expected silent claude template migrated with %q, got: %s", want, gotSilent.LaunchCmd)
		}
	}

	// 验证幂等性：再次执行 Seed 不会覆盖用户后续手动调整的配置
	manualCmd := `powershell -NoProfile -Command "$a=@('exec','-s','workspace-write','-c','approval_policy=never'); & codex.cmd @a"`
	db.Model(&model.Workflow{}).Where("id = ?", winLegacy.ID).Update("launch_cmd", manualCmd)
	if err := Seed(db, cfg); err != nil {
		t.Fatalf("second Seed failed: %v", err)
	}
	db.First(&gotWin, winLegacy.ID)
	if gotWin.LaunchCmd != manualCmd {
		t.Fatalf("expected one-time migration not to re-run, got: %s", gotWin.LaunchCmd)
	}
}
