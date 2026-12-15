package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-dev-platform/server/internal/app"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestAgentBinaryDownloadEndpoints(t *testing.T) {
	tmpDir := t.TempDir()
	agentDir := filepath.Join(tmpDir, "agents")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir agents: %v", err)
	}
	winPayload := []byte("MZ-fake-windows-agent-binary")
	macArmPayload := []byte("MACHO-fake-darwin-arm64-binary")
	if err := os.WriteFile(filepath.Join(agentDir, "aidev-agent.exe"), winPayload, 0o644); err != nil {
		t.Fatalf("write win bin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "aidev-agent-darwin-arm64"), macArmPayload, 0o755); err != nil {
		t.Fatalf("write mac arm bin: %v", err)
	}

	cfg := config.Default()
	cfg.Server.Mode = "release"
	cfg.Server.AgentBinDir = agentDir
	cfg.Server.WebDistDir = filepath.Join(tmpDir, "webdist")
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(tmpDir, "test.db")
	cfg.Upload.Dir = filepath.Join(tmpDir, "uploads")
	cfg.Auth.JWTSecret = "test-secret-key-0123456789abcdef0123456789abcdef"

	db, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := store.Seed(db, cfg); err != nil {
		t.Fatalf("seed db: %v", err)
	}

	srv := app.NewServer(cfg, db)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	// 1. List available downloads
	resp, err := http.Get(ts.URL + "/api/v1/term/agent-downloads")
	if err != nil {
		t.Fatalf("GET agent-downloads: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				Target      string `json:"target"`
				FileName    string `json:"file_name"`
				Available   bool   `json:"available"`
				SizeBytes   int64  `json:"size_bytes"`
				DownloadURL string `json:"download_url"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode list resp: %v", err)
	}
	if env.Code != 0 || len(env.Data.Items) < 4 {
		t.Fatalf("unexpected list response: %+v", env)
	}
	byTarget := map[string]bool{}
	for _, it := range env.Data.Items {
		byTarget[it.Target] = it.Available
	}
	if !byTarget["windows-amd64"] || !byTarget["darwin-arm64"] || byTarget["darwin-amd64"] || byTarget["linux-amd64"] {
		t.Fatalf("unexpected availability map: %+v", byTarget)
	}

	// 2. Download Windows binary
	dlWin, err := http.Get(ts.URL + "/api/v1/term/agent-downloads/windows-amd64")
	if err != nil {
		t.Fatalf("download windows: %v", err)
	}
	defer dlWin.Body.Close()
	if dlWin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for windows download, got %d", dlWin.StatusCode)
	}
	if cd := dlWin.Header.Get("Content-Disposition"); !strings.Contains(cd, "aidev-agent.exe") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	gotWin, _ := io.ReadAll(dlWin.Body)
	if string(gotWin) != string(winPayload) {
		t.Fatalf("windows payload mismatch: got %q", string(gotWin))
	}

	// 3. Download macOS ARM64 via target & alias
	dlMac, err := http.Get(ts.URL + "/api/v1/term/agent-downloads/darwin-arm64")
	if err != nil {
		t.Fatalf("download darwin-arm64: %v", err)
	}
	defer dlMac.Body.Close()
	if dlMac.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for darwin-arm64 download, got %d", dlMac.StatusCode)
	}
	if cd := dlMac.Header.Get("Content-Disposition"); !strings.Contains(cd, "aidev-agent-darwin-arm64") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	gotMac, _ := io.ReadAll(dlMac.Body)
	if string(gotMac) != string(macArmPayload) {
		t.Fatalf("mac arm64 payload mismatch: got %q", string(gotMac))
	}

	// 4. Missing binary returns 404
	dlMissing, err := http.Get(ts.URL + "/api/v1/term/agent-downloads/darwin-amd64")
	if err != nil {
		t.Fatalf("download missing: %v", err)
	}
	defer dlMissing.Body.Close()
	if dlMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for undeployed binary, got %d", dlMissing.StatusCode)
	}

	// 5. Invalid target returns 404
	dlBad, err := http.Get(ts.URL + "/api/v1/term/agent-downloads/nonexistent")
	if err != nil {
		t.Fatalf("download invalid: %v", err)
	}
	defer dlBad.Body.Close()
	if dlBad.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid target, got %d", dlBad.StatusCode)
	}
}

func TestRegularUserCanEnrollAndManageOwnAgentOnly(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	// Create a regular user with pm_qa_member role (NO node:manage and NO node:governance)
	var pmRole model.Role
	if err := srv.DB.Where("code = ?", "pm_qa_member").First(&pmRole).Error; err != nil {
		t.Fatalf("find pm_qa_member role: %v", err)
	}
	pwHash, _ := bcrypt.GenerateFromPassword([]byte("UserPass123"), bcrypt.DefaultCost)
	regularUser := model.User{
		TenantID:     model.DefaultTenantID,
		Username:     "regular_pm",
		Nickname:     "普通用户",
		PasswordHash: string(pwHash),
		RoleID:       pmRole.ID,
		Status:       1,
	}
	if err := srv.DB.Create(&regularUser).Error; err != nil {
		t.Fatalf("create regular user: %v", err)
	}

	adminTok := loginAs(t, srv, "admin", "admin123")
	userTok := loginAs(t, srv, "regular_pm", "UserPass123")

	callJSON := func(tok, method, path string, body any, dst any) int {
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
			t.Fatalf("%s %s: %v", method, path, err)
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

	// Admin creates an enrollment code and enrolls an admin-owned agent
	var adminCode model.EnrollmentCode
	if st := callJSON(adminTok, "POST", "/api/v1/term/access-codes", map[string]any{"remark": "admin-pc"}, &adminCode); st != 200 {
		t.Fatalf("admin create access code HTTP %d", st)
	}
	var adminEnroll struct {
		AgentID string `json:"agent_id"`
	}
	if st := callJSON("", "POST", "/api/v1/term/enroll", map[string]any{"code": adminCode.Code, "name": "admin-node", "os": "windows", "arch": "amd64"}, &adminEnroll); st != 200 {
		t.Fatalf("admin enroll HTTP %d", st)
	}

	// Regular user (without node:manage) can create own enrollment code
	var userCode model.EnrollmentCode
	if st := callJSON(userTok, "POST", "/api/v1/term/access-codes", map[string]any{"remark": "my-macbook"}, &userCode); st != 200 {
		t.Fatalf("regular user create access code HTTP %d", st)
	}
	if userCode.Code == "" || userCode.CreatedBy != regularUser.ID {
		t.Fatalf("unexpected regular user code: %+v", userCode)
	}

	// Regular user listing access codes only sees own codes (not admin's)
	var listRes struct {
		Items []model.EnrollmentCode `json:"items"`
	}
	if st := callJSON(userTok, "GET", "/api/v1/term/access-codes", nil, &listRes); st != 200 {
		t.Fatalf("regular user list access codes HTTP %d", st)
	}
	if len(listRes.Items) != 1 || listRes.Items[0].ID != userCode.ID {
		t.Fatalf("regular user should only see own code, got %+v", listRes.Items)
	}

	// Regular user can enroll own Mac node
	var userEnroll struct {
		AgentID string          `json:"agent_id"`
		Node    model.AgentNode `json:"node"`
	}
	if st := callJSON("", "POST", "/api/v1/term/enroll", map[string]any{"code": userCode.Code, "name": "macbook-pro", "os": "darwin", "arch": "arm64"}, &userEnroll); st != 200 {
		t.Fatalf("regular user enroll HTTP %d", st)
	}
	if userEnroll.Node.OwnerID != regularUser.ID {
		t.Fatalf("expected enrolled node owner_id=%d, got %d", regularUser.ID, userEnroll.Node.OwnerID)
	}

	// Regular user CANNOT delete admin's access code or modify/delete admin's node
	if st := callJSON(userTok, "DELETE", fmt.Sprintf("/api/v1/term/access-codes/%d", adminCode.ID), nil, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 deleting admin access code, got %d", st)
	}
	if st := callJSON(userTok, "PUT", "/api/v1/term/agents/"+adminEnroll.AgentID, map[string]any{"enabled": false}, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 updating admin agent, got %d", st)
	}
	if st := callJSON(userTok, "DELETE", "/api/v1/term/agents/"+adminEnroll.AgentID, nil, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 deleting admin agent, got %d", st)
	}

	// Regular user CAN update and delete own node and delete own enrollment code
	if st := callJSON(userTok, "PUT", "/api/v1/term/agents/"+userEnroll.AgentID, map[string]any{"enabled": false}, nil); st != 200 {
		t.Fatalf("expected 200 updating own agent, got %d", st)
	}
	if st := callJSON(userTok, "DELETE", "/api/v1/term/agents/"+userEnroll.AgentID, nil, nil); st != 200 {
		t.Fatalf("expected 200 deleting own agent, got %d", st)
	}
	if st := callJSON(userTok, "DELETE", fmt.Sprintf("/api/v1/term/access-codes/%d", userCode.ID), nil, nil); st != 200 {
		t.Fatalf("expected 200 deleting own access code, got %d", st)
	}
}
