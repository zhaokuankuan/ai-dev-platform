package pty

import (
	"sync"
	"testing"
	"time"
)

func TestClassifyLineAndStateRecovery(t *testing.T) {
	// False positives that previously triggered error/asking must be ignored
	ignored := []string{
		`approval: never`,
		`codex.cmd exec -s workspace-write -c approval_policy=never`,
		`Get-Command node -ErrorAction SilentlyContinue`,
		`s=base64.b64decode(os.environ['AIDEV_PROMPT_B64']).decode(errors='replace')`,
		`test_login_failed (test_service.ServiceTest) ... ok`,
		`12 passed, 0 failed`,
		`    "error": "none"`,
		`+ if err != nil { return errors.New("error: bad") }`,
	}
	for _, line := range ignored {
		if got := classifyLine(line); got == "error" || got == "asking" {
			t.Errorf("expected no error/asking for %q, got %q", line, got)
		}
	}

	// Real errors must be detected
	realErrors := []string{
		`Traceback (most recent call last):`,
		`ValueError: invalid key`,
		`error: unexpected argument '--full-auto' found`,
		`fatal: not a git repository`,
		`panic: runtime error: invalid memory address`,
	}
	for _, line := range realErrors {
		if got := classifyLine(line); got != "error" {
			t.Errorf("expected error for %q, got %q", line, got)
		}
	}

	// Prompt detection
	if got := classifyLine(`E:\git\AI-IM>`); got != "prompt" {
		t.Errorf("expected prompt for Windows prompt, got %q", got)
	}

	// Full recovery flow: error -> healthy -> working -> prompt -> idle
	var transitions []string
	mgr := NewManager(nil, func(_ string, st string) {
		transitions = append(transitions, st)
	})
	s := &Session{Name: "t1", state: "working"}
	mgr.detectState(s, "ValueError: bad key\r\nE:\\git\\AI-IM>")
	if s.state != "error" {
		t.Fatalf("expected error state, got %s", s.state)
	}
	// Simulating healthy server output clears error
	mgr.detectState(s, "127.0.0.1 - - [11/Dec/2026 09:40:00] \"GET / HTTP/1.1\" 200 -\r\n")
	if s.state != "working" || s.hadErr {
		t.Fatalf("expected working & hadErr=false after 200 log, got state=%s hadErr=%v", s.state, s.hadErr)
	}
	// Prompt return after clean execution transitions to idle
	mgr.detectState(s, "E:\\git\\AI-IM>")
	if s.state != "idle" {
		t.Fatalf("expected idle after prompt return, got %s", s.state)
	}
	if len(transitions) != 3 {
		t.Fatalf("expected 3 transitions (error, working, idle), got %v", transitions)
	}
}

func TestRecreateSessionDoesNotEmitStaleDone(t *testing.T) {
	var mu sync.Mutex
	var states []string
	mgr := NewManager(nil, func(_ string, st string) {
		mu.Lock()
		states = append(states, st)
		mu.Unlock()
	})
	defer mgr.CloseAll()

	if err := mgr.Create("wf-race", "", "", nil); err != nil {
		t.Fatalf("first Create failed: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	// Recreate with same session name -> old process killed must NOT emit "done"
	if err := mgr.Create("wf-race", "", "echo hello", nil); err != nil {
		t.Fatalf("second Create failed: %v", err)
	}
	time.Sleep(250 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	for _, st := range states {
		if st == "done" {
			t.Fatalf("expected no stale done state on session recreate, got states=%v", states)
		}
	}
}
