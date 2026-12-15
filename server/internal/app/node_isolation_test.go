package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPerUserNodeOwnershipAndExecutionIsolation(t *testing.T) {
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

	// 1. Lookup rd_member & proj_dev roles
	var globalRoles, projRoles []struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
		Code string `json:"code"`
	}
	call(adminTok, "GET", "/api/v1/roles/options?scope=1", nil, &globalRoles)
	call(adminTok, "GET", "/api/v1/roles/options?scope=2", nil, &projRoles)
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

	// 2. Admin creates an admin-owned node & project referencing it
	var adminCode struct {
		Code string `json:"code"`
	}
	call(adminTok, "POST", "/api/v1/term/access-codes", map[string]any{"remark": "admin-box", "max_bind": 0}, &adminCode)
	var adminNode struct {
		AgentID string `json:"agent_id"`
	}
	call("", "POST", "/api/v1/term/enroll", map[string]any{"code": adminCode.Code, "name": "admin-srv", "os": "linux", "arch": "amd64"}, &adminNode)

	var proj struct {
		ID uint64 `json:"id"`
	}
	call(adminTok, "POST", "/api/v1/projects", map[string]any{
		"name":               "SharedTeamProj",
		"code":               "shared-team",
		"preferred_agent_id": adminNode.AgentID,
		"local_workdir":      "/srv/shared",
		"skip_review":        true,
	}, &proj)

	// 3. Create 3 rd_member users bound to the project
	var devA, devB, devC struct {
		ID uint64 `json:"id"`
	}
	for _, u := range []struct {
		un, nick string
		dst      *struct{ ID uint64 `json:"id"` }
	}{
		{"deva_iso", "研发甲", &devA},
		{"devb_iso", "研发乙", &devB},
		{"devc_iso", "研发丙", &devC},
	} {
		st, msg := call(adminTok, "POST", "/api/v1/users", map[string]any{
			"username":        u.un,
			"nickname":        u.nick,
			"password":        "pass1234",
			"role_id":         rdRoleID,
			"project_ids":     []uint64{proj.ID},
			"project_role_id": devRoleID,
		}, u.dst)
		if st != 200 || u.dst.ID == 0 {
			t.Fatalf("create user %s failed: HTTP %d %s", u.un, st, msg)
		}
	}

	tokA := loginAs(t, srv, "deva_iso", "pass1234")
	tokB := loginAs(t, srv, "devb_iso", "pass1234")
	tokC := loginAs(t, srv, "devc_iso", "pass1234")

	// 4. DevA creates 1 unlimited code and enrolls 2 terminals (multi-terminal per user!)
	var codeA struct {
		Code string `json:"code"`
	}
	if st, msg := call(tokA, "POST", "/api/v1/term/access-codes", map[string]any{"remark": "devA-multi", "max_bind": 0}, &codeA); st != 200 {
		t.Fatalf("devA create code HTTP %d %s", st, msg)
	}
	var nodeA1, nodeA2 struct {
		AgentID string `json:"agent_id"`
	}
	call("", "POST", "/api/v1/term/enroll", map[string]any{"code": codeA.Code, "name": "devA-desktop", "os": "windows", "arch": "amd64"}, &nodeA1)
	call("", "POST", "/api/v1/term/enroll", map[string]any{"code": codeA.Code, "name": "devA-laptop", "os": "darwin", "arch": "arm64"}, &nodeA2)

	// DevB creates own code and enrolls 1 terminal
	var codeB struct {
		Code string `json:"code"`
	}
	call(tokB, "POST", "/api/v1/term/access-codes", map[string]any{"remark": "devB-mac", "max_bind": 1}, &codeB)
	var nodeB struct {
		AgentID string `json:"agent_id"`
	}
	call("", "POST", "/api/v1/term/enroll", map[string]any{"code": codeB.Code, "name": "devB-mac", "os": "darwin", "arch": "arm64"}, &nodeB)

	// 5. Strict node visibility: each user sees ONLY their own terminals; admin sees ALL with owner metadata
	type agentListResp struct {
		Items []struct {
			AgentID       string `json:"agent_id"`
			OwnerID       uint64 `json:"owner_id"`
			OwnerUsername string `json:"owner_username"`
			OwnerNickname string `json:"owner_nickname"`
			IsMine        bool   `json:"is_mine"`
		} `json:"items"`
	}
	var listA, listB, listC, listAdmin, listAdminFiltered agentListResp
	call(tokA, "GET", "/api/v1/term/agents", nil, &listA)
	call(tokB, "GET", "/api/v1/term/agents", nil, &listB)
	call(tokC, "GET", "/api/v1/term/agents", nil, &listC)
	call(adminTok, "GET", "/api/v1/term/agents", nil, &listAdmin)
	call(adminTok, "GET", fmt.Sprintf("/api/v1/term/agents?owner_id=%d", devA.ID), nil, &listAdminFiltered)

	if len(listA.Items) != 2 {
		t.Fatalf("expected DevA to see exactly 2 own nodes, got %+v", listA.Items)
	}
	for _, it := range listA.Items {
		if it.OwnerID != devA.ID || it.OwnerUsername != "deva_iso" || it.OwnerNickname != "研发甲" || !it.IsMine {
			t.Fatalf("unexpected DevA node item: %+v", it)
		}
	}
	if len(listB.Items) != 1 || listB.Items[0].AgentID != nodeB.AgentID {
		t.Fatalf("expected DevB to see only nodeB, got %+v", listB.Items)
	}
	if len(listC.Items) != 0 {
		t.Fatalf("expected DevC (0 nodes) to see 0 nodes, got %+v", listC.Items)
	}
	if len(listAdmin.Items) != 4 {
		t.Fatalf("expected Admin to see all 4 nodes, got %d: %+v", len(listAdmin.Items), listAdmin.Items)
	}
	if len(listAdminFiltered.Items) != 2 {
		t.Fatalf("expected Admin filter owner_id=devA to return 2 nodes, got %+v", listAdminFiltered.Items)
	}

	// 6. Access codes visibility & creator metadata
	var codesA, codesAdmin struct {
		Items []struct {
			Code            string `json:"code"`
			CreatorUsername string `json:"creator_username"`
			CreatorNickname string `json:"creator_nickname"`
		} `json:"items"`
	}
	call(tokA, "GET", "/api/v1/term/access-codes", nil, &codesA)
	call(adminTok, "GET", "/api/v1/term/access-codes", nil, &codesAdmin)
	if len(codesA.Items) != 1 || codesA.Items[0].CreatorUsername != "deva_iso" || codesA.Items[0].CreatorNickname != "研发甲" {
		t.Fatalf("unexpected DevA access codes: %+v", codesA.Items)
	}
	if len(codesAdmin.Items) != 3 {
		t.Fatalf("expected Admin to see all 3 access codes, got %+v", codesAdmin.Items)
	}

	// 7. Workspace isolation: available_agents only lists own nodes; binding foreign node returns 403
	var wsA struct {
		AvailableAgents []struct {
			AgentID string `json:"agent_id"`
		} `json:"available_agents"`
	}
	call(tokA, "GET", fmt.Sprintf("/api/v1/projects/%d/workspaces", proj.ID), nil, &wsA)
	if len(wsA.AvailableAgents) != 2 {
		t.Fatalf("expected DevA workspace available_agents=2 own nodes, got %+v", wsA.AvailableAgents)
	}
	if st, _ := call(tokA, "PUT", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), map[string]any{
		"agent_id": nodeB.AgentID, "local_workdir": `D:\steal`,
	}, nil); st != http.StatusForbidden {
		t.Fatalf("expected DevA binding DevB's node to return 403, got %d", st)
	}
	if st, msg := call(tokA, "PUT", fmt.Sprintf("/api/v1/projects/%d/workspaces/me", proj.ID), map[string]any{
		"agent_id": nodeA1.AgentID, "local_workdir": `D:\deva\shared-team`,
	}, nil); st != 200 {
		t.Fatalf("expected DevA binding own nodeA1 to succeed, got %d %s", st, msg)
	}

	// 8. Workflow execution & terminal isolation
	var reqItem struct {
		ID uint64 `json:"id"`
	}
	call(tokA, "POST", "/api/v1/requirements", map[string]any{
		"project_id": proj.ID, "title": "隔离测试需求", "body_md": "验证只能用自己的终端", "category": 1,
	}, &reqItem)

	// DevA trying to start workflow on DevB's or Admin's node -> rejected!
	if st, _ := call(tokA, "POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", reqItem.ID), map[string]any{
		"agent_id": nodeB.AgentID,
	}, nil); st == 200 {
		t.Fatal("expected DevA starting workflow on DevB's node to be rejected")
	}
	if st, _ := call(tokA, "POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", reqItem.ID), map[string]any{
		"agent_id": adminNode.AgentID,
	}, nil); st == 200 {
		t.Fatal("expected DevA starting workflow on Admin's node to be rejected")
	}

	// DevC (0 owned nodes) starting workflow without specifying agent -> must NOT fall back to Admin's or DevA's node!
	if st, _ := call(tokC, "POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", reqItem.ID), map[string]any{}, nil); st == 200 {
		t.Fatal("expected DevC with 0 owned nodes to fail workflow-start instead of using admin's or others' node")
	}

	// DevA CAN start workflow on their own 2nd terminal (nodeA2)!
	var wfRes struct {
		Run struct {
			AgentID string `json:"agent_id"`
		} `json:"run"`
	}
	if st, msg := call(tokA, "POST", fmt.Sprintf("/api/v1/requirements/%d/workflow-start", reqItem.ID), map[string]any{
		"agent_id": nodeA2.AgentID,
	}, &wfRes); st != 200 || wfRes.Run.AgentID != nodeA2.AgentID {
		t.Fatalf("expected DevA starting workflow on own 2nd terminal nodeA2 to succeed, got HTTP %d %s (%+v)", st, msg, wfRes)
	}

	// DevA trying bypass takeover or creating WebTerm session on DevB's node -> 403!
	if st, _ := call(tokA, "POST", fmt.Sprintf("/api/v1/requirements/%d/takeover", reqItem.ID), map[string]any{
		"kind": "bypass", "agent_id": nodeB.AgentID,
	}, nil); st != http.StatusForbidden {
		t.Fatalf("expected DevA bypass takeover on DevB's node to return 403, got %d", st)
	}
	if st, _ := call(tokA, "POST", "/api/v1/term/sessions", map[string]any{
		"agent_id": nodeB.AgentID, "name": "hack-sess",
	}, nil); st != http.StatusForbidden {
		t.Fatalf("expected DevA creating session on DevB's node to return 403, got %d", st)
	}

	// DevB creates a session on own nodeB; DevA's session list must NOT see it!
	if st, msg := call(tokB, "POST", "/api/v1/term/sessions", map[string]any{
		"agent_id": nodeB.AgentID, "name": "devb-private",
	}, nil); st != 200 {
		t.Fatalf("expected DevB creating session on own nodeB to succeed, got %d %s", st, msg)
	}
	var sessListA struct {
		Items []struct {
			AgentID string `json:"agent_id"`
			Name    string `json:"name"`
		} `json:"items"`
	}
	call(tokA, "GET", "/api/v1/term/sessions", nil, &sessListA)
	for _, s := range sessListA.Items {
		if s.AgentID == nodeB.AgentID || s.AgentID == adminNode.AgentID {
			t.Fatalf("DevA session list leaked foreign node session: %+v", s)
		}
	}

	// 9. Admin can reassign node owner (e.g., transfer adminNode to DevC); DevC now sees it!
	if st, msg := call(adminTok, "PUT", "/api/v1/term/agents/"+adminNode.AgentID, map[string]any{
		"owner_id": devC.ID,
	}, nil); st != 200 {
		t.Fatalf("expected admin owner reassignment to succeed, got %d %s", st, msg)
	}
	listC.Items = nil
	call(tokC, "GET", "/api/v1/term/agents", nil, &listC)
	if len(listC.Items) != 1 || listC.Items[0].AgentID != adminNode.AgentID || listC.Items[0].OwnerUsername != "devc_iso" {
		t.Fatalf("expected DevC to see newly assigned node, got %+v", listC.Items)
	}
}
