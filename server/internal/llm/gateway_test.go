package llm_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"github.com/gin-gonic/gin"
)

func TestJoinGatewayUpstreamURL(t *testing.T) {
	cases := []struct {
		base, sub, query, want string
	}{
		{"http://127.0.0.1:18080/v1", "/v1/responses", "", "http://127.0.0.1:18080/v1/responses"},
		{"http://127.0.0.1:18080/v1/", "/responses", "beta=1", "http://127.0.0.1:18080/v1/responses?beta=1"},
		{"https://api.anthropic.com", "/v1/messages", "", "https://api.anthropic.com/v1/messages"},
		{"http://127.0.0.1:18080/v1", "/v1/chat/completions", "", "http://127.0.0.1:18080/v1/chat/completions"},
	}
	for _, tc := range cases {
		got, err := llm.JoinGatewayUpstreamURL(tc.base, tc.sub, tc.query)
		if err != nil {
			t.Fatalf("JoinGatewayUpstreamURL(%q,%q) err: %v", tc.base, tc.sub, err)
		}
		if got != tc.want {
			t.Fatalf("JoinGatewayUpstreamURL(%q,%q) = %q, want %q", tc.base, tc.sub, got, tc.want)
		}
	}
}

func TestLLMGatewayAuthStreamingAndMetering(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := config.Default()
	cfg.Server.Mode = "release"
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(tmpDir, "gw_test.db")
	db, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	telemetry := store.NewTelemetryStore(cfg, db)
	llmSvc := llm.NewService(db, telemetry)
	audit := auth.NewAuditLogger(db)
	handler := llm.NewHandler(db, llmSvc, audit)

	// Mock upstream Responses API SSE server
	var capturedAuth, capturedPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		capturedPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		chunks := []string{
			"event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"model\":\"gpt-6.3-astra\"}}\n\n",
			"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"GATEWAY_OK\"}\n\n",
			"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"model\":\"gpt-6.3-astra\",\"usage\":{\"input_tokens\":120,\"output_tokens\":30,\"input_tokens_details\":{\"cached_tokens\":20}}}}\n\n",
		}
		for _, ch := range chunks {
			_, _ = io.WriteString(w, ch)
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer upstream.Close()

	// Seed channel (Tenant 1) and another tenant channel (Tenant 2)
	ch1 := model.ModelChannel{
		TenantID: 1, Name: "Sub2API-Codex", Provider: "openai",
		BaseURL: upstream.URL + "/v1", APIKey: "sk-upstream-master-secret",
		Enabled: true,
	}
	if err := db.Create(&ch1).Error; err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	chOther := model.ModelChannel{
		TenantID: 2, Name: "OtherTenant", Provider: "openai",
		BaseURL: upstream.URL + "/v1", APIKey: "sk-other-tenant",
		Enabled: true,
	}
	_ = db.Create(&chOther).Error

	// Seed valid, disabled, and expired MCP keys
	makeKey := func(raw string, enabled bool, exp *time.Time) {
		sum := sha256.Sum256([]byte(raw))
		k := model.MCPKey{
			TenantID:       1,
			UserID:         5,
			Name:           "wf-test",
			KeyPrefix:      raw[:8],
			KeyHash:        hex.EncodeToString(sum[:]),
			KeyType:        "workflow_temp",
			Enabled:        true,
			ProjectIDsJSON: "[3]",
			BoundReqID:     12,
			ExpiresAt:      exp,
		}
		_ = db.Create(&k).Error
		if !enabled {
			_ = db.Model(&k).Update("enabled", false).Error
		}
	}
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Minute)
	makeKey("mcp_valid_key_123456", true, &future)
	makeKey("mcp_disabled_key_123", false, &future)
	makeKey("mcp_expired_key_1234", true, &past)

	r := gin.New()
	apiV1 := r.Group("/api/v1")
	handler.RegisterGatewayRoutes(apiV1)
	gwSrv := httptest.NewServer(r)
	defer gwSrv.Close()

	postGW := func(chID uint64, token string) (*http.Response, string) {
		reqBody := `{"model":"gpt-6.3-astra","stream":true,"input":[{"role":"user","content":"hi"}]}`
		req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/llm-gateway/%d/v1/responses", gwSrv.URL, chID), bytes.NewBufferString(reqBody))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("gateway request failed: %v", err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}

	// 1. Auth rejections
	for _, tc := range []struct {
		name, tok string
		wantCode  int
	}{
		{"missing", "", http.StatusUnauthorized},
		{"invalid", "mcp_unknown_000", http.StatusUnauthorized},
		{"disabled", "mcp_disabled_key_123", http.StatusUnauthorized},
		{"expired", "mcp_expired_key_1234", http.StatusUnauthorized},
	} {
		resp, _ := postGW(ch1.ID, tc.tok)
		if resp.StatusCode != tc.wantCode {
			t.Fatalf("%s key: expected HTTP %d, got %d", tc.name, tc.wantCode, resp.StatusCode)
		}
	}

	// 2. Cross-tenant isolation: Tenant 1 key cannot access Tenant 2 channel
	respCross, _ := postGW(chOther.ID, "mcp_valid_key_123456")
	if respCross.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant channel access expected 404, got %d", respCross.StatusCode)
	}

	// 3. Valid SSE streaming pass-through & master key swap
	respOK, bodyOK := postGW(ch1.ID, "mcp_valid_key_123456")
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", respOK.StatusCode, bodyOK)
	}
	if !strings.Contains(bodyOK, "GATEWAY_OK") {
		t.Fatalf("expected streamed GATEWAY_OK in body, got %s", bodyOK)
	}
	if capturedPath != "/v1/responses" {
		t.Fatalf("expected deduplicated upstream path /v1/responses, got %q", capturedPath)
	}
	if capturedAuth != "Bearer sk-upstream-master-secret" {
		t.Fatalf("expected upstream master key swapped in, got %q", capturedAuth)
	}

	// 4. Verify async token metering recorded exact attribution (user=5, project=3, req=12)
	deadline := time.Now().Add(2 * time.Second)
	var rec model.TokenUsageRecord
	for time.Now().Before(deadline) {
		if db.Where("source = ? AND user_id = ? AND requirement_id = ?", "cli_gateway", 5, 12).First(&rec).Error == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rec.ID == 0 {
		t.Fatalf("expected cli_gateway TokenUsageRecord recorded")
	}
	if rec.ProjectID != 3 || rec.ModelName != "gpt-6.3-astra" || rec.InputTokens != 100 || rec.OutputTokens != 30 || rec.CacheRead != 20 {
		t.Fatalf("unexpected usage record: %+v", rec)
	}
}

func TestLLMGatewayAnthropicMessagesAndCountTokensFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := config.Default()
	cfg.Server.Mode = "release"
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(tmpDir, "gw_anth_test.db")
	db, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	telemetry := store.NewTelemetryStore(cfg, db)
	llmSvc := llm.NewService(db, telemetry)
	handler := llm.NewHandler(db, llmSvc, auth.NewAuditLogger(db))

	var gotXAPIKey, gotAuth, gotVer, gotBeta, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXAPIKey = r.Header.Get("x-api-key")
		gotAuth = r.Header.Get("Authorization")
		gotVer = r.Header.Get("anthropic-version")
		gotBeta = r.Header.Get("anthropic-beta")
		rb, _ := io.ReadAll(r.Body)
		gotBody = string(rb)
		if strings.HasSuffix(r.URL.Path, "/count_tokens") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"type":"not_found_error"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		events := []string{
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"model\":\"gemini-4-neon\",\"usage\":{\"input_tokens\":210,\"output_tokens\":10}}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"GEMINI_ANTH_OK\"}}\n\n",
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":210,\"output_tokens\":25}}\n\n",
		}
		for _, e := range events {
			_, _ = io.WriteString(w, e)
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer upstream.Close()

	// Channel provider is "openai" (Sub2API aggregator), yet /v1/messages must still get x-api-key + anthropic-version!
	ch2 := model.ModelChannel{
		TenantID: 1, Name: "Sub2API-Gemini", Provider: "openai",
		BaseURL: upstream.URL + "/v1", APIKey: "sk-sub2api-gemini-secret",
		Enabled: true,
	}
	_ = db.Create(&ch2).Error
	rawKey := "mcp_gemini_gw_key_1234"
	sum := sha256.Sum256([]byte(rawKey))
	_ = db.Create(&model.MCPKey{
		TenantID: 1, UserID: 5, Name: "wf-gem", KeyPrefix: rawKey[:8],
		KeyHash: hex.EncodeToString(sum[:]), KeyType: "workflow_temp",
		Enabled: true, ProjectIDsJSON: "[3]", BoundReqID: 12,
	}).Error

	r := gin.New()
	handler.RegisterGatewayRoutes(r.Group("/api/v1"))
	gwSrv := httptest.NewServer(r)
	defer gwSrv.Close()

	// 1. /v1/messages/count_tokens 404 from upstream -> graceful HTTP 200 fallback
	reqCT, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/llm-gateway/%d/v1/messages/count_tokens", gwSrv.URL, ch2.ID), bytes.NewBufferString(`{"model":"gemini-4-neon","messages":[{"role":"user","content":"hello world"}]}`))
	reqCT.Header.Set("Authorization", "Bearer "+rawKey)
	respCT, err := http.DefaultClient.Do(reqCT)
	if err != nil {
		t.Fatalf("count_tokens req err: %v", err)
	}
	ctBytes, _ := io.ReadAll(respCT.Body)
	respCT.Body.Close()
	if respCT.StatusCode != http.StatusOK || !strings.Contains(string(ctBytes), `"input_tokens"`) {
		t.Fatalf("expected count_tokens fallback 200, got %d: %s", respCT.StatusCode, string(ctBytes))
	}

	// 2. /v1/messages?beta=true -> injects x-api-key + Bearer + anthropic-version, sanitizes Claude SDK boilerplate for Gemini & records usage
	claudeBody := `{"model":"gemini-4-neon","stream":true,"max_tokens":32000,"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},"system":[{"type":"text","text":"You are a Claude agent, built on Anthropic's Claude Agent SDK. C2 frameworks.","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`
	reqMsg, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/llm-gateway/%d/v1/messages?beta=true", gwSrv.URL, ch2.ID), bytes.NewBufferString(claudeBody))
	reqMsg.Header.Set("Authorization", "Bearer "+rawKey)
	reqMsg.Header.Set("anthropic-beta", "claude-code-20250219,interleaved-thinking-2025-05-14")
	respMsg, err := http.DefaultClient.Do(reqMsg)
	if err != nil {
		t.Fatalf("messages req err: %v", err)
	}
	msgBytes, _ := io.ReadAll(respMsg.Body)
	respMsg.Body.Close()
	if respMsg.StatusCode != http.StatusOK || !strings.Contains(string(msgBytes), "GEMINI_ANTH_OK") {
		t.Fatalf("expected 200 GEMINI_ANTH_OK, got %d: %s", respMsg.StatusCode, string(msgBytes))
	}
	if gotXAPIKey != "sk-sub2api-gemini-secret" || gotAuth != "Bearer sk-sub2api-gemini-secret" || gotVer != "2023-06-01" || gotBeta != "" {
		t.Fatalf("unexpected upstream headers x-api-key=%q auth=%q ver=%q beta=%q", gotXAPIKey, gotAuth, gotVer, gotBeta)
	}
	if strings.Contains(gotBody, "cache_control") || strings.Contains(gotBody, "Claude Agent SDK") || strings.Contains(gotBody, "output_config") {
		t.Fatalf("expected Claude boilerplate & beta fields sanitized for Gemini, got: %s", gotBody)
	}

	deadline := time.Now().Add(2 * time.Second)
	var rec model.TokenUsageRecord
	for time.Now().Before(deadline) {
		if db.Where("source = ? AND model_name = ?", "cli_gateway", "gemini-4-neon").First(&rec).Error == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rec.ID == 0 || rec.InputTokens != 210 || rec.OutputTokens != 25 {
		t.Fatalf("expected gemini-4-neon usage (210/25), got %+v", rec)
	}
}
