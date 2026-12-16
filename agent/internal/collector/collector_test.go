package collector

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCollectorSkipsOldHistoryDeduplicatesStreamingAndPersistsState(t *testing.T) {
	tmp := t.TempDir()
	stateDir := filepath.Join(tmp, "state")
	logsDir := filepath.Join(tmp, "claude_projects")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Pre-existing old JSONL file (mtime in the past) must NOT be replayed on fresh agent startup
	oldFile := filepath.Join(logsDir, "old-session.jsonl")
	oldLine := `{"message":{"id":"msg_old","model":"claude-opus-4-7","usage":{"input_tokens":500,"output_tokens":1000,"cache_read_input_tokens":100000}}}` + "\n"
	if err := os.WriteFile(oldFile, []byte(oldLine), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Minute)
	_ = os.Chtimes(oldFile, past, past)

	c1 := NewWithStateDir(stateDir)
	if items := c1.CollectClaudeJSONLFromDir(logsDir); len(items) != 0 {
		t.Fatalf("expected 0 items from pre-existing old file, got %d: %+v", len(items), items)
	}

	// 2. Newly created session with duplicate streaming lines sharing the same message.id
	newFile := filepath.Join(logsDir, "live-session.jsonl")
	streamLines := "" +
		`{"message":{"id":"msg_01","model":"claude-sonnet-4-6","usage":{"input_tokens":10,"output_tokens":50,"cache_read_input_tokens":2000,"cache_creation":{"ephemeral_5m_input_tokens":300,"ephemeral_1h_input_tokens":100}}}}` + "\n" +
		`{"message":{"id":"msg_01","model":"claude-sonnet-4-6","usage":{"input_tokens":10,"output_tokens":420,"cache_read_input_tokens":2000,"cache_creation":{"ephemeral_5m_input_tokens":300,"ephemeral_1h_input_tokens":100}}}}` + "\n" +
		`{"message":{"id":"msg_01","model":"claude-sonnet-4-6","usage":{"input_tokens":10,"output_tokens":420,"cache_read_input_tokens":2000,"cache_creation":{"ephemeral_5m_input_tokens":300,"ephemeral_1h_input_tokens":100}}}}` + "\n"
	if err := os.WriteFile(newFile, []byte(streamLines), 0o644); err != nil {
		t.Fatal(err)
	}

	items := c1.CollectClaudeJSONLFromDir(logsDir)
	if len(items) != 1 {
		t.Fatalf("expected exactly 1 deduplicated item, got %d: %+v", len(items), items)
	}
	if items[0].EventKey != "msg_01" || items[0].OutputTokens != 420 || items[0].CacheWrite5m != 300 || items[0].CacheWrite1h != 100 {
		t.Fatalf("unexpected deduplicated item: %+v", items[0])
	}

	// 3. Restart collector from persisted stateDir -> must NOT re-emit already collected records
	c2 := NewWithStateDir(stateDir)
	if again := c2.CollectClaudeJSONLFromDir(logsDir); len(again) != 0 {
		t.Fatalf("expected 0 items after restart with persisted offsets, got %d: %+v", len(again), again)
	}
}
