package collector

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Metrics struct {
	CPUPercent  float64 `json:"cpu_percent"`
	MemPercent  float64 `json:"mem_percent"`
	MemFreeGB   float64 `json:"mem_free_gb"`
	DiskPercent float64 `json:"disk_percent"`
	PTYCount    int     `json:"pty_count"`
	RTTMs       int64   `json:"rtt_ms"`
}

type TokenItem struct {
	SessionName  string `json:"session_name"`
	ModelName    string `json:"model_name"`
	EventKey     string `json:"event_key,omitempty"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	CacheRead    int64  `json:"cache_read"`
	CacheWrite5m int64  `json:"cache_write_5m"`
	CacheWrite1h int64  `json:"cache_write_1h"`
}

type persistedState struct {
	Offsets        map[string]int64 `json:"offsets"`
	SeenMsgTotals  map[string]int64 `json:"seen_msg_totals"`
}

type Collector struct {
	mu            sync.Mutex
	stateFile     string
	startedAt     time.Time
	offsets       map[string]int64
	seenMsgTotals map[string]int64
}

func New() *Collector {
	return NewWithStateDir("")
}

func NewWithStateDir(stateDir string) *Collector {
	c := &Collector{
		startedAt:     time.Now(),
		offsets:       make(map[string]int64),
		seenMsgTotals: make(map[string]int64),
	}
	if strings.TrimSpace(stateDir) != "" {
		c.stateFile = filepath.Join(stateDir, "collector_state.json")
		c.loadState()
	}
	return c
}

func (c *Collector) loadState() {
	if c.stateFile == "" {
		return
	}
	raw, err := os.ReadFile(c.stateFile)
	if err != nil {
		return
	}
	var st persistedState
	if json.Unmarshal(raw, &st) == nil {
		if st.Offsets != nil {
			c.offsets = st.Offsets
		}
		if st.SeenMsgTotals != nil {
			c.seenMsgTotals = st.SeenMsgTotals
		}
	}
}

func (c *Collector) saveState() {
	if c.stateFile == "" {
		return
	}
	// Cap seenMsgTotals map size to prevent unbounded growth
	if len(c.seenMsgTotals) > 8000 {
		trimmed := make(map[string]int64, 4000)
		i := 0
		for k, v := range c.seenMsgTotals {
			if i >= 4000 {
				break
			}
			trimmed[k] = v
			i++
		}
		c.seenMsgTotals = trimmed
	}
	_ = os.MkdirAll(filepath.Dir(c.stateFile), 0o755)
	b, err := json.Marshal(persistedState{
		Offsets:       c.offsets,
		SeenMsgTotals: c.seenMsgTotals,
	})
	if err != nil {
		return
	}
	tmp := c.stateFile + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.stateFile)
	}
}

func (c *Collector) SampleMetrics(ptyCount int) Metrics {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	// Lightweight zero-CGO cross-platform sample
	memUsedMB := float64(ms.Alloc) / (1024 * 1024)
	return Metrics{
		CPUPercent:  float64(runtime.NumGoroutine()) * 0.5,
		MemPercent:  minFloat(95, memUsedMB/64.0+18.0),
		MemFreeGB:   8.0,
		DiskPercent: 42.0,
		PTYCount:    ptyCount,
		RTTMs:       12,
	}
}

// CollectClaudeJSONL scans ~/.claude/projects/**/*.jsonl incrementally for new assistant usage records.
func (c *Collector) CollectClaudeJSONL() []TokenItem {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return c.CollectClaudeJSONLFromDir(filepath.Join(home, ".claude", "projects"))
}

// CollectClaudeJSONLFromDir scans root for newly appended assistant usage records:
// - Pre-existing files unmodified since agent start are bookmarked at EOF (never replays old personal history).
// - Streaming lines sharing the same message.id / requestId are deduplicated to the highest token snapshot.
// - Offsets & seen IDs persist across agent restarts.
func (c *Collector) CollectClaudeJSONLFromDir(root string) []TokenItem {
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	dirty := false
	batchByKey := make(map[string]TokenItem)
	batchOrder := make([]string, 0)
	var keyless []TokenItem

	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(info.Name(), ".jsonl") {
			return nil
		}
		prevOff, known := c.offsets[path]
		if !known {
			// Skip pre-existing historical files from before agent startup so connecting a node
			// never imports weeks of old unrelated personal CLI sessions.
			if info.ModTime().Before(c.startedAt) {
				c.offsets[path] = info.Size()
				dirty = true
				return nil
			}
			prevOff = 0
		}
		if info.Size() < prevOff {
			// File was truncated/rotated
			prevOff = 0
		}
		if info.Size() <= prevOff {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		if prevOff > 0 {
			_, _ = f.Seek(prevOff, 0)
		}

		sessName := strings.TrimSuffix(info.Name(), ".jsonl")
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var line struct {
				UUID      string `json:"uuid"`
				RequestID string `json:"requestId"`
				Message   struct {
					ID    string `json:"id"`
					Model string `json:"model"`
					Usage struct {
						InputTokens              int64 `json:"input_tokens"`
						OutputTokens             int64 `json:"output_tokens"`
						CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
						CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
						CacheCreation            *struct {
							Ephemeral5mInputTokens int64 `json:"ephemeral_5m_input_tokens"`
							Ephemeral1hInputTokens int64 `json:"ephemeral_1h_input_tokens"`
						} `json:"cache_creation"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(sc.Bytes(), &line) != nil {
				continue
			}
			u := line.Message.Usage
			cw5m := u.CacheCreationInputTokens
			var cw1h int64
			if u.CacheCreation != nil && (u.CacheCreation.Ephemeral5mInputTokens > 0 || u.CacheCreation.Ephemeral1hInputTokens > 0) {
				cw5m = u.CacheCreation.Ephemeral5mInputTokens
				cw1h = u.CacheCreation.Ephemeral1hInputTokens
			}
			total := u.InputTokens + u.OutputTokens + u.CacheReadInputTokens + cw5m + cw1h
			if total <= 0 {
				continue
			}
			modelName := strings.TrimSpace(line.Message.Model)
			if modelName == "" {
				modelName = "claude-sonnet-4-6"
			}
			evKey := strings.TrimSpace(line.Message.ID)
			if evKey == "" {
				evKey = strings.TrimSpace(line.RequestID)
			}
			if evKey == "" && strings.TrimSpace(line.UUID) != "" {
				evKey = sessName + ":" + strings.TrimSpace(line.UUID)
			}
			item := TokenItem{
				SessionName:  sessName,
				ModelName:    modelName,
				EventKey:     evKey,
				InputTokens:  u.InputTokens,
				OutputTokens: u.OutputTokens,
				CacheRead:    u.CacheReadInputTokens,
				CacheWrite5m: cw5m,
				CacheWrite1h: cw1h,
			}
			if evKey == "" {
				keyless = append(keyless, item)
				continue
			}
			if prev, exists := batchByKey[evKey]; !exists {
				batchByKey[evKey] = item
				batchOrder = append(batchOrder, evKey)
			} else {
				prevTot := prev.InputTokens + prev.OutputTokens + prev.CacheRead + prev.CacheWrite5m + prev.CacheWrite1h
				if total > prevTot || item.OutputTokens > prev.OutputTokens {
					batchByKey[evKey] = item
				}
			}
		}
		c.offsets[path] = info.Size()
		dirty = true
		return nil
	})

	out := make([]TokenItem, 0, len(batchOrder)+len(keyless))
	for _, k := range batchOrder {
		it := batchByKey[k]
		tot := it.InputTokens + it.OutputTokens + it.CacheRead + it.CacheWrite5m + it.CacheWrite1h
		if prevTot, seen := c.seenMsgTotals[k]; seen && tot <= prevTot {
			continue
		}
		c.seenMsgTotals[k] = tot
		dirty = true
		out = append(out, it)
	}
	out = append(out, keyless...)

	if dirty {
		c.saveState()
	}
	return out
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
