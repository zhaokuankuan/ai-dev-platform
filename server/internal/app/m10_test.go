package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestM10P0P1P2FullEndpoints(t *testing.T) {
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

	// 1. Login admin & create a project + two requirements
	token := loginAs(t, srv, "admin", "admin123")
	st, projRes := doReq("POST", "/api/v1/projects", token, map[string]any{
		"name":        "M10全功能测试项目",
		"code":        "m10-test",
		"description": "M10 P0-P2 联调验证",
	})
	if st != 200 {
		t.Fatalf("create project failed: %d %v", st, projRes)
	}
	projID := int(projRes["data"].(map[string]any)["id"].(float64))

	st, req1Res := doReq("POST", "/api/v1/requirements", token, map[string]any{
		"project_id": projID,
		"title":      "M10测试需求1",
		"body_md":    "用于验证质量闸门时间线与打包下载",
	})
	if st != 200 {
		t.Fatalf("create req1 failed: %d %v", st, req1Res)
	}
	req1ID := int(req1Res["data"].(map[string]any)["id"].(float64))

	st, req2Res := doReq("POST", "/api/v1/requirements", token, map[string]any{
		"project_id": projID,
		"title":      "M10复杂需求2",
		"body_md":    "用于验证收口线",
		"exec_mode":  2,
	})
	if st != 200 {
		t.Fatalf("create req2 failed: %d %v", st, req2Res)
	}
	req2ID := int(req2Res["data"].(map[string]any)["id"].(float64))

	// 2. Filter presets CRUD (P0.1)
	st, pres := doReq("POST", "/api/v1/filter-presets", token, map[string]any{
		"name":        "我的测试视图",
		"scope":       "board",
		"config_json": `{"compact":true,"sort_mode":"project_chain"}`,
	})
	if st != 200 {
		t.Fatalf("save filter preset failed: %d %v", st, pres)
	}
	st, listPres := doReq("GET", "/api/v1/filter-presets?scope=board", token, nil)
	if st != 200 || len(listPres["data"].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list filter presets failed: %d %v", st, listPres)
	}

	// 3. Project P0/P1 settings (warn_pending_test_on_create, qa_gate_mode=observe, workflow_bindings)
	st, updProj := doReq("PUT", fmt.Sprintf("/api/v1/projects/%d", projID), token, map[string]any{
		"qa_gate_mode":                "observe",
		"warn_pending_test_on_create": true,
		"workflow_bindings":           map[string]int{"general": 1, "bugfix": 1},
	})
	if st != 200 {
		t.Fatalf("update project failed: %d %v", st, updProj)
	}
	st, ptSum := doReq("GET", fmt.Sprintf("/api/v1/projects/%d/pending-test-summary", projID), token, nil)
	if st != 200 || ptSum["data"].(map[string]any)["warn_pending_test_on_create"] != true {
		t.Fatalf("pending-test-summary failed: %d %v", st, ptSum)
	}

	// 4. SmartChat secret auto-redaction + Fork up_to_seq + preview (P0.2)
	st, chatRes := doReq("POST", "/api/v1/smart-chats", token, map[string]any{
		"title":       "P0安全与分叉测试",
		"project_ids": []int{projID},
	})
	if st != 200 {
		t.Fatalf("create smart chat failed: %d %v", st, chatRes)
	}
	chatID := int(chatRes["data"].(map[string]any)["id"].(float64))
	st, msgRes := doReq("POST", fmt.Sprintf("/api/v1/smart-chats/%d/messages", chatID), token, map[string]any{
		"content": "测试连接密码：SecretPass#2026，API Key: sk-testsecret1234567890abcdef",
	})
	if st != 200 {
		t.Fatalf("send msg failed: %d %v", st, msgRes)
	}
	msgData := msgRes["data"].(map[string]any)
	contentMD := msgData["content_md"].(string)
	if strings.Contains(contentMD, "SecretPass#2026") || strings.Contains(contentMD, "sk-testsecret") {
		t.Fatalf("secrets were NOT redacted: %s", contentMD)
	}
	vaulted := msgData["vaulted_env_keys"].([]any)
	if len(vaulted) != 2 {
		t.Fatalf("expected 2 vaulted keys, got %v", vaulted)
	}
	st, forkRes := doReq("POST", fmt.Sprintf("/api/v1/smart-chats/%d/copy", chatID), token, map[string]any{
		"up_to_seq": 1,
	})
	if st != 200 {
		t.Fatalf("fork chat failed: %d %v", st, forkRes)
	}
	st, prevRes := doReq("GET", fmt.Sprintf("/api/v1/smart-chats/%d/preview", chatID), token, nil)
	if st != 200 || prevRes["data"].(map[string]any)["chat"] == nil {
		t.Fatalf("preview chat failed: %d %v", st, prevRes)
	}

	// 5. Dashboard FlowBoard + Analytics P1.2 (range=30d, period_kpi, token_summary)
	st, fbRes := doReq("GET", "/api/v1/dashboard/flowboard?sort_mode=project_chain", token, nil)
	if st != 200 {
		t.Fatalf("flowboard failed: %d %v", st, fbRes)
	}
	st, anaRes := doReq("GET", "/api/v1/dashboard/analytics?range=30d", token, nil)
	if st != 200 {
		t.Fatalf("analytics failed: %d %v", st, anaRes)
	}
	anaData := anaRes["data"].(map[string]any)
	if anaData["period_kpi"] == nil || anaData["token_summary"] == nil {
		t.Fatalf("analytics missing period_kpi or token_summary: %v", anaData)
	}

	// 6. QA Timeline (P0.3) & Project Baseline (P1.3) & Complex Closing Lane (P1.1) & Attachment Bundle
	st, qaTL := doReq("GET", fmt.Sprintf("/api/v1/requirements/%d/qa-timeline", req1ID), token, nil)
	if st != 200 || qaTL["data"].(map[string]any)["gate_mode"] != "observe" {
		t.Fatalf("qa-timeline failed: %d %v", st, qaTL)
	}
	st, baseRes := doReq("GET", fmt.Sprintf("/api/v1/projects/%d/baseline", projID), token, nil)
	if st != 200 || baseRes["data"].(map[string]any)["project_id"] == nil {
		t.Fatalf("project baseline failed: %d %v", st, baseRes)
	}
	st, closeRes := doReq("POST", fmt.Sprintf("/api/v1/requirements/%d/complex-start-closing", req2ID), token, nil)
	if st != 200 || closeRes["data"].(map[string]any)["closing_run"] == nil {
		t.Fatalf("complex start closing failed: %d %v", st, closeRes)
	}

	// 7. IM 16 Events Catalog & Personal Private Push Channels (P2.1)
	st, evRes := doReq("GET", "/api/v1/im-channels/events", token, nil)
	if st != 200 || len(evRes["data"].(map[string]any)["events"].([]any)) != 16 {
		t.Fatalf("expected 16 IM events, got: %d %v", st, evRes)
	}
	st, myCh := doReq("POST", "/api/v1/my/im-channels", token, map[string]any{
		"name":          "我的私信提醒",
		"platform":      "feishu",
		"webhook_url":   "https://example.invalid/webhook",
		"events":        []string{"req_testing_ready", "qa_gate_failed"},
		"mention_rules": []map[string]string{{"from_user_name": "张三", "to_mention": "@李四"}},
	})
	if st != 200 {
		t.Fatalf("create personal IM channel failed: %d %v", st, myCh)
	}
	st, myList := doReq("GET", "/api/v1/my/im-channels", token, nil)
	if st != 200 || len(myList["data"].(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list personal IM channels failed: %d %v", st, myList)
	}
}
