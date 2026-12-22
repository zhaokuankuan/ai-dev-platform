package workflow

import (
	"encoding/base64"
	"fmt"
	"regexp"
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
			`if [ -n "$AIDEV_EXEC_WORKDIR" ]; then cd "$AIDEV_EXEC_WORKDIR" || { echo "[ERR] 工作目录不存在: $AIDEV_EXEC_WORKDIR" >&2; echo "[AIDEV_WF_EXIT code=1]"; exit 1; }; fi; ` +
			`_f=$(mktemp "${TMPDIR:-/tmp}/aidev-p-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX.txt"); ` +
			`_cfg=""; ` +
			`trap '\''rm -f "$_f"; [ -n "$_cfg" ] && rm -rf "$_cfg"'\'' EXIT; ` +
			`(printf "%s" "$AIDEV_PROMPT_B64" | base64 --decode > "$_f" 2>/dev/null || printf "%s" "$AIDEV_PROMPT_B64" | base64 -D > "$_f"); ` +
			`_bin=$(command -v claude 2>/dev/null || true); ` +
			`if [ -z "$_bin" ]; then echo "[ERR] 本机未检测到 claude CLI，请先执行 npm i -g @anthropic-ai/claude-code" >&2; echo "[AIDEV_WF_EXIT code=1]"; exit 1; fi; ` +
			`printf "\033[33m[AI] 启动 Claude/Gemini CLI req=#%s model=%s effort=%s\033[0m\n" "${AIDEV_REQ_ID:-0}" "${AIDEV_MODEL:-default}" "${AIDEV_EFFORT:-medium}"; ` +
			`args=(-p --permission-mode bypassPermissions --no-session-persistence --verbose --output-format stream-json); ` +
			`[ -n "$AIDEV_MODEL" ] && args+=(--model "$AIDEV_MODEL"); ` +
			`case "$AIDEV_MODEL" in *gemini*|*GEMINI*) _sysp="You are a senior full-stack software engineer working autonomously in a local git repository. Before major phases (exploration, design, editing, testing, fixing), emit a brief 1-sentence Chinese progress note explaining what you found and what you are doing next. Use the provided tools to read code, implement changes cleanly, run automated tests, and report results via the platform MCP HTTP API."; if [ -n "$AIDEV_WORKTREE_DIR" ] && [ -n "$AIDEV_MAIN_REPO_DIR" ]; then _sysp="$_sysp STRICT WORKTREE ISOLATION: You are working inside isolated worktree $AIDEV_WORKTREE_DIR. NEVER read, edit, write, or cd into main repository $AIDEV_MAIN_REPO_DIR outside this worktree."; fi; args+=(--system-prompt "$_sysp") ;; esac; ` +
			`if [ -n "$AIDEV_EFFORT" ]; then _ef="$AIDEV_EFFORT"; [ "$_ef" = "xhigh" ] && _ef="max"; args+=(--effort "$_ef"); fi; ` +
			`if [ -n "$AIDEV_BASE_URL" ] && [ -n "$AIDEV_API_KEY" ]; then ` +
			`_cfg=$(mktemp -d "${TMPDIR:-/tmp}/aidev-claude-${AIDEV_WORKFLOW_RUN:-0}-XXXXXX"); ` +
			`export CLAUDE_CONFIG_DIR="$_cfg"; ` +
			`if [ -n "$AIDEV_WORKTREE_DIR" ] && [ -n "$AIDEV_MAIN_REPO_DIR" ] && [ -n "$AIDEV_WT_GUARD_B64" ]; then ` +
			`(printf "%s" "$AIDEV_WT_GUARD_B64" | base64 --decode > "$_cfg/wt-guard.cjs" 2>/dev/null || printf "%s" "$AIDEV_WT_GUARD_B64" | base64 -D > "$_cfg/wt-guard.cjs"); ` +
			`printf '\''{"hooks":{"PreToolUse":[{"matcher":"Edit|Write|MultiEdit|NotebookEdit|Read|Glob|Grep|LS|Bash","hooks":[{"type":"command","command":"node \"%s/wt-guard.cjs\""}]}]}}\n'\'' "$_cfg" > "$_cfg/settings.json"; ` +
			`fi; ` +
			`unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy; ` +
			`export ANTHROPIC_BASE_URL="${AIDEV_BASE_URL%/v1}"; ` +
			`export ANTHROPIC_AUTH_TOKEN="$AIDEV_API_KEY"; ` +
			`export ANTHROPIC_API_KEY=""; ` +
			`if [ -n "$AIDEV_MODEL" ]; then export ANTHROPIC_DEFAULT_HAIKU_MODEL="$AIDEV_MODEL" ANTHROPIC_DEFAULT_SONNET_MODEL="$AIDEV_MODEL" ANTHROPIC_DEFAULT_OPUS_MODEL="$AIDEV_MODEL" ANTHROPIC_SMALL_FAST_MODEL="$AIDEV_MODEL"; fi; ` +
			`export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 CLAUDE_CODE_ATTRIBUTION_HEADER=0; ` +
			`fi; ` +
			`if command -v node >/dev/null 2>&1; then ` +
			`"$_bin" "${args[@]}" < "$_f" 2>&1 | node -e "const rl=require(\"readline\").createInterface({input:process.stdin});const tools=new Map();let lastTxt=\"\",hadApiErr=false;rl.on(\"line\",l=>{if(!l.trim())return;try{const o=JSON.parse(l);if(o.type===\"system\"&&o.subtype===\"init\")console.log(\"\\x1b[36m[INIT] model=\"+o.model+\" cwd=\"+o.cwd+\"\\x1b[0m\");else if(o.type===\"system\"&&o.subtype===\"api_retry\")console.log(\"\\x1b[33m[RETRY #\"+o.attempt+\"] status=\"+o.error_status+\" \"+(o.error||\"\")+\"\\x1b[0m\");else if(o.type===\"assistant\"&&o.message&&Array.isArray(o.message.content)){for(const b of o.message.content){if(b.type===\"thinking\"&&b.thinking){let th=String(b.thinking).trim().replace(/(\\r?\\n){3,}/g,\"\\n\");if(th.length>600)th=th.slice(0,600)+\"...\";console.log(\"\\x1b[90m[THINK] \"+th+\"\\x1b[0m\");}else if(b.type===\"text\"&&b.text){const tx=String(b.text).trim();if(tx){lastTxt=tx;if(/Failed to authenticate|API Error:\\s*40[23]|insufficient balance|billing_error/i.test(tx))hadApiErr=true;console.log(\"\\x1b[32m[AI]\\x1b[0m \"+tx);}}else if(b.type===\"tool_use\"){if(b.id)tools.set(String(b.id),String(b.name||\"\"));let a=\"\";const p=b.input||{};for(const k of [\"command\",\"file_path\",\"path\",\"pattern\",\"query\",\"url\",\"description\"]){if(p[k]){a=String(p[k]);break;}}a=a.replace(/[\\r\\n]+/g,\" \");if(a.length>180)a=a.slice(0,180)+\"...\";console.log(\"\\x1b[36m[TOOL] \"+b.name+\"\\x1b[0m \"+a);}}}else if(o.type===\"user\"&&o.message&&Array.isArray(o.message.content)){for(const b of o.message.content){if(b.type===\"tool_result\"){const tn=tools.get(String(b.tool_use_id||\"\"))||\"\";let txt=\"\";if(typeof b.content===\"string\")txt=b.content;else if(Array.isArray(b.content))txt=b.content.map(c=>typeof c===\"string\"?c:(c&&c.text?String(c.text):\"\")).join(\"\\n\");txt=txt.trim();const ls=txt?txt.split(/\\r?\\n/):[];if(b.is_error){let et=ls.slice(0,8).join(\"\\n\");if(et.length>600)et=et.slice(0,600)+\"...\";console.log(\"\\x1b[31m[ERR \"+tn+\"] \"+et+\"\\x1b[0m\");}else if(/^(Read|Glob|Grep|LS)$/.test(tn)){console.log(\"\\x1b[90m  [OK] \"+tn+\" (\"+ls.length+\" 行, \"+txt.length+\" 字符)\\x1b[0m\");}else if(/^(Write|Edit|MultiEdit|NotebookEdit)$/.test(tn)){let fl=ls[0]||\"\";if(fl.length>160)fl=fl.slice(0,160)+\"...\";console.log(\"\\x1b[32m  [OK] \"+fl+\"\\x1b[0m\");}else if(!txt){console.log(\"\\x1b[90m  [OUT] (无输出)\\x1b[0m\");}else{let show=ls.length<=12?ls.join(\"\\n\"):[...ls.slice(0,6),\"  ... (省略 \"+(ls.length-12)+\" 行) ...\",...ls.slice(-6)].join(\"\\n\");if(show.length>1000)show=show.slice(0,1000)+\"...\";console.log(\"\\x1b[90m  [OUT] \"+show+\"\\x1b[0m\");}}}}else if(o.type===\"result\"){const s=o.duration_ms?Math.round(o.duration_ms/100)/10:0;const tok=o.usage?\" tokens=in:\"+o.usage.input_tokens+\"/out:\"+o.usage.output_tokens:\"\";const isErr=!!(o.is_error||hadApiErr);if(isErr)hadApiErr=true;console.log(\"\\x1b[33m[DONE] status=\"+(isErr?\"error\":o.subtype)+\" turns=\"+o.num_turns+\" duration=\"+s+\"s\"+tok+\"\\x1b[0m\");if(o.result){const rs=String(o.result).trim();if(rs&&rs!==lastTxt){console.log((isErr?\"\\x1b[31m[ERR] \":\"\\x1b[32m[SUMMARY]\\x1b[0m \")+rs+(isErr?\"\\x1b[0m\":\"\"));}}}}catch{if(!l.includes(\"unrecognized_model\"))console.log(l);}});rl.on(\"close\",()=>{console.log(\"[AIDEV_WF_EXIT code=\"+(hadApiErr?1:0)+\"]\");if(hadApiErr)process.exitCode=1;});"; ` +
			`else "$_bin" "${args[@]}" < "$_f"; _ec=$?; echo "[AIDEV_WF_EXIT code=$_ec]"; exit $_ec; fi'`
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
			`if [ -n "$AIDEV_EXEC_WORKDIR" ]; then cd "$AIDEV_EXEC_WORKDIR" || true; fi; ` +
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
		`bash -lc 'PIDS=$(lsof -tiTCP:%d -sTCP:LISTEN 2>/dev/null || ss -tlnp 2>/dev/null | awk -F"pid=" "/:%d /{print \$2}" | cut -d, -f1 || true); if [ -n "$PIDS" ]; then kill -9 $PIDS 2>/dev/null || true; echo "[OK] Stopped port %d PID=$PIDS"; else echo "[INFO] Port %d not running"; fi'`,
		port, port, port, port,
	)
}

// BuildPOSIXTestStartCmd builds a macOS/Linux auto-detecting background test server start command
// that binds 0.0.0.0 so remote browsers can access shared test nodes directly.
func BuildPOSIXTestStartCmd(port int, workdir string) string {
	if port <= 0 {
		port = 9000
	}
	wdEsc := escapeSingleQuotesShell(strings.TrimSpace(workdir))
	return fmt.Sprintf(
		`bash -lc 'export PATH="/usr/local/go/bin:/usr/local/bin:$HOME/.local/bin:$PATH"; PORT=%d; HOST=0.0.0.0; export PORT HOST; cd "%s" || { echo "[ERR] 工作目录不存在: %s"; exit 1; }; `+
			`PIDS=$(lsof -tiTCP:$PORT -sTCP:LISTEN 2>/dev/null || ss -tlnp 2>/dev/null | awk -F"pid=" "/:$PORT /{print \$2}" | cut -d, -f1 || true); if [ -n "$PIDS" ]; then kill -9 $PIDS 2>/dev/null || true; sleep 0.6; fi; `+
			`if [ -f pom.xml ]; then `+
			`mvn -q package -DskipTests || { echo "[ERR] mvn package failed"; exit 1; }; `+
			`JAR=$(ls -t target/*.jar 2>/dev/null | grep -vE "(original-|-sources\.jar|-javadoc\.jar)" | head -n 1 || true); `+
			`if [ -n "$JAR" ]; then nohup java -jar "$JAR" --server.address=0.0.0.0 --server.port=$PORT > test_server.log 2> test_server.err.log </dev/null & else nohup mvn spring-boot:run -Dspring-boot.run.arguments="--server.address=0.0.0.0 --server.port=$PORT" > test_server.log 2> test_server.err.log </dev/null & fi; `+
			`PID=$!; sleep 3; kill -0 $PID 2>/dev/null && echo "[OK] Java PID=$PID PORT=$PORT" || { echo "[ERR] Java exited early"; tail -n 20 test_server.err.log 2>/dev/null; exit 1; }; `+
			`elif [ -f go.mod ] || [ -f vas-backend/go.mod ] || [ -f backend/go.mod ] || [ -f server/go.mod ]; then `+
			`GDIR="."; [ -f go.mod ] || { [ -f vas-backend/go.mod ] && GDIR="vas-backend" || { [ -f backend/go.mod ] && GDIR="backend" || GDIR="server"; }; }; `+
			`PKG="."; [ -f "$GDIR/cmd/vasd/main.go" ] && PKG="./cmd/vasd" || { [ -f "$GDIR/cmd/server/main.go" ] && PKG="./cmd/server"; }; `+
			`(cd "$GDIR" && go build -o test_server "$PKG") || { echo "[ERR] go build failed"; exit 1; }; `+
			`(cd "$GDIR" && nohup ./test_server > "%s/test_server.log" 2> "%s/test_server.err.log" </dev/null & echo $! > "%s/.test_server.pid"); `+
			`PID=$(cat "%s/.test_server.pid" 2>/dev/null); sleep 2; kill -0 "$PID" 2>/dev/null && echo "[OK] Go PID=$PID PORT=$PORT" || { echo "[ERR] Go exited early"; tail -n 20 test_server.err.log 2>/dev/null; exit 1; }; `+
			`elif [ -f package.json ]; then `+
			`nohup npm run dev -- --host 0.0.0.0 --port $PORT > test_server.log 2> test_server.err.log </dev/null & `+
			`PID=$!; sleep 3; kill -0 $PID 2>/dev/null && echo "[OK] Node PID=$PID PORT=$PORT" || { echo "[ERR] Node exited early"; tail -n 20 test_server.err.log 2>/dev/null; exit 1; }; `+
			`elif [ -f server.py ] || [ -f app.py ] || [ -f main.py ]; then `+
			`ENTRY="server.py"; [ -f "$ENTRY" ] || { [ -f app.py ] && ENTRY="app.py" || ENTRY="main.py"; }; `+
			`PY=$(command -v python3 || command -v python); `+
			`nohup "$PY" -u "$ENTRY" --host 0.0.0.0 --port $PORT > test_server.log 2> test_server.err.log </dev/null & `+
			`PID=$!; sleep 2; kill -0 $PID 2>/dev/null && echo "[OK] Python PID=$PID PORT=$PORT" || { echo "[ERR] Python exited early"; tail -n 20 test_server.err.log 2>/dev/null; exit 1; }; `+
			`elif [ -f index.html ]; then `+
			`PY=$(command -v python3 || command -v python); `+
			`nohup "$PY" -m http.server $PORT --bind 0.0.0.0 > test_server.log 2> test_server.err.log </dev/null & `+
			`PID=$!; sleep 1; kill -0 $PID 2>/dev/null && echo "[OK] Static HTTP PID=$PID PORT=$PORT" || { echo "[ERR] Static HTTP exited early"; exit 1; }; `+
			`else echo "[WARN] 未检测到可运行的入口文件（pom.xml / go.mod / package.json / server.py / index.html），请在项目配置中自定义启动命令"; exit 1; fi'`,
		port, wdEsc, wdEsc, wdEsc, wdEsc, wdEsc, wdEsc,
	)
}

var reWinPSCmd = regexp.MustCompile(`(?is)^(?:chcp\s+65001\s*>nul\s*&&\s*)?(powershell(?:\.exe)?|pwsh(?:\.exe)?)\s+(?:-(?:NoProfile|NonInteractive)\s+|-(?:ExecutionPolicy)\s+\S+\s+)*-Command\s+"(.+)"$`)

const (
	winPSUTF8Prelude = `[Console]::OutputEncoding=[System.Text.Encoding]::UTF8;$OutputEncoding=[System.Text.Encoding]::UTF8;`
	winPSPathPrelude = `[Console]::OutputEncoding=[System.Text.Encoding]::UTF8;$OutputEncoding=[System.Text.Encoding]::UTF8;$_e=@('C:\Program Files\Go\bin','D:\Go\bin','C:\Go\bin','C:\Program Files\nodejs','D:\nodejs',(Join-Path $env:APPDATA 'npm'))|Where-Object{$_ -and (Test-Path $_)};$env:Path=(@($env:Path,[Environment]::GetEnvironmentVariable('Path','Machine'),[Environment]::GetEnvironmentVariable('Path','User'))+$_e|Where-Object{$_}|ForEach-Object{$_-split';'}|Where-Object{$_}|Select-Object -Unique)-join';';`
)

// extractWindowsPowerShellCommand parses a single-line Windows cmd/PowerShell command of the form
// `[chcp 65001 >nul &&] powershell [-NoProfile] -Command "<script>"` so it can be re-encoded safely
// via -EncodedCommand (UTF-16LE Base64), avoiding cmd.exe GBK(936) corruption of Chinese paths.
func extractWindowsPowerShellCommand(cmd string) (exe string, script string, ok bool) {
	m := reWinPSCmd.FindStringSubmatch(strings.TrimSpace(cmd))
	if len(m) != 3 {
		return "", "", false
	}
	inner := m[2]
	// Reject if there is an unescaped double quote inside (e.g. chained `... " && ... "`),
	// which indicates multiple commands rather than a single -Command "..." argument.
	var sb strings.Builder
	sb.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) && inner[i+1] == '"' {
			sb.WriteByte('"')
			i++
			continue
		}
		if inner[i] == '"' {
			return "", "", false
		}
		sb.WriteByte(inner[i])
	}
	return m[1], sb.String(), true
}

// ResolveTestCmdForAgent translates Windows PowerShell test commands into POSIX bash commands
// automatically when executing on a macOS or Linux agent node, and wraps Windows PowerShell test
// commands in UTF-16LE -EncodedCommand with automatic PATH refresh so Chinese workdirs never get
// corrupted by cmd.exe GBK(936) codepages and newly installed toolchains (Go/Node/Java) are found.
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
	resolved := normalizePTYCommand(strings.ReplaceAll(rawCmd, "{{workdir}}", workdir))
	if !isUnixAgentOS(agentOS) {
		if exe, script, ok := extractWindowsPowerShellCommand(resolved); ok {
			prelude := winPSUTF8Prelude
			if kind != "stop" {
				prelude = winPSPathPrelude
			}
			fullScript := prelude + script
			// Prefer pure-ASCII UTF-8 Base64 Invoke-Expression over -EncodedCommand:
			// 1) Avoids cmd.exe GBK(936) mangling of Chinese workdirs (e.g. D:\漏扫代码);
			// 2) Eliminates PowerShell 5.1's verbose #< CLIXML <Objs> stderr spam in WebTerm;
			// 3) Half the byte length of UTF-16LE -EncodedCommand, comfortably under 8,191 chars.
			utf8B64 := base64.StdEncoding.EncodeToString([]byte(fullScript))
			compact := fmt.Sprintf(`chcp 65001 >nul && %s -NoProfile -Command "Invoke-Expression ([System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s')))"`, exe, utf8B64)
			if len(compact) <= 7800 {
				return compact
			}
		}
	}
	return resolved
}
