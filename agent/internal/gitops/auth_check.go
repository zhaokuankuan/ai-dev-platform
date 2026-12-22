package gitops

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// GitAuth carries ephemeral per-RPC credentials for private remote Git operations.
// Credentials are NEVER persisted to .git/config or logged in command output.
type GitAuth struct {
	AuthType string `json:"auth_type"` // pat_https | ssh_key
	Username string `json:"username"`
	Secret   string `json:"secret"`
}

func runGitWithAuth(repoDir string, auth *GitAuth, args ...string) (string, error) {
	if auth == nil || strings.TrimSpace(auth.Secret) == "" {
		return runGit(repoDir, args...)
	}
	if repoDir == "" {
		repoDir = "."
	}
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var fullArgs []string
	var redactTokens []string

	if auth.AuthType == "ssh_key" {
		tmpFile, err := os.CreateTemp("", "aidev-ssh-*.key")
		if err != nil {
			return "", fmt.Errorf("创建临时 SSH 私钥文件失败: %v", err)
		}
		tmpPath := tmpFile.Name()
		keyData := strings.ReplaceAll(strings.TrimSpace(auth.Secret), "\r\n", "\n") + "\n"
		_, _ = tmpFile.WriteString(keyData)
		_ = tmpFile.Close()
		_ = os.Chmod(tmpPath, 0o600)
		defer os.Remove(tmpPath)

		sshPath := filepath.ToSlash(tmpPath)
		env = append(env, fmt.Sprintf("GIT_SSH_COMMAND=ssh -i \"%s\" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o BatchMode=yes", sshPath))
		fullArgs = append([]string{"-C", repoDir}, args...)
		redactTokens = append(redactTokens, strings.TrimSpace(auth.Secret))
	} else {
		user := strings.TrimSpace(auth.Username)
		if user == "" {
			user = "oauth2"
		}
		rawCred := user + ":" + strings.TrimSpace(auth.Secret)
		b64 := base64.StdEncoding.EncodeToString([]byte(rawCred))
		fullArgs = append([]string{"-C", repoDir, "-c", "http.extraHeader=Authorization: Basic " + b64}, args...)
		redactTokens = append(redactTokens, strings.TrimSpace(auth.Secret), b64)
	}

	cmd := exec.Command("git", fullArgs...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	cleaned := redactOutput(strings.TrimRight(string(out), "\r\n"), redactTokens)
	return cleaned, err
}

func runGitCloneWithAuth(auth *GitAuth, args ...string) (string, error) {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var fullArgs []string
	var redactTokens []string
	if auth != nil && strings.TrimSpace(auth.Secret) != "" {
		if auth.AuthType == "ssh_key" {
			tmpFile, err := os.CreateTemp("", "aidev-ssh-*.key")
			if err != nil {
				return "", fmt.Errorf("创建临时 SSH 私钥文件失败: %v", err)
			}
			tmpPath := tmpFile.Name()
			keyData := strings.ReplaceAll(strings.TrimSpace(auth.Secret), "\r\n", "\n") + "\n"
			_, _ = tmpFile.WriteString(keyData)
			_ = tmpFile.Close()
			_ = os.Chmod(tmpPath, 0o600)
			defer os.Remove(tmpPath)
			sshPath := filepath.ToSlash(tmpPath)
			env = append(env, fmt.Sprintf("GIT_SSH_COMMAND=ssh -i \"%s\" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o BatchMode=yes", sshPath))
			fullArgs = args
			redactTokens = append(redactTokens, strings.TrimSpace(auth.Secret))
		} else {
			user := strings.TrimSpace(auth.Username)
			if user == "" {
				user = "oauth2"
			}
			rawCred := user + ":" + strings.TrimSpace(auth.Secret)
			b64 := base64.StdEncoding.EncodeToString([]byte(rawCred))
			fullArgs = append([]string{"-c", "http.extraHeader=Authorization: Basic " + b64}, args...)
			redactTokens = append(redactTokens, strings.TrimSpace(auth.Secret), b64)
		}
	} else {
		fullArgs = args
	}
	cmd := exec.Command("git", fullArgs...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return redactOutput(strings.TrimRight(string(out), "\r\n"), redactTokens), err
}

func redactOutput(text string, tokens []string) string {
	for _, tk := range tokens {
		if tk != "" && len(tk) >= 4 {
			text = strings.ReplaceAll(text, tk, "***REDACTED***")
		}
	}
	return text
}

// runPreMergeCheck executes a project-configured pre-merge verification command (e.g. `go test ./...` or `npm run build`)
// inside dir with a 150s timeout. Returns trimmed output and error if non-zero exit.
func runPreMergeCheck(dir, checkCmd string) (string, error) {
	checkCmd = strings.TrimSpace(checkCmd)
	if checkCmd == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", checkCmd)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", checkCmd)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	outStr := strings.TrimSpace(string(out))
	if len(outStr) > 6000 {
		outStr = outStr[len(outStr)-6000:]
	}
	if err != nil {
		return outStr, fmt.Errorf("合入前预检命令执行失败（%s）：%v\n%s", checkCmd, err, outStr)
	}
	return outStr, nil
}
