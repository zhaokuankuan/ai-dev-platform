package project

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

// StackTemplate describes a reusable tech-stack project initialization template
// including ready-to-run test environment start/stop commands, health checks and coding rules.
type StackTemplate struct {
	Key              string `json:"key"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	DefaultPort      int    `json:"default_port"`
	TestStartCmd     string `json:"test_start_cmd"`
	TestStopCmd      string `json:"test_stop_cmd"`
	TestEnvURL       string `json:"test_env_url"`
	TestHealthURL    string `json:"test_health_url"`
	ConcurrencyMode  string `json:"concurrency_mode"`
	QAGateMode       string `json:"qa_gate_mode"`
	AutoDeployTest   bool   `json:"auto_deploy_test"`
	AutoSmokeTest    bool   `json:"auto_smoke_test"`
	AutoGenTestCases bool   `json:"auto_gen_test_cases"`
	CodingRules      string `json:"coding_rules"`
}

var reSlugInvalid = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// ExtractURLPort extracts the TCP port from an HTTP/HTTPS URL, returning 0 if none is explicit.
func ExtractURLPort(rawURL string) int {
	uStr := strings.TrimSpace(rawURL)
	if uStr == "" {
		return 0
	}
	if !strings.Contains(uStr, "://") {
		uStr = "http://" + uStr
	}
	u, err := url.Parse(uStr)
	if err != nil {
		return 0
	}
	pStr := u.Port()
	if pStr == "" {
		return 0
	}
	p, err := strconv.Atoi(pStr)
	if err != nil || p <= 0 || p > 65535 {
		return 0
	}
	return p
}

// CollectUsedTestPorts returns sorted unique ports currently configured by active projects in the tenant.
func CollectUsedTestPorts(db *gorm.DB, tenantID uint64) []int {
	if db == nil {
		return nil
	}
	var projs []model.Project
	_ = db.Select("test_env_url", "test_health_url").
		Where("tenant_id = ? AND status = ?", tenantID, model.ProjectStatusActive).
		Find(&projs).Error
	seen := map[int]bool{}
	for _, p := range projs {
		if port := ExtractURLPort(p.TestEnvURL); port > 0 {
			seen[port] = true
		}
		if port := ExtractURLPort(p.TestHealthURL); port > 0 {
			seen[port] = true
		}
	}
	out := make([]int, 0, len(seen))
	for port := range seen {
		out = append(out, port)
	}
	sort.Ints(out)
	return out
}

// NextAvailableTestPort allocates the first unused local test port starting at startPort,
// skipping port 8080 (commonly reserved by the platform itself) and ports used by existing active projects.
func NextAvailableTestPort(db *gorm.DB, tenantID uint64, startPort int) int {
	if startPort <= 0 {
		startPort = 9000
	}
	used := map[int]bool{
		8080: true, // avoid colliding with platform server port
	}
	for _, p := range CollectUsedTestPorts(db, tenantID) {
		used[p] = true
	}
	for p := startPort; p < startPort+500; p++ {
		if !used[p] {
			return p
		}
	}
	return startPort
}

// BuildTestStopCmd creates a clean PowerShell 5.1 & cmd.exe compatible command to stop the listener on port.
func BuildTestStopCmd(port int) string {
	if port <= 0 {
		port = 9000
	}
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$p=Get-NetTCPConnection -LocalPort %d -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Write-Host ('[OK] Stopped port %d PID=' + ($p -join ','))} else {Write-Host '[INFO] Port %d not running'}"`,
		port, port, port,
	)
}

func buildAutoStartCmd(port int) string {
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$ErrorActionPreference='Continue'; $port=%d; $env:PORT='%d'; Set-Location '{{workdir}}'; $p=Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; if(Test-Path 'pom.xml'){ $mvnArgs=@('-q','package','-DskipTests'); if(Test-Path 'target\.maven-cache'){ $mvnArgs=@('-q','-o',('-Dmaven.repo.local=' + (Join-Path '{{workdir}}' 'target\.maven-cache')),'package','-DskipTests') }; & mvn @mvnArgs; $jar=Get-ChildItem 'target\*.jar' -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch '^(original-|.*-(sources|javadoc)\.jar$)' } | Sort-Object LastWriteTime -Descending | Select-Object -First 1; if($jar){ $proc=Start-Process -FilePath java -ArgumentList '-jar',$jar.FullName,('--server.port=' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru } else { $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c',('mvn spring-boot:run -Dspring-boot.run.arguments=--server.port=' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru }; Start-Sleep -Seconds 3; Write-Host ('[OK] Java PID=' + $proc.Id + ' PORT=' + $port) } elseif(Test-Path 'go.mod'){ $pkg='.'; if(Test-Path '.\cmd\server\main.go'){$pkg='./cmd/server'} elseif(Test-Path '.\cmd'){$m=Get-ChildItem '.\cmd' -Recurse -Filter main.go -ErrorAction SilentlyContinue | Select-Object -First 1; if($m){$pkg='./'+(Resolve-Path -Relative $m.DirectoryName).Replace('\','/').TrimStart('./')}}; go build -o test_server.exe $pkg; if($LASTEXITCODE -ne 0){Write-Error '[ERR] go build failed'; exit $LASTEXITCODE}; $proc=Start-Process -FilePath '{{workdir}}\test_server.exe' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Go PID=' + $proc.Id + ' PORT=' + $port) } elseif(Test-Path 'package.json'){ $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c',('npm run dev -- --host 0.0.0.0 --port ' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 3; Write-Host ('[OK] Node PID=' + $proc.Id + ' PORT=' + $port) } elseif((Test-Path 'server.py') -or (Test-Path 'app.py') -or (Test-Path 'main.py')){ $entry='server.py'; if(-not (Test-Path $entry)){ if(Test-Path 'app.py'){$entry='app.py'} else {$entry='main.py'} }; $proc=Start-Process -FilePath python -ArgumentList '-u',$entry,'--host','0.0.0.0','--port',($port.ToString()) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Python PID=' + $proc.Id + ' PORT=' + $port) } else { Write-Host '[WARN] 未检测到可运行的入口文件（pom.xml / go.mod / package.json / server.py），请完成开发或在项目配置中自定义启动命令' }"`,
		port, port,
	)
}

func buildJavaStartCmd(port int) string {
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$ErrorActionPreference='Stop'; $port=%d; Set-Location '{{workdir}}'; $p=Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $mvnArgs=@('-q','package','-DskipTests'); if(Test-Path 'target\.maven-cache'){ $mvnArgs=@('-q','-o',('-Dmaven.repo.local=' + (Join-Path '{{workdir}}' 'target\.maven-cache')),'package','-DskipTests') }; & mvn @mvnArgs; $jar=Get-ChildItem 'target\*.jar' -ErrorAction SilentlyContinue | Where-Object { $_.Name -notmatch '^(original-|.*-(sources|javadoc)\.jar$)' } | Sort-Object LastWriteTime -Descending | Select-Object -First 1; if($jar){ $proc=Start-Process -FilePath java -ArgumentList '-jar',$jar.FullName,('--server.port=' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru } else { $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c',('mvn spring-boot:run -Dspring-boot.run.arguments=--server.port=' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru }; Start-Sleep -Seconds 4; Write-Host ('[OK] SpringBoot PID=' + $proc.Id + ' PORT=' + $port)"`,
		port,
	)
}

func buildPythonStartCmd(port int) string {
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$port=%d; $env:PORT='%d'; Set-Location '{{workdir}}'; $p=Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $entry='server.py'; if(-not (Test-Path $entry)){ if(Test-Path 'app.py'){$entry='app.py'} elseif(Test-Path 'main.py'){$entry='main.py'} }; $proc=Start-Process -FilePath python -ArgumentList '-u',$entry,'--host','0.0.0.0','--port',($port.ToString()) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Python PID=' + $proc.Id + ' PORT=' + $port)"`,
		port, port,
	)
}

func buildNodeStartCmd(port int) string {
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$port=%d; $env:PORT='%d'; Set-Location '{{workdir}}'; $p=Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $proc=Start-Process -FilePath cmd.exe -ArgumentList '/c',('npm run dev -- --host 0.0.0.0 --port ' + $port) -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 3; Write-Host ('[OK] Vite/Node PID=' + $proc.Id + ' PORT=' + $port)"`,
		port, port,
	)
}

func buildGoStartCmd(port int) string {
	return fmt.Sprintf(
		`powershell -NoProfile -Command "$port=%d; $env:PORT='%d'; Set-Location '{{workdir}}'; $p=Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -ExpandProperty OwningProcess -Unique; if($p){Stop-Process -Id $p -Force -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 600}; $pkg='.'; if(Test-Path '.\cmd\server\main.go'){$pkg='./cmd/server'} elseif(Test-Path '.\cmd'){$m=Get-ChildItem '.\cmd' -Recurse -Filter main.go -ErrorAction SilentlyContinue | Select-Object -First 1; if($m){$pkg='./'+(Resolve-Path -Relative $m.DirectoryName).Replace('\','/').TrimStart('./')}}; Write-Host ('[BUILD] go build -o test_server.exe ' + $pkg); go build -o test_server.exe $pkg; if($LASTEXITCODE -ne 0){Write-Error '[ERR] go build failed'; exit $LASTEXITCODE}; $proc=Start-Process -FilePath '{{workdir}}\test_server.exe' -WorkingDirectory '{{workdir}}' -WindowStyle Hidden -RedirectStandardOutput '{{workdir}}\test_server.log' -RedirectStandardError '{{workdir}}\test_server.err.log' -PassThru; Start-Sleep -Seconds 2; Write-Host ('[OK] Go PID=' + $proc.Id + ' PORT=' + $port)"`,
		port, port,
	)
}

// BuildStackTemplates returns all built-in project templates rendered for the given port.
// When port <= 0, defaults to 9000 (and 5173 for node_react when nodePort <= 0).
func BuildStackTemplates(port int, nodePort int) []StackTemplate {
	if port <= 0 {
		port = 9000
	}
	if nodePort <= 0 {
		nodePort = port
	}
	return []StackTemplate{
		{
			Key:              "auto",
			Name:             "智能通用自适应（推荐默认 · 自动识别 Java / Go / Node / Python）",
			Description:      fmt.Sprintf("无需预先绑定单一语言，启动时自动识别项目技术栈并在 %d 端口后台拉起测试服务", port),
			DefaultPort:      port,
			TestStartCmd:     buildAutoStartCmd(port),
			TestStopCmd:      BuildTestStopCmd(port),
			TestEnvURL:       fmt.Sprintf("http://127.0.0.1:%d", port),
			TestHealthURL:    fmt.Sprintf("http://127.0.0.1:%d/", port),
			ConcurrencyMode:  "worktree",
			QAGateMode:       "observe",
			AutoDeployTest:   true,
			AutoSmokeTest:    true,
			AutoGenTestCases: true,
			CodingRules: fmt.Sprintf(
				"1. 本地测试环境默认端口为 %d（可通过环境变量 PORT 或启动参数覆盖），服务需提供首页 `/` 或 `GET /api/health` 返回 HTTP 200；\n2. 每次功能改动必须补充/更新自动化单元测试并确保 100%% 通过；\n3. 运行期日志（如 test_server.log / test_server.err.log）与构建产物必须写入 .gitignore，禁止提交到 Git；\n4. 开发完成后通过 MCP `submit_test_report` 提交自测报告再调用 `update_requirement_progress(100)`。",
				port,
			),
		},
		{
			Key:              "java",
			Name:             "Java Spring Boot 后端 / 全栈服务",
			Description:      fmt.Sprintf("适用于 Maven Spring Boot 项目，自动打包并在 %d 端口后台启动（避开 8080 端口冲突）", port),
			DefaultPort:      port,
			TestStartCmd:     buildJavaStartCmd(port),
			TestStopCmd:      BuildTestStopCmd(port),
			TestEnvURL:       fmt.Sprintf("http://127.0.0.1:%d", port),
			TestHealthURL:    fmt.Sprintf("http://127.0.0.1:%d/api/health", port),
			ConcurrencyMode:  "worktree",
			QAGateMode:       "observe",
			AutoDeployTest:   true,
			AutoSmokeTest:    true,
			AutoGenTestCases: true,
			CodingRules: fmt.Sprintf(
				"1. 严格分层（Controller / Service / Repository / DTO），默认测试端口 %d，暴露免鉴权 `GET /api/health` 返回 HTTP 200；\n2. 变更后必须运行 `mvn test` 确保所有单测通过；\n3. 接口保持向后兼容，异常统一通过全局异常处理器返回，运行日志写入 .gitignore；\n4. 完成后通过 MCP `submit_test_report` 上报结果。",
				port,
			),
		},
		{
			Key:              "python",
			Name:             "Python Web / API（FastAPI / Flask / Stdlib）",
			Description:      fmt.Sprintf("适用于 Python 后端/全栈服务，默认 %d 端口后台启动并执行 unittest/pytest 自测", port),
			DefaultPort:      port,
			TestStartCmd:     buildPythonStartCmd(port),
			TestStopCmd:      BuildTestStopCmd(port),
			TestEnvURL:       fmt.Sprintf("http://127.0.0.1:%d", port),
			TestHealthURL:    fmt.Sprintf("http://127.0.0.1:%d/", port),
			ConcurrencyMode:  "worktree",
			QAGateMode:       "observe",
			AutoDeployTest:   true,
			AutoSmokeTest:    true,
			AutoGenTestCases: true,
			CodingRules: fmt.Sprintf(
				"1. 遵循 PEP8 规范与模块化拆分，默认监听 %d 端口并支持 `--port` / `PORT` 环境变量；\n2. 每次改动必须补充/更新单元测试并执行 `python -m unittest -v` 或 `pytest` 确保 100%% 通过；\n3. 避免在主线程阻塞或硬编码敏感密钥；\n4. 完成后通过 MCP `submit_test_report` 提交测试报告再调用 `update_requirement_progress(100)`。",
				port,
			),
		},
		{
			Key:              "node_react",
			Name:             "Node.js / React / Vite 全栈项目",
			Description:      fmt.Sprintf("适用于前端或 Node BFF 项目，默认 %d 端口后台运行并执行 npm run build / test 校验", nodePort),
			DefaultPort:      nodePort,
			TestStartCmd:     buildNodeStartCmd(nodePort),
			TestStopCmd:      BuildTestStopCmd(nodePort),
			TestEnvURL:       fmt.Sprintf("http://127.0.0.1:%d", nodePort),
			TestHealthURL:    fmt.Sprintf("http://127.0.0.1:%d/", nodePort),
			ConcurrencyMode:  "worktree",
			QAGateMode:       "observe",
			AutoDeployTest:   true,
			AutoSmokeTest:    true,
			AutoGenTestCases: true,
			CodingRules: fmt.Sprintf(
				"1. 使用 TypeScript 严格类型校验，禁止新增未处理的 any，开发服务默认监听 %d 端口；\n2. 修改后必须执行 `npm run build` 确保编译零报错；\n3. 组件保持职责单一，界面风格与现有设计体系一致；\n4. 完成后通过 MCP `submit_test_report` 提交构建与测试报告。",
				nodePort,
			),
		},
		{
			Key:              "go",
			Name:             "Go 后端微服务（Gin / Echo / Stdlib）",
			Description:      fmt.Sprintf("适用于 Go 服务项目，自动识别 ./cmd/server 或根目录入口，默认 %d 端口后台编译运行并执行 go test ./...", port),
			DefaultPort:      port,
			TestStartCmd:     buildGoStartCmd(port),
			TestStopCmd:      BuildTestStopCmd(port),
			TestEnvURL:       fmt.Sprintf("http://127.0.0.1:%d", port),
			TestHealthURL:    fmt.Sprintf("http://127.0.0.1:%d/api/health", port),
			ConcurrencyMode:  "worktree",
			QAGateMode:       "observe",
			AutoDeployTest:   true,
			AutoSmokeTest:    true,
			AutoGenTestCases: true,
			CodingRules: fmt.Sprintf(
				"1. 遵循 Go idiomatic 规范，所有 error 必须显式处理，默认读取 `PORT` 环境变量（兜底 %d）并提供 `GET /api/health` 返回 HTTP 200；\n2. 每次提交前必须执行 `go test ./...` 全部通过；\n3. 新增数据库字段需兼容 AutoMigrate 且不影响历史数据；\n4. 完成后调用 MCP `submit_test_report` 与 `update_requirement_progress(100)`。",
				port,
			),
		},
	}
}

// FindStackTemplate returns the stack template matching key (falling back to "auto").
func FindStackTemplate(key string, port int) StackTemplate {
	k := strings.ToLower(strings.TrimSpace(key))
	tpls := BuildStackTemplates(port, port)
	for _, t := range tpls {
		if t.Key == k {
			return t
		}
	}
	return tpls[0]
}

// SanitizeSessionSlug converts a project code into a safe WebTerm session slug.
func SanitizeSessionSlug(code string) string {
	s := strings.TrimSpace(strings.ToLower(code))
	s = reSlugInvalid.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

// ApplyDefaultTestConfig fills any omitted test environment fields on a newly created project
// so every new project works out-of-the-box without requiring manual command entry.
// Any fields explicitly provided by the caller are strictly preserved.
func ApplyDefaultTestConfig(db *gorm.DB, proj *model.Project) {
	if proj == nil {
		return
	}
	stackKey := strings.ToLower(strings.TrimSpace(proj.TechStack))
	if stackKey == "" || stackKey == "custom" {
		stackKey = "auto"
	}

	// Determine target port: reuse caller's explicit URL port if provided, otherwise allocate next free port
	port := ExtractURLPort(proj.TestEnvURL)
	if port == 0 {
		port = ExtractURLPort(proj.TestHealthURL)
	}
	if port == 0 {
		basePort := 9000
		if stackKey == "node_react" {
			basePort = 5173
		}
		port = NextAvailableTestPort(db, proj.TenantID, basePort)
	}

	tpl := FindStackTemplate(stackKey, port)
	if strings.TrimSpace(proj.TestEnvURL) == "" {
		envHost := ""
		if db != nil && strings.TrimSpace(proj.PreferredAgentID) != "" {
			var node model.AgentNode
			if db.Select("public_host").Where("tenant_id = ? AND agent_id = ?", proj.TenantID, strings.TrimSpace(proj.PreferredAgentID)).First(&node).Error == nil {
				envHost = strings.TrimSpace(node.PublicHost)
			}
		}
		if envHost != "" {
			envHost = strings.TrimPrefix(strings.TrimPrefix(envHost, "http://"), "https://")
			envHost = strings.TrimRight(envHost, "/")
			proj.TestEnvURL = fmt.Sprintf("http://%s:%d", envHost, port)
		} else {
			proj.TestEnvURL = tpl.TestEnvURL
		}
	}
	if strings.TrimSpace(proj.TestHealthURL) == "" {
		proj.TestHealthURL = tpl.TestHealthURL
	}
	if strings.TrimSpace(proj.TestStartCmd) == "" {
		proj.TestStartCmd = tpl.TestStartCmd
	}
	if strings.TrimSpace(proj.TestStopCmd) == "" {
		proj.TestStopCmd = tpl.TestStopCmd
	}
	if strings.TrimSpace(proj.TestSessionName) == "" {
		if slug := SanitizeSessionSlug(proj.Code); slug != "" {
			proj.TestSessionName = slug + "-test"
		}
	}
}
