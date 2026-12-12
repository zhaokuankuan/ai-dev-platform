package qa

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ai-dev-platform/server/internal/config"
	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/term"
	"ai-dev-platform/server/internal/workflow"
	"gorm.io/gorm"
)

type Service struct {
	db      *gorm.DB
	cfg     *config.Config
	termHub *term.Hub
	llmSvc  *llm.Service
	wfSvc   *workflow.Service
}

func NewService(db *gorm.DB, cfg *config.Config, termHub *term.Hub, llmSvc *llm.Service, wfSvc *workflow.Service) *Service {
	return &Service{
		db:      db,
		cfg:     cfg,
		termHub: termHub,
		llmSvc:  llmSvc,
		wfSvc:   wfSvc,
	}
}

func (s *Service) ScreenshotDir() string {
	base := "./data/uploads"
	if s.cfg != nil && strings.TrimSpace(s.cfg.Upload.Dir) != "" {
		base = s.cfg.Upload.Dir
	}
	dir := filepath.Join(base, "qa_screenshots")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (s *Service) saveScreenshotB64(name, dataB64 string) string {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dataB64))
	if err != nil || len(raw) == 0 {
		return ""
	}
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	ext := ".png"
	if strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
		ext = ".jpg"
	}
	fname := "qa_" + hex.EncodeToString(b) + ext
	full := filepath.Join(s.ScreenshotDir(), fname)
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		return ""
	}
	return "/api/v1/qa/screenshots/" + fname
}

func (s *Service) pickOnlineAgent(tenantID uint64, preferSess string) string {
	if s.termHub == nil {
		return ""
	}
	if strings.TrimSpace(preferSess) != "" {
		var sess model.TermSession
		if s.db.Where("tenant_id = ? AND name = ?", tenantID, strings.TrimSpace(preferSess)).Order("id DESC").First(&sess).Error == nil {
			if s.termHub.IsAgentOnline(sess.AgentID) {
				return sess.AgentID
			}
		}
	}
	var nodes []model.AgentNode
	_ = s.db.Where("tenant_id = ? AND enabled = ?", tenantID, true).Order("pty_count ASC, id ASC").Find(&nodes).Error
	for _, n := range nodes {
		if s.termHub.IsAgentOnline(n.AgentID) {
			return n.AgentID
		}
	}
	return ""
}

func (s *Service) buildFixtureVars(tenantID, projectID uint64, proj *model.Project) map[string]string {
	vars := map[string]string{}
	baseURL := originFromURL(proj.TestEnvURL)
	if baseURL != "" {
		vars["base_url"] = baseURL
	}
	if strings.TrimSpace(proj.LocalWorkdir) != "" {
		vars["workdir"] = strings.TrimSpace(proj.LocalWorkdir)
	}

	var fixtures []model.TestFixture
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, projectID, true).Order("id ASC").Find(&fixtures).Error
	for _, f := range fixtures {
		k := strings.TrimSpace(f.KeyName)
		val := strings.TrimSpace(f.Content)
		if val == "" {
			continue
		}
		if k != "" {
			vars[k] = val
		}
		// If content is a JSON object, expose top-level keys directly and prefixed with key_name
		var obj map[string]any
		if json.Unmarshal([]byte(val), &obj) == nil {
			for mk, mv := range obj {
				sv := fmt.Sprintf("%v", mv)
				if k != "" {
					vars[k+"."+mk] = sv
				}
				if _, exists := vars[mk]; !exists {
					vars[mk] = sv
				}
			}
		}
	}
	return vars
}

func originFromURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(raw, "/")
	}
	return u.Scheme + "://" + u.Host
}

type RunTestsRequest struct {
	ProjectID     uint64   `json:"project_id"`
	SuiteID       uint64   `json:"suite_id"`
	CaseIDs       []uint64 `json:"case_ids"`
	SmokeOnly     bool     `json:"smoke_only"`
	RequirementID uint64   `json:"requirement_id"`
	BaseURL       string   `json:"base_url"`
	TriggerSource string   `json:"trigger_source"` // manual | auto_gate | ai
}

func (s *Service) RunTests(tenantID, userID uint64, userName string, req RunTestsRequest) (*model.TestRun, []model.TestRunItem, error) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, nil, errors.New("项目不存在")
	}

	var cases []model.TestCase
	suiteName := "全部启用用例"
	if len(req.CaseIDs) > 0 {
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND id IN ?", tenantID, proj.ID, req.CaseIDs).Order("sort ASC, id ASC").Find(&cases).Error
		suiteName = fmt.Sprintf("选定用例 (%d 条)", len(cases))
	} else if req.SuiteID > 0 {
		var suite model.TestSuite
		if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.SuiteID).First(&suite).Error; err != nil {
			return nil, nil, errors.New("测试套件不存在")
		}
		suiteName = suite.Name
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND suite_id = ? AND enabled = ?", tenantID, proj.ID, suite.ID, true).
			Order("sort ASC, id ASC").Find(&cases).Error
	} else if req.SmokeOnly {
		suiteName = "冒烟回归套件 (P0)"
		var smokeSuites []model.TestSuite
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND is_smoke = ?", tenantID, proj.ID, true).Find(&smokeSuites).Error
		sIDs := make([]uint64, 0, len(smokeSuites))
		for _, ss := range smokeSuites {
			sIDs = append(sIDs, ss.ID)
		}
		q := s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true)
		if len(sIDs) > 0 {
			q = q.Where("suite_id IN ? OR priority = ?", sIDs, "P0")
		} else {
			q = q.Where("priority = ?", "P0")
		}
		_ = q.Order("sort ASC, id ASC").Find(&cases).Error
	} else {
		_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Order("suite_id ASC, sort ASC, id ASC").Find(&cases).Error
	}

	if len(cases) == 0 {
		return nil, nil, errors.New("未找到可执行的测试用例，请先在测试资料库中添加或由 AI 生成用例")
	}

	agentID := s.pickOnlineAgent(tenantID, proj.TestSessionName)
	if agentID == "" {
		return nil, nil, errors.New("当前无在线执行节点，无法运行自动化测试")
	}

	vars := s.buildFixtureVars(tenantID, proj.ID, &proj)
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		baseURL = vars["base_url"]
	}
	if baseURL != "" {
		vars["base_url"] = baseURL
	}
	trigSrc := strings.TrimSpace(req.TriggerSource)
	if trigSrc == "" {
		trigSrc = "manual"
	}

	now := time.Now()
	run := &model.TestRun{
		TenantID:        tenantID,
		ProjectID:       proj.ID,
		SuiteID:         req.SuiteID,
		SuiteName:       suiteName,
		RequirementID:   req.RequirementID,
		TriggerSource:   trigSrc,
		AgentID:         agentID,
		BaseURL:         baseURL,
		Status:          "running",
		TotalCount:      len(cases),
		TriggeredByName: userName,
		StartedAt:       now,
	}
	if err := s.db.Create(run).Error; err != nil {
		return nil, nil, err
	}

	var apiCases []model.TestCase
	var unitCases []model.TestCase
	var e2eCases []model.TestCase
	var manualCases []model.TestCase
	for _, tc := range cases {
		switch tc.CaseType {
		case "api":
			apiCases = append(apiCases, tc)
		case "unit":
			unitCases = append(unitCases, tc)
		case "e2e":
			e2eCases = append(e2eCases, tc)
		default:
			manualCases = append(manualCases, tc)
		}
	}

	items := make([]model.TestRunItem, 0, len(cases))
	allScreenshots := make([]string, 0)
	checkItems := make([]model.TestCheckItem, 0, len(cases))
	var logParts []string
	passedCnt, failedCnt, skippedCnt := 0, 0, 0
	tRunStart := time.Now()

	// 1. Run all API cases together as an ordered chain (preserves cookies + extracted tokens)
	if len(apiCases) > 0 {
		specs := make([]map[string]any, 0, len(apiCases))
		caseByID := map[uint64]model.TestCase{}
		for _, tc := range apiCases {
			caseByID[tc.ID] = tc
			var cfg map[string]any
			_ = json.Unmarshal([]byte(tc.ConfigJSON), &cfg)
			if cfg == nil {
				cfg = map[string]any{}
			}
			cfg["case_id"] = tc.ID
			cfg["name"] = tc.Name
			specs = append(specs, cfg)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		raw, err := s.termHub.CallAgentRPC(ctx, agentID, "run_api_suite", "", map[string]any{
			"base_url":    baseURL,
			"vars":        vars,
			"timeout_sec": 15,
			"cases":       specs,
		})
		cancel()
		if err != nil {
			for _, tc := range apiCases {
				failedCnt++
				it := model.TestRunItem{
					TenantID: tenantID, RunID: run.ID, CaseID: tc.ID, CaseName: tc.Name, CaseType: "api",
					Status: "failed", ErrorMsg: err.Error(), CreatedAt: time.Now(),
				}
				_ = s.db.Create(&it).Error
				items = append(items, it)
				s.updateCaseLastStatus(tc.ID, "failed")
				checkItems = append(checkItems, model.TestCheckItem{Name: "[API] " + tc.Name, Passed: false, Detail: err.Error()})
			}
		} else {
			var apiResp struct {
				Results []struct {
					CaseID           uint64            `json:"case_id"`
					Name             string            `json:"name"`
					Status           string            `json:"status"`
					StatusCode       int               `json:"status_code"`
					LatencyMs        int64             `json:"latency_ms"`
					RequestURL       string            `json:"request_url"`
					RequestMethod    string            `json:"request_method"`
					ResponseSnippet  string            `json:"response_snippet"`
					ExtractedVars    map[string]string `json:"extracted_vars"`
					AssertionResults json.RawMessage   `json:"assertion_results"`
					Error            string            `json:"error"`
				} `json:"results"`
			}
			_ = json.Unmarshal(raw, &apiResp)
			for _, r := range apiResp.Results {
				// Propagate extracted API vars (e.g. token) to downstream E2E steps too
				for ek, ev := range r.ExtractedVars {
					vars[ek] = ev
				}
				if r.Status == "passed" {
					passedCnt++
				} else {
					failedCnt++
				}
				it := model.TestRunItem{
					TenantID:        tenantID,
					RunID:           run.ID,
					CaseID:          r.CaseID,
					CaseName:        r.Name,
					CaseType:        "api",
					Status:          r.Status,
					DurationMs:      r.LatencyMs,
					StatusCode:      r.StatusCode,
					RequestInfo:     fmt.Sprintf("%s %s", r.RequestMethod, r.RequestURL),
					ResponseSnippet: r.ResponseSnippet,
					AssertionsJSON:  string(r.AssertionResults),
					ErrorMsg:        r.Error,
					CreatedAt:       time.Now(),
				}
				_ = s.db.Create(&it).Error
				items = append(items, it)
				s.updateCaseLastStatus(r.CaseID, r.Status)
				det := fmt.Sprintf("HTTP %d · %dms", r.StatusCode, r.LatencyMs)
				if r.Error != "" {
					det = r.Error
				}
				checkItems = append(checkItems, model.TestCheckItem{Name: "[API] " + r.Name, Passed: r.Status == "passed", Detail: det})
				logParts = append(logParts, fmt.Sprintf("[API][%s] %s (%s %s -> %d, %dms)", strings.ToUpper(r.Status), r.Name, r.RequestMethod, r.RequestURL, r.StatusCode, r.LatencyMs))
			}
		}
	}

	// 2. Run Unit / CLI command cases
	for _, tc := range unitCases {
		var cfg struct {
			Command    string `json:"command"`
			Workdir    string `json:"workdir"`
			TimeoutSec int    `json:"timeout_sec"`
		}
		_ = json.Unmarshal([]byte(tc.ConfigJSON), &cfg)
		wd := strings.TrimSpace(cfg.Workdir)
		if wd == "" {
			wd = proj.LocalWorkdir
		}
		ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
		raw, err := s.termHub.CallAgentRPC(ctx, agentID, "run_test_cmd", "", map[string]any{
			"workdir":     wd,
			"command":     cfg.Command,
			"timeout_sec": cfg.TimeoutSec,
		})
		cancel()
		it := model.TestRunItem{
			TenantID: tenantID, RunID: run.ID, CaseID: tc.ID, CaseName: tc.Name, CaseType: "unit",
			RequestInfo: cfg.Command, CreatedAt: time.Now(),
		}
		if err != nil {
			it.Status = "failed"
			it.ErrorMsg = err.Error()
			failedCnt++
		} else {
			var ur struct {
				Status       string `json:"status"`
				ExitCode     int    `json:"exit_code"`
				PassedCount  int    `json:"passed_count"`
				FailedCount  int    `json:"failed_count"`
				SkippedCount int    `json:"skipped_count"`
				DurationMs   int64  `json:"duration_ms"`
				OutputLog    string `json:"output_log"`
			}
			_ = json.Unmarshal(raw, &ur)
			it.Status = ur.Status
			it.DurationMs = ur.DurationMs
			it.OutputLog = ur.OutputLog
			if ur.Status == "passed" {
				passedCnt++
			} else {
				failedCnt++
				it.ErrorMsg = fmt.Sprintf("命令退出码 %d（通过 %d / 失败 %d）", ur.ExitCode, ur.PassedCount, ur.FailedCount)
			}
			logParts = append(logParts, fmt.Sprintf("[UNIT][%s] %s ($ %s -> passed=%d failed=%d, %dms)", strings.ToUpper(ur.Status), tc.Name, cfg.Command, ur.PassedCount, ur.FailedCount, ur.DurationMs))
		}
		_ = s.db.Create(&it).Error
		items = append(items, it)
		s.updateCaseLastStatus(tc.ID, it.Status)
		checkItems = append(checkItems, model.TestCheckItem{Name: "[单测] " + tc.Name, Passed: it.Status == "passed", Detail: it.ErrorMsg})
	}

	// 3. Run Playwright E2E Browser cases + persist screenshots
	for _, tc := range e2eCases {
		var cfg struct {
			BaseURL      string `json:"base_url"`
			Steps        any    `json:"steps"`
			CustomScript string `json:"custom_script"`
			TimeoutSec   int    `json:"timeout_sec"`
		}
		_ = json.Unmarshal([]byte(tc.ConfigJSON), &cfg)
		e2eBase := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		if e2eBase == "" {
			e2eBase = baseURL
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
		raw, err := s.termHub.CallAgentRPC(ctx, agentID, "run_e2e_playwright", "", map[string]any{
			"base_url":      e2eBase,
			"vars":          vars,
			"steps":         cfg.Steps,
			"custom_script": cfg.CustomScript,
			"timeout_sec":   cfg.TimeoutSec,
		})
		cancel()
		it := model.TestRunItem{
			TenantID: tenantID, RunID: run.ID, CaseID: tc.ID, CaseName: tc.Name, CaseType: "e2e",
			RequestInfo: e2eBase, CreatedAt: time.Now(),
		}
		if err != nil {
			it.Status = "failed"
			it.ErrorMsg = err.Error()
			failedCnt++
		} else {
			var er struct {
				Status      string          `json:"status"`
				PassedCount int             `json:"passed_count"`
				FailedCount int             `json:"failed_count"`
				DurationMs  int64           `json:"duration_ms"`
				StepResults json.RawMessage `json:"step_results"`
				Screenshots []struct {
					Name    string `json:"name"`
					DataB64 string `json:"data_b64"`
				} `json:"screenshots"`
				OutputLog string `json:"output_log"`
			}
			_ = json.Unmarshal(raw, &er)
			it.Status = er.Status
			it.DurationMs = er.DurationMs
			it.AssertionsJSON = string(er.StepResults)
			it.OutputLog = er.OutputLog
			shotURLs := make([]string, 0, len(er.Screenshots))
			for _, sh := range er.Screenshots {
				if u := s.saveScreenshotB64(sh.Name, sh.DataB64); u != "" {
					shotURLs = append(shotURLs, u)
					allScreenshots = append(allScreenshots, u)
				}
			}
			sb, _ := json.Marshal(shotURLs)
			it.ScreenshotsJSON = string(sb)
			it.Screenshots = shotURLs
			if er.Status == "passed" {
				passedCnt++
			} else {
				failedCnt++
				it.ErrorMsg = fmt.Sprintf("E2E 步骤失败（通过 %d / 失败 %d）", er.PassedCount, er.FailedCount)
			}
			logParts = append(logParts, fmt.Sprintf("[E2E][%s] %s (steps passed=%d failed=%d, screenshots=%d, %dms)", strings.ToUpper(er.Status), tc.Name, er.PassedCount, er.FailedCount, len(shotURLs), er.DurationMs))
		}
		_ = s.db.Create(&it).Error
		items = append(items, it)
		s.updateCaseLastStatus(tc.ID, it.Status)
		checkItems = append(checkItems, model.TestCheckItem{Name: "[E2E] " + tc.Name, Passed: it.Status == "passed", Detail: it.ErrorMsg})
	}

	// 4. Record Manual Checklist cases as skipped
	for _, tc := range manualCases {
		skippedCnt++
		it := model.TestRunItem{
			TenantID: tenantID, RunID: run.ID, CaseID: tc.ID, CaseName: tc.Name, CaseType: "manual",
			Status: "skipped", OutputLog: tc.Description, CreatedAt: time.Now(),
		}
		_ = s.db.Create(&it).Error
		items = append(items, it)
	}

	ended := time.Now()
	run.DurationMs = time.Since(tRunStart).Milliseconds()
	run.PassedCount = passedCnt
	run.FailedCount = failedCnt
	run.SkippedCount = skippedCnt
	if failedCnt > 0 {
		run.Status = "failed"
		run.Summary = fmt.Sprintf("自动化测试未通过：共 %d 条（通过 %d / 失败 %d / 跳过 %d）", len(cases), passedCnt, failedCnt, skippedCnt)
	} else {
		run.Status = "passed"
		run.Summary = fmt.Sprintf("自动化测试全部通过：共 %d 条（通过 %d / 跳过 %d，截图 %d 张）", len(cases), passedCnt, skippedCnt, len(allScreenshots))
	}
	shotsJSON, _ := json.Marshal(allScreenshots)
	run.ScreenshotsJSON = string(shotsJSON)
	run.Screenshots = allScreenshots
	run.EndedAt = &ended
	_ = s.db.Save(run).Error

	// Bridge into RequirementTestReport when linked to a requirement
	if req.RequirementID > 0 {
		checksB, _ := json.Marshal(checkItems)
		rep := model.RequirementTestReport{
			TenantID:        tenantID,
			RequirementID:   req.RequirementID,
			ProjectID:       proj.ID,
			Status:          run.Status,
			Summary:         fmt.Sprintf("[%s] %s", suiteName, run.Summary),
			Command:         fmt.Sprintf("QA Center Run #%d (%s)", run.ID, trigSrc),
			PassedCount:     passedCnt,
			FailedCount:     failedCnt,
			SkippedCount:    skippedCnt,
			DurationMs:      run.DurationMs,
			OutputLog:       strings.Join(logParts, "\n"),
			ChecksJSON:      string(checksB),
			ScreenshotsJSON: string(shotsJSON),
			CreatedByName:   userName,
			CreatedAt:       ended,
		}
		_ = s.db.Create(&rep).Error
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: req.RequirementID,
			ProjectID:     proj.ID,
			Action:        "qa_auto_run",
			Note:          fmt.Sprintf("QA 自动化测试 Run #%d（%s）：%s", run.ID, suiteName, run.Summary),
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     ended,
		}).Error
	}

	return run, items, nil
}

func (s *Service) updateCaseLastStatus(caseID uint64, status string) {
	if caseID == 0 {
		return
	}
	now := time.Now()
	_ = s.db.Model(&model.TestCase{}).Where("id = ?", caseID).Updates(map[string]any{
		"last_status": status,
		"last_run_at": &now,
	}).Error
}

// RunAutoSmokeGate runs automatically after test environment health check passes (if enabled on the project).
func (s *Service) RunAutoSmokeGate(tenantID, projectID, reqID uint64) {
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return
	}
	if !proj.AutoSmokeTest {
		return
	}
	_, _, _ = s.RunTests(tenantID, 0, "冒烟质量门禁", RunTestsRequest{
		ProjectID:     projectID,
		SmokeOnly:     true,
		RequirementID: reqID,
		TriggerSource: "auto_gate",
	})
}

// ==================== AI One-Click Test Case Generator ====================

func (s *Service) AIGenerateCases(tenantID, userID uint64, userName string, projectID, suiteID, reqID uint64, extraPrompt string) ([]model.TestCase, error) {
	if s.llmSvc == nil {
		return nil, errors.New("LLM 服务未初始化")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, projectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return nil, err
	}

	var reqObj *model.Requirement
	if reqID > 0 {
		var r model.Requirement
		if s.db.First(&r, reqID).Error == nil {
			reqObj = &r
		}
	}

	// Ensure target suite exists
	if suiteID == 0 {
		sName := "AI 生成自动化测试集"
		if reqObj != nil {
			sName = fmt.Sprintf("需求 #%d 自动化用例集", reqObj.ID)
		}
		var existing model.TestSuite
		if s.db.Where("tenant_id = ? AND project_id = ? AND name = ?", tenantID, proj.ID, sName).First(&existing).Error == nil {
			suiteID = existing.ID
		} else {
			ns := model.TestSuite{
				TenantID: tenantID, ProjectID: proj.ID, Name: sName,
				Description: "由平台大模型自动生成的结构化测试用例套件", IsSmoke: false, Sort: 20, CreatedByName: userName,
			}
			_ = s.db.Create(&ns).Error
			suiteID = ns.ID
		}
	}

	var fixtures []model.TestFixture
	_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Find(&fixtures).Error
	var fixLines []string
	for _, f := range fixtures {
		fixLines = append(fixLines, fmt.Sprintf("- [%s] %s (key=%s): %s", f.Category, f.Name, f.KeyName, f.Content))
	}

	var existingCases []model.TestCase
	_ = s.db.Where("tenant_id = ? AND project_id = ?", tenantID, proj.ID).Limit(30).Find(&existingCases).Error
	var existNames []string
	for _, ec := range existingCases {
		existNames = append(existNames, fmt.Sprintf("- [%s/%s] %s", ec.CaseType, ec.Priority, ec.Name))
	}

	var userPrompt strings.Builder
	userPrompt.WriteString(fmt.Sprintf("项目名称：%s\n技术栈：%s\n测试访问地址：%s\n开发规范：\n%s\n\n", proj.Name, proj.TechStack, proj.TestEnvURL, proj.CodingRules))
	if len(fixLines) > 0 {
		userPrompt.WriteString("项目测试资料/账号夹具（用例中可用 {{变量名}} 引用）：\n" + strings.Join(fixLines, "\n") + "\n\n")
	}
	if len(existNames) > 0 {
		userPrompt.WriteString("已有用例（请避免重复）：\n" + strings.Join(existNames, "\n") + "\n\n")
	}
	if reqObj != nil {
		userPrompt.WriteString(fmt.Sprintf("目标需求 #%d：%s\n需求正文：\n%s\n\n", reqObj.ID, reqObj.Title, reqObj.BodyMD))
	}
	if strings.TrimSpace(extraPrompt) != "" {
		userPrompt.WriteString("额外要求：\n" + strings.TrimSpace(extraPrompt) + "\n\n")
	}
	userPrompt.WriteString(`请输出严格 JSON 数组（不要任何解释文字），包含 4~6 条高质量可执行测试用例，覆盖 api / unit / e2e / manual 类型。
每条元素格式如下：
{
  "name": "用例名称",
  "case_type": "api | unit | e2e | manual",
  "priority": "P0 | P1 | P2",
  "description": "测试目标说明",
  "config": {
    // 若 case_type == "api":
    //   "method": "GET|POST", "url": "/api/...", "headers": {"Authorization": "Bearer {{token}}"}, "body": "{...}",
    //   "extract": [{"name": "token", "source": "json", "path": "token"}],
    //   "assertions": [{"type": "status", "expected": "200"}, {"type": "json_exists", "target": "user.role"}]
    // 若 case_type == "unit":
    //   "command": "python -m unittest -v"
    // 若 case_type == "e2e":
    //   "steps": [{"action":"goto","value":"/login","name":"打开登录页"},{"action":"screenshot","value":"login_page","name":"登录页截图"}]
    // 若 case_type == "manual":
    //   "checklist": ["检查项1", "检查项2"]
  }
}`)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(ctx, ch, "", []llm.ChatMessage{
		{Role: "system", Content: "你是资深测试架构师，专精自动化接口测试、单元测试和 Playwright E2E 测试。请严格只返回合法的 JSON 数组。"},
		{Role: "user", Content: userPrompt.String()},
	}, nil)
	if err != nil {
		return nil, err
	}
	_ = s.llmSvc.RecordUsage(ctx, tenantID, proj.ID, reqID, userID, "qa_ai_gen", res.ModelName, res.Usage)

	rawJSON := extractJSONArray(res.Content)
	var draftList []struct {
		Name        string          `json:"name"`
		CaseType    string          `json:"case_type"`
		Priority    string          `json:"priority"`
		Description string          `json:"description"`
		Config      json.RawMessage `json:"config"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &draftList); err != nil || len(draftList) == 0 {
		return nil, fmt.Errorf("AI 返回的测试用例 JSON 解析失败，请重试（原文片段：%s）", truncateStr(res.Content, 200))
	}

	created := make([]model.TestCase, 0, len(draftList))
	for i, d := range draftList {
		if strings.TrimSpace(d.Name) == "" {
			continue
		}
		ct := strings.ToLower(strings.TrimSpace(d.CaseType))
		if ct != "api" && ct != "unit" && ct != "e2e" && ct != "manual" {
			ct = "manual"
		}
		pr := strings.ToUpper(strings.TrimSpace(d.Priority))
		if pr != "P0" && pr != "P1" && pr != "P2" {
			pr = "P1"
		}
		cfgStr := string(d.Config)
		if cfgStr == "" || cfgStr == "null" {
			cfgStr = "{}"
		}
		tc := model.TestCase{
			TenantID:      tenantID,
			ProjectID:     proj.ID,
			SuiteID:       suiteID,
			Name:          strings.TrimSpace(d.Name),
			CaseType:      ct,
			Priority:      pr,
			Description:   strings.TrimSpace(d.Description),
			ConfigJSON:    cfgStr,
			SourceReqID:   reqID,
			Enabled:       true,
			Sort:          (i + 1) * 10,
			LastStatus:    "untested",
			CreatedByName: "AI生成(" + userName + ")",
		}
		if err := s.db.Create(&tc).Error; err == nil {
			created = append(created, tc)
		}
	}
	return created, nil
}

// ==================== Failed TestRun -> Auto-Fix by AI ====================

func (s *Service) TriggerFixFromRun(tenantID, userID uint64, userName string, runID uint64) (map[string]any, error) {
	var run model.TestRun
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, runID).First(&run).Error; err != nil {
		return nil, errors.New("测试执行记录不存在")
	}
	var failedItems []model.TestRunItem
	_ = s.db.Where("run_id = ? AND status = ?", run.ID, "failed").Order("id ASC").Find(&failedItems).Error
	if len(failedItems) == 0 {
		return nil, errors.New("本次执行没有失败用例，无需回传修复")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("【QA 自动化测试失败 · 自动回传修复（Run #%d · %s）】\n", run.ID, run.SuiteName))
	for _, it := range failedItems {
		sb.WriteString(fmt.Sprintf("\n### 失败用例：[%s] %s\n", strings.ToUpper(it.CaseType), it.CaseName))
		if it.RequestInfo != "" {
			sb.WriteString("- 请求/命令：`" + it.RequestInfo + "`\n")
		}
		if it.ErrorMsg != "" {
			sb.WriteString("- 错误说明：" + it.ErrorMsg + "\n")
		}
		if it.AssertionsJSON != "" {
			sb.WriteString("- 断言明细：`" + truncateStr(it.AssertionsJSON, 800) + "`\n")
		}
		if it.ResponseSnippet != "" {
			sb.WriteString("- 响应片段：\n```\n" + truncateStr(it.ResponseSnippet, 600) + "\n```\n")
		}
		if it.OutputLog != "" {
			sb.WriteString("- 输出日志：\n```\n" + truncateStr(it.OutputLog, 1000) + "\n```\n")
		}
	}
	reportMD := sb.String()
	now := time.Now()

	var targetReq model.Requirement
	if run.RequirementID > 0 && s.db.First(&targetReq, run.RequirementID).Error == nil {
		from := targetReq.Status
		_ = s.db.Create(&model.RequirementSupplement{
			TenantID: tenantID, RequirementID: targetReq.ID, ContentMD: reportMD,
			CreatedBy: userID, CreatedByName: userName, CreatedAt: now,
		}).Error
		targetReq.Status = model.ReqStatusInDev
		targetReq.BackCount++
		targetReq.Progress = 50
		targetReq.StatusChangedAt = now
		_ = s.db.Save(&targetReq).Error
		_ = s.db.Create(&model.RequirementLog{
			TenantID: tenantID, RequirementID: targetReq.ID, ProjectID: targetReq.ProjectID,
			Action: "test_back", FromStatus: from, ToStatus: model.ReqStatusInDev,
			Note:      fmt.Sprintf("QA 自动化测试 Run #%d 存在 %d 条失败用例，一键回传 AI 修复", run.ID, len(failedItems)),
			CreatedBy: userID, CreatedByName: userName, CreatedAt: now,
		}).Error
	} else {
		// Create a dedicated Bug Requirement in this project
		targetReq = model.Requirement{
			TenantID:        tenantID,
			ProjectID:       run.ProjectID,
			Title:           fmt.Sprintf("[自动回归缺陷] %s (%d 条用例失败)", run.SuiteName, len(failedItems)),
			BodyMD:          reportMD,
			Category:        model.ReqCatBugfix,
			Status:          model.ReqStatusInDev,
			ExecMode:        model.ExecModeSingle,
			BillingPoints:   1,
			EstimatedDays:   0.5,
			CreatedBy:       userID,
			DeveloperID:     userID,
			SubmittedAt:     &now,
			DevStartedAt:    &now,
			StatusChangedAt: now,
		}
		if err := s.db.Create(&targetReq).Error; err != nil {
			return nil, err
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID: tenantID, RequirementID: targetReq.ID, ProjectID: targetReq.ProjectID,
			Action: "submit", FromStatus: model.ReqStatusDraft, ToStatus: model.ReqStatusInDev,
			Note:      fmt.Sprintf("由 QA 自动化测试 Run #%d 失败自动生成 Bug 需求并触发 AI 修复", run.ID),
			CreatedBy: userID, CreatedByName: userName, CreatedAt: now,
		}).Error
	}

	if s.wfSvc != nil {
		wfRun, _, err := s.wfSvc.StartRun(tenantID, userID, userName, targetReq.ID, 0, "", 1)
		if err != nil {
			return map[string]any{"requirement": targetReq, "workflow_error": err.Error()}, nil
		}
		return map[string]any{"requirement": targetReq, "workflow_run": wfRun}, nil
	}
	return map[string]any{"requirement": targetReq}, nil
}

func extractJSONArray(s string) string {
	s = strings.TrimSpace(s)
	if start := strings.Index(s, "["); start >= 0 {
		if end := strings.LastIndex(s, "]"); end > start {
			return s[start : end+1]
		}
	}
	return s
}

func truncateStr(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return string(r)
}
