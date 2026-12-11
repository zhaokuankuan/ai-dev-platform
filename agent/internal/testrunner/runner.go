package testrunner

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ==================== L1: Native Go HTTP API Suite Runner ====================

type ExtractorSpec struct {
	Name   string `json:"name"`
	Source string `json:"source"` // json | header | regex
	Path   string `json:"path"`
}

type AssertionSpec struct {
	Type     string `json:"type"` // status | json_eq | json_exists | json_not_empty | contains | not_contains | latency_lt
	Target   string `json:"target"`
	Expected string `json:"expected"`
}

type APICaseSpec struct {
	CaseID     uint64            `json:"case_id"`
	Name       string            `json:"name"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	Extract    []ExtractorSpec   `json:"extract"`
	Assertions []AssertionSpec   `json:"assertions"`
}

type APISuiteReq struct {
	BaseURL    string            `json:"base_url"`
	Vars       map[string]string `json:"vars"`
	TimeoutSec int               `json:"timeout_sec"`
	Cases      []APICaseSpec     `json:"cases"`
}

type AssertionResult struct {
	Type     string `json:"type"`
	Target   string `json:"target"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Passed   bool   `json:"passed"`
	Message  string `json:"message,omitempty"`
}

type APICaseResult struct {
	CaseID           uint64            `json:"case_id"`
	Name             string            `json:"name"`
	Status           string            `json:"status"` // passed | failed
	StatusCode       int               `json:"status_code"`
	LatencyMs        int64             `json:"latency_ms"`
	RequestURL       string            `json:"request_url"`
	RequestMethod    string            `json:"request_method"`
	ResponseSnippet  string            `json:"response_snippet"`
	ExtractedVars    map[string]string `json:"extracted_vars,omitempty"`
	AssertionResults []AssertionResult `json:"assertion_results"`
	Error            string            `json:"error,omitempty"`
}

type APISuiteResp struct {
	Status      string          `json:"status"` // passed | failed
	PassedCount int             `json:"passed_count"`
	FailedCount int             `json:"failed_count"`
	DurationMs  int64           `json:"duration_ms"`
	Results     []APICaseResult `json:"results"`
}

var tplVarRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

func substituteVars(input string, vars map[string]string) string {
	if input == "" || len(vars) == 0 {
		return input
	}
	return tplVarRe.ReplaceAllStringFunc(input, func(m string) string {
		sub := tplVarRe.FindStringSubmatch(m)
		if len(sub) > 1 {
			if v, ok := vars[sub[1]]; ok {
				return v
			}
		}
		return m
	})
}

func jsonPathLookup(data any, path string) (any, bool) {
	path = strings.TrimSpace(strings.TrimPrefix(path, "$."))
	if path == "" {
		return data, true
	}
	cur := data
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			val, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func stringifyVal(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func RunAPISuite(req APISuiteReq) (*APISuiteResp, error) {
	tStart := time.Now()
	vars := map[string]string{}
	for k, v := range req.Vars {
		vars[k] = v
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL != "" {
		vars["base_url"] = baseURL
	}
	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar:     jar,
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil, // Bypass system proxy for localhost / LAN test targets
		},
	}

	out := &APISuiteResp{
		Results: make([]APICaseResult, 0, len(req.Cases)),
	}

	for _, tc := range req.Cases {
		method := strings.ToUpper(strings.TrimSpace(tc.Method))
		if method == "" {
			method = "GET"
		}
		rawURL := substituteVars(strings.TrimSpace(tc.URL), vars)
		if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
			if baseURL != "" {
				if !strings.HasPrefix(rawURL, "/") {
					rawURL = "/" + rawURL
				}
				rawURL = baseURL + rawURL
			}
		}
		bodyStr := substituteVars(tc.Body, vars)

		res := APICaseResult{
			CaseID:           tc.CaseID,
			Name:             tc.Name,
			RequestMethod:    method,
			RequestURL:       rawURL,
			AssertionResults: make([]AssertionResult, 0),
		}

		var bodyReader io.Reader
		if bodyStr != "" && method != "GET" && method != "HEAD" {
			bodyReader = strings.NewReader(bodyStr)
		}
		httpReq, err := http.NewRequest(method, rawURL, bodyReader)
		if err != nil {
			res.Status = "failed"
			res.Error = "构造请求失败: " + err.Error()
			out.FailedCount++
			out.Results = append(out.Results, res)
			continue
		}
		hasCT := false
		for hk, hv := range tc.Headers {
			if strings.EqualFold(hk, "Content-Type") {
				hasCT = true
			}
			httpReq.Header.Set(hk, substituteVars(hv, vars))
		}
		if !hasCT && bodyStr != "" && strings.HasPrefix(strings.TrimSpace(bodyStr), "{") {
			httpReq.Header.Set("Content-Type", "application/json")
		}

		t0 := time.Now()
		resp, err := client.Do(httpReq)
		res.LatencyMs = time.Since(t0).Milliseconds()
		if err != nil {
			res.Status = "failed"
			res.Error = err.Error()
			out.FailedCount++
			out.Results = append(out.Results, res)
			continue
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		resp.Body.Close()
		respText := string(respBytes)
		res.StatusCode = resp.StatusCode
		if len(respText) > 2000 {
			res.ResponseSnippet = respText[:2000] + "\n... (truncated)"
		} else {
			res.ResponseSnippet = respText
		}

		var parsedJSON any
		jsonOK := json.Unmarshal(respBytes, &parsedJSON) == nil

		// Extract variables for downstream cases
		if len(tc.Extract) > 0 {
			res.ExtractedVars = map[string]string{}
			for _, ex := range tc.Extract {
				if strings.TrimSpace(ex.Name) == "" {
					continue
				}
				var val string
				switch strings.ToLower(strings.TrimSpace(ex.Source)) {
				case "header":
					val = resp.Header.Get(ex.Path)
				case "regex":
					if re, err := regexp.Compile(ex.Path); err == nil {
						if m := re.FindStringSubmatch(respText); len(m) > 1 {
							val = m[1]
						} else if len(m) == 1 {
							val = m[0]
						}
					}
				default: // json
					if jsonOK {
						if found, ok := jsonPathLookup(parsedJSON, ex.Path); ok {
							val = stringifyVal(found)
						}
					}
				}
				if val != "" {
					vars[ex.Name] = val
					res.ExtractedVars[ex.Name] = val
				}
			}
		}

		// Default assertion if none provided: HTTP 2xx
		assertions := tc.Assertions
		if len(assertions) == 0 {
			assertions = []AssertionSpec{{Type: "status", Expected: "200"}}
		}

		allPassed := true
		for _, as := range assertions {
			exp := substituteVars(strings.TrimSpace(as.Expected), vars)
			ar := AssertionResult{
				Type:     as.Type,
				Target:   as.Target,
				Expected: exp,
			}
			switch strings.ToLower(strings.TrimSpace(as.Type)) {
			case "status":
				ar.Actual = strconv.Itoa(resp.StatusCode)
				if exp == "2xx" {
					ar.Passed = resp.StatusCode >= 200 && resp.StatusCode < 300
				} else {
					ar.Passed = ar.Actual == exp
				}
			case "json_eq":
				if !jsonOK {
					ar.Actual = "<非JSON响应>"
					ar.Passed = false
				} else if v, ok := jsonPathLookup(parsedJSON, as.Target); !ok {
					ar.Actual = "<字段不存在>"
					ar.Passed = false
				} else {
					ar.Actual = stringifyVal(v)
					ar.Passed = ar.Actual == exp
				}
			case "json_exists":
				if !jsonOK {
					ar.Actual = "<非JSON响应>"
					ar.Passed = false
				} else {
					v, ok := jsonPathLookup(parsedJSON, as.Target)
					ar.Passed = ok
					if ok {
						ar.Actual = stringifyVal(v)
					} else {
						ar.Actual = "<不存在>"
					}
				}
			case "json_not_empty":
				if !jsonOK {
					ar.Actual = "<非JSON响应>"
					ar.Passed = false
				} else if v, ok := jsonPathLookup(parsedJSON, as.Target); !ok {
					ar.Actual = "<不存在>"
					ar.Passed = false
				} else {
					ar.Actual = stringifyVal(v)
					ar.Passed = ar.Actual != "" && ar.Actual != "[]" && ar.Actual != "{}" && ar.Actual != "null"
				}
			case "contains":
				ar.Passed = strings.Contains(respText, exp)
				if ar.Passed {
					ar.Actual = "包含目标文本"
				} else {
					ar.Actual = "未找到目标文本"
				}
			case "not_contains":
				ar.Passed = !strings.Contains(respText, exp)
				if ar.Passed {
					ar.Actual = "未包含禁用文本"
				} else {
					ar.Actual = "包含禁用文本"
				}
			case "latency_lt":
				lim, _ := strconv.ParseInt(exp, 10, 64)
				ar.Actual = strconv.FormatInt(res.LatencyMs, 10) + "ms"
				ar.Passed = lim > 0 && res.LatencyMs < lim
			default:
				ar.Passed = false
				ar.Message = "未知断言类型: " + as.Type
			}
			if !ar.Passed {
				allPassed = false
			}
			res.AssertionResults = append(res.AssertionResults, ar)
		}

		if allPassed {
			res.Status = "passed"
			out.PassedCount++
		} else {
			res.Status = "failed"
			out.FailedCount++
		}
		out.Results = append(out.Results, res)
	}

	out.DurationMs = time.Since(tStart).Milliseconds()
	if out.FailedCount > 0 {
		out.Status = "failed"
	} else {
		out.Status = "passed"
	}
	return out, nil
}

// ==================== L2: Unit / CLI Test Command Runner ====================

type TestCmdReq struct {
	Workdir    string `json:"workdir"`
	Command    string `json:"command"`
	TimeoutSec int    `json:"timeout_sec"`
}

type TestCmdResp struct {
	Status       string `json:"status"`
	ExitCode     int    `json:"exit_code"`
	PassedCount  int    `json:"passed_count"`
	FailedCount  int    `json:"failed_count"`
	SkippedCount int    `json:"skipped_count"`
	DurationMs   int64  `json:"duration_ms"`
	OutputLog    string `json:"output_log"`
}

var (
	reUnittestRan = regexp.MustCompile(`Ran\s+(\d+)\s+tests?\s+in`)
	reUnittestFail = regexp.MustCompile(`failures=(\d+)`)
	reUnittestErr  = regexp.MustCompile(`errors=(\d+)`)
	reUnittestSkip = regexp.MustCompile(`skipped=(\d+)`)
	rePytestPass   = regexp.MustCompile(`(\d+)\s+passed`)
	rePytestFail   = regexp.MustCompile(`(\d+)\s+failed`)
	rePytestSkip   = regexp.MustCompile(`(\d+)\s+skipped`)
	reGoPass       = regexp.MustCompile(`(?m)^--- PASS:`)
	reGoFail       = regexp.MustCompile(`(?m)^--- FAIL:`)
)

func RunTestCmd(req TestCmdReq) (*TestCmdResp, error) {
	if strings.TrimSpace(req.Command) == "" {
		return nil, fmt.Errorf("测试命令不能为空")
	}
	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/c", "chcp 65001 >nul && "+req.Command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", req.Command)
	}
	if strings.TrimSpace(req.Workdir) != "" {
		cmd.Dir = req.Workdir
	}
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")

	t0 := time.Now()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	dur := time.Since(t0).Milliseconds()

	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	output := buf.String()
	if len(output) > 48*1024 {
		output = output[len(output)-48*1024:]
	}

	passed, failed, skipped := parseTestCounts(output, exitCode)
	status := "passed"
	if exitCode != 0 || failed > 0 {
		status = "failed"
	}

	return &TestCmdResp{
		Status:       status,
		ExitCode:     exitCode,
		PassedCount:  passed,
		FailedCount:  failed,
		SkippedCount: skipped,
		DurationMs:   dur,
		OutputLog:    output,
	}, nil
}

func parseTestCounts(out string, exitCode int) (passed, failed, skipped int) {
	if m := reUnittestRan.FindStringSubmatch(out); len(m) > 1 {
		total, _ := strconv.Atoi(m[1])
		f, e, s := 0, 0, 0
		if mf := reUnittestFail.FindStringSubmatch(out); len(mf) > 1 {
			f, _ = strconv.Atoi(mf[1])
		}
		if me := reUnittestErr.FindStringSubmatch(out); len(me) > 1 {
			e, _ = strconv.Atoi(me[1])
		}
		if ms := reUnittestSkip.FindStringSubmatch(out); len(ms) > 1 {
			s, _ = strconv.Atoi(ms[1])
		}
		failed = f + e
		skipped = s
		passed = total - failed - skipped
		if passed < 0 {
			passed = 0
		}
		return
	}
	if mp := rePytestPass.FindStringSubmatch(out); len(mp) > 1 {
		passed, _ = strconv.Atoi(mp[1])
		if mf := rePytestFail.FindStringSubmatch(out); len(mf) > 1 {
			failed, _ = strconv.Atoi(mf[1])
		}
		if ms := rePytestSkip.FindStringSubmatch(out); len(ms) > 1 {
			skipped, _ = strconv.Atoi(ms[1])
		}
		return
	}
	gp := len(reGoPass.FindAllString(out, -1))
	gf := len(reGoFail.FindAllString(out, -1))
	if gp > 0 || gf > 0 {
		return gp, gf, 0
	}
	if exitCode == 0 {
		return 1, 0, 0
	}
	return 0, 1, 0
}

// ==================== L3: Playwright Browser E2E + Automatic Screenshots ====================

type E2EStep struct {
	Action   string `json:"action"`   // goto | fill | click | wait | assert_text | assert_url | screenshot
	Selector string `json:"selector"` // CSS selector
	Value    string `json:"value"`    // URL, text, ms, or expected substring
	Name     string `json:"name"`     // Friendly label / screenshot name
}

type E2EReq struct {
	BaseURL      string            `json:"base_url"`
	Vars         map[string]string `json:"vars"`
	Steps        []E2EStep         `json:"steps"`
	CustomScript string            `json:"custom_script"`
	TimeoutSec   int               `json:"timeout_sec"`
}

type E2EScreenshot struct {
	Name    string `json:"name"`
	DataB64 string `json:"data_b64"`
}

type E2EStepResult struct {
	Index      int    `json:"index"`
	Action     string `json:"action"`
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	Detail     string `json:"detail,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
}

type E2EResp struct {
	Status      string          `json:"status"`
	PassedCount int             `json:"passed_count"`
	FailedCount int             `json:"failed_count"`
	DurationMs  int64           `json:"duration_ms"`
	StepResults []E2EStepResult `json:"step_results"`
	Screenshots []E2EScreenshot `json:"screenshots"`
	OutputLog   string          `json:"output_log"`
}

const pyPlaywrightDriver = `# -*- coding: utf-8 -*-
import json, os, sys, time, traceback
from playwright.sync_api import sync_playwright

cfg = json.loads(open(sys.argv[1], 'r', encoding='utf-8').read())
shot_dir = sys.argv[2]
base_url = (cfg.get('base_url') or '').rstrip('/')
steps = cfg.get('steps') or []
results = []
passed = 0
failed = 0
shot_idx = 0

def take_shot(page, label):
    global shot_idx
    shot_idx += 1
    safe = ''.join(ch if ch.isalnum() or ch in '-_' else '_' for ch in (label or 'step'))[:40]
    fname = f"{shot_idx:02d}_{safe}.png"
    fpath = os.path.join(shot_dir, fname)
    page.screenshot(path=fpath, full_page=False)
    return fname

def launch_browser(p):
    last_err = None
    for kwargs in (
        {'headless': True},
        {'headless': True, 'channel': 'msedge'},
        {'headless': True, 'channel': 'chrome'},
    ):
        try:
            return p.chromium.launch(**kwargs)
        except Exception as ex:
            last_err = ex
    raise last_err

try:
    with sync_playwright() as p:
        browser = launch_browser(p)
        context = browser.new_context(viewport={'width': 1280, 'height': 800}, ignore_https_errors=True)
        page = context.new_page()
        page.set_default_timeout(15000)

        for idx, st in enumerate(steps):
            act = (st.get('action') or '').strip().lower()
            sel = (st.get('selector') or '').strip()
            val = st.get('value') or ''
            name = st.get('name') or f"{act} {sel or val}"[:60]
            try:
                shot_name = ''
                detail = ''
                if act == 'goto':
                    url = val
                    if not url.startswith('http://') and not url.startswith('https://'):
                        url = base_url + (url if url.startswith('/') else '/' + url)
                    page.goto(url, wait_until='networkidle', timeout=20000)
                    detail = f"URL={page.url}"
                elif act == 'fill':
                    page.locator(sel).first.fill(val)
                    detail = f"filled {sel}"
                elif act == 'click':
                    page.locator(sel).first.click()
                    try:
                        page.wait_for_load_state('networkidle', timeout=5000)
                    except Exception:
                        pass
                    detail = f"clicked {sel}"
                elif act == 'wait':
                    if sel:
                        page.locator(sel).first.wait_for(state='visible', timeout=12000)
                        detail = f"visible {sel}"
                    else:
                        ms = int(val) if str(val).isdigit() else 1000
                        time.sleep(min(ms, 15000) / 1000.0)
                        detail = f"waited {ms}ms"
                elif act == 'assert_text':
                    txt = page.locator(sel).first.inner_text() if sel else page.locator('body').inner_text()
                    if val not in txt:
                        raise AssertionError(f"Expected text '{val}' not found")
                    detail = f"matched '{val}'"
                elif act == 'assert_url':
                    if val not in page.url:
                        raise AssertionError(f"Expected URL containing '{val}', got '{page.url}'")
                    detail = f"url matched '{page.url}'"
                elif act == 'screenshot':
                    shot_name = take_shot(page, val or name)
                    detail = f"saved {shot_name}"
                else:
                    raise ValueError(f"Unsupported action: {act}")

                results.append({'index': idx + 1, 'action': act, 'name': name, 'passed': True, 'detail': detail, 'screenshot': shot_name})
                passed += 1
            except Exception as ex:
                shot_name = ''
                try:
                    shot_name = take_shot(page, f"fail_{idx+1}_{act}")
                except Exception:
                    pass
                results.append({'index': idx + 1, 'action': act, 'name': name, 'passed': False, 'detail': str(ex), 'screenshot': shot_name})
                failed += 1
                break

        if shot_idx == 0:
            try:
                fn = take_shot(page, 'final')
                if results:
                    results[-1]['screenshot'] = fn
            except Exception:
                pass
        browser.close()
except Exception as top_ex:
    failed += 1
    results.append({'index': len(results) + 1, 'action': 'engine', 'name': 'Playwright Engine', 'passed': False, 'detail': str(top_ex) + '\n' + traceback.format_exc()})

print('__E2E_JSON__:' + json.dumps({'passed': passed, 'failed': failed, 'results': results}, ensure_ascii=False))
`

func RunE2EPlaywright(req E2EReq) (*E2EResp, error) {
	t0 := time.Now()
	vars := map[string]string{}
	for k, v := range req.Vars {
		vars[k] = v
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL != "" {
		vars["base_url"] = baseURL
	}

	resolvedSteps := make([]E2EStep, 0, len(req.Steps))
	for _, st := range req.Steps {
		resolvedSteps = append(resolvedSteps, E2EStep{
			Action:   st.Action,
			Selector: substituteVars(st.Selector, vars),
			Value:    substituteVars(st.Value, vars),
			Name:     substituteVars(st.Name, vars),
		})
	}

	tmpDir, err := os.MkdirTemp("", "aidev-e2e-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	shotDir := filepath.Join(tmpDir, "shots")
	_ = os.MkdirAll(shotDir, 0o755)
	cfgPath := filepath.Join(tmpDir, "cfg.json")
	driverPath := filepath.Join(tmpDir, "driver.py")

	cfgBytes, _ := json.Marshal(map[string]any{
		"base_url": baseURL,
		"steps":    resolvedSteps,
	})
	_ = os.WriteFile(cfgPath, cfgBytes, 0o600)
	if strings.TrimSpace(req.CustomScript) != "" {
		_ = os.WriteFile(driverPath, []byte(req.CustomScript), 0o600)
	} else {
		_ = os.WriteFile(driverPath, []byte(pyPlaywrightDriver), 0o600)
	}

	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	pyBin := "python"
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("python3"); err == nil {
			pyBin = "python3"
		}
	}
	cmd := exec.CommandContext(ctx, pyBin, driverPath, cfgPath, shotDir)
	cmd.Env = append(os.Environ(),
		"PYTHONIOENCODING=utf-8",
		"PYTHONUTF8=1",
		"NO_PROXY=localhost,127.0.0.1,::1",
		"HTTP_PROXY=",
		"HTTPS_PROXY=",
		"http_proxy=",
		"https_proxy=",
	)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	dur := time.Since(t0).Milliseconds()
	rawOut := buf.String()

	resp := &E2EResp{
		DurationMs:  dur,
		StepResults: []E2EStepResult{},
		Screenshots: []E2EScreenshot{},
		OutputLog:   rawOut,
	}

	if idx := strings.LastIndex(rawOut, "__E2E_JSON__:"); idx >= 0 {
		jsonLine := strings.TrimSpace(rawOut[idx+len("__E2E_JSON__:"):])
		if nl := strings.IndexAny(jsonLine, "\r\n"); nl > 0 {
			jsonLine = jsonLine[:nl]
		}
		var parsed struct {
			Passed  int             `json:"passed"`
			Failed  int             `json:"failed"`
			Results []E2EStepResult `json:"results"`
		}
		if json.Unmarshal([]byte(jsonLine), &parsed) == nil {
			resp.PassedCount = parsed.Passed
			resp.FailedCount = parsed.Failed
			resp.StepResults = parsed.Results
		}
	} else if runErr != nil {
		resp.FailedCount = 1
	} else {
		resp.PassedCount = 1
	}

	// Collect up to 8 PNG screenshots
	if entries, err := os.ReadDir(shotDir); err == nil {
		for _, ent := range entries {
			if len(resp.Screenshots) >= 8 {
				break
			}
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".png") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(shotDir, ent.Name()))
			if err != nil || len(b) == 0 || len(b) > 2*1024*1024 {
				continue
			}
			resp.Screenshots = append(resp.Screenshots, E2EScreenshot{
				Name:    ent.Name(),
				DataB64: base64.StdEncoding.EncodeToString(b),
			})
		}
	}

	if resp.FailedCount > 0 || (runErr != nil && resp.PassedCount == 0) {
		resp.Status = "failed"
	} else {
		resp.Status = "passed"
	}
	return resp, nil
}
