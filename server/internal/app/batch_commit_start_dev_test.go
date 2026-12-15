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

func TestBatchCommitAndDraftStartDevImmediately(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	adminTok := loginAs(t, srv, "admin", "admin123")

	call := func(tok, method, path string, body any, dst any) (int, string) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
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
		return resp.StatusCode, env.Msg
	}

	// 1. Create a test project
	var proj struct {
		ID uint64 `json:"id"`
	}
	code, msg := call(adminTok, "POST", "/api/v1/projects", map[string]any{
		"name":             "P1 一键开工测试项目",
		"code":             "p1-start-dev",
		"default_branch":   "main",
		"skip_req_review":  false,
		"skip_dev_review":  false,
		"auto_start_on_ok": false,
	}, &proj)
	if code != 200 || proj.ID == 0 {
		t.Fatalf("create project failed: status=%d msg=%s", code, msg)
	}

	// 2. BatchCommit with start_dev_immediately=true (Item 1 root, Item 2 depends on Item 1)
	var commitRes struct {
		Count            int                 `json:"count"`
		PrereqLinks      int                 `json:"prereq_links"`
		StartedWorkflows int                 `json:"started_workflows"`
		WorkflowWarnings []string            `json:"workflow_warnings"`
		Requirements     []model.Requirement `json:"requirements"`
	}
	code, msg = call(adminTok, "POST", fmt.Sprintf("/api/v1/projects/%d/epics/batch-commit", proj.ID), map[string]any{
		"submit_immediately":    true,
		"start_dev_immediately": true,
		"items": []map[string]any{
			{
				"index":              1,
				"title":              "基础数据模型与接口",
				"body_md":            "实现基础表结构与 CRUD API",
				"category":           1,
				"billing_points":     2,
				"estimated_days":     1,
				"depends_on_indices": []int{},
			},
			{
				"index":              2,
				"title":              "前端页面对接接口",
				"body_md":            "依赖 #1 接口完成后对接前端页面",
				"category":           1,
				"billing_points":     3,
				"estimated_days":     1.5,
				"depends_on_indices": []int{1},
			},
		},
	}, &commitRes)
	if code != 200 {
		t.Fatalf("batch-commit failed: status=%d msg=%s", code, msg)
	}
	if commitRes.Count != 2 || len(commitRes.Requirements) != 2 {
		t.Fatalf("expected 2 created requirements, got count=%d len=%d", commitRes.Count, len(commitRes.Requirements))
	}
	if commitRes.PrereqLinks != 1 {
		t.Fatalf("expected 1 prereq link, got %d", commitRes.PrereqLinks)
	}
	if commitRes.Requirements[0].Status != model.ReqStatusInDev {
		t.Fatalf("expected root req #1 status=ReqStatusInDev(%d), got %d", model.ReqStatusInDev, commitRes.Requirements[0].Status)
	}
	if commitRes.Requirements[1].Status != model.ReqStatusDevPending {
		t.Fatalf("expected dependent req #2 status=ReqStatusDevPending(%d), got %d", model.ReqStatusDevPending, commitRes.Requirements[1].Status)
	}
	// Only the root item (#1) should trigger a workflow run; dependent item (#2) must NOT start prematurely
	if commitRes.StartedWorkflows != 1 {
		t.Fatalf("expected started_workflows=1 for root req only, got %d (warnings=%#v)", commitRes.StartedWorkflows, commitRes.WorkflowWarnings)
	}
	var rootRunCount, depRunCount int64
	srv.DB.Model(&model.WorkflowRun{}).Where("requirement_id = ?", commitRes.Requirements[0].ID).Count(&rootRunCount)
	srv.DB.Model(&model.WorkflowRun{}).Where("requirement_id = ?", commitRes.Requirements[1].ID).Count(&depRunCount)
	if rootRunCount != 1 {
		t.Fatalf("expected 1 workflow run for root req #%d, got %d", commitRes.Requirements[0].ID, rootRunCount)
	}
	if depRunCount != 0 {
		t.Fatalf("expected 0 workflow runs for dependent req #%d, got %d", commitRes.Requirements[1].ID, depRunCount)
	}

	// 3. SmartChat Draft Enter with start_dev=true
	var chatRes struct {
		ID uint64 `json:"id"`
	}
	code, msg = call(adminTok, "POST", "/api/v1/smart-chats", map[string]any{
		"title":       "P1 草稿直启开发测试",
		"project_ids": []uint64{proj.ID},
		"mode":        "api",
	}, &chatRes)
	if code != 200 || chatRes.ID == 0 {
		t.Fatalf("create smart chat failed: status=%d msg=%s", code, msg)
	}

	var draftRes struct {
		No int `json:"no"`
	}
	code, msg = call(adminTok, "POST", fmt.Sprintf("/api/v1/smart-chats/%d/drafts", chatRes.ID), map[string]any{
		"project_id":     proj.ID,
		"title":          "会话提炼的一键开工需求",
		"body_md":        "## 背景\n测试从会话草稿一键入库并开工",
		"billing_points": 2,
		"estimated_days": 1,
	}, &draftRes)
	if code != 200 || draftRes.No == 0 {
		t.Fatalf("create draft failed: status=%d msg=%s", code, msg)
	}

	var enterRes struct {
		RequirementID   uint64 `json:"requirement_id"`
		WorkflowWarning string `json:"workflow_warning"`
	}
	code, msg = call(adminTok, "POST", fmt.Sprintf("/api/v1/smart-chats/%d/drafts/%d/enter", chatRes.ID, draftRes.No), map[string]any{
		"project_id": proj.ID,
		"start_dev":  true,
	}, &enterRes)
	if code != 200 || enterRes.RequirementID == 0 {
		t.Fatalf("enter draft with start_dev failed: status=%d msg=%s", code, msg)
	}
	if enterRes.WorkflowWarning != "" {
		t.Fatalf("unexpected workflow_warning on admin start_dev: %s", enterRes.WorkflowWarning)
	}
	var enteredReq model.Requirement
	if err := srv.DB.First(&enteredReq, enterRes.RequirementID).Error; err != nil {
		t.Fatalf("load entered requirement failed: %v", err)
	}
	if enteredReq.Status != model.ReqStatusInDev {
		t.Fatalf("expected entered requirement status=ReqStatusInDev(%d), got %d", model.ReqStatusInDev, enteredReq.Status)
	}
	var draftRunCount int64
	srv.DB.Model(&model.WorkflowRun{}).Where("requirement_id = ?", enterRes.RequirementID).Count(&draftRunCount)
	if draftRunCount != 1 {
		t.Fatalf("expected 1 workflow run for entered draft req #%d, got %d", enterRes.RequirementID, draftRunCount)
	}
}
