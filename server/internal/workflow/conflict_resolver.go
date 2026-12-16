package workflow

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
)

// isAutoResolvableMergeErr detects Git merge conflicts or dirty-tracked main branch errors
// that our automated hygiene + AI 3-way conflict resolver can safely handle.
func isAutoResolvableMergeErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	return strings.Contains(msg, "存在代码冲突") ||
		strings.Contains(msg, "存在未提交的已跟踪文件改动") ||
		strings.Contains(low, "merge conflict") ||
		strings.Contains(low, "automatic merge failed") ||
		strings.Contains(low, "would be overwritten by merge") ||
		strings.Contains(low, "fix conflicts and then commit")
}

// extractResolvedFileContent extracts the complete resolved file text from an LLM response.
func extractResolvedFileContent(raw string) string {
	s := strings.TrimSpace(raw)
	if start := strings.Index(s, "<resolved_file>"); start >= 0 {
		rest := s[start+len("<resolved_file>"):]
		if end := strings.LastIndex(rest, "</resolved_file>"); end >= 0 {
			inner := rest[:end]
			inner = strings.TrimPrefix(inner, "\r\n")
			inner = strings.TrimPrefix(inner, "\n")
			inner = strings.TrimSuffix(inner, "\r\n")
			inner = strings.TrimSuffix(inner, "\n")
			return inner
		}
	}
	// Fallback: unwrap outer markdown code fence if the entire response is fenced
	if strings.HasPrefix(s, "```") {
		if nl := strings.Index(s, "\n"); nl >= 0 {
			body := s[nl+1:]
			if closeIdx := strings.LastIndex(body, "```"); closeIdx >= 0 {
				body = strings.TrimSuffix(body[:closeIdx], "\r\n")
				body = strings.TrimSuffix(body, "\n")
				return body
			}
		}
	}
	return s
}

func hasGitConflictMarkers(text string) bool {
	for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.HasPrefix(line, "<<<<<<< ") || line == "<<<<<<<" ||
			line == "=======" ||
			strings.HasPrefix(line, ">>>>>>> ") || line == ">>>>>>>" {
			return true
		}
	}
	return false
}

func validateResolvedFile(filePath, conflictedOriginal, resolved string) error {
	if strings.TrimSpace(resolved) == "" {
		return fmt.Errorf("AI 解决冲突文件 %s 返回内容为空", filePath)
	}
	if hasGitConflictMarkers(resolved) {
		return fmt.Errorf("AI 解决冲突文件 %s 后仍残留 Git 冲突标记（<<<<<<< / ======= / >>>>>>>）", filePath)
	}
	// Guard against accidental severe truncation of non-trivial files
	if len(conflictedOriginal) > 500 && len(resolved)*100 < len(conflictedOriginal)*20 {
		return fmt.Errorf("AI 解决冲突文件 %s 输出异常截断（原 %d 字节 -> %d 字节），已拒绝并回滚以保护代码", filePath, len(conflictedOriginal), len(resolved))
	}
	return nil
}

type conflictFileBlob struct {
	Path       string `json:"path"`
	ContentB64 string `json:"content_b64"`
}

type phase1MergeResp struct {
	Status           string             `json:"status"` // already_merged | merged_clean | needs_ai_resolve | abort_error
	Branch           string             `json:"branch"`
	SourceBranch     string             `json:"source_branch"`
	CommitHash       string             `json:"commit_hash"`
	CleanedEphemeral []string           `json:"cleaned_ephemeral"`
	Stashed          bool               `json:"stashed"`
	WorktreeCleaned  bool               `json:"worktree_cleaned"`
	Pushed           bool               `json:"pushed"`
	Conflicts        []conflictFileBlob `json:"conflicts"`
	Error            string             `json:"error"`
}

type phase3CommitResp struct {
	Status          string   `json:"status"` // resolved_and_merged | abort_error
	Branch          string   `json:"branch"`
	CommitHash      string   `json:"commit_hash"`
	ResolvedFiles   []string `json:"resolved_files"`
	WorktreeCleaned bool     `json:"worktree_cleaned"`
	Pushed          bool     `json:"pushed"`
	Error           string   `json:"error"`
}

func (s *Service) runScriptOnAgent(ctx context.Context, agentID, repoDir string, isWin bool, psScript, pyScript, cfgJSON string) (string, error) {
	scriptContent := pyScript
	if isWin {
		// Prepend UTF-8 BOM so Windows PowerShell 5.1 parses Chinese literals as UTF-8
		scriptContent = "\xef\xbb\xbf" + psScript
	}
	if s.execLocalScriptFn != nil {
		return s.execLocalScriptFn(ctx, repoDir, isWin, scriptContent, cfgJSON)
	}
	if s.termHub == nil || agentID == "" {
		return "", errors.New("当前无在线执行节点，无法自动解决冲突")
	}

	// Write script and config JSON under <repoDir>/.git/ via fs_write so we NEVER hit Windows cmd.exe's 8191-char limit
	// and never pollute git working tree status.
	scriptFile := ".aidev_merge.py"
	if isWin {
		scriptFile = ".aidev_merge.ps1"
	}
	scriptPath := joinRemotePath(repoDir, ".git", scriptFile)
	cfgPath := joinRemotePath(repoDir, ".git", ".aidev_merge_cfg.json")

	if _, err := s.termHub.CallAgentRPC(ctx, agentID, "fs_write", "", map[string]any{
		"path":    cfgPath,
		"content": cfgJSON,
	}); err != nil {
		return "", fmt.Errorf("写入合并配置到节点失败：%v", err)
	}
	if _, err := s.termHub.CallAgentRPC(ctx, agentID, "fs_write", "", map[string]any{
		"path":    scriptPath,
		"content": scriptContent,
	}); err != nil {
		return "", fmt.Errorf("写入合并脚本到节点失败：%v", err)
	}

	var cmd string
	if isWin {
		// Run with workdir=repoDir and quote-free relative paths under .git\ so Go's cmd.exe /c escaping
		// NEVER mangles quotes or hits Windows' 8191-char command line limit (even if repoDir has spaces/Unicode).
		cmd = `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File .git\.aidev_merge.ps1 .git\.aidev_merge_cfg.json`
	} else {
		cmd = `python3 .git/.aidev_merge.py .git/.aidev_merge_cfg.json`
	}
	raw, err := s.termHub.CallAgentRPC(ctx, agentID, "run_test_cmd", "", map[string]any{
		"workdir":     repoDir,
		"command":     cmd,
		"timeout_sec": 60,
	})
	if err != nil {
		return "", err
	}
	var rpcRes struct {
		ExitCode  int    `json:"exit_code"`
		OutputLog string `json:"output_log"`
	}
	if err := json.Unmarshal(raw, &rpcRes); err != nil {
		return "", errors.New("解析节点脚本输出失败")
	}
	return strings.TrimSpace(rpcRes.OutputLog), nil
}

func extractJSONObj(outStr string) string {
	start := strings.Index(outStr, "{")
	end := strings.LastIndex(outStr, "}")
	if start < 0 || end <= start {
		return ""
	}
	return outStr[start : end+1]
}

func buildPhase1Scripts(repoDir, worktreeDir, sourceBranch, targetBranch, commitMsg string, push bool) (string, string, string) {
	cfg := map[string]any{
		"repo_dir":      repoDir,
		"worktree_dir":  worktreeDir,
		"source_branch": sourceBranch,
		"target_branch": targetBranch,
		"commit_msg":    commitMsg,
		"push":          push,
	}
	cfgBytes, _ := json.Marshal(cfg)

	psScript := `param([string]$CfgPath)
$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$CfgAbs = (Resolve-Path -LiteralPath $CfgPath).Path
$cfg = [System.IO.File]::ReadAllText($CfgAbs, [System.Text.UTF8Encoding]::new($false)) | ConvertFrom-Json
$repo = [string]$cfg.repo_dir
$wt = [string]$cfg.worktree_dir
$src = [string]$cfg.source_branch
$tgt = [string]$cfg.target_branch
$msg = [string]$cfg.commit_msg
$doPush = [bool]$cfg.push
if (-not $msg) { $msg = 'chore: auto-merge via ai-dev-platform' }

function OutJson($obj) {
  Remove-Item -LiteralPath $CfgAbs -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
  ConvertTo-Json -InputObject $obj -Compress -Depth 6
  exit 0
}
function CommitSafe($dir, $m) {
  $o = git -C $dir commit -m $m 2>&1
  if ($LASTEXITCODE -ne 0) {
    $o = git -C $dir -c user.name=ai-dev-platform -c user.email=aidev@local commit -m $m 2>&1
  }
  return $LASTEXITCODE
}
function IsEphemeral($p) {
  $n = ($p -replace '\\','/').ToLower()
  return ($n -eq 'test_server.log' -or $n -eq 'test_server.err.log' -or $n.EndsWith('.log') -or $n.EndsWith('.pid') -or $n.StartsWith('.aidev/'))
}

# 1. Commit pending worktree changes if worktree exists
if ($wt -and (Test-Path -LiteralPath $wt -PathType Container)) {
  $wtBr = (git -C $wt rev-parse --abbrev-ref HEAD 2>$null).Trim()
  if ($wtBr -and $wtBr -ne 'HEAD') { $src = $wtBr }
  $wtPorc = git -C $wt status --porcelain=v1 2>$null
  if ($wtPorc) {
    git -C $wt add -A 2>$null | Out-Null
    git -C $wt reset -q HEAD -- test_server.log test_server.err.log 2>$null | Out-Null
    $staged = git -C $wt diff --cached --name-only 2>$null
    if ($staged) {
      CommitSafe $wt $msg | Out-Null
    }
  }
}

# 2. Switch main repo to targetBranch
$curBr = (git -C $repo rev-parse --abbrev-ref HEAD 2>$null).Trim()
if ($curBr -ne $tgt) {
  $coOut = git -C $repo checkout $tgt 2>&1
  if ($LASTEXITCODE -ne 0) {
    OutJson ([PSCustomObject]@{ status='abort_error'; error="切换目标分支 $tgt 失败: $coOut" })
  }
}

# 3. Handle dirty tracked files on targetBranch (auto-untrack runtime logs; stash other edits)
$cleanedEph = @()
$stashed = $false
$dirtyLines = @(git -C $repo status --porcelain=v1 --untracked-files=no 2>$null)
$ephList = @()
$otherDirty = @()
foreach ($ln in $dirtyLines) {
  if ($ln.Length -lt 4) { continue }
  $fp = $ln.Substring(3).Trim().Trim('"')
  if ($fp -match ' -> ') { $fp = ($fp -split ' -> ')[-1].Trim() }
  if (IsEphemeral $fp) { $ephList += $fp } else { $otherDirty += $fp }
}
if ($ephList.Count -gt 0) {
  $giPath = Join-Path $repo '.gitignore'
  $giText = ''
  if (Test-Path -LiteralPath $giPath) { $giText = [System.IO.File]::ReadAllText($giPath, [System.Text.UTF8Encoding]::new($false)) }
  $needAdd = @()
  foreach ($ef in $ephList) {
    $pat = ($ef -replace '\\','/')
    if ($giText -notmatch [regex]::Escape($pat)) { $needAdd += $pat }
  }
  if ($needAdd.Count -gt 0) {
    $nl = [string][char]10
    if ($giText -and -not $giText.EndsWith($nl)) { $giText += $nl }
    $giText += ($needAdd -join $nl) + $nl
    [System.IO.File]::WriteAllText($giPath, $giText, [System.Text.UTF8Encoding]::new($false))
    git -C $repo add -- .gitignore 2>$null | Out-Null
  }
  foreach ($ef in $ephList) {
    git -C $repo rm --cached --ignore-unmatch -- $ef 2>$null | Out-Null
    $cleanedEph += $ef
  }
  $hasStaged = git -C $repo diff --cached --name-only 2>$null
  if ($hasStaged) {
    CommitSafe $repo 'chore: ignore runtime log files before merge' | Out-Null
  }
}
$dirtyAfter = @(git -C $repo status --porcelain=v1 --untracked-files=no 2>$null)
if ($dirtyAfter.Count -gt 0) {
  git -C $repo stash push -m 'aidev-auto-merge-guard' 2>$null | Out-Null
  if ($LASTEXITCODE -eq 0) { $stashed = $true }
}

# 4. Check commits ahead
$aheadStr = (git -C $repo rev-list --count "$tgt..$src" 2>$null).Trim()
$ahead = 0
[int]::TryParse($aheadStr, [ref]$ahead) | Out-Null
$wtCleaned = $false
$pushed = $false
if ($ahead -le 0) {
  if ($wt -and (Test-Path -LiteralPath $wt -PathType Container)) {
    git -C $repo worktree remove --force $wt 2>$null | Out-Null
    git -C $repo worktree prune 2>$null | Out-Null
    $wtCleaned = $true
  }
  if ($doPush) {
    git -C $repo push 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) { git -C $repo push -u origin $tgt 2>$null | Out-Null }
    if ($LASTEXITCODE -eq 0) { $pushed = $true }
  }
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  $h = (git -C $repo rev-parse --short HEAD 2>$null).Trim()
  OutJson ([PSCustomObject]@{
    status='already_merged'; branch=$tgt; source_branch=$src; commit_hash=$h;
    cleaned_ephemeral=@($cleanedEph); stashed=$stashed; worktree_cleaned=$wtCleaned; pushed=$pushed
  })
}

# 5. Attempt merge (--no-ff --no-commit)
$mergeMsg = "Merge ${src}: $msg"
$mOut = git -C $repo merge --no-ff --no-commit $src 2>&1
if ($LASTEXITCODE -eq 0) {
  CommitSafe $repo $mergeMsg | Out-Null
  if ($wt -and (Test-Path -LiteralPath $wt -PathType Container)) {
    git -C $repo worktree remove --force $wt 2>$null | Out-Null
    git -C $repo worktree prune 2>$null | Out-Null
    $wtCleaned = $true
  }
  if ($doPush) {
    git -C $repo push 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) { git -C $repo push -u origin $tgt 2>$null | Out-Null }
    if ($LASTEXITCODE -eq 0) { $pushed = $true }
  }
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  $h = (git -C $repo rev-parse --short HEAD 2>$null).Trim()
  OutJson ([PSCustomObject]@{
    status='merged_clean'; branch=$tgt; source_branch=$src; commit_hash=$h;
    cleaned_ephemeral=@($cleanedEph); stashed=$stashed; worktree_cleaned=$wtCleaned; pushed=$pushed
  })
}

# 6. Collect conflicted files for AI 3-way resolution (keeping MERGE_HEAD active)
$confList = @(git -C $repo diff --name-only --diff-filter=U 2>$null | Where-Object { $_ -and $_.Trim() -ne '' })
if ($confList.Count -eq 0) {
  git -C $repo merge --abort 2>$null | Out-Null
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  OutJson ([PSCustomObject]@{ status='abort_error'; error="合并分支 $src 到 $tgt 失败: $mOut" })
}
if ($confList.Count -gt 10) {
  git -C $repo merge --abort 2>$null | Out-Null
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  OutJson ([PSCustomObject]@{ status='abort_error'; error="冲突文件超过 10 个（共 $($confList.Count) 个），建议人工核对后合入" })
}

$blobs = @()
foreach ($cf in $confList) {
  $fp = Join-Path $repo $cf
  if (-not (Test-Path -LiteralPath $fp -PathType Leaf)) {
    git -C $repo merge --abort 2>$null | Out-Null
    if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
    OutJson ([PSCustomObject]@{ status='abort_error'; error="存在删除/修改型冲突文件 $cf，暂不支持自动合并" })
  }
  $bytes = [System.IO.File]::ReadAllBytes($fp)
  if ($bytes.Length -gt 98304 -or ($bytes -contains 0)) {
    git -C $repo merge --abort 2>$null | Out-Null
    if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
    OutJson ([PSCustomObject]@{ status='abort_error'; error="冲突文件 $cf 为二进制或超过 96KB，已自动回滚，请人工处理" })
  }
  $blobs += [PSCustomObject]@{
    path = ($cf -replace '\\','/')
    content_b64 = [Convert]::ToBase64String($bytes)
  }
}

OutJson ([PSCustomObject]@{
  status='needs_ai_resolve'; branch=$tgt; source_branch=$src;
  cleaned_ephemeral=@($cleanedEph); stashed=$stashed; conflicts=@($blobs)
})
`

	pyScript := `import base64, json, os, subprocess, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    cfg = json.load(fh)
repo = cfg["repo_dir"]
wt = cfg.get("worktree_dir") or ""
src = cfg.get("source_branch") or ""
tgt = cfg.get("target_branch") or "main"
msg = cfg.get("commit_msg") or "chore: auto-merge via ai-dev-platform"
do_push = bool(cfg.get("push"))

def run(d, args):
    p = subprocess.run(["git", "-C", d] + args, capture_output=True, text=True)
    return p.returncode, (p.stdout + p.stderr).strip()

def commit_safe(d, m):
    rc, out = run(d, ["commit", "-m", m])
    if rc != 0:
        rc, out = run(d, ["-c", "user.name=ai-dev-platform", "-c", "user.email=aidev@local", "commit", "-m", m])
    return rc, out

def is_eph(p):
    n = p.replace("\\", "/").lower()
    return n in ("test_server.log", "test_server.err.log") or n.endswith(".log") or n.endswith(".pid") or n.startswith(".aidev/")

def out(obj):
    print(json.dumps(obj, ensure_ascii=False))
    sys.exit(0)

if wt and os.path.isdir(wt):
    rc, br = run(wt, ["rev-parse", "--abbrev-ref", "HEAD"])
    if rc == 0 and br and br != "HEAD":
        src = br
    _, porc = run(wt, ["status", "--porcelain=v1"])
    if porc:
        run(wt, ["add", "-A"])
        run(wt, ["reset", "-q", "HEAD", "--", "test_server.log", "test_server.err.log"])
        _, stg = run(wt, ["diff", "--cached", "--name-only"])
        if stg:
            commit_safe(wt, msg)

_, cur_br = run(repo, ["rev-parse", "--abbrev-ref", "HEAD"])
if cur_br != tgt:
    rc, o = run(repo, ["checkout", tgt])
    if rc != 0:
        out({"status": "abort_error", "error": f"切换目标分支 {tgt} 失败: {o}"})

cleaned_eph = []
stashed = False
_, dirty = run(repo, ["status", "--porcelain=v1", "--untracked-files=no"])
eph_list = []
for ln in dirty.splitlines():
    if len(ln) < 4:
        continue
    fp = ln[3:].strip().strip('"')
    if " -> " in fp:
        fp = fp.split(" -> ")[-1].strip()
    if is_eph(fp):
        eph_list.append(fp)

if eph_list:
    gi = os.path.join(repo, ".gitignore")
    txt = open(gi, "r", encoding="utf-8").read() if os.path.isfile(gi) else ""
    adds = [ef.replace("\\", "/") for ef in eph_list if ef.replace("\\", "/") not in txt]
    if adds:
        if txt and not txt.endswith("\n"):
            txt += "\n"
        txt += "\n".join(adds) + "\n"
        with open(gi, "w", encoding="utf-8", newline="\n") as f:
            f.write(txt)
        run(repo, ["add", "--", ".gitignore"])
    for ef in eph_list:
        run(repo, ["rm", "--cached", "--ignore-unmatch", "--", ef])
        cleaned_eph.append(ef)
    _, stg = run(repo, ["diff", "--cached", "--name-only"])
    if stg:
        commit_safe(repo, "chore: ignore runtime log files before merge")

_, dirty2 = run(repo, ["status", "--porcelain=v1", "--untracked-files=no"])
if dirty2:
    rc, _ = run(repo, ["stash", "push", "-m", "aidev-auto-merge-guard"])
    stashed = (rc == 0)

_, ahead_s = run(repo, ["rev-list", "--count", f"{tgt}..{src}"])
ahead = int(ahead_s) if ahead_s.isdigit() else 0
wt_cleaned = False
pushed = False
if ahead <= 0:
    if wt and os.path.isdir(wt):
        run(repo, ["worktree", "remove", "--force", wt])
        run(repo, ["worktree", "prune"])
        wt_cleaned = True
    if do_push:
        rc, _ = run(repo, ["push"])
        if rc != 0:
            rc, _ = run(repo, ["push", "-u", "origin", tgt])
        pushed = (rc == 0)
    if stashed:
        run(repo, ["stash", "pop"])
    _, h = run(repo, ["rev-parse", "--short", "HEAD"])
    out({"status": "already_merged", "branch": tgt, "source_branch": src, "commit_hash": h, "cleaned_ephemeral": cleaned_eph, "stashed": stashed, "worktree_cleaned": wt_cleaned, "pushed": pushed})

merge_msg = f"Merge {src}: {msg}"
rc, mout = run(repo, ["merge", "--no-ff", "--no-commit", src])
if rc == 0:
    commit_safe(repo, merge_msg)
    if wt and os.path.isdir(wt):
        run(repo, ["worktree", "remove", "--force", wt])
        run(repo, ["worktree", "prune"])
        wt_cleaned = True
    if do_push:
        rcp, _ = run(repo, ["push"])
        if rcp != 0:
            rcp, _ = run(repo, ["push", "-u", "origin", tgt])
        pushed = (rcp == 0)
    if stashed:
        run(repo, ["stash", "pop"])
    _, h = run(repo, ["rev-parse", "--short", "HEAD"])
    out({"status": "merged_clean", "branch": tgt, "source_branch": src, "commit_hash": h, "cleaned_ephemeral": cleaned_eph, "stashed": stashed, "worktree_cleaned": wt_cleaned, "pushed": pushed})

_, confs_raw = run(repo, ["diff", "--name-only", "--diff-filter=U"])
confs = [x.strip() for x in confs_raw.splitlines() if x.strip()]
if not confs:
    run(repo, ["merge", "--abort"])
    if stashed:
        run(repo, ["stash", "pop"])
    out({"status": "abort_error", "error": f"合并分支 {src} 到 {tgt} 失败: {mout}"})
if len(confs) > 10:
    run(repo, ["merge", "--abort"])
    if stashed:
        run(repo, ["stash", "pop"])
    out({"status": "abort_error", "error": f"冲突文件超过 10 个（共 {len(confs)} 个），建议人工核对后合入"})

blobs = []
for cf in confs:
    fp = os.path.join(repo, cf)
    if not os.path.isfile(fp):
        run(repo, ["merge", "--abort"])
        if stashed:
            run(repo, ["stash", "pop"])
        out({"status": "abort_error", "error": f"存在删除/修改型冲突文件 {cf}，暂不支持自动合并"})
    data = open(fp, "rb").read()
    if len(data) > 98304 or b"\x00" in data:
        run(repo, ["merge", "--abort"])
        if stashed:
            run(repo, ["stash", "pop"])
        out({"status": "abort_error", "error": f"冲突文件 {cf} 为二进制或超过 96KB，已自动回滚，请人工处理"})
    blobs.append({"path": cf.replace("\\", "/"), "content_b64": base64.b64encode(data).decode("ascii")})

out({"status": "needs_ai_resolve", "branch": tgt, "source_branch": src, "cleaned_ephemeral": cleaned_eph, "stashed": stashed, "conflicts": blobs})`

	return psScript, pyScript, string(cfgBytes)
}

func buildAbortScripts(repoDir string, stashed bool) (string, string, string) {
	cfgBytes, _ := json.Marshal(map[string]any{"repo_dir": repoDir, "stashed": stashed})
	psScript := `param([string]$CfgPath)
$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$CfgAbs = (Resolve-Path -LiteralPath $CfgPath).Path
$cfg = [System.IO.File]::ReadAllText($CfgAbs, [System.Text.UTF8Encoding]::new($false)) | ConvertFrom-Json
git -C $cfg.repo_dir merge --abort 2>$null | Out-Null
if ($cfg.stashed) { git -C $cfg.repo_dir stash pop 2>$null | Out-Null }
Remove-Item -LiteralPath $CfgAbs -Force -ErrorAction SilentlyContinue
Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
Write-Output '{"aborted":true}'
`
	pyScript := `import json, subprocess, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    cfg = json.load(fh)
subprocess.run(["git", "-C", cfg["repo_dir"], "merge", "--abort"], capture_output=True)
if cfg.get("stashed"):
    subprocess.run(["git", "-C", cfg["repo_dir"], "stash", "pop"], capture_output=True)
print('{"aborted":true}')`
	return psScript, pyScript, string(cfgBytes)
}

func buildPhase3Scripts(repoDir, worktreeDir, sourceBranch, targetBranch, commitMsg string, push, stashed bool, resolved []conflictFileBlob) (string, string, string) {
	cfg := map[string]any{
		"repo_dir":      repoDir,
		"worktree_dir":  worktreeDir,
		"source_branch": sourceBranch,
		"target_branch": targetBranch,
		"commit_msg":    commitMsg,
		"push":          push,
		"stashed":       stashed,
		"files":         resolved,
	}
	cfgBytes, _ := json.Marshal(cfg)

	psScript := `param([string]$CfgPath)
$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$CfgAbs = (Resolve-Path -LiteralPath $CfgPath).Path
$cfg = [System.IO.File]::ReadAllText($CfgAbs, [System.Text.UTF8Encoding]::new($false)) | ConvertFrom-Json
$repo = [string]$cfg.repo_dir
$wt = [string]$cfg.worktree_dir
$src = [string]$cfg.source_branch
$tgt = [string]$cfg.target_branch
$msg = [string]$cfg.commit_msg
$doPush = [bool]$cfg.push
$stashed = [bool]$cfg.stashed

function OutJson($obj) {
  Remove-Item -LiteralPath $CfgAbs -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
  ConvertTo-Json -InputObject $obj -Compress -Depth 6
  exit 0
}
function CommitSafe($dir, $m) {
  $o = git -C $dir commit -m $m 2>&1
  if ($LASTEXITCODE -ne 0) {
    $o = git -C $dir -c user.name=ai-dev-platform -c user.email=aidev@local commit -m $m 2>&1
  }
  return $LASTEXITCODE
}

$applied = @()
foreach ($f in @($cfg.files)) {
  $rel = [string]$f.path
  $fp = Join-Path $repo $rel
  $parent = Split-Path -Parent $fp
  if ($parent -and -not (Test-Path -LiteralPath $parent)) { New-Item -ItemType Directory -Path $parent -Force | Out-Null }
  $bytes = [Convert]::FromBase64String([string]$f.content_b64)
  [System.IO.File]::WriteAllBytes($fp, $bytes)
  git -C $repo add -- $rel 2>$null | Out-Null
  $applied += $rel
}

$rem = @(git -C $repo diff --name-only --diff-filter=U 2>$null | Where-Object { $_ -and $_.Trim() -ne '' })
if ($rem.Count -gt 0) {
  git -C $repo merge --abort 2>$null | Out-Null
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  OutJson ([PSCustomObject]@{ status='abort_error'; error="仍有未解决冲突文件：$($rem -join '、')" })
}

$mergeMsg = "Merge ${src}: $msg (AI 自动解决冲突)"
$rc = CommitSafe $repo $mergeMsg
if ($rc -ne 0) {
  git -C $repo merge --abort 2>$null | Out-Null
  if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
  OutJson ([PSCustomObject]@{ status='abort_error'; error="提交冲突解决合并失败" })
}

$wtCleaned = $false
if ($wt -and (Test-Path -LiteralPath $wt -PathType Container)) {
  git -C $repo worktree remove --force $wt 2>$null | Out-Null
  git -C $repo worktree prune 2>$null | Out-Null
  $wtCleaned = $true
}
$pushed = $false
if ($doPush) {
  git -C $repo push 2>$null | Out-Null
  if ($LASTEXITCODE -ne 0) { git -C $repo push -u origin $tgt 2>$null | Out-Null }
  if ($LASTEXITCODE -eq 0) { $pushed = $true }
}
if ($stashed) { git -C $repo stash pop 2>$null | Out-Null }
$h = (git -C $repo rev-parse --short HEAD 2>$null).Trim()
OutJson ([PSCustomObject]@{
  status='resolved_and_merged'; branch=$tgt; commit_hash=$h;
  resolved_files=@($applied); worktree_cleaned=$wtCleaned; pushed=$pushed
})
`

	pyScript := `import base64, json, os, subprocess, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    cfg = json.load(fh)
repo = cfg["repo_dir"]
wt = cfg.get("worktree_dir") or ""
src = cfg.get("source_branch") or ""
tgt = cfg.get("target_branch") or "main"
msg = cfg.get("commit_msg") or "chore: auto-merge"
do_push = bool(cfg.get("push"))
stashed = bool(cfg.get("stashed"))

def run(d, args):
    p = subprocess.run(["git", "-C", d] + args, capture_output=True, text=True)
    return p.returncode, (p.stdout + p.stderr).strip()

def commit_safe(d, m):
    rc, out = run(d, ["commit", "-m", m])
    if rc != 0:
        rc, out = run(d, ["-c", "user.name=ai-dev-platform", "-c", "user.email=aidev@local", "commit", "-m", m])
    return rc, out

def out(obj):
    print(json.dumps(obj, ensure_ascii=False))
    sys.exit(0)

applied = []
for f in cfg.get("files", []):
    rel = f["path"]
    fp = os.path.join(repo, rel)
    os.makedirs(os.path.dirname(fp) or repo, exist_ok=True)
    with open(fp, "wb") as fh:
        fh.write(base64.b64decode(f["content_b64"]))
    run(repo, ["add", "--", rel])
    applied.append(rel)

_, rem_raw = run(repo, ["diff", "--name-only", "--diff-filter=U"])
rem = [x.strip() for x in rem_raw.splitlines() if x.strip()]
if rem:
    run(repo, ["merge", "--abort"])
    if stashed:
        run(repo, ["stash", "pop"])
    out({"status": "abort_error", "error": "仍有未解决冲突文件：" + "、".join(rem)})

rc, _ = commit_safe(repo, f"Merge {src}: {msg} (AI 自动解决冲突)")
if rc != 0:
    run(repo, ["merge", "--abort"])
    if stashed:
        run(repo, ["stash", "pop"])
    out({"status": "abort_error", "error": "提交冲突解决合并失败"})

wt_cleaned = False
if wt and os.path.isdir(wt):
    run(repo, ["worktree", "remove", "--force", wt])
    run(repo, ["worktree", "prune"])
    wt_cleaned = True
pushed = False
if do_push:
    rcp, _ = run(repo, ["push"])
    if rcp != 0:
        rcp, _ = run(repo, ["push", "-u", "origin", tgt])
    pushed = (rcp == 0)
if stashed:
    run(repo, ["stash", "pop"])
_, h = run(repo, ["rev-parse", "--short", "HEAD"])
out({"status": "resolved_and_merged", "branch": tgt, "commit_hash": h, "resolved_files": applied, "worktree_cleaned": wt_cleaned, "pushed": pushed})`

	return psScript, pyScript, string(cfgBytes)
}

func (s *Service) resolveConflictedFileWithAI(
	ctx context.Context,
	tenantID, userID, projectID, reqID uint64,
	reqTitle, targetBranch, sourceBranch, filePath, conflictedContent string,
) (string, error) {
	if s.aiResolveConflictFn != nil {
		return s.aiResolveConflictFn(ctx, filePath, conflictedContent, targetBranch, sourceBranch)
	}
	if s.llmSvc == nil {
		return "", errors.New("未初始化大模型服务，无法自动解决代码冲突")
	}
	ch, err := s.llmSvc.ResolveChannel(tenantID, 0)
	if err != nil {
		return "", fmt.Errorf("未配置可用的 AI 模型渠道，无法自动解决冲突：%v", err)
	}
	prompt := fmt.Sprintf(`你正在执行 Git 三方合并冲突自动解决任务。
- 目标主分支 (HEAD / ours)：%s
- 待合入需求分支 (theirs)：%s
- 当前需求：#%d %s
- 冲突文件路径：%s

严格要求：
1. 同时保留主分支（<<<<<<< HEAD）与需求分支（>>>>>>> %s）双方的有效功能、接口、文档、导入与测试用例，严禁丢失任意一方已上线或新开发的代码逻辑。
2. 仅解决冲突标记区（<<<<<<< ... ======= ... >>>>>>>），不要随意删改冲突区以外的正常代码。
3. 必须输出解决后的**完整文件内容**，且必须用 <resolved_file> 与 </resolved_file> 标签完整包裹，标签内严禁残留任何 Git 冲突标记（<<<<<<<、=======、>>>>>>>）。

以下是包含冲突标记的完整文件内容：
%s`, targetBranch, sourceBranch, reqID, reqTitle, filePath, sourceBranch, conflictedContent)

	aiCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	res, err := s.llmSvc.StreamChat(aiCtx, ch, "", []llm.ChatMessage{
		{
			Role:    "system",
			Content: "你是资深全栈架构师与 Git 合并专家。你精确融合双分支代码冲突，只输出包裹在 <resolved_file>...</resolved_file> 中的完整无冲突文件。",
		},
		{
			Role:    "user",
			Content: prompt,
		},
	}, nil)
	if err != nil {
		return "", fmt.Errorf("调用 AI 解决文件 %s 冲突失败：%v", filePath, err)
	}
	_ = s.llmSvc.RecordUsage(context.Background(), tenantID, projectID, reqID, userID, "git_conflict_resolve", res.ModelName, res.Usage)

	resolved := extractResolvedFileContent(res.Content)
	if err := validateResolvedFile(filePath, conflictedContent, resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// AutoMergeWithConflictResolution automatically cleans ephemeral runtime logs (e.g. test_server.log),
// safely stashes dirty main edits, and uses the platform LLM to perform 3-way conflict resolution
// whenever a requirement branch conflicts with the target branch.
func (s *Service) AutoMergeWithConflictResolution(
	tenantID, userID uint64,
	userName string,
	proj *model.Project,
	reqPtr *model.Requirement,
	agentID, repoDir, worktreeDir, sourceBranch, targetBranch, commitMsg string,
	push bool,
) (map[string]any, error) {
	if proj == nil || strings.TrimSpace(repoDir) == "" {
		return nil, errors.New("缺少项目或本地仓库目录，无法自动合并")
	}
	targetBranch = strings.TrimSpace(targetBranch)
	if targetBranch == "" {
		targetBranch = strings.TrimSpace(proj.DefaultBranch)
		if targetBranch == "" {
			targetBranch = "main"
		}
	}
	var reqID uint64
	reqTitle := proj.Name
	if reqPtr != nil {
		reqID = reqPtr.ID
		if strings.TrimSpace(reqPtr.Title) != "" {
			reqTitle = reqPtr.Title
		}
	}
	if strings.TrimSpace(sourceBranch) == "" && reqID > 0 {
		sourceBranch = fmt.Sprintf("feat/req-%d", reqID)
	}
	if strings.TrimSpace(commitMsg) == "" {
		if reqID > 0 {
			commitMsg = fmt.Sprintf("feat(req-%d): %s", reqID, reqTitle)
		} else {
			commitMsg = fmt.Sprintf("chore(%s): auto-merge", proj.Name)
		}
	}

	var node model.AgentNode
	if agentID != "" && s.db != nil {
		_ = s.db.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).First(&node).Error
	}
	isWin := strings.Contains(strings.ToLower(node.OS), "win") || (len(repoDir) >= 2 && repoDir[1] == ':')

	// Phase 1: Hygiene + Attempt Merge
	ps1, py1, cfg1 := buildPhase1Scripts(repoDir, worktreeDir, sourceBranch, targetBranch, commitMsg, push)
	ctx1, cancel1 := context.WithTimeout(context.Background(), 65*time.Second)
	out1, err := s.runScriptOnAgent(ctx1, agentID, repoDir, isWin, ps1, py1, cfg1)
	cancel1()
	if err != nil {
		return nil, fmt.Errorf("自动合并阶段一失败：%v", err)
	}
	json1 := extractJSONObj(out1)
	if json1 == "" {
		return nil, fmt.Errorf("解析自动合并状态失败：%s", out1)
	}
	var p1 phase1MergeResp
	if err := json.Unmarshal([]byte(json1), &p1); err != nil {
		return nil, fmt.Errorf("解析自动合并 JSON 失败：%v", err)
	}
	if p1.SourceBranch != "" {
		sourceBranch = p1.SourceBranch
	}

	recordLog := func(note string) {
		if reqID == 0 || s.db == nil {
			return
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      tenantID,
			RequirementID: reqID,
			ProjectID:     proj.ID,
			Action:        "git_conflict_resolved",
			Note:          note,
			CreatedBy:     userID,
			CreatedByName: userName,
			CreatedAt:     time.Now(),
		}).Error
	}

	switch p1.Status {
	case "abort_error":
		return nil, errors.New(p1.Error)
	case "already_merged", "merged_clean":
		note := fmt.Sprintf("已自动处理主分支运行日志/工作区并完成合并（%s → %s · Commit %s）", sourceBranch, targetBranch, p1.CommitHash)
		if len(p1.CleanedEphemeral) > 0 {
			note += fmt.Sprintf("；已自动忽略运行日志：%s", strings.Join(p1.CleanedEphemeral, "、"))
		}
		recordLog(note)
		return map[string]any{
			"committed":          true,
			"merged":             p1.Status == "merged_clean",
			"already_merged":     p1.Status == "already_merged",
			"auto_resolved":      true,
			"cleaned_ephemeral":  p1.CleanedEphemeral,
			"worktree_cleaned":   p1.WorktreeCleaned,
			"pushed":             p1.Pushed,
			"branch":             p1.Branch,
			"source_branch":      sourceBranch,
			"commit_hash":        p1.CommitHash,
			"agent_id":           agentID,
			"message":            note,
		}, nil
	case "needs_ai_resolve":
		// Phase 2: Resolve each conflicted file via LLM
		abortCleanup := func() {
			psA, pyA, cfgA := buildAbortScripts(repoDir, p1.Stashed)
			ctxA, cancelA := context.WithTimeout(context.Background(), 20*time.Second)
			_, _ = s.runScriptOnAgent(ctxA, agentID, repoDir, isWin, psA, pyA, cfgA)
			cancelA()
		}
		resolvedBlobs := make([]conflictFileBlob, 0, len(p1.Conflicts))
		for _, cf := range p1.Conflicts {
			rawBytes, decErr := base64.StdEncoding.DecodeString(cf.ContentB64)
			if decErr != nil {
				abortCleanup()
				return nil, fmt.Errorf("解码冲突文件 %s 内容失败：%v", cf.Path, decErr)
			}
			resolvedText, aiErr := s.resolveConflictedFileWithAI(
				context.Background(),
				tenantID, userID, proj.ID, reqID,
				reqTitle, targetBranch, sourceBranch, cf.Path, string(rawBytes),
			)
			if aiErr != nil {
				abortCleanup()
				return nil, fmt.Errorf("AI 自动解决冲突失败（已自动回滚主分支）：%v", aiErr)
			}
			resolvedBlobs = append(resolvedBlobs, conflictFileBlob{
				Path:       cf.Path,
				ContentB64: base64.StdEncoding.EncodeToString([]byte(resolvedText)),
			})
		}

		// Phase 3: Write resolved files, stage, commit merge, cleanup worktree
		ps3, py3, cfg3 := buildPhase3Scripts(repoDir, worktreeDir, sourceBranch, targetBranch, commitMsg, push, p1.Stashed, resolvedBlobs)
		ctx3, cancel3 := context.WithTimeout(context.Background(), 65*time.Second)
		out3, err3 := s.runScriptOnAgent(ctx3, agentID, repoDir, isWin, ps3, py3, cfg3)
		cancel3()
		if err3 != nil {
			abortCleanup()
			return nil, fmt.Errorf("写入 AI 冲突解决结果失败（已回滚）：%v", err3)
		}
		json3 := extractJSONObj(out3)
		if json3 == "" {
			abortCleanup()
			return nil, fmt.Errorf("解析合并提交结果失败：%s", out3)
		}
		var p3 phase3CommitResp
		if err := json.Unmarshal([]byte(json3), &p3); err != nil {
			abortCleanup()
			return nil, fmt.Errorf("解析合并结果 JSON 失败：%v", err)
		}
		if p3.Status != "resolved_and_merged" {
			return nil, errors.New(p3.Error)
		}
		note := fmt.Sprintf("AI 已自动解决 %d 个冲突文件并完成合并（%s → %s · Commit %s），冲突文件：%s",
			len(p3.ResolvedFiles), sourceBranch, targetBranch, p3.CommitHash, strings.Join(p3.ResolvedFiles, "、"))
		if len(p1.CleanedEphemeral) > 0 {
			note += fmt.Sprintf("；同步清理运行日志：%s", strings.Join(p1.CleanedEphemeral, "、"))
		}
		recordLog(note)
		return map[string]any{
			"committed":         true,
			"merged":            true,
			"auto_resolved":     true,
			"resolved_files":    p3.ResolvedFiles,
			"cleaned_ephemeral": p1.CleanedEphemeral,
			"worktree_cleaned":  p3.WorktreeCleaned,
			"pushed":            p3.Pushed,
			"branch":            p3.Branch,
			"source_branch":     sourceBranch,
			"commit_hash":       p3.CommitHash,
			"agent_id":          agentID,
			"message":           note,
		}, nil
	default:
		return nil, fmt.Errorf("未知的自动合并返回状态：%s", p1.Status)
	}
}

// AutoResolveRequirementMerge explicitly runs conflict-tolerant auto-merge for a requirement
// (single-repo or multi-repo), usable directly via API button or automatically during release.
func (s *Service) AutoResolveRequirementMerge(tenantID, userID uint64, userName string, reqID uint64, commitMsg string, push bool) (map[string]any, error) {
	var req model.Requirement
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, reqID).First(&req).Error; err != nil {
		return nil, errors.New("需求不存在")
	}
	var proj model.Project
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, req.ProjectID).First(&proj).Error; err != nil {
		return nil, errors.New("项目不存在")
	}
	defaultBranch := strings.TrimSpace(proj.DefaultBranch)
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	if strings.TrimSpace(commitMsg) == "" {
		commitMsg = fmt.Sprintf("feat(req-%d): %s", req.ID, req.Title)
	}

	var repoCnt int64
	s.db.Model(&model.ProjectRepo{}).Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, proj.ID, true).Count(&repoCnt)
	if repoCnt > 0 {
		return s.CommitRequirementMultiRepo(tenantID, userID, userName, reqID, nil, commitMsg, push, true, "")
	}

	target, _, err := s.ResolveOnlineTargetForUser(tenantID, userID, &proj, &req, "", proj.TestSessionName)
	if err != nil || target.AgentID == "" {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("当前无在线执行节点，无法自动解决冲突并合入")
	}
	if strings.TrimSpace(target.Workdir) == "" {
		return nil, errors.New("尚未配置本地代码目录")
	}
	hasRemoteGit := strings.TrimSpace(proj.GitURL) != "" || strings.EqualFold(strings.TrimSpace(proj.SourceMode), "remote_git")
	effectivePush := (push || target.AutoPushGit) && hasRemoteGit
	wtDir, wtBranch := resolveReqWorktreeForDir(&proj, target.Workdir, req.ID)
	if wtBranch == "" {
		wtBranch = fmt.Sprintf("feat/req-%d", req.ID)
	}
	return s.AutoMergeWithConflictResolution(
		tenantID, userID, userName, &proj, &req,
		target.AgentID, target.Workdir, wtDir, wtBranch, defaultBranch, commitMsg, effectivePush,
	)
}
