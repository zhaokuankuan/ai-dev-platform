package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUserProjectBindingAndProjectOwnerPerms(t *testing.T) {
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

	// 1. Create two projects as admin
	var projA, projB struct {
		ID uint64 `json:"id"`
	}
	if st := doJSON(adminToken, "POST", "/api/v1/projects", map[string]any{"name": "Alpha", "code": "alpha"}, &projA); st != 200 {
		t.Fatalf("create projA HTTP %d", st)
	}
	if st := doJSON(adminToken, "POST", "/api/v1/projects", map[string]any{"name": "Beta", "code": "beta"}, &projB); st != 200 {
		t.Fatalf("create projB HTTP %d", st)
	}

	// 2. Fetch global & project role IDs
	var globalRoles, projRoles []struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
		Code string `json:"code"`
	}
	doJSON(adminToken, "GET", "/api/v1/roles/options?scope=1", nil, &globalRoles)
	doJSON(adminToken, "GET", "/api/v1/roles/options?scope=2", nil, &projRoles)

	var rdRoleID, ownerRoleID, devRoleID uint64
	for _, r := range globalRoles {
		if r.Name == "研发成员" || r.Code == "rd_member" {
			rdRoleID = r.ID
		}
	}
	for _, r := range projRoles {
		if r.Name == "项目负责人" || r.Code == "proj_owner" {
			ownerRoleID = r.ID
		}
		if r.Name == "项目研发" || r.Code == "proj_dev" {
			devRoleID = r.ID
		}
	}
	if rdRoleID == 0 || ownerRoleID == 0 || devRoleID == 0 {
		t.Fatalf("missing expected seeded roles: rd=%d owner=%d dev=%d", rdRoleID, ownerRoleID, devRoleID)
	}

	// 3. Create new user alice bound directly to projA as proj_owner
	var createdUser struct {
		ID uint64 `json:"id"`
	}
	if st := doJSON(adminToken, "POST", "/api/v1/users", map[string]any{
		"username":        "alice_bind",
		"nickname":        "Alice",
		"password":        "alice123",
		"role_id":         rdRoleID,
		"project_ids":     []uint64{projA.ID},
		"project_role_id": ownerRoleID,
	}, &createdUser); st != 200 || createdUser.ID == 0 {
		t.Fatalf("create user with project binding failed: HTTP %d id=%d", st, createdUser.ID)
	}

	// 4. Verify ListUsers includes alice's project binding
	var userList struct {
		Items []struct {
			ID           uint64 `json:"id"`
			Username     string `json:"username"`
			ProjectCount int    `json:"project_count"`
			Projects     []struct {
				ProjectID       uint64 `json:"project_id"`
				ProjectName     string `json:"project_name"`
				ProjectRoleID   uint64 `json:"project_role_id"`
				ProjectRoleName string `json:"project_role_name"`
			} `json:"projects"`
		} `json:"items"`
	}
	doJSON(adminToken, "GET", "/api/v1/users?keyword=alice_bind", nil, &userList)
	if len(userList.Items) != 1 || userList.Items[0].ProjectCount != 1 || userList.Items[0].Projects[0].ProjectID != projA.ID || userList.Items[0].Projects[0].ProjectRoleID != ownerRoleID {
		t.Fatalf("unexpected user project bindings in ListUsers: %+v", userList.Items)
	}

	// 5. Log in as alice: must only see projA and have can_manage=true & can_assign_member=true (even though not creator!)
	aliceToken := loginAs(t, srv, "alice_bind", "alice123")
	var aliceProjs struct {
		Items []struct {
			ID              uint64 `json:"id"`
			Name            string `json:"name"`
			CanManage       bool   `json:"can_manage"`
			CanEdit         bool   `json:"can_edit"`
			CanAssignMember bool   `json:"can_assign_member"`
		} `json:"items"`
	}
	doJSON(aliceToken, "GET", "/api/v1/projects", nil, &aliceProjs)
	if len(aliceProjs.Items) != 1 || aliceProjs.Items[0].ID != projA.ID {
		t.Fatalf("expected alice to see only projA, got %+v", aliceProjs.Items)
	}
	if !aliceProjs.Items[0].CanManage || !aliceProjs.Items[0].CanEdit || !aliceProjs.Items[0].CanAssignMember {
		t.Fatalf("expected proj_owner alice to have full manage flags on projA, got %+v", aliceProjs.Items[0])
	}
	// Ordinary developer (rd_member) must NOT be allowed to create new projects (admin-only by default).
	if st := doJSON(aliceToken, "POST", "/api/v1/projects", map[string]any{"name": "UnauthorizedProj", "code": "unauth"}, nil); st != http.StatusForbidden {
		t.Fatalf("expected rd_member alice POST /api/v1/projects to return 403, got HTTP %d", st)
	}

	// 6. Reassign alice via PUT /api/v1/users/:id/projects -> projA(proj_dev) + projB(proj_owner)
	var setRes struct {
		ProjectCount int `json:"project_count"`
	}
	if st := doJSON(adminToken, "PUT", fmt.Sprintf("/api/v1/users/%d/projects", createdUser.ID), map[string]any{
		"bindings": []map[string]any{
			{"project_id": projA.ID, "project_role_id": devRoleID},
			{"project_id": projB.ID, "project_role_id": ownerRoleID},
		},
	}, &setRes); st != 200 || setRes.ProjectCount != 2 {
		t.Fatalf("SetUserProjects failed: HTTP %d count=%d", st, setRes.ProjectCount)
	}

	// 7. Verify alice sees both projects with distinct per-project permissions
	aliceProjs.Items = nil
	doJSON(aliceToken, "GET", "/api/v1/projects", nil, &aliceProjs)
	if len(aliceProjs.Items) != 2 {
		t.Fatalf("expected alice to see 2 projects, got %+v", aliceProjs.Items)
	}
	for _, pr := range aliceProjs.Items {
		if pr.ID == projA.ID && (pr.CanAssignMember || pr.CanManage) {
			t.Fatalf("expected proj_dev alice NOT to have assign/manage on projA, got %+v", pr)
		}
		if pr.ID == projB.ID && (!pr.CanAssignMember || !pr.CanManage) {
			t.Fatalf("expected proj_owner alice to have assign/manage on projB, got %+v", pr)
		}
	}
}
