package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/workflow"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestProjectSkillsTwoLevelPromptAndMCPGetSkill(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Project{}, &model.Requirement{}, &model.RequirementLog{},
		&model.Skill{}, &model.SkillVersion{}, &model.ProjectSkill{},
		&model.WorkflowRun{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	proj := model.Project{TenantID: 1, Name: "DemoProj", TechStack: "go"}
	_ = db.Create(&proj).Error
	req := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "支付回调", Status: model.ReqStatusInDev}
	_ = db.Create(&req).Error

	skAlways := model.Skill{TenantID: 1, Name: "go-error-wrap", Category: "backend", Description: "Go 错误包装规范", LoadMode: "always", Enabled: true}
	_ = db.Create(&skAlways).Error
	v1 := model.SkillVersion{TenantID: 1, SkillID: skAlways.ID, VersionNo: 1, SkillMD: "ALWAYS_INLINE_SECRET_RULE: wrap errors with %w", FilesJSON: "{}"}
	_ = db.Create(&v1).Error
	db.Model(&skAlways).Update("current_version_id", v1.ID)

	skDemand := model.Skill{TenantID: 1, Name: "db-migration-safe", Category: "devops", Description: "数据库变更规范", TriggerHint: "涉及 SQL 表结构变更时使用", LoadMode: "on_demand", Enabled: true}
	_ = db.Create(&skDemand).Error
	v2 := model.SkillVersion{TenantID: 1, SkillID: skDemand.ID, VersionNo: 1, SkillMD: "ONDEMAND_FULL_BODY: never drop column directly", FilesJSON: `{"checklist.md":"check lock timeout"}`}
	_ = db.Create(&v2).Error
	db.Model(&skDemand).Update("current_version_id", v2.ID)

	_ = db.Create(&model.ProjectSkill{TenantID: 1, ProjectID: proj.ID, SkillID: skAlways.ID, Enabled: true, CustomNote: "禁止 panic"}).Error
	_ = db.Create(&model.ProjectSkill{TenantID: 1, ProjectID: proj.ID, SkillID: skDemand.ID, Enabled: true}).Error

	wfSvc := workflow.NewService(db, nil)
	promptBlock := wfSvc.BuildProjectSkillsPrompt(1, proj.ID)
	if !strings.Contains(promptBlock, "ALWAYS_INLINE_SECRET_RULE") || !strings.Contains(promptBlock, "禁止 panic") {
		t.Fatalf("expected always skill inlined into prompt, got:\n%s", promptBlock)
	}
	if !strings.Contains(promptBlock, "db-migration-safe") || !strings.Contains(promptBlock, "get_skill") {
		t.Fatalf("expected on_demand skill catalog in prompt, got:\n%s", promptBlock)
	}
	if strings.Contains(promptBlock, "ONDEMAND_FULL_BODY") {
		t.Fatalf("on_demand skill full body should NOT be inlined upfront to save tokens")
	}

	// Now verify MCP tools list_project_skills & get_skill
	srv := NewServer(db, nil, nil, nil, nil)
	key := &model.MCPKey{TenantID: 1, UserID: 7, Writable: true, ProjectIDs: []uint64{proj.ID}, BoundReqID: req.ID}

	resList := srv.HandleJSONRPC(context.Background(), key, JSONRPCRequest{
		JSONRPC: "2.0", ID: 1, Method: "tools/call",
		Params: map[string]any{"name": "list_project_skills", "arguments": map[string]any{}},
	})
	rawList, _ := json.Marshal(resList.Result)
	if !strings.Contains(string(rawList), "db-migration-safe") {
		t.Fatalf("expected db-migration-safe in list_project_skills, got: %s", string(rawList))
	}

	resGet := srv.HandleJSONRPC(context.Background(), key, JSONRPCRequest{
		JSONRPC: "2.0", ID: 2, Method: "tools/call",
		Params: map[string]any{"name": "get_skill", "arguments": map[string]any{"name": "db-migration-safe"}},
	})
	rawGet, _ := json.Marshal(resGet.Result)
	if !strings.Contains(string(rawGet), "ONDEMAND_FULL_BODY") {
		t.Fatalf("expected full skill body from get_skill, got: %s", string(rawGet))
	}

	// Verify usage_count incremented and RequirementLog recorded
	var refreshed model.Skill
	_ = db.First(&refreshed, skDemand.ID).Error
	if refreshed.UsageCount != 1 {
		t.Fatalf("expected usage_count=1, got %d", refreshed.UsageCount)
	}
	var logCnt int64
	db.Model(&model.RequirementLog{}).Where("requirement_id = ? AND action = ?", req.ID, "skill_loaded").Count(&logCnt)
	if logCnt != 1 {
		t.Fatalf("expected 1 skill_loaded requirement log, got %d", logCnt)
	}

	// Verify companion file fetch
	resFile := srv.HandleJSONRPC(context.Background(), key, JSONRPCRequest{
		JSONRPC: "2.0", ID: 3, Method: "tools/call",
		Params: map[string]any{"name": "get_skill", "arguments": map[string]any{"name": "db-migration-safe", "file_path": "checklist.md"}},
	})
	rawFile, _ := json.Marshal(resFile.Result)
	if !strings.Contains(string(rawFile), "check lock timeout") {
		t.Fatalf("expected companion file content, got: %s", string(rawFile))
	}
}
