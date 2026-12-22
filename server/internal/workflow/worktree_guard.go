package workflow

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// WorktreeGuardHookJS is a zero-dependency Node.js CommonJS PreToolUse hook written into
// each workflow run's ephemeral CLAUDE_CONFIG_DIR/settings.json when Git Worktree isolation
// is active. It physically blocks (exit 2) any file read/write/search or Bash command that
// attempts to escape the isolated .worktrees/req-XX directory into the shared main repository.
const WorktreeGuardHookJS = `const fs = require("fs");
const path = require("path");

function norm(p) {
  if (!p) return "";
  let s = String(p).trim().replace(/^["']|["']$/g, "");
  const m = s.match(/^\/([a-zA-Z])(\/.*|$)/);
  if (m) s = m[1] + ":" + (m[2] || "/");
  s = s.replace(/\\/g, "/").replace(/\/+/g, "/").replace(/\/$/, "");
  if (process.platform === "win32" || /^[a-zA-Z]:/.test(s)) s = s.toLowerCase();
  return s;
}

function isInside(target, base) {
  return !!target && !!base && (target === base || target.startsWith(base + "/"));
}

function suggestWT(orig, mainRaw, wtRaw) {
  const nOrig = norm(orig);
  const nMain = norm(mainRaw);
  const rel = nOrig.slice(nMain.length).replace(/^\/+/, "");
  const sep = wtRaw.includes("\\") ? "\\" : "/";
  const base = wtRaw.replace(/[\\/]+$/, "");
  return rel ? base + sep + rel.replace(/\//g, sep) : base;
}

let raw = "";
try { raw = fs.readFileSync(0, "utf8"); } catch {}

const wtRaw = (process.env.AIDEV_WORKTREE_DIR || "").trim();
const mainRaw = (process.env.AIDEV_MAIN_REPO_DIR || "").trim();
if (!wtRaw || !mainRaw) process.exit(0);

const wt = norm(wtRaw);
const main = norm(mainRaw);
if (!wt || !main || wt === main) process.exit(0);

let payload = {};
try { payload = JSON.parse(raw || "{}"); } catch { process.exit(0); }

const tool = String(payload.tool_name || "");
const inp = payload.tool_input || {};

function block(badPath, sug) {
  process.stderr.write(
    "[Worktree 隔离拦截] 禁止越界访问主仓库目录 (" + badPath + ")！" +
    "当前任务已运行在独立隔离 Worktree (" + wtRaw + ") 中，请改用隔离目录内路径：" + sug + "\n"
  );
  process.exit(2);
}

if (/^(Write|Edit|MultiEdit|NotebookEdit|Read|Glob|Grep|LS)$/i.test(tool)) {
  const cand = inp.file_path || inp.notebook_path || inp.path || "";
  if (cand) {
    const resolved = path.isAbsolute(cand) || /^\/[a-zA-Z](\/|$)/.test(cand)
      ? cand
      : path.resolve(process.cwd(), cand);
    const nRes = norm(resolved);
    const isGitMeta = isInside(nRes, main + "/.git");
    if (isInside(nRes, main) && !isInside(nRes, wt) && !isGitMeta) {
      block(cand, suggestWT(resolved, mainRaw, wtRaw));
    }
  }
} else if (/^Bash$/i.test(tool)) {
  const cmd = String(inp.command || "");
  if (cmd) {
    let scan = cmd.replace(/\\/g, "/").replace(/\/([a-zA-Z])\//g, "$1:/");
    if (process.platform === "win32" || /^[a-zA-Z]:/.test(main)) scan = scan.toLowerCase();
    const stripped = scan.split(wt).join("<WT>").split(main + "/.git").join("<GIT>");
    if (stripped.includes(main)) {
      block(mainRaw, wtRaw);
    }
  }
}
process.exit(0);
`

// WorktreeGuardHookBase64 returns the base64-encoded PreToolUse guard script for safe env injection.
func WorktreeGuardHookBase64() string {
	return base64.StdEncoding.EncodeToString([]byte(WorktreeGuardHookJS))
}

func normComparePath(p string) string {
	s := strings.TrimSpace(p)
	s = strings.ReplaceAll(s, `\`, "/")
	s = strings.TrimRight(s, "/")
	return strings.ToLower(s)
}

// AppendWorktreeGuardInstructions appends strict isolation instructions to the rendered prompt
// whenever a workflow runs inside a dedicated Git Worktree so the model never escapes into mainRepoDir.
func AppendWorktreeGuardInstructions(prompt, worktreeDir, mainRepoDir, branch string) string {
	wt := strings.TrimSpace(worktreeDir)
	main := strings.TrimSpace(mainRepoDir)
	if wt == "" || main == "" || normComparePath(wt) == normComparePath(main) {
		return prompt
	}
	var sb strings.Builder
	sb.WriteString(prompt)
	sb.WriteString("\n\n## Git Worktree 物理隔离约束（强制执行）\n")
	sb.WriteString(fmt.Sprintf("- **当前专属隔离工作区**：`%s`", wt))
	if strings.TrimSpace(branch) != "" {
		sb.WriteString(fmt.Sprintf("（需求分支 `%s`）", strings.TrimSpace(branch)))
	}
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf("- **严禁越界访问主仓库**：禁止通过绝对路径（含 Windows 盘符路径或 `/d/...` 路径）或 `../` 读取、编辑、新建或执行命令修改主仓库目录 `%s` 下的任何文件。\n", main))
	sb.WriteString("- **路径映射规则**：所有代码读写、搜索、编译与单元测试必须严格在当前 Worktree 目录下（优先使用相对路径）执行；即使需求正文或历史记录中提及主仓库路径，也必须自动映射到当前隔离工作区内对应路径。\n")
	sb.WriteString("- **硬拦截提示**：平台已启用 `PreToolUse` 路径守卫，任何越界访问主仓库目录的工具调用都将被直接拒绝；如被拦截请立即改用隔离目录内路径重试。\n")
	return sb.String()
}
