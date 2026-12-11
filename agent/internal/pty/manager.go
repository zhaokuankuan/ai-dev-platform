package pty

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

var (
	ansiRe       = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
	winPromptRe  = regexp.MustCompile(`^[A-Za-z]:\\[^<>|"?*\r\n]*>$`)
	unixPromptRe = regexp.MustCompile(`^[^\s@]+@[^\s:]+:[^$#]*[$#]$`)
	pyErrLineRe  = regexp.MustCompile(`^[a-z][a-z0-9_]*(error|exception):\s`)
)

type OutputCallback func(sessionName, data string)
type StateCallback func(sessionName, state string)

type Session struct {
	Name       string
	Workdir    string
	InitScript string
	Env        map[string]string

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	closed bool
	state  string
	hadErr bool
}

type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	onOut    OutputCallback
	onState  StateCallback
}

func NewManager(onOut OutputCallback, onState StateCallback) *Manager {
	return &Manager{
		sessions: make(map[string]*Session),
		onOut:    onOut,
		onState:  onState,
	}
}

func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

func (m *Manager) Create(name, workdir, initScript string, env map[string]string) error {
	m.mu.Lock()
	if old, ok := m.sessions[name]; ok {
		m.mu.Unlock()
		old.closeProc()
	} else {
		m.mu.Unlock()
	}

	s := &Session{
		Name:       name,
		Workdir:    workdir,
		InitScript: initScript,
		Env:        env,
	}
	if err := m.startSessionProc(s); err != nil {
		return err
	}
	m.mu.Lock()
	m.sessions[name] = s
	m.mu.Unlock()
	return nil
}

func (m *Manager) startSessionProc(s *Session) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		shell := os.Getenv("AIDEV_SHELL")
		if shell == "" {
			shell = "cmd.exe"
		}
		if strings.HasSuffix(strings.ToLower(shell), "cmd.exe") {
			cmd = exec.Command(shell, "/Q")
		} else {
			cmd = exec.Command(shell)
		}
	} else {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		cmd = exec.Command(shell, "-i")
	}

	if s.Workdir != "" {
		if st, err := os.Stat(s.Workdir); err == nil && st.IsDir() {
			cmd.Dir = s.Workdir
		}
	}
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	s.mu.Lock()
	s.cmd = cmd
	s.stdin = stdin
	s.closed = false
	s.hadErr = false
	s.mu.Unlock()

	if m.onOut != nil {
		m.onOut(s.Name, fmt.Sprintf("\r\n\x1b[32m[AI自动化开发平台 Agent] 已启动终端会话 %s (%s/%s)\x1b[0m\r\n", s.Name, runtime.GOOS, runtime.GOARCH))
	}
	if strings.TrimSpace(s.InitScript) != "" {
		m.setState(s, "working")
	} else {
		m.setState(s, "idle")
	}

	streamReader := func(r io.Reader) {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunk := string(buf[:n])
				// Normalize LF to CRLF for xterm.js rendering
				chunk = strings.ReplaceAll(chunk, "\r\n", "\n")
				chunk = strings.ReplaceAll(chunk, "\n", "\r\n")
				if m.onOut != nil {
					m.onOut(s.Name, chunk)
				}
				m.detectState(s, chunk)
			}
			if err != nil {
				break
			}
		}
	}
	go streamReader(stdout)
	go streamReader(stderr)
	go func() {
		_ = cmd.Wait()
		if m.onOut != nil {
			m.onOut(s.Name, "\r\n\x1b[33m[会话进程已退出]\x1b[0m\r\n")
		}
		m.setState(s, "done")
	}()

	if strings.TrimSpace(s.InitScript) != "" {
		_, _ = io.WriteString(stdin, s.InitScript+"\n")
	}
	return nil
}

func (m *Manager) setState(s *Session, next string) {
	if s == nil || next == "" {
		return
	}
	s.mu.Lock()
	if s.state == next {
		s.mu.Unlock()
		return
	}
	s.state = next
	s.mu.Unlock()
	if m.onState != nil {
		m.onState(s.Name, next)
	}
}

func classifyLine(rawLine string) string {
	clean := strings.TrimSpace(ansiRe.ReplaceAllString(rawLine, ""))
	if clean == "" {
		return ""
	}
	low := strings.ToLower(clean)

	// 1. Prompt return -> idle (unless an error occurred in the same command)
	if winPromptRe.MatchString(clean) || unixPromptRe.MatchString(clean) {
		return "prompt"
	}

	// 2. Interactive confirmation prompts (exclude config banners like "approval: never")
	if !strings.HasPrefix(low, "approval:") && !strings.Contains(low, "approval_policy") && !strings.Contains(low, "--approve") {
		if strings.Contains(low, "do you want to ") ||
			strings.Contains(low, "(y/n)") ||
			strings.Contains(low, "[y/n]") ||
			strings.Contains(low, "proceed? ") ||
			strings.Contains(low, "approve this") {
			return "asking"
		}
	}

	// 3. Explicit healthy/success signals clear transient errors
	if strings.Contains(low, " 200 ") ||
		strings.Contains(low, "succeeded in ") ||
		strings.HasPrefix(low, "listening on") ||
		strings.HasPrefix(low, "serving http") ||
		clean == "OK" ||
		(strings.HasPrefix(low, "ran ") && strings.Contains(low, " test")) {
		return "healthy"
	}

	// 4. Ignore common false-positive lines (source code, diffs, passing test names, 0 failed, PS flags)
	if strings.HasPrefix(clean, "+") ||
		strings.HasPrefix(clean, "-") ||
		strings.HasPrefix(clean, "//") ||
		strings.HasPrefix(clean, "#") ||
		strings.HasPrefix(clean, "\"") ||
		strings.Contains(low, "0 failed") ||
		strings.Contains(low, "failed=0") ||
		strings.Contains(low, "0 errors") ||
		strings.Contains(low, "-erroraction") ||
		strings.Contains(low, "errors='") ||
		strings.Contains(low, "errors=\"") ||
		strings.HasSuffix(low, "... ok") {
		return ""
	}

	// 5. Real runtime / CLI errors anchored at line start
	if strings.HasPrefix(low, "traceback (most recent call last):") ||
		strings.HasPrefix(low, "error:") ||
		strings.HasPrefix(low, "fatal:") ||
		strings.HasPrefix(low, "panic:") ||
		strings.HasPrefix(low, "npm err!") ||
		strings.HasPrefix(low, "unhandled ") ||
		pyErrLineRe.MatchString(low) ||
		strings.Contains(low, "build failed") ||
		strings.Contains(low, "command failed") {
		return "error"
	}

	return ""
}

func (m *Manager) detectState(s *Session, chunk string) {
	if s == nil {
		return
	}
	normalized := strings.ReplaceAll(chunk, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	sawPrompt := false
	for _, line := range lines {
		kind := classifyLine(line)
		switch kind {
		case "asking":
			m.setState(s, "asking")
			return
		case "error":
			s.mu.Lock()
			s.hadErr = true
			s.mu.Unlock()
			m.setState(s, "error")
			return
		case "healthy":
			s.mu.Lock()
			s.hadErr = false
			cur := s.state
			s.mu.Unlock()
			if cur == "error" || cur == "asking" || cur == "" {
				m.setState(s, "working")
			}
		case "prompt":
			sawPrompt = true
		}
	}
	if sawPrompt {
		s.mu.Lock()
		hadErr := s.hadErr
		s.mu.Unlock()
		if !hadErr {
			m.setState(s, "idle")
		}
	}
}

func (m *Manager) Write(name, data string) error {
	m.mu.RLock()
	s, ok := m.sessions[name]
	m.mu.RUnlock()
	if !ok {
		if err := m.Create(name, "", "", nil); err != nil {
			return err
		}
		m.mu.RLock()
		s = m.sessions[name]
		m.mu.RUnlock()
	}
	s.mu.Lock()
	if s.stdin == nil || s.closed {
		s.mu.Unlock()
		return fmt.Errorf("session %s closed", name)
	}
	// Translate CR to LF for piped shell stdin while echoing cleanly to xterm
	wire := strings.ReplaceAll(data, "\r", "\n")
	if m.onOut != nil {
		echo := strings.ReplaceAll(data, "\r", "\r\n")
		m.onOut(name, echo)
	}
	submitted := strings.ContainsAny(data, "\r\n")
	if submitted {
		s.hadErr = false
	}
	_, err := io.WriteString(s.stdin, wire)
	s.mu.Unlock()
	if err == nil && submitted {
		m.setState(s, "working")
	}
	return err
}

func (m *Manager) Restart(name string) error {
	m.mu.RLock()
	s, ok := m.sessions[name]
	m.mu.RUnlock()
	if !ok {
		return m.Create(name, "", "", nil)
	}
	s.closeProc()
	return m.startSessionProc(s)
}

func (m *Manager) Close(name string) {
	m.mu.Lock()
	s, ok := m.sessions[name]
	delete(m.sessions, name)
	m.mu.Unlock()
	if ok {
		s.closeProc()
	}
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = make(map[string]*Session)
	m.mu.Unlock()
	for _, s := range list {
		s.closeProc()
	}
}

func (s *Session) closeProc() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.stdin != nil {
		_ = s.stdin.Close()
		s.stdin = nil
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}
