//go:build !windows

package pty

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	creackpty "github.com/creack/pty"
)

func (m *Manager) startPlatformProc(s *Session) (io.WriteCloser, []io.Reader, func(cols, rows int), bool, error) {
	shell := strings.TrimSpace(os.Getenv("AIDEV_SHELL"))
	if shell == "" {
		shell = strings.TrimSpace(os.Getenv("SHELL"))
	}
	if shell == "" {
		if runtime.GOOS == "darwin" {
			if _, err := os.Stat("/bin/zsh"); err == nil {
				shell = "/bin/zsh"
			}
		}
		if shell == "" {
			if _, err := os.Stat("/bin/bash"); err == nil {
				shell = "/bin/bash"
			} else {
				shell = "/bin/sh"
			}
		}
	}

	// Launch interactive shell inside a real kernel PTY so zsh/bash prompts, echo,
	// history, Ctrl+C, arrow keys, and interactive CLIs (codex/claude) work natively.
	cmd := exec.Command(shell, "-i")
	if s.Workdir != "" {
		if st, err := os.Stat(s.Workdir); err == nil && st.IsDir() {
			cmd.Dir = s.Workdir
		}
	}
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"LANG=en_US.UTF-8",
		"LC_ALL=en_US.UTF-8",
	)
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	ptmx, err := creackpty.StartWithSize(cmd, &creackpty.Winsize{
		Rows: 32,
		Cols: 120,
	})
	if err != nil {
		return nil, nil, nil, false, err
	}

	s.mu.Lock()
	s.cmd = cmd
	s.mu.Unlock()

	resizeFn := func(cols, rows int) {
		if cols <= 0 || rows <= 0 {
			return
		}
		_ = creackpty.Setsize(ptmx, &creackpty.Winsize{
			Cols: uint16(cols),
			Rows: uint16(rows),
		})
	}

	if strings.TrimSpace(s.InitScript) != "" {
		initCmd := s.InitScript
		go func() {
			// Give interactive zsh/bash a brief moment to initialize rc files before feeding init command
			time.Sleep(300 * time.Millisecond)
			s.mu.Lock()
			closed := s.closed
			w := s.stdin
			s.mu.Unlock()
			if !closed && w != nil {
				_, _ = io.WriteString(w, initCmd+"\n")
			}
		}()
	}

	return ptmx, []io.Reader{ptmx}, resizeFn, true, nil
}
