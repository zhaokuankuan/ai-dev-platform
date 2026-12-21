package workflow

import (
	"fmt"
	"strings"

	"ai-dev-platform/server/internal/project"
)

func isUnixAgentOS(osName string) bool {
	low := strings.ToLower(strings.TrimSpace(osName))
	return low == "darwin" || low == "macos" || low == "linux"
}

func looksLikeWindowsShellCmd(cmd string) bool {
	low := strings.ToLower(strings.TrimSpace(cmd))
	if low == "" {
		return false
	}
	return strings.HasPrefix(low, "powershell") ||
		strings.HasPrefix(low, "pwsh") ||
		strings.HasPrefix(low, "chcp 65001") ||
		strings.HasPrefix(low, "cmd.exe") ||
		strings.Contains(low, "get-nettcpconnection") ||
		strings.Contains(low, "start-process") ||
		strings.Contains(low, "codex.cmd") ||
		strings.Contains(low, "claude.cmd")
}

// DefaultPOSIXLaunchCmdForTool returns a macOS / Linux compatible bash command
// honoring AIDEV_PROMPT_B64, AIDEV_MODEL, AIDEV_EFFORT, AIDEV_BASE_URL, and AIDEV_API_KEY
// with per-run isolated config directories so developer laptops need zero local CLI login.
func DefaultPOSIXLaunchCmdForTool(cliTool string) string {
	pathSetup := `export PATH="$HOME/.npm-global/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"; if [ -d "$HOME/.nvm/versions/node" ]; then _nv=$(ls -1 "$HOME/.nvm/versions/node" 2>/dev/null | sort -V | tail -n 1); [ -n "$_nv" ] && export PATH="$HOME/.nvm/versions/node/$_nv/bin:$PATH"; fi`
	switch strings.ToLower(strings.TrimSpace(cliTool)) {
	case "claude":
		return `bash -lc '` + pathSetup + `; set -o pipefail; ` +
			`_f=$(mktemp "${TMPDIR:-/tmp}/aidev-p-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX.txt"); ` +
			`_cfg=""; ` +
			`trap '\''rm -f "$_f"; [ -n "$_cfg" ] && rm -rf "$_cfg"'\'' EXIT; ` +
			`(printf "%s" "$AIDEV_PROMPT_B64" | base64 --decode > "$_f" 2>/dev/null || printf "%s" "$AIDEV_PROMPT_B64" | base64 -D > "$_f"); ` +
			`_bin=$(command -v claude 2>/dev/null || true); ` +
			`if [ -z "$_bin" ]; then echo "[ERR] 本机未检测到 claude CLI，请先执行 npm i -g @anthropic-ai/claude-code" >&2; exit 1; fi; ` +
			`echo "[AI] 启动 Claude/Gemini CLI req=#${AIDEV_REQ_ID:-0} model=${AIDEV_MODEL:-default} effort=${AIDEV_EFFORT:-medium}"; ` +
			`args=(-p --permission-mode bypassPermissions --no-session-persistence --verbose --output-format stream-json); ` +
			`[ -n "$AIDEV_MODEL" ] && args+=(--model "$AIDEV_MODEL"); ` +
			`case "$AIDEV_MODEL" in *gemini*|*GEMINI*) args+=(--system-prompt "You are a senior full-stack software engineer working autonomously in a local git repository. Use the provided tools to read code, implement changes cleanly, run automated tests, and report results via the platform MCP HTTP API.") ;; esac; ` +
			`if [ -n "$AIDEV_EFFORT" ]; then _ef="$AIDEV_EFFORT"; [ "$_ef" = "xhigh" ] && _ef="max"; args+=(--effort "$_ef"); fi; ` +
			`if [ -n "$AIDEV_BASE_URL" ] && [ -n "$AIDEV_API_KEY" ]; then ` +
			`_cfg=$(mktemp -d "${TMPDIR:-/tmp}/aidev-claude-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX"); ` +
			`export CLAUDE_CONFIG_DIR="$_cfg"; ` +
			`unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy; ` +
			`export ANTHROPIC_BASE_URL="${AIDEV_BASE_URL%/v1}"; ` +
			`export ANTHROPIC_AUTH_TOKEN="$AIDEV_API_KEY"; ` +
			`export ANTHROPIC_API_KEY=""; ` +
			`if [ -n "$AIDEV_MODEL" ]; then export ANTHROPIC_DEFAULT_HAIKU_MODEL="$AIDEV_MODEL" ANTHROPIC_DEFAULT_SONNET_MODEL="$AIDEV_MODEL" ANTHROPIC_DEFAULT_OPUS_MODEL="$AIDEV_MODEL" ANTHROPIC_SMALL_FAST_MODEL="$AIDEV_MODEL"; fi; ` +
			`export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 CLAUDE_CODE_ATTRIBUTION_HEADER=0; ` +
			`fi; ` +
			`if command -v node >/dev/null 2>&1; then ` +
			`"$_bin" "${args[@]}" < "$_f" 2>&1 | node -e "const rl=require(\"readline\").createInterface({input:process.stdin});rl.on(\"line\",l=>{if(!l.trim())return;try{const o=JSON.parse(l);if(o.type===\"system\"&&o.subtype===\"init\")console.log(\"[INIT] model=\"+o.model+\" cwd=\"+o.cwd);else if(o.type===\"system\"&&o.subtype===\"api_retry\")console.log(\"[RETRY #\"+o.attempt+\"] status=\"+o.error_status+\" \"+(o.error||\"\"));else if(o.type===\"assistant\"&&o.message&&Array.isArray(o.message.content)){for(const b of o.message.content){if(b.type===\"text\"&&b.text)console.log(b.text);else if(b.type===\"tool_use\"){let a=\"\";const p=b.input||{};for(const k of [\"command\",\"file_path\",\"path\",\"pattern\",\"query\",\"url\",\"description\"]){if(p[k]){a=String(p[k]);break;}}a=a.replace(/[\\r\\n]+/g,\" \");if(a.length>140)a=a.slice(0,140)+\"...\";console.log(\"[TOOL] \"+b.name+\" \"+a);}}}else if(o.type===\"user\"&&o.message&&Array.isArray(o.message.content)){for(const b of o.message.content){if(b.type===\"tool_result\"&&b.is_error){let e=String(b.content||\"\").replace(/[\\r\\n]+/g,\" \");if(e.length>180)e=e.slice(0,180)+\"...\";console.log(\"[TOOL ERR] \"+e);}}}else if(o.type===\"result\"){const s=o.duration_ms?Math.round(o.duration_ms/100)/10:0;console.log(\"[DONE] status=\"+o.subtype+\" turns=\"+o.num_turns+\" duration=\"+s+\"s\");if(o.is_error&&o.result)console.log(\"[ERR] \"+o.result);}}catch{if(!l.includes(\"unrecognized_model\"))console.log(l);}});"; ` +
			`else "$_bin" "${args[@]}" < "$_f"; fi'`
	case "agy":
		return `bash -lc '` + pathSetup + `; ` +
			`_f=$(mktemp "${TMPDIR:-/tmp}/aidev-p-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX.txt"); ` +
			`trap '\''rm -f "$_f"'\'' EXIT; ` +
			`(printf "%s" "$AIDEV_PROMPT_B64" | base64 --decode > "$_f" 2>/dev/null || printf "%s" "$AIDEV_PROMPT_B64" | base64 -D > "$_f"); ` +
			`_bin=$(command -v agy 2>/dev/null || true); ` +
			`if [ -z "$_bin" ]; then echo "[ERR] 本机未检测到 agy CLI" >&2; exit 1; fi; ` +
			`args=(--dangerously-skip-permissions --disable-slash-commands); ` +
			`[ -n "$AIDEV_MODEL" ] && args+=(--model "$AIDEV_MODEL"); ` +
			`[ -n "$AIDEV_EFFORT" ] && args+=(--effort "$AIDEV_EFFORT"); ` +
			`"$_bin" "${args[@]}" -p "$(cat "$_f")"'`
	default:
		// Codex CLI on macOS / Linux
		return `bash -lc '` + pathSetup + `; ` +
			`_f=$(mktemp "${TMPDIR:-/tmp}/aidev-p-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX.txt"); ` +
			`_chome=""; ` +
			`trap '\''rm -f "$_f"; [ -n "$_chome" ] && rm -rf "$_chome"'\'' EXIT; ` +
			`(printf "%s" "$AIDEV_PROMPT_B64" | base64 --decode > "$_f" 2>/dev/null || printf "%s" "$AIDEV_PROMPT_B64" | base64 -D > "$_f"); ` +
			`_bin=$(command -v codex 2>/dev/null || true); ` +
			`if [ -z "$_bin" ]; then echo "[ERR] 本机未检测到 codex CLI，请先执行 npm i -g @openai/codex" >&2; exit 1; fi; ` +
			`args=(exec --dangerously-bypass-approvals-and-sandbox --skip-git-repo-check); ` +
			`[ -n "$AIDEV_MODEL" ] && args+=(-m "$AIDEV_MODEL"); ` +
			`[ -n "$AIDEV_EFFORT" ] && args+=(-c "model_reasoning_effort=$AIDEV_EFFORT"); ` +
			`if [ -n "$AIDEV_BASE_URL" ] && [ -n "$AIDEV_API_KEY" ]; then ` +
			`_chome=$(mktemp -d "$HOME/.aidev-codex-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX" 2>/dev/null || mktemp -d "${TMPDIR:-/tmp}/aidev-codex-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX"); ` +
			`export CODEX_HOME="$_chome"; ` +
			`unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy; ` +
			`export CODEX_API_KEY="$AIDEV_API_KEY"; ` +
			`args+=(-c "model_provider=\"aidev_ch\"" -c "model_providers.aidev_ch.name=\"AIDevChannel\"" -c "model_providers.aidev_ch.base_url=\"$AIDEV_BASE_URL\"" -c "model_providers.aidev_ch.env_key=\"AIDEV_API_KEY\"" -c "model_providers.aidev_ch.wire_api=\"responses\""); ` +
			`fi; ` +
			`args+=(-); ` +
			`"$_bin" "${args[@]}" < "$_f"'`
	}
}

// ResolveLaunchCmdForAgent selects a POSIX command automatically when dispatching a workflow
// with a Windows PowerShell template to a macOS or Linux agent node.
func ResolveLaunchCmdForAgent(cliTool, rawCmd, agentOS string) string {
	cmd := strings.TrimSpace(rawCmd)
	if isUnixAgentOS(agentOS) {
		if cmd == "" || looksLikeWindowsShellCmd(cmd) {
			return DefaultPOSIXLaunchCmdForTool(cliTool)
		}
		return cmd
	}
	if cmd == "" {
		return DefaultLaunchCmdForTool(cliTool)
	}
	return cmd
}

func escapeSingleQuotesShell(s string) string {
	return strings.ReplaceAll(s, `'`, `'\''`)
}

// BuildPOSIXTestStopCmd builds a macOS/Linux command to stop any process listening on port.
func BuildPOSIXTestStopCmd(port int) string {
	if port <= 0 {
		port = 9000
	}
	return fmt.Sprintf(
		`bash -lc 'PIDS=$(lsof -tiTCP:%d -sTCP:LISTEN 2>/dev/null || true); if [ -n "$PIDS" ]; then kill -9 $PIDS 2>/dev/null || true; echo "[OK] Stopped port %d PID=$PIDS"; else echo "[INFO] Port %d not running"; fi'`,
		port, port, port,
	)
}

// BuildPOSIXTestStartCmd builds a macOS/Linux auto-detecting background test server start command.
func BuildPOSIXTestStartCmd(port int, workdir string) string {
	if port <= 0 {
		port = 9000
	}
	wdEsc := escapeSingleQuotesShell(strings.TrimSpace(workdir))
	return fmt.Sprintf(
		`bash -lc 'PORT=%d; export PORT; cd "%s" || exit 1; `+
			`PIDS=$(lsof -tiTCP:$PORT -sTCP:LISTEN 2>/dev/null || true); if [ -n "$PIDS" ]; then kill -9 $PIDS 2>/dev/null || true; sleep 0.6; fi; `+
			`if [ -f pom.xml ]; then `+
			`mvn -q package -DskipTests; `+
			`JAR=$(ls -t target/*.jar 2>/dev/null | grep -vE "(original-|-sources\.jar|-javadoc\.jar)" | head -n 1 || true); `+
			`if [ -n "$JAR" ]; then nohup java -jar "$JAR" --server.port=$PORT > test_server.log 2> test_server.err.log </dev/null & else nohup mvn spring-boot:run -Dspring-boot.run.arguments="--server.port=$PORT" > test_server.log 2> test_server.err.log </dev/null & fi; `+
			`sleep 3; echo "[OK] Java PID=$! PORT=$PORT"; `+
			`elif [ -f go.mod ]; then `+
			`PKG="."; [ -f ./cmd/server/main.go ] && PKG="./cmd/server"; `+
			`go build -o test_server "$PKG" && nohup ./test_server > test_server.log 2> test_server.err.log </dev/null & `+
			`sleep 2; echo "[OK] Go PID=$! PORT=$PORT"; `+
			`elif [ -f package.json ]; then `+
			`nohup npm run dev -- --host 0.0.0.0 --port $PORT > test_server.log 2> test_server.err.log </dev/null & `+
			`sleep 3; echo "[OK] Node PID=$! PORT=$PORT"; `+
			`elif [ -f server.py ] || [ -f app.py ] || [ -f main.py ]; then `+
			`ENTRY="server.py"; [ -f "$ENTRY" ] || { [ -f app.py ] && ENTRY="app.py" || ENTRY="main.py"; }; `+
			`PY=$(command -v python3 || command -v python); `+
			`nohup "$PY" -u "$ENTRY" --host 0.0.0.0 --port $PORT > test_server.log 2> test_server.err.log </dev/null & `+
			`sleep 2; echo "[OK] Python PID=$! PORT=$PORT"; `+
			`else echo "[WARN] 未检测到可运行的入口文件（pom.xml / go.mod / package.json / server.py），请在项目配置中自定义启动命令"; fi'`,
		port, wdEsc,
	)
}

// ResolveTestCmdForAgent translates Windows PowerShell test commands into POSIX bash commands
// automatically when executing on a macOS or Linux agent node.
func ResolveTestCmdForAgent(kind, rawCmd, agentOS, workdir, envURL, healthURL string) string {
	if isUnixAgentOS(agentOS) && looksLikeWindowsShellCmd(rawCmd) {
		port := project.ExtractURLPort(envURL)
		if port == 0 {
			port = project.ExtractURLPort(healthURL)
		}
		if port == 0 {
			port = 9000
		}
		if kind == "stop" {
			return BuildPOSIXTestStopCmd(port)
		}
		return BuildPOSIXTestStartCmd(port, workdir)
	}
	return normalizePTYCommand(strings.ReplaceAll(rawCmd, "{{workdir}}", workdir))
}
