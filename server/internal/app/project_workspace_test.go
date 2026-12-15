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

func TestMultiDeveloperDistributedWorkspaceMapping(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	adminToken := loginAs(t, srv, "admin", "admin123")

	doJSON := func(tok, method, path string, body any, dst any) int {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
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

	// 1. Create a multi-repo project with remote Git URLs (admin has NO forced shared local workdir)
	var proj struct {
		ID uint64 `json:"id"`
	}
	if st := doJSON(adminToken, "POST", "/api/v1/projects", map[string]any{
		"name":           "Distributed MultiRepo",
		"code":           "dist-mr",
		"repo_mode":      "multi",
		"git_url":        "https://github.com/example/dist-mr.git",
		"default_branch": "main",
	}, &proj); st != 200 || proj.ID == 0 {
		t.Fatalf("create project failed: HTTP %d", st)
	}

	// Add 2 sub-repos with relative_path
	if st := doJSON(adminToken, "POST", fmt.Sprintf("/api/v1/projects/%d/repos", proj.ID), map[string]any{
		"name":          "gateway",
		"code":          "gateway",
		"relative_path": "services/gateway",
		"git_url":       "https://github.com/example/gateway.git",
		"local_workdir": `E:\shared\gateway`,
	}, nil); st != 200 {
		t.Fatalf("add repo gateway failed: HTTP %d", st)
	}
	if st := doJSON(adminToken, "POST", fmt.Sprintf("/api/v1/projects/%d/repos", proj.ID), map[string]any{
		"name":          "billing",
		"code":          "billing",
		"git_url":       "https://github.com/example/billing.git",
		"local_workdir": `E:\shared\billing`,
	}, nil); st != 200 {
		t.Fatalf("add repo billing failed: HTTP %d", st)
	}

	// 2. Lookup rd_member & proj_dev roles
	var globalRoles, projRoles []struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
		Code string `json:"code"`
	}
	doJSON(adminToken, "GET", "/api/v1/roles/options?scope=1", nil, &globalRoles)
	doJSON(adminToken, "GET", "/api/v1/roles/options?scope=2", nil, &projRoles)
	var rdRoleID, devRoleID uint64
	for _, r := range globalRoles {
		if r.Code == "rd_member" || r.Name == "研发成员" {
			rdRoleID = r.ID
		}
	}
	for _, r := range projRoles {
		if r.Code == "proj_dev" || r.Name == "项目研发" {
			devRoleID = r.ID
		}
	}

	// 3. Create 2 developers assigned to proj, plus 1 outsider NOT in proj
	var devA, devB, outsider struct {
		ID uint64 `json:"id"`
	}
	for _, spec := range []struct {
		u    string
		nick string
		bind bool
		dst  *struct {
			ID uint64 `json:"id"`
		}
	}{
		{"deva_ws", "DevA", true, &devA},
		{"devb_ws", "DevB", true, &devB},
		{"outsider_ws", "Outsider", false, &outsider},
	} {
		body := map[string]any{
			"username": spec.u,
			"nickname": spec.nick,
			"password": "pass1234",
			"role_id":  rdRoleID,
		}
		if spec.bind {
			body["project_ids"] = []uint64{proj.ID}
			body["project_role_id"] = devRoleID
		}
		if st := doJSON(adminToken, "POST", "/api/v1/users", body, spec.dst); st != 200 || spec.dst.ID == 0 {
			t.Fatalf("create user %s failed: HTTP %d", spec.u, st)
		}
	}

	// 4. Seed two distinct developer agent nodes directly in DB
	srv.DB.Create(&model.AgentNode{
		TenantID: 1, AgentID: "agent-win-a", Name: "DevA-WinPC", OS: "windows", OwnerID: devA.ID, Enabled: true, Online: true,
	})
	srv.DB.Create(&model.AgentNode{
		TenantID: 1, AgentID: "agent-mac-b", Name: "DevB-MacBook", OS: "darwin", OwnerID: devB.ID, Enabled: true, Online: true,
	})

	tokA := loginAs(t, srv, "deva_ws", "pass1234")
	tokB := loginAs(t, srv, "devb_ws", "pass1234")
	tokOut := loginAs(t, srv, "outsider_ws", "pass1234")

	// 5. Outsider must be forbidden from listing or binding workspace on this project
	if st := doJSON(tokOut, "GET", fmt.Sprintf("/api/v1/projects/%d/workspaces", proj.ID), nil, nil); st != http.StatusForbidden {
		t.Fatalf("expected outsider GET workspaces 403, got %d", st)
	}
	if st := doJSON(tokOut, "PUT", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), map[string]any{
		"agent_id": "agent-win-a", "local_workdir": `C:\hack`,
	}, nil); st != http.StatusForbidden {
		t.Fatalf("expected outsider PUT workspaces/me 403, got %d", st)
	}

	// 6. DevA binds Windows node & dir; DevB binds macOS node & dir independently
	if st := doJSON(tokA, "PUT", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), map[string]any{
		"agent_id":      "agent-win-a",
		"local_workdir": `D:\work\dist-mr`,
		"auto_sync_git": true,
		"auto_push_git": true,
	}, nil); st != 200 {
		t.Fatalf("DevA bind workspace failed: HTTP %d", st)
	}
	if st := doJSON(tokB, "PUT", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), map[string]any{
		"agent_id":      "agent-mac-b",
		"local_workdir": "/Users/devb/code/dist-mr",
		"auto_sync_git": true,
		"auto_push_git": false,
	}, nil); st != 200 {
		t.Fatalf("DevB bind workspace failed: HTTP %d", st)
	}

	// 7. Verify GET /api/v1/projects returns each developer's OWN workspace binding + team workspace_count=2
	type projListResp struct {
		Items []struct {
			ID                 uint64 `json:"id"`
			MyWorkspaceAgentID string `json:"my_workspace_agent_id"`
			MyWorkspaceDir     string `json:"my_workspace_dir"`
			MyWorkspacePush    bool   `json:"my_workspace_auto_push"`
			WorkspaceCount     int    `json:"workspace_count"`
		} `json:"items"`
	}
	var listA, listB projListResp
	doJSON(tokA, "GET", "/api/v1/projects", nil, &listA)
	doJSON(tokB, "GET", "/api/v1/projects", nil, &listB)

	if len(listA.Items) != 1 || listA.Items[0].MyWorkspaceAgentID != "agent-win-a" || listA.Items[0].MyWorkspaceDir != `D:\work\dist-mr` || !listA.Items[0].MyWorkspacePush || listA.Items[0].WorkspaceCount != 2 {
		t.Fatalf("unexpected project list for DevA: %+v", listA.Items)
	}
	if len(listB.Items) != 1 || listB.Items[0].MyWorkspaceAgentID != "agent-mac-b" || listB.Items[0].MyWorkspaceDir != "/Users/devb/code/dist-mr" || listB.Items[0].MyWorkspacePush || listB.Items[0].WorkspaceCount != 2 {
		t.Fatalf("unexpected project list for DevB: %+v", listB.Items)
	}

	// 8. Verify GET /api/v1/projects/:id/workspaces returns both workspaces and inferred relative paths
	var wsResp struct {
		RepoMode    string `json:"repo_mode"`
		MyWorkspace struct {
			AgentID      string `json:"agent_id"`
			LocalWorkdir string `json:"local_workdir"`
			IsMine       bool   `json:"is_mine"`
		} `json:"my_workspace"`
		Workspaces []struct {
			UserID       uint64 `json:"user_id"`
			AgentID      string `json:"agent_id"`
			LocalWorkdir string `json:"local_workdir"`
		} `json:"workspaces"`
		Repos []struct {
			Name         string `json:"name"`
			RelativePath string `json:"relative_path"`
		} `json:"repos"`
	}
	if st := doJSON(tokB, "GET", fmt.Sprintf("/api/v1/projects/%d/workspaces", proj.ID), nil, &wsResp); st != 200 {
		t.Fatalf("GET workspaces failed: HTTP %d", st)
	}
	if wsResp.MyWorkspace.AgentID != "agent-mac-b" || !wsResp.MyWorkspace.IsMine || len(wsResp.Workspaces) != 2 {
		t.Fatalf("unexpected workspaces payload: %+v", wsResp)
	}
	relMap := map[string]string{}
	for _, r := range wsResp.Repos {
		relMap[r.Name] = r.RelativePath
	}
	if relMap["gateway"] != "services/gateway" || relMap["billing"] != "billing" {
		t.Fatalf("unexpected repo relative paths: %+v", relMap)
	}

	// 9. Verify DevB can unbind their workspace cleanly without affecting DevA
	if st := doJSON(tokB, "DELETE", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), nil, nil); st != 200 {
		t.Fatalf("DELETE workspaces/me failed: HTTP %d", st)
	}
	listB.Items = nil
	doJSON(tokB, "GET", "/api/v1/projects", nil, &listB)
	if len(listB.Items) != 1 || listB.Items[0].MyWorkspaceDir != "" || listB.Items[0].WorkspaceCount != 1 {
		t.Fatalf("expected DevB workspace cleared and count=1, got %+v", listB.Items)
	}
}
