package project_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/project"
	"ai-dev-platform/server/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupProjectHandlerTest(t *testing.T) (*gin.Engine, *gorm.DB, *project.Handler, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()
	cfg := config.Default()
	cfg.Server.Mode = "release"
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(tmpDir, "proj_test.db")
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

	authSvc := auth.NewService(db, cfg)
	audit := auth.NewAuditLogger(db)
	authHandler := auth.NewHandler(db, cfg, authSvc, audit)
	projHandler := project.NewHandler(db, authSvc, audit)

	r := gin.New()
	api := r.Group("/api/v1")
	authHandler.RegisterPublicRoutes(api)
	authed := api.Group("")
	authed.Use(authSvc.Middleware())
	projHandler.RegisterRoutes(authed)

	// Login as admin
	loginBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "admin123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("admin login HTTP %d: %s", w.Code, w.Body.String())
	}
	var loginRes struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginRes); err != nil || loginRes.Data.Token == "" {
		t.Fatalf("parse login token failed: %s", w.Body.String())
	}
	return r, db, projHandler, loginRes.Data.Token
}

func doProjReq(t *testing.T, r *gin.Engine, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var buf []byte
	if body != nil {
		buf, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestSingleLocalAutoInitAndMultiLocalValidation(t *testing.T) {
	r, db, h, tok := setupProjectHandlerTest(t)

	initCalls := 0
	var lastInitDir, lastInitBranch string
	h.OnInitLocalRepo = func(tenantID, projectID uint64, repoDir, defaultBranch, projectName, gitURL, preferredAgentID string) (map[string]any, error) {
		initCalls++
		lastInitDir = repoDir
		lastInitBranch = defaultBranch
		return map[string]any{
			"repo_dir": repoDir,
			"branch":   defaultBranch,
			"message":  fmt.Sprintf("已在节点自动创建并初始化 Git 仓库（分支 %s）", defaultBranch),
		}, nil
	}

	h.OnScanParentDirMeta = func(tenantID, projectID uint64, parentDir, preferredAgentID string) (*project.ParentDirScanMeta, error) {
		switch parentDir {
		case `E:\git\single-repo-only`:
			return &project.ParentDirScanMeta{
				ParentExists:    true,
				ParentIsGitRepo: true,
				Items:           []project.ScannedRepoInfo{},
				AgentID:         "ag-mock",
			}, nil
		case `E:\git\not-found`:
			return &project.ParentDirScanMeta{
				ParentExists:    false,
				ParentIsGitRepo: false,
				Items:           []project.ScannedRepoInfo{},
				AgentID:         "ag-mock",
			}, nil
		case `E:\git\valid-multi`:
			return &project.ParentDirScanMeta{
				ParentExists:    true,
				ParentIsGitRepo: false,
				AgentID:         "ag-mock",
				Items: []project.ScannedRepoInfo{
					{Name: "backend", Code: "backend", DefaultBranch: "main", LocalWorkdir: `E:\git\valid-multi\backend`, TechStack: "Java", RoleTag: "service"},
					{Name: "frontend", Code: "frontend", DefaultBranch: "main", LocalWorkdir: `E:\git\valid-multi\frontend`, TechStack: "Node", RoleTag: "frontend"},
				},
			}, nil
		case `E:\git\offline-dir`:
			return nil, errors.New("当前无在线执行节点")
		default:
			return &project.ParentDirScanMeta{
				ParentExists:    true,
				ParentIsGitRepo: false,
				Items:           []project.ScannedRepoInfo{},
				AgentID:         "ag-mock",
			}, nil
		}
	}

	// 1. Single-Repo + Local-Only automatically invokes OnInitLocalRepo on CreateProject
	st, res := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":           "自动初始化单仓项目",
		"code":           "auto-single",
		"repo_mode":      "single",
		"source_mode":    "local_only",
		"local_workdir":  `E:\git\auto-single`,
		"default_branch": "main",
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 creating single+local project, got %d: %v", st, res)
	}
	if initCalls != 1 || lastInitDir != `E:\git\auto-single` || lastInitBranch != "main" {
		t.Fatalf("expected auto init call on E:\\git\\auto-single (main), got calls=%d dir=%q branch=%q", initCalls, lastInitDir, lastInitBranch)
	}
	data := res["data"].(map[string]any)
	singleProjID := uint64(data["id"].(float64))
	if msg, _ := data["auto_init_message"].(string); !strings.Contains(msg, "自动创建并初始化 Git 仓库") {
		t.Fatalf("expected auto_init_message in response, got %v", data)
	}

	// 2. Pre-create scan endpoint catches parent_is_git_repo
	st, scanRes := doProjReq(t, r, http.MethodPost, "/api/v1/projects/scan-parent-dir", tok, map[string]any{
		"parent_dir": `E:\git\single-repo-only`,
	})
	if st != http.StatusOK {
		t.Fatalf("scan-parent-dir HTTP %d: %v", st, scanRes)
	}
	scanData := scanRes["data"].(map[string]any)
	if scanData["valid"] != false || scanData["parent_is_git_repo"] != true {
		t.Fatalf("expected valid=false & parent_is_git_repo=true, got %v", scanData)
	}

	// 3. CreateProject (multi + local_only) rejects single-git-repo directory without inserting project
	st, errRes := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":          "误选多仓的单仓目录",
		"repo_mode":     "multi",
		"source_mode":   "local_only",
		"local_workdir": `E:\git\single-repo-only`,
	})
	if st != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting single-git dir as multi-repo, got %d: %v", st, errRes)
	}
	if msg, _ := errRes["msg"].(string); !strings.Contains(msg, "单 Git 仓库") {
		t.Fatalf("expected helpful single-git message, got %q", msg)
	}
	var rejectedCnt int64
	db.Model(&model.Project{}).Where("name = ?", "误选多仓的单仓目录").Count(&rejectedCnt)
	if rejectedCnt != 0 {
		t.Fatalf("rejected project should not be persisted in DB")
	}

	// 4. CreateProject (multi + local_only) rejects non-existent parent dir & empty parent dir
	st, errRes = doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":          "不存在父目录",
		"repo_mode":     "multi",
		"source_mode":   "local_only",
		"local_workdir": `E:\git\not-found`,
	})
	if st != http.StatusBadRequest || !strings.Contains(fmt.Sprint(errRes["msg"]), "不存在") {
		t.Fatalf("expected 400 mentioning 不存在, got %d: %v", st, errRes)
	}
	st, errRes = doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":        "空父目录",
		"repo_mode":   "multi",
		"source_mode": "local_only",
	})
	if st != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty local_workdir in multi+local_only, got %d: %v", st, errRes)
	}

	// 5. CreateProject (multi + local_only) succeeds on valid parent dir AND auto-imports sub-repos!
	st, multiRes := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":          "前后端双仓项目",
		"code":          "dual-repo",
		"repo_mode":     "multi",
		"source_mode":   "local_only",
		"local_workdir": `E:\git\valid-multi`,
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 creating valid multi+local project, got %d: %v", st, multiRes)
	}
	mData := multiRes["data"].(map[string]any)
	multiProjID := uint64(mData["id"].(float64))
	if int(mData["imported_repo_count"].(float64)) != 2 {
		t.Fatalf("expected imported_repo_count=2, got %v", mData)
	}
	var importedRepos []model.ProjectRepo
	db.Where("project_id = ?", multiProjID).Order("name ASC").Find(&importedRepos)
	if len(importedRepos) != 2 || importedRepos[0].Name != "backend" || importedRepos[1].Name != "frontend" {
		t.Fatalf("expected 2 auto-imported repos [backend, frontend], got %+v", importedRepos)
	}

	// 6. UpdateProject rejects switching single project to multi+local_only on invalid dir without modifying DB
	st, updErr := doProjReq(t, r, http.MethodPut, fmt.Sprintf("/api/v1/projects/%d", singleProjID), tok, map[string]any{
		"repo_mode":     "multi",
		"source_mode":   "local_only",
		"local_workdir": `E:\git\single-repo-only`,
	})
	if st != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting switch to invalid multi dir, got %d: %v", st, updErr)
	}
	var reloaded model.Project
	db.First(&reloaded, singleProjID)
	if reloaded.RepoMode != "single" {
		t.Fatalf("project repo_mode should remain 'single' after rejected update, got %q", reloaded.RepoMode)
	}

	// 7. UpdateProject auto-inits when single+local_only changes local_workdir
	st, updOk := doProjReq(t, r, http.MethodPut, fmt.Sprintf("/api/v1/projects/%d", singleProjID), tok, map[string]any{
		"local_workdir": `E:\git\auto-single-v2`,
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 updating workdir, got %d: %v", st, updOk)
	}
	if initCalls != 2 || lastInitDir != `E:\git\auto-single-v2` {
		t.Fatalf("expected 2nd auto-init call on E:\\git\\auto-single-v2, got calls=%d dir=%q", initCalls, lastInitDir)
	}

	// 8. Offline agent graceful degradation for multi+local_only
	st, offlineRes := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":          "离线节点多仓项目",
		"repo_mode":     "multi",
		"source_mode":   "local_only",
		"local_workdir": `E:\git\offline-dir`,
	})
	if st != http.StatusOK {
		t.Fatalf("expected graceful 200 when no agent online, got %d: %v", st, offlineRes)
	}
	oData := offlineRes["data"].(map[string]any)
	if warn, _ := oData["auto_init_warning"].(string); !strings.Contains(warn, "无在线执行节点") {
		t.Fatalf("expected offline warning in auto_init_warning, got %v", oData)
	}
}
