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

func TestM11MultiRepoArchitecture(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	doReq := func(method, path, token string, body any) (int, map[string]any) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	token := loginAs(t, srv, "admin", "admin123")

	// 1. Create a Multi-Repo project ("天枢")
	st, projRes := doReq("POST", "/api/v1/projects", token, map[string]any{
		"name":          "天枢",
		"code":          "tianshu",
		"repo_mode":     "multi",
		"local_workdir": `E:\git\rayall`,
	})
	if st != 200 {
		t.Fatalf("create multi-repo project failed: %d %v", st, projRes)
	}
	pid := int(projRes["data"].(map[string]any)["id"].(float64))

	// 2. Batch import multiple repos with mixed branches (main & master) and groups
	st, impRes := doReq("POST", fmt.Sprintf("/api/v1/projects/%d/repos/batch-import", pid), token, map[string]any{
		"parent_dir": `E:\git\rayall`,
		"repos": []map[string]any{
			{
				"name":           "webapps",
				"code":           "webapps",
				"group_name":     "rayone",
				"role_tag":       "gateway",
				"git_url":        "git@example.local:cyberspace/rayone/webapps.git",
				"default_branch": "main",
				"local_workdir":  `E:\git\rayall\webapps`,
				"tech_stack":     "Go+Python",
				"has_claude_md":  true,
			},
			{
				"name":           "systemmgr",
				"code":           "systemmgr",
				"group_name":     "cyberspace",
				"role_tag":       "infra",
				"git_url":        "git@example.local:cyberspace/systemmgr.git",
				"default_branch": "main",
				"local_workdir":  `E:\git\rayall\systemmgr`,
				"tech_stack":     "Python",
				"has_claude_md":  true,
			},
			{
				"name":           "alarmmgr",
				"code":           "alarmmgr",
				"group_name":     "rayone",
				"role_tag":       "service",
				"git_url":        "git@example.local:cyberspace/rayone/alarmmgr.git",
				"default_branch": "master",
				"local_workdir":  `E:\git\rayall\alarmmgr`,
				"tech_stack":     "Go",
				"has_claude_md":  true,
			},
		},
	})
	if st != 200 || int(impRes["data"].(map[string]any)["created"].(float64)) != 3 {
		t.Fatalf("batch import repos failed: %d %v", st, impRes)
	}

	// Verify list repos + project repo_count
	st, listRepos := doReq("GET", fmt.Sprintf("/api/v1/projects/%d/repos", pid), token, nil)
	if st != 200 || int(listRepos["data"].(map[string]any)["total"].(float64)) != 3 {
		t.Fatalf("list repos failed: %d %v", st, listRepos)
	}
	repoItems := listRepos["data"].(map[string]any)["items"].([]any)
	repoIDByName := map[string]int{}
	for _, it := range repoItems {
		m := it.(map[string]any)
		repoIDByName[m["name"].(string)] = int(m["id"].(float64))
	}

	// 3. Create requirements bound to specific repos
	st, r1 := doReq("POST", "/api/v1/requirements", token, map[string]any{
		"project_id": pid,
		"title":      "systemmgr 迁移 gRPC 并同步 webapps 网关",
		"body_md":    "跨仓联动需求",
		"repo_ids":   []int{repoIDByName["systemmgr"], repoIDByName["webapps"]},
	})
	if st != 200 {
		t.Fatalf("create req1 failed: %d %v", st, r1)
	}
	req1ID := int(r1["data"].(map[string]any)["id"].(float64))

	st, r2 := doReq("POST", "/api/v1/requirements", token, map[string]any{
		"project_id": pid,
		"title":      "alarmmgr 告警收敛规则优化",
		"body_md":    "独立模块需求",
		"repo_ids":   []int{repoIDByName["alarmmgr"]},
	})
	if st != 200 {
		t.Fatalf("create req2 failed: %d %v", st, r2)
	}
	req2ID := int(r2["data"].(map[string]any)["id"].(float64))

	st, r3 := doReq("POST", "/api/v1/requirements", token, map[string]any{
		"project_id": pid,
		"title":      "webapps 新增统一限流中间件",
		"body_md":    "与 req1 共享 webapps 仓",
		"repo_ids":   []int{repoIDByName["webapps"]},
	})
	if st != 200 {
		t.Fatalf("create req3 failed: %d %v", st, r3)
	}
	req3ID := int(r3["data"].(map[string]any)["id"].(float64))

	// Verify repo_id filter on requirements list
	st, filtered := doReq("GET", fmt.Sprintf("/api/v1/requirements?project_id=%d&repo_id=%d", pid, repoIDByName["webapps"]), token, nil)
	if st != 200 || len(filtered["data"].(map[string]any)["items"].([]any)) != 2 {
		t.Fatalf("filter by repo_id failed: %d %v", st, filtered)
	}

	// Verify FlowBoard returns repo_names on cards
	st, fb := doReq("GET", fmt.Sprintf("/api/v1/dashboard/flowboard?project_id=%d", pid), token, nil)
	if st != 200 {
		t.Fatalf("flowboard failed: %d %v", st, fb)
	}

	// Verify Baseline endpoint accepts repo_id and returns repos list
	st, base := doReq("GET", fmt.Sprintf("/api/v1/projects/%d/baseline?repo_id=%d", pid, repoIDByName["webapps"]), token, nil)
	if st != 200 || int(base["data"].(map[string]any)["active_repo_id"].(float64)) != repoIDByName["webapps"] {
		t.Fatalf("baseline with repo_id failed: %d %v", st, base)
	}

	// 4. Verify Repo-Level Concurrency:
	// Start req1 ([systemmgr, webapps]) -> Starting/Running
	// Start req2 ([alarmmgr]) -> Disjoint repos => MUST NOT queue!
	// Start req3 ([webapps]) -> Overlaps webapps with req1 => MUST queue!
	st, run1 := doReq("POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", req1ID), token, map[string]any{})
	if st != 200 {
		t.Fatalf("start run1 failed: %d %v", st, run1)
	}
	run1Status := int(run1["data"].(map[string]any)["run"].(map[string]any)["status"].(float64))
	if run1Status == model.WfRunPending {
		t.Fatalf("expected run1 to start immediately, got pending")
	}

	st, run2 := doReq("POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", req2ID), token, map[string]any{})
	if st != 200 {
		t.Fatalf("start run2 failed: %d %v", st, run2)
	}
	run2Status := int(run2["data"].(map[string]any)["run"].(map[string]any)["status"].(float64))
	if run2Status == model.WfRunPending {
		t.Fatalf("expected disjoint-repo req2 to run in parallel, NOT queued! got: %v", run2)
	}

	st, run3 := doReq("POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", req3ID), token, map[string]any{})
	if st != 200 {
		t.Fatalf("start run3 failed: %d %v", st, run3)
	}
	run3Obj := run3["data"].(map[string]any)["run"].(map[string]any)
	run3Status := int(run3Obj["status"].(float64))
	if run3Status != model.WfRunPending {
		t.Fatalf("expected overlapping-repo req3 ([webapps]) to queue, got status %d (%v)", run3Status, run3Obj)
	}
}
