package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func TestWorkflowCompleteAutoClosesSessionAndProjectPresets(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	token := loginAs(t, srv, "admin", "admin123")

	doJSON := func(method, path string, body any, dst any) int {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var env struct {
			Code int             `json:"code"`
			Data json.RawMessage `json:"data"`
			Msg  string          `json:"msg"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if dst != nil && len(env.Data) > 0 {
			_ = json.Unmarshal(env.Data, dst)
		}
		return resp.StatusCode
	}

	// 1. Seed a TermSession and a running WorkflowRun tied to a destroy_on_done=true workflow
	var wf model.Workflow
	if err := srv.DB.Where("destroy_on_done = ?", true).First(&wf).Error; err != nil {
		t.Fatalf("expected seeded workflow with destroy_on_done=true: %v", err)
	}
	sess := model.TermSession{
		TenantID: 1, AgentID: "ag-test", Name: "wf-r99-l1", OwnerID: 1,
		ProjectID: 1, RequirementID: 99, Status: "active", CLIState: "working",
	}
	if err := srv.DB.Create(&sess).Error; err != nil {
		t.Fatalf("create session: %v", err)
	}
	run := model.WorkflowRun{
		TenantID: 1, WorkflowID: wf.ID, RequirementID: 99, ProjectID: 1,
		AgentID: "ag-test", SessionName: "wf-r99-l1", Status: model.WfRunRunning,
	}
	if err := srv.DB.Create(&run).Error; err != nil {
		t.Fatalf("create run: %v", err)
	}

	// Complete the workflow run -> session must auto-close!
	if st := doJSON("POST", fmt.Sprintf("/api/v1/workflow-runs/%d/complete", run.ID), map[string]any{}, nil); st != 200 {
		t.Fatalf("complete run HTTP %d", st)
	}

	var refreshed model.TermSession
	if err := srv.DB.First(&refreshed, sess.ID).Error; err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if refreshed.Status != "closed" {
		t.Fatalf("expected TermSession status='closed' after completeRun (DestroyOnDone=true), got %q", refreshed.Status)
	}

	// Verify default session list RETAINS auto-closed session trace with status='closed'
	var listRes struct {
		Items []model.TermSession `json:"items"`
	}
	if st := doJSON("GET", "/api/v1/term/sessions", nil, &listRes); st != 200 {
		t.Fatalf("list sessions HTTP %d", st)
	}
	foundClosed := false
	for _, it := range listRes.Items {
		if it.Name == "wf-r99-l1" {
			foundClosed = true
			if it.Status != "closed" {
				t.Fatalf("expected wf-r99-l1 status='closed' in default list, got %q", it.Status)
			}
		}
	}
	if !foundClosed {
		t.Fatalf("expected auto-closed session wf-r99-l1 to remain visible in default session history")
	}

	// Verify active-only filter excludes closed sessions
	var activeOnly struct {
		Items []model.TermSession `json:"items"`
	}
	if st := doJSON("GET", "/api/v1/term/sessions?status=active", nil, &activeOnly); st != 200 {
		t.Fatalf("list active sessions HTTP %d", st)
	}
	for _, it := range activeOnly.Items {
		if it.Name == "wf-r99-l1" {
			t.Fatalf("auto-closed session wf-r99-l1 should be excluded when status=active")
		}
	}

	// Verify restarting a closed workflow session reopens it as a plain shell (stripping stale init_script)
	// and restarting an already-active ended workflow session is blocked to avoid replaying revoked temp keys.
	var reopenRes map[string]any
	if st := doJSON("POST", "/api/v1/term/sessions/ag-test/wf-r99-l1/restart", map[string]any{}, &reopenRes); st != 200 {
		t.Fatalf("reopen closed session HTTP %d", st)
	}
	if err := srv.DB.First(&refreshed, sess.ID).Error; err != nil || refreshed.Status != "active" {
		t.Fatalf("expected restarted closed session to reopen as active, got %q (err=%v)", refreshed.Status, err)
	}
	if plain, _ := reopenRes["plain_shell"].(bool); !plain {
		t.Fatalf("expected closed ended workflow session to reopen as plain_shell=true, got %+v", reopenRes)
	}
	if st := doJSON("POST", "/api/v1/term/sessions/ag-test/wf-r99-l1/restart", map[string]any{}, nil); st != 400 {
		t.Fatalf("expected active ended workflow session restart to be rejected with HTTP 400, got %d", st)
	}

	// 2. Project-scoped presets
	if st := doJSON("POST", "/api/v1/term/presets", map[string]any{
		"project_id": 1, "kind": "script", "name": "P1 构建", "content": "cd {{workdir}} && go build ./...",
	}, nil); st != 200 {
		t.Fatalf("create preset P1 HTTP %d", st)
	}
	if st := doJSON("POST", "/api/v1/term/presets", map[string]any{
		"project_id": 2, "kind": "script", "name": "P2 构建", "content": "cd {{workdir}} && mvn compile",
	}, nil); st != 200 {
		t.Fatalf("create preset P2 HTTP %d", st)
	}
	var p1Presets struct {
		Items []model.PresetItem `json:"items"`
	}
	if st := doJSON("GET", "/api/v1/term/presets?project_id=1", nil, &p1Presets); st != 200 {
		t.Fatalf("list presets for project 1 HTTP %d", st)
	}
	for _, pr := range p1Presets.Items {
		if pr.ProjectID == 2 {
			t.Fatalf("project 2 preset leaked into project 1 list: %+v", pr)
		}
	}
}
