package project_test

import (
	"fmt"
	"net/http"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func TestDeleteProjectGuardAndForceCascade(t *testing.T) {
	r, db, _, tok := setupProjectHandlerTest(t)

	// Create project via API
	stC, resC := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":        "ToDeleteProj",
		"code":        "delp",
		"repo_mode":   "single",
		"source_mode": "remote_git",
		"git_url":     "https://example.com/org/delp.git",
	})
	if stC != http.StatusOK {
		t.Fatalf("create project HTTP %d: %+v", stC, resC)
	}
	pid := uint64(resC["data"].(map[string]any)["id"].(float64))

	// Populate child records across requirements, docs, workspaces, repos, workflow runs & temp MCP keys
	req := model.Requirement{TenantID: 1, ProjectID: pid, Title: "Active Req", Status: model.ReqStatusInDev, CreatedBy: 1}
	db.Create(&req)
	doc := model.ProjectDoc{TenantID: 1, ProjectID: pid, Title: "PRD", DocType: "prd"}
	db.Create(&doc)
	db.Create(&model.ProjectDocRevision{TenantID: 1, DocID: doc.ID, Version: 1, ContentMD: "v1"})
	db.Create(&model.ProjectWorkspace{TenantID: 1, ProjectID: pid, UserID: 1, AgentID: "ag-1", LocalWorkdir: "/tmp/p"})
	db.Create(&model.ProjectRepo{TenantID: 1, ProjectID: pid, Name: "svc", LocalWorkdir: "/tmp/p/svc"})
	key := model.MCPKey{TenantID: 1, KeyHash: "h_del", KeyPrefix: "mk_del", Enabled: true}
	db.Create(&key)
	db.Create(&model.WorkflowRun{TenantID: 1, ProjectID: pid, RequirementID: req.ID, Status: model.WfRunRunning, TempMCPKeyID: key.ID})

	// 1. Without force=1 -> rejected because active requirement exists
	st1, res1 := doProjReq(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", pid), tok, nil)
	if st1 != http.StatusBadRequest {
		t.Fatalf("expected 400 without force=1, got %d res=%+v", st1, res1)
	}

	// 2. With force=1 -> succeeds and cascades cleanly
	st2, res2 := doProjReq(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d?force=1", pid), tok, nil)
	if st2 != http.StatusOK {
		t.Fatalf("expected 200 with force=1, got %d res=%+v", st2, res2)
	}

	var cnt int64
	db.Model(&model.Project{}).Where("id = ?", pid).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected project deleted, count=%d", cnt)
	}
	db.Model(&model.Requirement{}).Where("project_id = ?", pid).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected requirements deleted, count=%d", cnt)
	}
	db.Model(&model.ProjectWorkspace{}).Where("project_id = ?", pid).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected workspaces deleted, count=%d", cnt)
	}
	db.Model(&model.ProjectDocRevision{}).Where("doc_id = ?", doc.ID).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected doc revisions deleted, count=%d", cnt)
	}
	var reloadedKey model.MCPKey
	db.First(&reloadedKey, key.ID)
	if reloadedKey.Enabled {
		t.Fatalf("expected temp MCP key disabled on project deletion")
	}

	// 3. Deleting a non-existent project returns 404
	st3, _ := doProjReq(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d?force=1", pid), tok, nil)
	if st3 != http.StatusNotFound {
		t.Fatalf("expected 404 for already-deleted project, got %d", st3)
	}
}
