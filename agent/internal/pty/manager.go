package pty

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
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
	s.mu.Unlock()

	if m.onOut != nil {
		m.onOut(s.Name, fmt.Sprintf("\r\n\x1b[32m[AI自动化开发平台 Agent] 已启动终端会话 %s (%s/%s)\x1b[0m\r\n", s.Name, runtime.GOOS, runtime.GOARCH))
	}
	if m.onState != nil {
		m.onState(s.Name, "idle")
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
				m.detectState(s.Name, chunk)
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
		if m.onState != nil {
			m.onState(s.Name, "done")
		}
	}()

	if strings.TrimSpace(s.InitScript) != "" {
		_, _ = io.WriteString(stdin, s.InitScript+"\n")
	}
	return nil
}

func (m *Manager) detectState(name, chunk string) {
	if m.onState == nil {
		return
	}
	low := strings.ToLower(chunk)
	switch {
	case strings.Contains(low, "do you want to") || strings.Contains(low, "(y/n)") || strings.Contains(low, "approve"):
		m.onState(name, "asking")
	case strings.Contains(low, "error:") || strings.Contains(low, "panic:") || strings.Contains(low, "failed"):
		m.onState(name, "error")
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
	defer s.mu.Unlock()
	if s.stdin == nil || s.closed {
		return fmt.Errorf("session %s closed", name)
	}
	// Translate CR to LF for piped shell stdin while echoing cleanly to xterm
	wire := strings.ReplaceAll(data, "\r", "\n")
	if m.onOut != nil {
		echo := strings.ReplaceAll(data, "\r", "\r\n")
		m.onOut(name, echo)
	}
	_, err := io.WriteString(s.stdin, wire)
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
