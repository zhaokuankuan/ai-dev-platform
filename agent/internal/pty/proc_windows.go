//go:build windows

package pty

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func (m *Manager) startPlatformProc(s *Session) (io.WriteCloser, []io.Reader, func(cols, rows int), bool, error) {
	shell := strings.TrimSpace(os.Getenv("AIDEV_SHELL"))
	if shell == "" {
		shell = "cmd.exe"
	}
	var cmd *exec.Cmd
	if strings.HasSuffix(strings.ToLower(shell), "cmd.exe") {
		cmd = exec.Command(shell, "/Q")
	} else {
		cmd = exec.Command(shell)
	}
	if wd := strings.TrimSpace(s.Workdir); wd != "" {
		wd = filepath.Clean(wd)
		if st, err := os.Stat(wd); err == nil && st.IsDir() {
			cmd.Dir = wd
		}
	}
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, false, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, nil, false, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, nil, false, err
	}

	s.mu.Lock()
	s.cmd = cmd
	s.mu.Unlock()

	if strings.TrimSpace(s.InitScript) != "" {
		_, _ = io.WriteString(stdin, s.InitScript+"\n")
	}
	return stdin, []io.Reader{stdout, stderr}, nil, false, nil
}
