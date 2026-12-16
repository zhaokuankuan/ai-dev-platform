package project_test

import (
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"ai-dev-platform/server/internal/project"
)

func TestCreateProjectAutoFillsDefaultTestConfigAndAllocatesFreePort(t *testing.T) {
	r, _, _, tok := setupProjectHandlerTest(t)

	// 1. Minimal create payload: omits ALL test config fields and test switches
	st1, res1 := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":        "订单中心",
		"code":        "order-hub",
		"repo_mode":   "single",
		"source_mode": "remote_git",
		"git_url":     "https://example.com/org/order-hub.git",
	})
	if st1 != http.StatusOK {
		t.Fatalf("create project 1 HTTP %d: %+v", st1, res1)
	}
	d1 := res1["data"].(map[string]any)
	if d1["test_env_url"] != "http://127.0.0.1:9000" {
		t.Fatalf("expected default test_env_url http://127.0.0.1:9000, got %v", d1["test_env_url"])
	}
	if d1["test_health_url"] != "http://127.0.0.1:9000/" {
		t.Fatalf("expected default test_health_url http://127.0.0.1:9000/, got %v", d1["test_health_url"])
	}
	if d1["test_session_name"] != "order-hub-test" {
		t.Fatalf("expected default test_session_name order-hub-test, got %v", d1["test_session_name"])
	}
	startCmd1, _ := d1["test_start_cmd"].(string)
	stopCmd1, _ := d1["test_stop_cmd"].(string)
	if !strings.Contains(startCmd1, "{{workdir}}") || !strings.Contains(startCmd1, "$port=9000") {
		t.Fatalf("unexpected test_start_cmd: %s", startCmd1)
	}
	if strings.Contains(startCmd1, "chcp 65001") || strings.Contains(stopCmd1, "chcp 65001") {
		t.Fatalf("commands must not contain cmd-only 'chcp 65001 &&' prefix")
	}
	if !strings.Contains(stopCmd1, "-LocalPort 9000") {
		t.Fatalf("unexpected test_stop_cmd: %s", stopCmd1)
	}
	if d1["auto_deploy_test"] != true || d1["auto_smoke_test"] != true || d1["auto_gen_test_cases"] != true {
		t.Fatalf("expected test automation switches enabled by default, got deploy=%v smoke=%v gen=%v",
			d1["auto_deploy_test"], d1["auto_smoke_test"], d1["auto_gen_test_cases"])
	}
	if d1["qa_gate_mode"] != "observe" {
		t.Fatalf("expected qa_gate_mode=observe, got %v", d1["qa_gate_mode"])
	}

	// 2. Second project (no code, Java stack) must automatically allocate port 9001 and p<id>-test session name
	st2, res2 := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":        "支付服务",
		"tech_stack":  "java",
		"repo_mode":   "single",
		"source_mode": "remote_git",
		"git_url":     "https://example.com/org/pay.git",
	})
	if st2 != http.StatusOK {
		t.Fatalf("create project 2 HTTP %d: %+v", st2, res2)
	}
	d2 := res2["data"].(map[string]any)
	if d2["test_env_url"] != "http://127.0.0.1:9001" {
		t.Fatalf("expected next free port 9001, got %v", d2["test_env_url"])
	}
	if d2["test_health_url"] != "http://127.0.0.1:9001/api/health" {
		t.Fatalf("expected java health url on 9001, got %v", d2["test_health_url"])
	}
	sess2, _ := d2["test_session_name"].(string)
	if !strings.HasPrefix(sess2, "p") || !strings.HasSuffix(sess2, "-test") {
		t.Fatalf("expected auto fallback session name p<id>-test, got %q", sess2)
	}

	// 3. Explicit false switches & custom URL/port must be respected (not overwritten)
	st3, res3 := doProjReq(t, r, http.MethodPost, "/api/v1/projects", tok, map[string]any{
		"name":                "自定义服务",
		"code":                "custom-app",
		"repo_mode":           "single",
		"source_mode":         "remote_git",
		"git_url":             "https://example.com/org/custom.git",
		"test_env_url":        "http://127.0.0.1:9888",
		"auto_deploy_test":    false,
		"auto_smoke_test":     false,
		"auto_gen_test_cases": false,
	})
	if st3 != http.StatusOK {
		t.Fatalf("create project 3 HTTP %d: %+v", st3, res3)
	}
	d3 := res3["data"].(map[string]any)
	if d3["test_env_url"] != "http://127.0.0.1:9888" {
		t.Fatalf("expected explicit test_env_url preserved, got %v", d3["test_env_url"])
	}
	if !strings.Contains(d3["test_stop_cmd"].(string), "-LocalPort 9888") {
		t.Fatalf("expected auto-filled stop cmd to align with explicit port 9888, got %v", d3["test_stop_cmd"])
	}
	if d3["auto_deploy_test"] != false || d3["auto_smoke_test"] != false || d3["auto_gen_test_cases"] != false {
		t.Fatalf("expected explicit false switches respected, got deploy=%v smoke=%v gen=%v",
			d3["auto_deploy_test"], d3["auto_smoke_test"], d3["auto_gen_test_cases"])
	}
}

func TestStackTemplatePowerShellCommandsParseCleanly(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell AST check only runs on Windows")
	}
	tpls := project.BuildStackTemplates(9001, 5174)
	if len(tpls) < 5 {
		t.Fatalf("expected at least 5 stack templates, got %d", len(tpls))
	}
	for _, tpl := range tpls {
		for _, pair := range []struct {
			kind string
			cmd  string
		}{
			{"start", tpl.TestStartCmd},
			{"stop", tpl.TestStopCmd},
		} {
			if strings.Contains(pair.cmd, "chcp 65001") {
				t.Fatalf("%s/%s contains cmd-only chcp prefix", tpl.Key, pair.kind)
			}
			// Extract inner script between -Command "..." and parse with Windows PowerShell 5.1 AST parser
			idx := strings.Index(pair.cmd, `-Command "`)
			if idx < 0 || !strings.HasSuffix(pair.cmd, `"`) {
				t.Fatalf("%s/%s unexpected command wrapper: %s", tpl.Key, pair.kind, pair.cmd)
			}
			inner := pair.cmd[idx+len(`-Command "`):len(pair.cmd)-1]
			inner = strings.ReplaceAll(inner, "{{workdir}}", `C:\temp\demo`)
			check := `$src=[Console]::In.ReadToEnd(); $errs=$null; [void][System.Management.Automation.Language.Parser]::ParseInput($src, [ref]$null, [ref]$errs); if($errs -and $errs.Count -gt 0){ $errs | ForEach-Object { Write-Error $_.Message }; exit 1 }`
			c := exec.Command("powershell", "-NoProfile", "-Command", check)
			c.Stdin = strings.NewReader(inner)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%s/%s PowerShell AST syntax error: %v\n%s\nScript: %s", tpl.Key, pair.kind, err, string(out), inner)
			}
		}
	}
}
