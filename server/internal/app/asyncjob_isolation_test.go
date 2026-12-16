package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ai-dev-platform/server/internal/asyncjob"
	"ai-dev-platform/server/internal/model"
)

func TestAsyncJobOperatorIsolation(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Engine)
	defer ts.Close()

	adminTok := loginAs(t, srv, "admin", "admin123")

	call := func(tok, method, path string, body any, dst any) int {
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

	// Create a second non-admin user (dev_b)
	var devRole model.Role
	if err := srv.DB.Where("code = ?", "rd_member").First(&devRole).Error; err != nil {
		t.Fatalf("find rd_member role: %v", err)
	}
	var devB model.User
	if st := call(adminTok, "POST", "/api/v1/users", map[string]any{
		"username": "dev_b",
		"password": "password123",
		"nickname": "研发B",
		"role_id":  devRole.ID,
	}, &devB); st != 200 || devB.ID == 0 {
		t.Fatalf("create dev_b failed HTTP %d", st)
	}
	devBTok := loginAs(t, srv, "dev_b", "password123")

	now := time.Now()
	jobAdminRun := model.AsyncJob{
		TenantID: 1, ProjectID: 1, Kind: asyncjob.KindPRDSync, Title: "Admin Running Job",
		Status: asyncjob.StatusRunning, CreatedBy: 1, CreatedByName: "管理员", StartedAt: now,
	}
	jobAdminDone := model.AsyncJob{
		TenantID: 1, ProjectID: 1, Kind: asyncjob.KindAIDecompose, Title: "Admin Done Job",
		Status: asyncjob.StatusSucceeded, CreatedBy: 1, CreatedByName: "管理员", StartedAt: now, FinishedAt: &now,
	}
	jobDevBRun := model.AsyncJob{
		TenantID: 1, ProjectID: 1, Kind: asyncjob.KindQAAIGen, Title: "DevB Running Job",
		Status: asyncjob.StatusRunning, CreatedBy: devB.ID, CreatedByName: "研发B", StartedAt: now,
	}
	srv.DB.Create(&jobAdminRun)
	srv.DB.Create(&jobAdminDone)
	srv.DB.Create(&jobDevBRun)

	type jobListResp struct {
		Items        []model.AsyncJob `json:"items"`
		RunningCount int64            `json:"running_count"`
	}

	// 1. Default list for Admin only shows Admin's own jobs (NO DevB popups!)
	var adminJobs jobListResp
	if st := call(adminTok, "GET", "/api/v1/jobs", nil, &adminJobs); st != 200 {
		t.Fatalf("admin list jobs HTTP %d", st)
	}
	if len(adminJobs.Items) != 2 || adminJobs.RunningCount != 1 {
		t.Fatalf("expected admin to see only own 2 jobs (1 running), got %d items, running=%d", len(adminJobs.Items), adminJobs.RunningCount)
	}
	for _, j := range adminJobs.Items {
		if j.CreatedBy != 1 {
			t.Fatalf("admin default job list leaked other operator's job: %+v", j)
		}
	}

	// 2. Default list for DevB only shows DevB's own job (NO Admin popups!)
	var devBJobs jobListResp
	if st := call(devBTok, "GET", "/api/v1/jobs", nil, &devBJobs); st != 200 {
		t.Fatalf("devB list jobs HTTP %d", st)
	}
	if len(devBJobs.Items) != 1 || devBJobs.RunningCount != 1 || devBJobs.Items[0].ID != jobDevBRun.ID {
		t.Fatalf("expected devB to see only own job #%d (1 running), got %+v", jobDevBRun.ID, devBJobs)
	}

	// 3. DevB cannot bypass isolation with ?scope=all
	var devBAll jobListResp
	if st := call(devBTok, "GET", "/api/v1/jobs?scope=all", nil, &devBAll); st != 200 || len(devBAll.Items) != 1 {
		t.Fatalf("devB ?scope=all must stay isolated to own jobs, got HTTP %d items=%d", st, len(devBAll.Items))
	}

	// 4. DevB cannot inspect or delete Admin's job
	if st := call(devBTok, "GET", fmt.Sprintf("/api/v1/jobs/%d", jobAdminDone.ID), nil, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 when devB fetches admin job detail, got %d", st)
	}
	_ = call(devBTok, "DELETE", fmt.Sprintf("/api/v1/jobs/%d", jobAdminDone.ID), nil, nil)
	var stillThere int64
	srv.DB.Model(&model.AsyncJob{}).Where("id = ?", jobAdminDone.ID).Count(&stillThere)
	if stillThere != 1 {
		t.Fatalf("devB must not be able to delete admin's job")
	}

	// 5. Admin explicit audit ?scope=all sees all 3 jobs
	var auditAll jobListResp
	if st := call(adminTok, "GET", "/api/v1/jobs?scope=all", nil, &auditAll); st != 200 || len(auditAll.Items) != 3 || auditAll.RunningCount != 2 {
		t.Fatalf("admin ?scope=all expected 3 items (2 running), got HTTP %d %+v", st, auditAll)
	}
}
