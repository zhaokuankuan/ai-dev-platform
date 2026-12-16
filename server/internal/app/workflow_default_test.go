package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkflowSetDefaultExclusivePerKind(t *testing.T) {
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

	type wfRow struct {
		ID        uint64 `json:"id"`
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		CLITool   string `json:"cli_tool"`
		IsDefault bool   `json:"is_default"`
		Enabled   bool   `json:"enabled"`
	}
	var listResp struct {
		Items []wfRow `json:"items"`
	}
	if st := doJSON("GET", "/api/v1/workflows", nil, &listResp); st != 200 {
		t.Fatalf("list workflows HTTP %d", st)
	}

	var geminiGen, codexGen, geminiComplex uint64
	for _, w := range listResp.Items {
		if w.Kind == "general" && (w.CLITool == "claude" || w.CLITool == "agy") {
			geminiGen = w.ID
		}
		if w.Kind == "general" && w.CLITool == "codex" {
			codexGen = w.ID
		}
		if w.Kind == "complex" && (w.CLITool == "claude" || w.CLITool == "agy") {
			geminiComplex = w.ID
		}
	}
	if geminiGen == 0 || codexGen == 0 || geminiComplex == 0 {
		t.Fatalf("expected seeded workflows, got %+v", listResp.Items)
	}

	// Switch 'general' default to Codex
	if st := doJSON("PUT", fmt.Sprintf("/api/v1/workflows/%d", codexGen), map[string]any{
		"is_default": true,
		"enabled":    true,
	}, nil); st != 200 {
		t.Fatalf("update default workflow HTTP %d", st)
	}

	// Reload and assert sole default in 'general' while 'complex' stays untouched
	listResp.Items = nil
	if st := doJSON("GET", "/api/v1/workflows", nil, &listResp); st != 200 {
		t.Fatalf("relist workflows HTTP %d", st)
	}

	var genDefaults, complexDefaults int
	for _, w := range listResp.Items {
		if w.Kind == "general" && w.IsDefault {
			genDefaults++
			if w.ID != codexGen {
				t.Fatalf("expected codex general #%d to be sole default, found #%d", codexGen, w.ID)
			}
		}
		if w.Kind == "complex" && w.IsDefault {
			complexDefaults++
			if w.ID != geminiComplex {
				t.Fatalf("expected complex default #%d untouched, got #%d", geminiComplex, w.ID)
			}
		}
	}
	if genDefaults != 1 || complexDefaults != 1 {
		t.Fatalf("expected 1 default per kind, got general=%d complex=%d", genDefaults, complexDefaults)
	}
}
