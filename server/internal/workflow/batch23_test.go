package workflow

import (
	"strings"
	"testing"
	"time"

	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/secretbox"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestBatch23GitAuthCodeReviewPlanMemoryAndAlerts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Project{}, &model.ProjectRepo{}, &model.ProjectFuncArea{}, &model.ProjectDoc{},
		&model.Requirement{}, &model.RequirementSupplement{}, &model.RequirementLog{},
		&model.RequirementTestReport{}, &model.Workflow{}, &model.WorkflowRun{},
		&model.GitCredential{}, &model.CodeReviewRequest{},
		&model.ModelChannel{}, &model.AgentNode{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	svc := NewService(db, nil)
	svc.SecretKey = "unit-test-secret"

	// 1. Encrypted Git Credential resolution by ID and by host_pattern
	enc, _ := secretbox.EncryptAESGCM(svc.SecretKey, "glpat-secret-token-xyz")
	cred := model.GitCredential{TenantID: 1, Name: "Corp GitLab", AuthType: "pat_https", HostPattern: "gitlab.corp.local", Username: "oauth2", SecretEnc: enc}
	_ = db.Create(&cred).Error
	auth1 := svc.ResolveGitAuth(1, cred.ID, "")
	if auth1 == nil || auth1["secret"] != "glpat-secret-token-xyz" {
		t.Fatalf("expected decrypted credential by ID, got %+v", auth1)
	}
	auth2 := svc.ResolveGitAuth(1, 0, "https://gitlab.corp.local/team/app.git")
	if auth2 == nil || auth2["username"] != "oauth2" {
		t.Fatalf("expected credential matched by host_pattern, got %+v", auth2)
	}

	// 2. Code Review Gate blocks direct merge when RequireCodeReview is true
	proj := model.Project{
		TenantID: 1, Name: "SafeApp", TechStack: "go", DefaultBranch: "main",
		ConcurrencyMode: "worktree", GitBranchIsolate: true, RequireCodeReview: true,
		CodingRules: "所有接口必须带单测", PreMergeCheckCmd: "go test ./...",
	}
	_ = db.Create(&proj).Error
	req := model.Requirement{TenantID: 1, ProjectID: proj.ID, Title: "订单退款", Status: model.ReqStatusInDev}
	_ = db.Create(&req).Error

	_, err = svc.EnsureWorktreeMergedForTesting(1, 1, "张三", proj.ID, req.ID)
	if err == nil || !strings.Contains(err.Error(), "Code Review") {
		t.Fatalf("expected Code Review gate to block direct merge, got: %v", err)
	}
	var crCnt int64
	db.Model(&model.CodeReviewRequest{}).Where("requirement_id = ? AND status = ?", req.ID, "pending").Count(&crCnt)
	if crCnt != 1 {
		t.Fatalf("expected auto-created pending CodeReviewRequest, got %d", crCnt)
	}
	var cr model.CodeReviewRequest
	_ = db.Where("requirement_id = ?", req.ID).First(&cr).Error
	updatedCR, _, err := svc.RequestChangesCodeReview(1, 2, "李四", cr.ID, "请补充退款幂等键校验", false)
	if err != nil || updatedCR.Status != "changes_requested" {
		t.Fatalf("expected changes_requested, got %+v err=%v", updatedCR, err)
	}

	// 3. Plan Approval Phase 1 -> Phase 2 Prompt switching
	wf := model.Workflow{TenantID: 1, Name: "PlanFlow", RequirePlanApproval: true}
	p1 := AppendPlanModeInstructions("BASE", &wf, &req)
	if !strings.Contains(p1, "submit_dev_plan") || !strings.Contains(p1, "严禁直接修改任何业务代码文件") {
		t.Fatalf("expected Phase 1 plan-only instructions, got:\n%s", p1)
	}
	req.PlanStatus = "approved"
	req.PlanMD = "1. 修改 refund.go\n2. 新增 refund_test.go"
	req.PlanComment = "注意加分布式锁"
	p2 := AppendPlanModeInstructions("BASE", &wf, &req)
	if !strings.Contains(p2, "修改 refund.go") || !strings.Contains(p2, "注意加分布式锁") {
		t.Fatalf("expected Phase 2 approved plan instructions, got:\n%s", p2)
	}

	// 4. Project AI Memory Sync aggregates coding rules + CodeReview comments + test reports
	_ = db.Create(&model.RequirementTestReport{TenantID: 1, ProjectID: proj.ID, RequirementID: req.ID, Status: "passed", PassedCount: 8, Summary: "退款接口全部通过"}).Error
	doc, err := svc.SyncProjectMemory(1, 1, "张三", proj.ID)
	if err != nil || !doc.PinnedToAI || !strings.Contains(doc.ContentMD, "请补充退款幂等键校验") || !strings.Contains(doc.ContentMD, "退款接口全部通过") {
		t.Fatalf("expected synced ai_memory doc with review & test insights, got doc=%+v err=%v", doc, err)
	}

	// 5. Operational IM Alerting (low balance + dedup)
	_ = db.Create(&model.ModelChannel{TenantID: 1, Name: "LowBalCh", Provider: "openai", Enabled: true, BalanceCNY: 5, BalanceAlertCNY: 20}).Error
	var alertCount int
	svc.OnOperationalAlert = func(tenantID uint64, level, title, body string) {
		alertCount++
	}
	opAlertMu.Lock()
	opAlertLastRun = time.Time{}
	opAlertDedup = map[string]time.Time{}
	opAlertMu.Unlock()
	now := time.Now()
	svc.ReconcileOperationalAlerts(now)
	if alertCount != 1 {
		t.Fatalf("expected 1 low balance operational alert, got %d", alertCount)
	}
	// Second run within dedup window must not re-fire the same alert
	opAlertMu.Lock()
	opAlertLastRun = time.Time{}
	opAlertMu.Unlock()
	svc.ReconcileOperationalAlerts(now.Add(10 * time.Minute))
	if alertCount != 1 {
		t.Fatalf("expected dedup to prevent duplicate alert within 30m, got %d", alertCount)
	}
}
