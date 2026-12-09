package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ai-dev-platform/server/internal/app"
	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
)

type apiResp struct {
	Code int             `json:"code"`
	Data json.RawMessage `json:"data"`
	Msg  string          `json:"msg"`
}

func setupTestServer(t *testing.T) *app.Server {
	t.Helper()
	tmpDir := t.TempDir()
	cfg := config.Default()
	cfg.Server.Mode = "release"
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
	return app.NewServer(cfg, db)
}

func doJSON(t *testing.T, srv *app.Server, method, path, token string, body any) (int, apiResp) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	srv.Engine.ServeHTTP(w, req)

	var resp apiResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp
}

func loginAs(t *testing.T, srv *app.Server, username, password string) string {
	t.Helper()
	code, resp := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": username, "password": password,
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("login failed: http=%d msg=%s", code, resp.Msg)
	}
	var data struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(resp.Data, &data)
	if data.Token == "" {
		t.Fatal("empty token")
	}
	return data.Token
}

func TestBrandAndRequirementLifecycleAndCycleDetection(t *testing.T) {
	srv := setupTestServer(t)

	// 1. Public login-config verifies platform name
	code, resp := doJSON(t, srv, http.MethodGet, "/api/v1/auth/login-config", "", nil)
	if code != 200 || resp.Code != 0 {
		t.Fatalf("login-config failed: %d %s", code, resp.Msg)
	}
	var lcfg map[string]any
	_ = json.Unmarshal(resp.Data, &lcfg)
	if lcfg["platform_name"] != config.DefaultPlatformName {
		t.Fatalf("expected platform_name=%s got %v", config.DefaultPlatformName, lcfg["platform_name"])
	}

	adminTok := loginAs(t, srv, "admin", "admin123")

	// 2. Create a new project with release stage enabled
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/projects", adminTok, map[string]any{
		"name":                 "核心交付测试项目",
		"code":                 "core-delivery",
		"git_url":              "https://git.example.com/core/delivery.git",
		"default_branch":       "main",
		"enable_release_stage": true,
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("create project failed: %d %s", code, resp.Msg)
	}
	var proj model.Project
	_ = json.Unmarshal(resp.Data, &proj)

	// 3. Create Requirement A as Draft -> Submit -> ReviewPass -> StartDev -> SplitModules -> 100% -> PendingRelease -> Release -> TestBack(back_count=1) -> StartDev(preserves dev_started_at) -> Progress -> Release -> TestConfirm -> DoneBack -> TestConfirm
	code, resp = doJSON(t, srv, http.MethodPost, "/api/v1/requirements", adminTok, map[string]any{
		"project_id":     proj.ID,
		"title":          "需求A：基础框架",
		"body_md":        "正文内容",
		"category":       model.ReqCatFeature,
		"save_as_draft":  true,
		"billing_points": 3,
	})
	if code != 200 {
		t.Fatalf("create req A failed: %d %s", code, resp.Msg)
	}
	var reqA model.Requirement
	_ = json.Unmarshal(resp.Data, &reqA)
	if reqA.Status != model.ReqStatusDraft {
		t.Fatalf("expected draft(8), got %d", reqA.Status)
	}

	// Submit draft -> ReviewPending(6)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/submit", reqA.ID), adminTok, nil)
	if code != 200 {
		t.Fatalf("submit failed: %s", resp.Msg)
	}
	_ = json.Unmarshal(resp.Data, &reqA)
	if reqA.Status != model.ReqStatusReviewPending {
		t.Fatalf("expected review_pending(6), got %d", reqA.Status)
	}

	// ReviewPass -> DevPending(1)
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/review-pass", reqA.ID), adminTok, map[string]string{"note": "通过"})
	if code != 200 {
		t.Fatalf("review-pass failed")
	}

	// StartDev -> InDev(3)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/start-dev", reqA.ID), adminTok, nil)
	if code != 200 {
		t.Fatalf("start-dev failed: %s", resp.Msg)
	}
	_ = json.Unmarshal(resp.Data, &reqA)
	if reqA.DevStartedAt == nil {
		t.Fatal("expected dev_started_at to be set")
	}
	firstStartedAt := *reqA.DevStartedAt

	// Split 2 modules and update both to 100% -> auto PendingRelease(7)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/modules", reqA.ID), adminTok, map[string]any{
		"modules": []map[string]any{
			{"name": "模块1", "billing_points": 2, "estimated_days": 1},
			{"name": "模块2", "billing_points": 3, "estimated_days": 1.5},
		},
	})
	if code != 200 {
		t.Fatalf("split modules failed: %s", resp.Msg)
	}
	var splitRes struct {
		Requirement model.Requirement         `json:"requirement"`
		Modules     []model.RequirementModule `json:"modules"`
	}
	_ = json.Unmarshal(resp.Data, &splitRes)
	if splitRes.Requirement.BillingPoints != 5 {
		t.Fatalf("expected recalculated points=5, got %v", splitRes.Requirement.BillingPoints)
	}

	// Module 1 -> 100% (weighted progress = 40%)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/modules/%d/progress", splitRes.Modules[0].ID), adminTok, map[string]any{"progress": 100})
	if code != 200 {
		t.Fatalf("mod1 progress failed: %s", resp.Msg)
	}
	var mp1 struct {
		Requirement model.Requirement `json:"requirement"`
	}
	_ = json.Unmarshal(resp.Data, &mp1)
	if mp1.Requirement.Status != model.ReqStatusInDev || mp1.Requirement.Progress != 40 {
		t.Fatalf("expected InDev/40%%, got status=%d progress=%d", mp1.Requirement.Status, mp1.Requirement.Progress)
	}

	// Module 2 -> 100% -> auto advances to PendingRelease(7)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/modules/%d/progress", splitRes.Modules[1].ID), adminTok, map[string]any{"progress": 100})
	if code != 200 {
		t.Fatalf("mod2 progress failed: %s", resp.Msg)
	}
	_ = json.Unmarshal(resp.Data, &mp1)
	if mp1.Requirement.Status != model.ReqStatusPendingRelease {
		t.Fatalf("expected PendingRelease(7), got %d", mp1.Requirement.Status)
	}

	// Release -> Testing(4)
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/release", reqA.ID), adminTok, map[string]string{"note": "v1.0"})
	if code != 200 {
		t.Fatal("release failed")
	}

	// TestBack -> DevPending(1), back_count=1
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/test-back", reqA.ID), adminTok, map[string]string{"reason": "发现边界问题"})
	if code != 200 {
		t.Fatalf("test-back failed: %s", resp.Msg)
	}
	_ = json.Unmarshal(resp.Data, &reqA)
	if reqA.Status != model.ReqStatusDevPending || reqA.BackCount != 1 {
		t.Fatalf("expected DevPending & back_count=1, got status=%d back=%d", reqA.Status, reqA.BackCount)
	}

	// Re-enter dev -> DevStartedAt MUST stay preserved
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/start-dev", reqA.ID), adminTok, nil)
	if code != 200 {
		t.Fatal("re-start dev failed")
	}
	_ = json.Unmarshal(resp.Data, &reqA)
	if !reqA.DevStartedAt.Equal(firstStartedAt) {
		t.Fatalf("expected dev_started_at preserved on rework")
	}

	// 4. Prerequisite DFS cycle detection: B depends on A, C depends on B, A depends on C => MUST reject!
	createSimple := func(title string) uint64 {
		c, r := doJSON(t, srv, http.MethodPost, "/api/v1/requirements", adminTok, map[string]any{
			"project_id": proj.ID, "title": title, "category": model.ReqCatFeature,
		})
		if c != 200 {
			t.Fatalf("create %s failed: %s", title, r.Msg)
		}
		var item model.Requirement
		_ = json.Unmarshal(r.Data, &item)
		return item.ID
	}
	idB := createSimple("需求B")
	idC := createSimple("需求C")

	if c, r := doJSON(t, srv, http.MethodPut, fmt.Sprintf("/api/v1/requirements/%d/prereqs", idB), adminTok, map[string]any{"prereq_ids": []uint64{reqA.ID}}); c != 200 {
		t.Fatalf("B->A failed: %s", r.Msg)
	}
	if c, r := doJSON(t, srv, http.MethodPut, fmt.Sprintf("/api/v1/requirements/%d/prereqs", idC), adminTok, map[string]any{"prereq_ids": []uint64{idB}}); c != 200 {
		t.Fatalf("C->B failed: %s", r.Msg)
	}
	if c, _ := doJSON(t, srv, http.MethodPut, fmt.Sprintf("/api/v1/requirements/%d/prereqs", reqA.ID), adminTok, map[string]any{"prereq_ids": []uint64{idC}}); c == 200 {
		t.Fatal("expected cycle A->C->B->A to be rejected, but succeeded")
	}

	// 5. Dual-layer RBAC check: register normal user -> verify cannot access project -> add with proj_qa + extra_perm -> verify additive union
	code, _ = doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"username": "qa_alice", "nickname": "测试Alice", "password": "password123",
	})
	if code != 200 {
		t.Fatal("register qa_alice failed")
	}
	aliceTok := loginAs(t, srv, "qa_alice", "password123")

	// Alice cannot view proj before membership
	code, _ = doJSON(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", proj.ID), aliceTok, nil)
	if code != 403 {
		t.Fatalf("expected 403 for non-member alice, got %d", code)
	}

	// Lookup Alice user ID and proj_qa role ID
	var alice model.User
	srv.DB.Where("username = ?", "qa_alice").First(&alice)
	var qaRole model.Role
	srv.DB.Where("code = ?", "proj_qa").First(&qaRole)

	// Add Alice as proj_qa (does NOT have PermReqReview)
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/members", proj.ID), adminTok, map[string]any{
		"user_ids": []uint64{alice.ID}, "project_role_id": qaRole.ID,
	})
	if code != 200 {
		t.Fatalf("add alice failed: %s", resp.Msg)
	}
	// Alice tries to review B (status=ReviewPending) -> 403
	code, _ = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/review-pass", idB), aliceTok, nil)
	if code != 403 {
		t.Fatalf("expected 403 for proj_qa review-pass, got %d", code)
	}
	// Grant Alice project extra_perm PermReqReview -> now succeeds!
	code, resp = doJSON(t, srv, http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/members/%d/extra-perms", proj.ID, alice.ID), adminTok, map[string]any{
		"perms": []string{auth.PermReqReview},
	})
	if code != 200 {
		t.Fatalf("grant extra-perm failed: %s", resp.Msg)
	}
	code, resp = doJSON(t, srv, http.MethodPost, fmt.Sprintf("/api/v1/requirements/%d/review-pass", idB), aliceTok, map[string]string{"note": "补充权限审核通过"})
	if code != 200 {
		t.Fatalf("expected 200 after extra-perm, got %d %s", code, resp.Msg)
	}

	// 6. FlowBoard check
	code, resp = doJSON(t, srv, http.MethodGet, fmt.Sprintf("/api/v1/dashboard/flowboard?project_id=%d", proj.ID), adminTok, nil)
	if code != 200 || resp.Code != 0 {
		t.Fatalf("flowboard failed: %d %s", code, resp.Msg)
	}
}
