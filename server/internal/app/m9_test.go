package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func TestM9BusinessFlowClosure(t *testing.T) {
	srv := setupTestServer(t)
	tok := loginAs(t, srv, "admin", "admin123")

	// 1. Candidate options endpoint works & returns users, project_roles, agents
	code, resp := doJSON(t, srv, http.MethodGet, "/api/v1/projects/candidate-options", tok, nil)
	if code != 200 {
		t.Fatalf("candidate-options failed: %d %s", code, resp.Msg)
	}
	var cand struct {
		Users        []struct{ ID uint64 } `json:"users"`
		ProjectRoles []struct{ ID uint64 } `json:"project_roles"`
	}
	_ = json.Unmarshal(resp.Data, &cand)
	if len(cand.ProjectRoles) == 0 {
		t.Fatal("expected builtin project roles in candidate-options")
	}

	// Create a second user so we can test initial_members on CreateProject
	var devRole model.Role
	if err := srv.DB.Where("code = ?", "rd_member").First(&devRole).Error; err != nil {
		t.Fatalf("rd_member role missing: %v", err)
	}
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/users", tok, map[string]any{
		"username": "m9dev", "nickname": "M9研发", "password": "Password123", "role_id": devRole.ID,
	})
	if code != 200 {
		t.Fatalf("create user failed: %d %s", code, resp.Msg)
	}
	var newUser struct{ ID uint64 }
	_ = json.Unmarshal(resp.Data, &newUser)

	// Enroll an offline agent to test strict multi-node project binding
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/term/access-codes", tok, map[string]any{
		"remark": "m9-offline-node", "max_bind": 5,
	})
	if code != 200 {
		t.Fatalf("enroll code failed: %d", code)
	}
	var ec struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(resp.Data, &ec)
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/term/enroll", "", map[string]any{
		"code": ec.Code, "name": "mac-build-02", "hostname": "mac02", "os": "darwin", "arch": "arm64",
	})
	if code != 200 {
		t.Fatalf("agent enroll failed: %d", code)
	}
	var enrolled struct {
		AgentID string `json:"agent_id"`
	}
	_ = json.Unmarshal(resp.Data, &enrolled)

	// 2. Create project with preferred_agent_id AND initial_members
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":                 "M9 闭环测试项目",
		"code":                 "m9-proj",
		"local_workdir":        "/tmp/m9-proj",
		"preferred_agent_id":   enrolled.AgentID,
		"enable_release_stage": false,
		"skip_review":          true,
		"initial_members": []map[string]any{
			{"user_id": newUser.ID, "project_role_id": cand.ProjectRoles[0].ID},
		},
	})
	if code != 200 {
		t.Fatalf("create project failed: %d %s", code, resp.Msg)
	}
	var proj model.Project
	_ = json.Unmarshal(resp.Data, &proj)
	if proj.PreferredAgentID != enrolled.AgentID {
		t.Fatalf("expected preferred_agent_id=%s, got %s", enrolled.AgentID, proj.PreferredAgentID)
	}
	var memCnt int64
	srv.DB.Model(&model.ProjectMember{}).Where("project_id = ?", proj.ID).Count(&memCnt)
	if memCnt != 2 {
		t.Fatalf("expected 2 project members (creator + initial_member), got %d", memCnt)
	}

	// 3. Create upstream & downstream requirements with prereq link
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/requirements", tok, map[string]any{
		"project_id": proj.ID, "title": "上游基础接口", "body_md": "先开发基础接口", "category": 1,
	})
	if code != 200 {
		t.Fatalf("create req1 failed: %d %s", code, resp.Msg)
	}
	var req1 model.Requirement
	_ = json.Unmarshal(resp.Data, &req1)

	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/requirements", tok, map[string]any{
		"project_id": proj.ID, "title": "下游业务页面", "body_md": "依赖上游接口", "category": 1,
		"prereq_ids": []uint64{req1.ID},
	})
	if code != 200 {
		t.Fatalf("create req2 failed: %d %s", code, resp.Msg)
	}
	var req2 model.Requirement
	_ = json.Unmarshal(resp.Data, &req2)

	// 3a. Manual start-dev on downstream req2 must be blocked with HTTP 409 (code 40901)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/start-dev", req2.ID), tok, map[string]any{})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 prereq block on req2 start-dev, got %d %s", code, resp.Msg)
	}

	// 3b. Complete req1 to Testing (status 4), which satisfies prereq gate
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/start-dev", req1.ID), tok, map[string]any{})
	if code != 200 {
		t.Fatalf("start-dev req1 failed: %d", code)
	}
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/progress", req1.ID), tok, map[string]any{
		"progress": 100, "note": "开发完成",
	})
	if code != 200 {
		t.Fatalf("progress 100 req1 failed: %d", code)
	}

	// Now req2 should pass start-dev cleanly without force!
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/start-dev", req2.ID), tok, map[string]any{})
	if code != 200 {
		t.Fatalf("expected req2 start-dev to succeed after req1 entered Testing, got %d %s", code, resp.Msg)
	}

	// 4. Multi-node strict offline check: workflow-start on project with offline preferred_agent_id must fail fast
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/workflow-start", req2.ID), tok, map[string]any{})
	if code == 200 {
		t.Fatalf("expected workflow-start to fail fast when project's pinned agent is offline, got 200")
	}

	// 5. Epic Release Note generation & archive to PRD
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/epics", proj.ID), tok, map[string]any{
		"title": "M9 首个正式里程碑", "version_tag": "V1.0.0", "priority": "P0", "goal_md": "交付核心闭环能力",
	})
	if code != 200 {
		t.Fatalf("create epic failed: %d %s", code, resp.Msg)
	}
	var epic model.ProjectEpic
	_ = json.Unmarshal(resp.Data, &epic)
	_, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/epics/%d/assign", proj.ID, epic.ID), tok, map[string]any{
		"requirement_ids": []uint64{req1.ID, req2.ID},
	})
	code, resp = doJSON(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/epics/%d/release-note", proj.ID, epic.ID), tok, nil)
	if code != 200 {
		t.Fatalf("get epic release-note failed: %d %s", code, resp.Msg)
	}
	var rn struct {
		Markdown string `json:"markdown"`
	}
	_ = json.Unmarshal(resp.Data, &rn)
	if rn.Markdown == "" {
		t.Fatal("expected non-empty generated release note markdown")
	}
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/epics/%d/release", proj.ID, epic.ID), tok, map[string]any{
		"version_tag": "V1.0.0", "release_note_md": rn.Markdown, "save_to_doc": true, "mark_epic_completed": true,
	})
	if code != 200 {
		t.Fatalf("publish epic release failed: %d %s", code, resp.Msg)
	}
	var rnDocCnt int64
	srv.DB.Model(&model.ProjectDoc{}).Where("project_id = ? AND doc_type = ?", proj.ID, "release_note").Count(&rnDocCnt)
	if rnDocCnt != 1 {
		t.Fatalf("expected 1 archived release_note doc, got %d", rnDocCnt)
	}

	// 6. My Todos endpoint aggregates pending_test (req1 is in Testing!)
	code, resp = doJSON(t, srv, http.MethodGet, "/api/v1/me/todos", tok, nil)
	if code != 200 {
		t.Fatalf("my todos failed: %d %s", code, resp.Msg)
	}
	var todos struct {
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
	}
	_ = json.Unmarshal(resp.Data, &todos)
	if todos.Counts["pending_test"] < 1 || todos.Total < 1 {
		t.Fatalf("expected pending_test >= 1 in /me/todos, got total=%d counts=%v", todos.Total, todos.Counts)
	}
}
