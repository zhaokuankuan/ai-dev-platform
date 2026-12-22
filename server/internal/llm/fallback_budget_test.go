package llm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupLLMTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.ModelChannel{}, &model.ModelPrice{}, &model.BudgetPolicy{}, &model.TokenUsageRecord{}, &model.MCPKey{}, &model.Requirement{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestGatewayFailoverOn429AndCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupLLMTestDB(t)
	svc := NewService(db, nil)
	h := NewHandler(db, svc, nil)

	var primaryHits, backupHits int32
	var receivedBackupModel string

	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&primaryHits, 1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer primarySrv.Close()

	backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&backupHits, 1)
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		receivedBackupModel, _ = m["model"].(string)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg_1","content":[{"text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer backupSrv.Close()

	backupCh := model.ModelChannel{
		TenantID:   1,
		Name:       "Backup Anthropic",
		Provider:   "anthropic",
		BaseURL:    backupSrv.URL,
		APIKey:     "sk-backup",
		ModelsJSON: `["claude-sonnet-4-6"]`,
		Enabled:    true,
	}
	if err := db.Create(&backupCh).Error; err != nil {
		t.Fatalf("create backup channel: %v", err)
	}
	fbIDs, _ := json.Marshal([]uint64{backupCh.ID})
	fbMap, _ := json.Marshal(map[string]string{"gemini-4-neon": "claude-sonnet-4-6"})
	primaryCh := model.ModelChannel{
		TenantID:               1,
		Name:                   "Primary Anthropic",
		Provider:               "anthropic",
		BaseURL:                primarySrv.URL,
		APIKey:                 "sk-primary",
		ModelsJSON:             `["gemini-4-neon"]`,
		FallbackChannelIDsJSON: string(fbIDs),
		FallbackModelMapJSON:   string(fbMap),
		Enabled:                true,
	}
	if err := db.Create(&primaryCh).Error; err != nil {
		t.Fatalf("create primary channel: %v", err)
	}

	rawKey := "mcp_test_failover_key"
	sum := sha256.Sum256([]byte(rawKey))
	key := model.MCPKey{
		TenantID:   1,
		UserID:     10,
		Name:       "gw-test",
		KeyHash:    hex.EncodeToString(sum[:]),
		KeyPrefix:  "mcp_test",
		Enabled:    true,
		BoundReqID: 99,
	}
	_ = db.Create(&key).Error

	r := gin.New()
	h.RegisterGatewayRoutes(r.Group("/api/v1"))

	// First request hits primary (429), automatically fails over to backup with rewritten model, and cools down primary.
	body := `{"model":"gemini-4-neon","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/llm-gateway/2/v1/messages", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+rawKey)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after failover, got %d: %s", rec.Code, rec.Body.String())
	}
	if receivedBackupModel != "claude-sonnet-4-6" {
		t.Fatalf("expected mapped model claude-sonnet-4-6, got %q", receivedBackupModel)
	}
	if rec.Header().Get("X-AIDev-Fallback-From") == "" {
		t.Fatalf("expected X-AIDev-Fallback-From header to be set")
	}

	// Verify primary is now in cooldown so second request skips primary directly!
	var refreshed model.ModelChannel
	_ = db.First(&refreshed, primaryCh.ID).Error
	if refreshed.CooldownUntil == nil || !refreshed.CooldownUntil.After(time.Now()) {
		t.Fatalf("expected primary channel to enter cooldown after 429")
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/llm-gateway/2/v1/messages", bytes.NewBufferString(body))
	req2.Header.Set("Authorization", "Bearer "+rawKey)
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on cooldown-routed request, got %d", rec2.Code)
	}
	if atomic.LoadInt32(&primaryHits) != 1 || atomic.LoadInt32(&backupHits) != 2 {
		t.Fatalf("expected primary hits=1 and backup hits=2 (cooldown skip), got primary=%d backup=%d", primaryHits, backupHits)
	}
}

func TestBudgetPolicyHardBlockAndSoftWarn(t *testing.T) {
	db := setupLLMTestDB(t)
	svc := NewService(db, nil)

	_ = db.Create(&model.TokenUsageRecord{
		TenantID:      1,
		ProjectID:     5,
		RequirementID: 77,
		UserID:        8,
		ModelName:     "gemini-4-neon",
		InputTokens:   900,
		OutputTokens:  100,
		CostCNY:       12.5,
		RecordedAt:    time.Now(),
	}).Error

	// Soft warn policy (80% of 1200 = 960 -> current 1000 triggers warn, not block)
	softPol := model.BudgetPolicy{
		TenantID:    1,
		Name:        "需求软预警",
		ScopeType:   "requirement",
		ScopeID:     0,
		MaxTokens:   1200,
		WarnPercent: 80,
		HardBlock:   false,
		Enabled:     true,
	}
	_ = db.Create(&softPol).Error
	res := svc.CheckBudget(1, 5, 77, 8)
	if res.Blocked || res.WarnMsg == "" {
		t.Fatalf("expected soft warn without block, got %+v", res)
	}

	// Hard block policy on cost >= 10 CNY
	hardPol := model.BudgetPolicy{
		TenantID:   1,
		Name:       "单需求费用熔断",
		ScopeType:  "requirement",
		ScopeID:    0,
		MaxCostCNY: 10.0,
		HardBlock:  true,
		Enabled:    true,
	}
	_ = db.Create(&hardPol).Error
	res2 := svc.CheckBudget(1, 5, 77, 8)
	if !res2.Blocked || res2.PolicyID != hardPol.ID {
		t.Fatalf("expected hard block by policy #%d, got %+v", hardPol.ID, res2)
	}
}
