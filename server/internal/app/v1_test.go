package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestV1FullStackM2M3M4(t *testing.T) {
	srv := setupTestServer(t)
	tok := loginAs(t, srv, "admin", "admin123")

	// 0. Create a project for testing
	code, resp := doJSON(t, srv, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name": "AI交付演示项目", "code": "AIDEMO", "skip_review": true,
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("create project failed: %d %s", code, resp.Msg)
	}
	var proj struct{ ID uint64 `json:"id"` }
	_ = json.Unmarshal(resp.Data, &proj)

	// ==================== M2: Model Channels, Prices & SmartChat ====================
	code, resp = doJSON(t, srv, http.MethodGet, "/api/v1/model-channels", tok, nil)
	if code != 200 {
		t.Fatalf("list channels failed: %d", code)
	}
	var chs []struct {
		ID       uint64 `json:"id"`
		Provider string `json:"provider"`
	}
	_ = json.Unmarshal(resp.Data, &chs)
	if len(chs) == 0 {
		t.Fatal("expected seeded default model channel")
	}

	// Test connectivity on built-in mock channel
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/model-channels/test", tok, map[string]any{
		"channel_id": chs[0].ID,
	})
	if code != 200 {
		t.Fatalf("test channel failed: %d %s", code, resp.Msg)
	}

	// Create SmartChat, send a message, verify draft & 1-click official requirement entry
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/smart-chats", tok, map[string]any{
		"title":       "订单导出需求访谈",
		"project_ids": []uint64{proj.ID},
		"tool_mode":   "interview",
	})
	if code != 200 {
		t.Fatalf("create smart chat failed: %d %s", code, resp.Msg)
	}
	var chat struct{ ID uint64 `json:"id"` }
	_ = json.Unmarshal(resp.Data, &chat)

	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/smart-chats/%d/messages", chat.ID), tok, map[string]any{
		"content": "我们需要给订单列表增加导出 Excel 与按时间范围筛选的功能",
	})
	if code != 200 {
		t.Fatalf("send chat message failed: %d %s", code, resp.Msg)
	}

	// Wait briefly for async built-in mock reply & draft extraction
	deadline := time.Now().Add(4 * time.Second)
	var draftCount int
	for time.Now().Before(deadline) {
		_, dResp := doJSON(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/smart-chats/%d", chat.ID), tok, nil)
		var detail struct {
			Chat   struct{ State string `json:"state"` } `json:"chat"`
			Drafts []struct{ No int `json:"no"` }        `json:"drafts"`
		}
		_ = json.Unmarshal(dResp.Data, &detail)
		if detail.Chat.State == "idle" && len(detail.Drafts) > 0 {
			draftCount = len(detail.Drafts)
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if draftCount == 0 {
		t.Fatal("expected auto-extracted requirement draft from SmartChat")
	}

	// Check duplicates & 1-click enter draft into official requirement
	code, _ = doJSON(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/smart-chats/%d/drafts/1/duplicates", chat.ID), tok, nil)
	if code != 200 {
		t.Fatalf("check duplicates failed: %d", code)
	}
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/smart-chats/%d/drafts/1/enter", chat.ID), tok, map[string]any{
		"project_id": proj.ID,
	})
	if code != 200 {
		t.Fatalf("enter draft failed: %d %s", code, resp.Msg)
	}
	var entered struct{ RequirementID uint64 `json:"requirement_id"` }
	_ = json.Unmarshal(resp.Data, &entered)
	if entered.RequirementID == 0 {
		t.Fatal("expected valid entered requirement_id")
	}

	// M1 Polish: Gantt & CSV Export
	code, _ = doJSON(t, srv, http.MethodGet, "/api/v1/dashboard/gantt", tok, nil)
	if code != 200 {
		t.Fatalf("gantt failed: %d", code)
	}
	reqCSV := httptest.NewRequest(http.MethodGet, "/api/v1/requirements/export", nil)
	reqCSV.Header.Set("Authorization", "Bearer "+tok)
	wCSV := httptest.NewRecorder()
	srv.Engine.ServeHTTP(wCSV, reqCSV)
	if wCSV.Code != 200 || !strings.Contains(wCSV.Body.String(), "订单") {
		t.Fatalf("csv export unexpected: %d", wCSV.Code)
	}

	// ==================== M3: Enrollment, Sessions, Workflows, Takeover & MCP ====================
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/term/access-codes", tok, map[string]any{
		"remark": "测试节点", "max_bind": 5,
	})
	if code != 200 {
		t.Fatalf("create access code failed: %d", code)
	}
	var ec struct{ Code string `json:"code"` }
	_ = json.Unmarshal(resp.Data, &ec)

	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/term/enroll", "", map[string]any{
		"code": ec.Code, "name": "win-dev-01", "hostname": "dev01", "os": "windows", "arch": "amd64",
	})
	if code != 200 {
		t.Fatalf("agent enroll failed: %d %s", code, resp.Msg)
	}
	var enrolled struct {
		AgentID     string `json:"agent_id"`
		DeviceToken string `json:"device_token"`
	}
	_ = json.Unmarshal(resp.Data, &enrolled)
	if enrolled.AgentID == "" || enrolled.DeviceToken == "" {
		t.Fatal("missing agent credentials")
	}

	// Start Workflow Run, Takeover (Bypass), Bypass Auth Request + Decision, Release
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/workflow-start", entered.RequirementID), tok, map[string]any{
		"agent_id": enrolled.AgentID,
	})
	if code != 200 {
		t.Fatalf("workflow-start failed: %d %s", code, resp.Msg)
	}
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/takeover", entered.RequirementID), tok, map[string]any{
		"kind": "bypass", "reason": "人工排查依赖", "agent_id": enrolled.AgentID,
	})
	if code != 200 {
		t.Fatalf("bypass takeover failed: %d %s", code, resp.Msg)
	}
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/bypass-auth-requests", tok, map[string]any{
		"requirement_id": entered.RequirementID,
		"session_name":   "bypass-test",
		"items":          []map[string]string{{"key": "git_push", "label": "推送分支", "reason": "提交热修"}},
	})
	if code != 200 {
		t.Fatalf("create bypass auth req failed: %d", code)
	}
	var bpr struct{ ID uint64 `json:"id"` }
	_ = json.Unmarshal(resp.Data, &bpr)
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/bypass-auth-requests/%d/decide", bpr.ID), tok, map[string]any{
		"decision": "approved", "approved_keys": []string{"git_push"}, "note": "同意",
	})
	if code != 200 {
		t.Fatalf("decide bypass auth failed: %d", code)
	}
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/takeover/release", entered.RequirementID), tok, map[string]any{
		"mode": "keep_paused",
	})
	if code != 200 {
		t.Fatalf("release takeover failed: %d", code)
	}

	// MCP Key Issue + Spec 2025-06-18 JSON-RPC initialize / tools/list / tools/call + Dynamic Manual
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/my/mcp-keys", tok, map[string]any{
		"name": "ci-key", "key_type": "normal", "writable": true, "rate_limit_rpm": 600,
	})
	if code != 200 {
		t.Fatalf("create mcp key failed: %d", code)
	}
	var mk struct{ Plaintext string `json:"plaintext"` }
	_ = json.Unmarshal(resp.Data, &mk)

	mcpCall := func(method string, params map[string]any) map[string]any {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req := httptest.NewRequest(http.MethodPost, "/mcp/v1", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+mk.Plaintext)
		w := httptest.NewRecorder()
		srv.Engine.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("mcp %s http %d: %s", method, w.Code, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	initRes := mcpCall("initialize", nil)
	resObj := initRes["result"].(map[string]any)
	if resObj["protocolVersion"] != "2025-06-18" {
		t.Fatalf("unexpected protocolVersion: %v", resObj["protocolVersion"])
	}
	listRes := mcpCall("tools/list", nil)
	toolsArr := listRes["result"].(map[string]any)["tools"].([]any)
	if len(toolsArr) < 35 {
		t.Fatalf("expected >=35 MCP tools, got %d", len(toolsArr))
	}
	callRes := mcpCall("tools/call", map[string]any{"name": "list_projects", "arguments": map[string]any{}})
	if callRes["error"] != nil {
		t.Fatalf("mcp tools/call error: %v", callRes["error"])
	}

	// Dynamic Manual
	reqMan := httptest.NewRequest(http.MethodGet, "/api/v1/mcp/manual/view", nil)
	wMan := httptest.NewRecorder()
	srv.Engine.ServeHTTP(wMan, reqMan)
	if wMan.Code != 200 || !strings.Contains(wMan.Body.String(), "AI自动化开发平台") {
		t.Fatalf("manual view failed: %d", wMan.Code)
	}

	// ==================== M4: Complex Parallel, Governance, IM & Metering ====================
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/complex-plan", entered.RequirementID), tok, map[string]any{
		"modules": []map[string]any{
			{"name": "核心API", "lane_no": 1, "billing_points": 2, "estimated_days": 1},
			{"name": "前端页面", "lane_no": 2, "depends_on_idx": []int{0}, "billing_points": 2, "estimated_days": 1},
		},
	})
	if code != 200 {
		t.Fatalf("complex plan failed: %d", code)
	}
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/complex-handoff", entered.RequirementID), tok, map[string]any{
		"lane_no": 1, "summary": "完成数据库迁移与API单测", "next_step": "联调导出接口", "context_pct": 81,
	})
	if code != 200 {
		t.Fatalf("complex handoff failed: %d", code)
	}

	// Governance: Global Rules, Skills, Env
	code, _ = doJSON(t, srv, http.MethodPost, "/api/v1/global-rules/center", tok, map[string]any{
		"content": "# 团队编码规范\n- 所有接口必须带单测\n", "note": "v2",
	})
	if code != 200 {
		t.Fatalf("publish global rule failed: %d", code)
	}
	code, _ = doJSON(t, srv, http.MethodPost, "/api/v1/node-env/vars", tok, map[string]any{
		"project_id": 0, "name": "CI_REGISTRY_TOKEN", "value": "secret-val-999", "description": "镜像仓库凭证",
	})
	if code != 200 {
		t.Fatalf("upsert env var failed: %d", code)
	}

	// IM Channel + Inbound @Bot -> SmartChat
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/im-channels", tok, map[string]any{
		"name": "飞书研发群", "platform": "feishu", "mode": "bot_ws", "default_chat_project_id": proj.ID,
	})
	if code != 200 {
		t.Fatalf("create im channel failed: %d", code)
	}
	var imCh struct{ ID uint64 `json:"id"` }
	_ = json.Unmarshal(resp.Data, &imCh)
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/im-channels/%d/inbound", imCh.ID), tok, map[string]any{
		"sender_name": "李四", "content": "@机器人 帮我查一下当前项目进展",
	})
	if code != 200 {
		t.Fatalf("im inbound failed: %d", code)
	}

	// Metering Overview + Series + Plan Limits + API Prefer
	code, resp = doJSON(t, srv, http.MethodGet, "/api/v1/usage/overview", tok, nil)
	if code != 200 {
		t.Fatalf("usage overview failed: %d", code)
	}
	var ov struct {
		Total struct{ TotalTokens int64 `json:"total_tokens"` } `json:"total"`
	}
	_ = json.Unmarshal(resp.Data, &ov)
	if ov.Total.TotalTokens == 0 {
		t.Fatal("expected recorded token usage from SmartChat API calls")
	}
	code, _ = doJSON(t, srv, http.MethodPut, "/api/v1/usage/api-prefer", tok, map[string]any{
		"enabled": true, "enter_threshold_pct": 90, "exit_threshold_pct": 75,
	})
	if code != 200 {
		t.Fatalf("save api-prefer failed: %d", code)
	}
}
