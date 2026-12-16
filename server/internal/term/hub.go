package term

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// AgentFrame is the multiplexed JSON control/data frame over /api/v1/term/agent-ws.
type AgentFrame struct {
	Type        string          `json:"type"`
	ReqID       string          `json:"req_id,omitempty"`
	SessionName string          `json:"session_name,omitempty"`
	Data        string          `json:"data,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Cols        int             `json:"cols,omitempty"`
	Rows        int             `json:"rows,omitempty"`
	Error       string          `json:"error,omitempty"`
}

type agentConn struct {
	agentID  string
	tenantID uint64
	conn     *websocket.Conn
	writeMu  sync.Mutex
	closed   chan struct{}
}

func (a *agentConn) send(frame AgentFrame) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return a.conn.WriteJSON(frame)
}

type browserClient struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

func (b *browserClient) sendJSON(v any) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return b.conn.WriteJSON(v)
}

// ringBuffer stores recent terminal output lines for read_screen & replay.
type ringBuffer struct {
	mu   sync.Mutex
	buf  strings.Builder
	maxB int
}

func newRingBuffer(maxBytes int) *ringBuffer {
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	return &ringBuffer{maxB: maxBytes}
}

func (r *ringBuffer) Write(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.WriteString(s)
	if r.buf.Len() > r.maxB {
		cur := r.buf.String()
		r.buf.Reset()
		r.buf.WriteString(cur[len(cur)-r.maxB:])
	}
}

func (r *ringBuffer) Snapshot() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func (r *ringBuffer) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Reset()
}

type rpcResult struct {
	Payload json.RawMessage
	Err     error
}

type Hub struct {
	db        *gorm.DB
	telemetry store.TelemetryStore
	llmSvc    *llm.Service

	// Optional workflow lifecycle hooks
	OnSessionClosed   func(agentID, sessionName, reason string)
	OnSessionCLIState func(agentID, sessionName, state string)

	mu            sync.RWMutex
	agents        map[string]*agentConn
	browsers      map[string]map[*browserClient]struct{} // key: agentID + ":" + sessionName
	screens       map[string]*ringBuffer
	lastOutAt     map[string]time.Time // key: agentID + ":" + sessionName -> last PTY output/input timestamp
	activePresets map[string]uint64    // key: agentID + ":" + sessionName -> running preset ID

	rpcMu      sync.Mutex
	rpcWaiters map[string]chan rpcResult
}

func NewHub(db *gorm.DB, telemetry store.TelemetryStore, llmSvc *llm.Service) *Hub {
	h := &Hub{
		db:            db,
		telemetry:     telemetry,
		llmSvc:        llmSvc,
		agents:        make(map[string]*agentConn),
		browsers:      make(map[string]map[*browserClient]struct{}),
		screens:       make(map[string]*ringBuffer),
		lastOutAt:     make(map[string]time.Time),
		activePresets: make(map[string]uint64),
		rpcWaiters:    make(map[string]chan rpcResult),
	}
	// Reset stale online flags on server startup
	_ = db.Model(&model.AgentNode{}).Where("online = ?", true).Update("online", false).Error
	go h.timedInputLoop()
	return h
}

func sessKey(agentID, sessionName string) string {
	return agentID + ":" + sessionName
}

func (h *Hub) IsAgentOnline(agentID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.agents[agentID]
	return ok
}

func (h *Hub) OnlineAgentIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, 0, len(h.agents))
	for id := range h.agents {
		out = append(out, id)
	}
	return out
}

func (h *Hub) registerAgent(agentID string, tenantID uint64, conn *websocket.Conn) *agentConn {
	ac := &agentConn{
		agentID:  agentID,
		tenantID: tenantID,
		conn:     conn,
		closed:   make(chan struct{}),
	}
	h.mu.Lock()
	if old, ok := h.agents[agentID]; ok {
		_ = old.conn.Close()
	}
	h.agents[agentID] = ac
	h.mu.Unlock()

	now := time.Now()
	_ = h.db.Model(&model.AgentNode{}).Where("agent_id = ?", agentID).Updates(map[string]any{
		"online":       true,
		"last_seen_at": now,
	}).Error
	return ac
}

func (h *Hub) unregisterAgent(ac *agentConn) {
	h.mu.Lock()
	if cur, ok := h.agents[ac.agentID]; ok && cur == ac {
		delete(h.agents, ac.agentID)
		_ = h.db.Model(&model.AgentNode{}).Where("agent_id = ?", ac.agentID).Update("online", false).Error
	}
	h.mu.Unlock()
	close(ac.closed)
}

func (h *Hub) getOrCreateScreen(agentID, sessionName string) *ringBuffer {
	key := sessKey(agentID, sessionName)
	h.mu.Lock()
	defer h.mu.Unlock()
	rb, ok := h.screens[key]
	if !ok {
		rb = newRingBuffer(256 * 1024)
		h.screens[key] = rb
	}
	return rb
}

func (h *Hub) broadcastToBrowsers(agentID, sessionName string, payload any) {
	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	clients := make([]*browserClient, 0, len(h.browsers[key]))
	for bc := range h.browsers[key] {
		clients = append(clients, bc)
	}
	h.mu.RUnlock()
	for _, bc := range clients {
		_ = bc.sendJSON(payload)
	}
}

func (h *Hub) SetActivePreset(agentID, sessionName string, presetID uint64) {
	key := sessKey(agentID, sessionName)
	h.mu.Lock()
	if presetID == 0 {
		delete(h.activePresets, key)
	} else {
		h.activePresets[key] = presetID
	}
	h.mu.Unlock()
	h.broadcastToBrowsers(agentID, sessionName, map[string]any{
		"type":      "preset_state",
		"preset_id": presetID,
		"running":   presetID > 0,
	})
}

func (h *Hub) GetActivePreset(agentID, sessionName string) uint64 {
	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.activePresets[key]
}

func (h *Hub) ReadScreen(agentID, sessionName string, tailLines int) string {
	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	rb, ok := h.screens[key]
	h.mu.RUnlock()
	raw := ""
	if ok {
		raw = rb.Snapshot()
	}
	// Fallback to persisted term_log_records when in-memory ring buffer is empty (e.g. after server restart)
	if raw == "" && h.db != nil {
		var recs []model.TermLogRecord
		_ = h.db.Where("agent_id = ? AND session_name = ? AND direction = ?", agentID, sessionName, "out").
			Order("id DESC").Limit(400).Find(&recs).Error
		if len(recs) > 0 {
			var sb strings.Builder
			for i := len(recs) - 1; i >= 0; i-- {
				sb.WriteString(recs[i].Content)
			}
			raw = sb.String()
			if raw != "" {
				h.getOrCreateScreen(agentID, sessionName).Write(raw)
			}
		}
	}
	if raw == "" {
		return ""
	}
	if tailLines <= 0 {
		return raw
	}
	lines := strings.Split(raw, "\n")
	if len(lines) <= tailLines {
		return raw
	}
	return strings.Join(lines[len(lines)-tailLines:], "\n")
}

func (h *Hub) ClearScreen(agentID, sessionName string) {
	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	rb, ok := h.screens[key]
	h.mu.RUnlock()
	if ok {
		rb.Clear()
	}
}

func (h *Hub) AppendOutput(tenantID uint64, agentID, sessionName, data string) {
	rb := h.getOrCreateScreen(agentID, sessionName)
	rb.Write(data)

	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	clients := make([]*browserClient, 0, len(h.browsers[key]))
	for bc := range h.browsers[key] {
		clients = append(clients, bc)
	}
	h.mu.RUnlock()
	for _, bc := range clients {
		_ = bc.sendJSON(map[string]any{"type": "pty_out", "data": data})
	}

	if h.telemetry != nil && strings.TrimSpace(data) != "" {
		// Store clipped chunks for full-text search
		chunk := data
		if len(chunk) > 4096 {
			chunk = chunk[:4096]
		}
		_ = h.telemetry.RecordTermLog(context.Background(), &model.TermLogRecord{
			TenantID:    tenantID,
			AgentID:     agentID,
			SessionName: sessionName,
			Direction:   "out",
			Content:     chunk,
			RecordedAt:  time.Now(),
		})
	}
}

func (h *Hub) MarkSessionActivity(agentID, sessionName string) {
	if agentID == "" || sessionName == "" {
		return
	}
	key := sessKey(agentID, sessionName)
	h.mu.Lock()
	h.lastOutAt[key] = time.Now()
	h.mu.Unlock()
}

func (h *Hub) LastActivityAt(agentID, sessionName string) (time.Time, bool) {
	if agentID == "" || sessionName == "" {
		return time.Time{}, false
	}
	key := sessKey(agentID, sessionName)
	h.mu.RLock()
	t, ok := h.lastOutAt[key]
	h.mu.RUnlock()
	return t, ok
}

func (h *Hub) SendPTYInput(tenantID uint64, agentID, sessionName, data string) error {
	if data != "" {
		h.MarkSessionActivity(agentID, sessionName)
	}
	if h.telemetry != nil && data != "" {
		_ = h.telemetry.RecordTermLog(context.Background(), &model.TermLogRecord{
			TenantID:    tenantID,
			AgentID:     agentID,
			SessionName: sessionName,
			Direction:   "in",
			Content:     data,
			RecordedAt:  time.Now(),
		})
	}
	h.mu.RLock()
	ac, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		// Record locally in ring buffer as offline echo note when agent is disconnected
		h.AppendOutput(tenantID, agentID, sessionName, fmt.Sprintf("\r\n[离线缓存输入] %s", data))
		return errors.New("节点当前离线，输入未到达远端 PTY")
	}
	return ac.send(AgentFrame{
		Type:        "pty_in",
		SessionName: sessionName,
		Data:        data,
	})
}

func (h *Hub) ResizePTY(agentID, sessionName string, cols, rows int) error {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	h.mu.RLock()
	ac, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		return errors.New("agent offline")
	}
	return ac.send(AgentFrame{
		Type:        "pty_resize",
		SessionName: sessionName,
		Cols:        cols,
		Rows:        rows,
	})
}

// CallAgentRPC sends a request frame to an online agent and awaits its rpc_resp.
func (h *Hub) CallAgentRPC(ctx context.Context, agentID, frameType, sessionName string, payload any) (json.RawMessage, error) {
	h.mu.RLock()
	ac, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("节点 %s 当前离线", agentID)
	}

	reqID := randomHex(12)
	var rawPayload json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		rawPayload = b
	}
	ch := make(chan rpcResult, 1)
	h.rpcMu.Lock()
	h.rpcWaiters[reqID] = ch
	h.rpcMu.Unlock()
	defer func() {
		h.rpcMu.Lock()
		delete(h.rpcWaiters, reqID)
		h.rpcMu.Unlock()
	}()

	if err := ac.send(AgentFrame{
		Type:        frameType,
		ReqID:       reqID,
		SessionName: sessionName,
		Payload:     rawPayload,
	}); err != nil {
		return nil, err
	}

	var fallbackTimer <-chan time.Time
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		fallbackTimer = time.After(20 * time.Second)
	}
	select {
	case res := <-ch:
		return res.Payload, res.Err
	case <-ctx.Done():
		return nil, errors.New("节点响应超时")
	case <-ac.closed:
		return nil, errors.New("节点连接已断开")
	case <-fallbackTimer:
		return nil, errors.New("节点响应超时")
	}
}

func (h *Hub) SendFireAndForget(agentID, frameType, sessionName string, payload any) error {
	h.mu.RLock()
	ac, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("节点 %s 当前离线", agentID)
	}
	var rawPayload json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		rawPayload = b
	}
	return ac.send(AgentFrame{
		Type:        frameType,
		SessionName: sessionName,
		Payload:     rawPayload,
	})
}

func (h *Hub) handleAgentFrame(ac *agentConn, frame AgentFrame) {
	now := time.Now()
	switch frame.Type {
	case "heartbeat":
		var p struct {
			Hostname string `json:"hostname"`
			OS       string `json:"os"`
			Arch     string `json:"arch"`
			Version  string `json:"version"`
			PTYCount int    `json:"pty_count"`
		}
		_ = json.Unmarshal(frame.Payload, &p)
		updates := map[string]any{"online": true, "last_seen_at": now, "pty_count": p.PTYCount}
		if p.Hostname != "" {
			updates["hostname"] = p.Hostname
		}
		if p.OS != "" {
			updates["os"] = p.OS
		}
		if p.Arch != "" {
			updates["arch"] = p.Arch
		}
		if p.Version != "" {
			updates["agent_version"] = p.Version
		}
		_ = h.db.Model(&model.AgentNode{}).Where("agent_id = ?", ac.agentID).Updates(updates).Error

	case "metrics":
		var m struct {
			CPUPercent  float64 `json:"cpu_percent"`
			MemPercent  float64 `json:"mem_percent"`
			MemFreeGB   float64 `json:"mem_free_gb"`
			DiskPercent float64 `json:"disk_percent"`
			PTYCount    int     `json:"pty_count"`
			RTTMs       int64   `json:"rtt_ms"`
		}
		if json.Unmarshal(frame.Payload, &m) == nil {
			_ = h.db.Model(&model.AgentNode{}).Where("agent_id = ?", ac.agentID).Updates(map[string]any{
				"online":       true,
				"last_seen_at": now,
				"cpu_percent":  m.CPUPercent,
				"mem_percent":  m.MemPercent,
				"mem_free_gb":  m.MemFreeGB,
				"disk_percent": m.DiskPercent,
				"pty_count":    m.PTYCount,
			}).Error
			if h.telemetry != nil {
				_ = h.telemetry.RecordAgentMetric(context.Background(), &model.AgentMetricRecord{
					TenantID:    ac.tenantID,
					AgentID:     ac.agentID,
					CPUPercent:  m.CPUPercent,
					MemPercent:  m.MemPercent,
					DiskPercent: m.DiskPercent,
					PTYCount:    m.PTYCount,
					RTTMs:       m.RTTMs,
					RecordedAt:  now,
				})
			}
		}

	case "pty_out":
		if len(frame.Data) > 0 {
			h.MarkSessionActivity(ac.agentID, frame.SessionName)
		}
		h.AppendOutput(ac.tenantID, ac.agentID, frame.SessionName, frame.Data)

	case "cli_state":
		var st struct {
			State string `json:"state"`
		}
		if json.Unmarshal(frame.Payload, &st) == nil && st.State != "" {
			_ = h.db.Model(&model.TermSession{}).
				Where("agent_id = ? AND name = ?", ac.agentID, frame.SessionName).
				Updates(map[string]any{"cli_state": st.State, "cli_state_since": now}).Error
			h.broadcastToBrowsers(ac.agentID, frame.SessionName, map[string]any{
				"type":  "cli_state",
				"state": st.State,
			})
			if st.State == "idle" || st.State == "done" || st.State == "error" {
				if h.GetActivePreset(ac.agentID, frame.SessionName) > 0 {
					h.SetActivePreset(ac.agentID, frame.SessionName, 0)
				}
			}
			if h.OnSessionCLIState != nil {
				go h.OnSessionCLIState(ac.agentID, frame.SessionName, st.State)
			}
		}

	case "token_batch":
		var items []struct {
			ProjectID     uint64 `json:"project_id"`
			RequirementID uint64 `json:"requirement_id"`
			SessionName   string `json:"session_name"`
			ModelName     string `json:"model_name"`
			EventKey      string `json:"event_key"`
			InputTokens   int64  `json:"input_tokens"`
			OutputTokens  int64  `json:"output_tokens"`
			CacheRead     int64  `json:"cache_read"`
			CacheWrite5m  int64  `json:"cache_write_5m"`
			CacheWrite1h  int64  `json:"cache_write_1h"`
		}
		if json.Unmarshal(frame.Payload, &items) == nil && h.telemetry != nil {
			var ownerID uint64
			var nodeRow model.AgentNode
			if h.db.Select("owner_id").Where("tenant_id = ? AND agent_id = ?", ac.tenantID, ac.agentID).First(&nodeRow).Error == nil {
				ownerID = nodeRow.OwnerID
			}
			for _, it := range items {
				if it.InputTokens+it.OutputTokens+it.CacheRead+it.CacheWrite5m+it.CacheWrite1h <= 0 {
					continue
				}
				usage := llm.Usage{
					InputTokens:  it.InputTokens,
					OutputTokens: it.OutputTokens,
					CacheRead:    it.CacheRead,
					CacheWrite5m: it.CacheWrite5m,
					CacheWrite1h: it.CacheWrite1h,
				}
				var cost float64
				if h.llmSvc != nil {
					cost = h.llmSvc.CalculateCostCNY(ac.tenantID, it.ModelName, usage)
				}
				evKey := strings.TrimSpace(it.EventKey)
				if evKey != "" {
					var existing model.TokenUsageRecord
					err := h.db.Where("tenant_id = ? AND agent_id = ? AND event_key = ?", ac.tenantID, ac.agentID, evKey).First(&existing).Error
					if err == nil {
						// Deduplicate repeated streaming lines for the same message ID; update only if token totals grew
						existingTotal := existing.InputTokens + existing.OutputTokens + existing.CacheRead + existing.CacheWrite5m + existing.CacheWrite1h
						nextTotal := it.InputTokens + it.OutputTokens + it.CacheRead + it.CacheWrite5m + it.CacheWrite1h
						if nextTotal > existingTotal || it.OutputTokens > existing.OutputTokens {
							_ = h.db.Model(&existing).Updates(map[string]any{
								"model_name":     it.ModelName,
								"input_tokens":   it.InputTokens,
								"output_tokens":  it.OutputTokens,
								"cache_read":     it.CacheRead,
								"cache_write5m":  it.CacheWrite5m,
								"cache_write1h":  it.CacheWrite1h,
								"cost_cny":       cost,
								"recorded_at":    now,
							}).Error
						}
						continue
					}
				}
				_ = h.telemetry.RecordTokenUsage(context.Background(), &model.TokenUsageRecord{
					TenantID:      ac.tenantID,
					ProjectID:     it.ProjectID,
					RequirementID: it.RequirementID,
					Source:        "cli_jsonl",
					AgentID:       ac.agentID,
					SessionName:   it.SessionName,
					ModelName:     it.ModelName,
					InputTokens:   it.InputTokens,
					OutputTokens:  it.OutputTokens,
					CacheRead:     it.CacheRead,
					CacheWrite5m:  it.CacheWrite5m,
					CacheWrite1h:  it.CacheWrite1h,
					CostCNY:       cost,
					UserID:        ownerID,
					EventKey:      evKey,
					RecordedAt:    now,
				})
			}
		}

	case "plan_quota":
		var q struct {
			AccountEmail      string     `json:"account_email"`
			PlanTier          string     `json:"plan_tier"`
			Window5hPct       float64    `json:"window_5h_pct"`
			Window5hResetAt   *time.Time `json:"window_5h_reset_at"`
			Window7dPct       float64    `json:"window_7d_pct"`
			Window7dResetAt   *time.Time `json:"window_7d_reset_at"`
			ExtraUsageEnabled bool       `json:"extra_usage_enabled"`
			LoginExpired      bool       `json:"login_expired"`
		}
		if json.Unmarshal(frame.Payload, &q) == nil {
			if q.AccountEmail == "" {
				q.AccountEmail = ac.agentID + "@local"
			}
			var existing model.AgentPlanQuota
			err := h.db.Where("agent_id = ? AND account_email = ?", ac.agentID, q.AccountEmail).First(&existing).Error
			if err != nil {
				existing = model.AgentPlanQuota{
					TenantID:     ac.tenantID,
					AgentID:      ac.agentID,
					AccountEmail: q.AccountEmail,
				}
			}
			if q.PlanTier != "" {
				existing.PlanTier = q.PlanTier
			}
			existing.Window5hPct = q.Window5hPct
			existing.Window5hResetAt = q.Window5hResetAt
			existing.Window7dPct = q.Window7dPct
			existing.Window7dResetAt = q.Window7dResetAt
			existing.ExtraUsageEnabled = q.ExtraUsageEnabled
			existing.LoginExpired = q.LoginExpired
			existing.UpdatedAt = now
			_ = h.db.Save(&existing).Error
		}

	case "rule_scan_report":
		var rp struct {
			CommonFP       string `json:"common_fp"`
			LocalContent   string `json:"local_content"`
			CommonContent  string `json:"common_content"`
			LoadedVerified bool   `json:"loaded_verified"`
		}
		if json.Unmarshal(frame.Payload, &rp) == nil {
			var curVer model.GlobalRuleVersion
			_ = h.db.Where("tenant_id = ? AND is_current = ?", ac.tenantID, true).First(&curVer).Error
			var st model.AgentRuleState
			if err := h.db.Where("agent_id = ?", ac.agentID).First(&st).Error; err != nil {
				st = model.AgentRuleState{TenantID: ac.tenantID, AgentID: ac.agentID}
			}
			st.CommonFP = rp.CommonFP
			st.LocalContent = rp.LocalContent
			st.CommonContent = rp.CommonContent
			st.LoadedVerified = rp.LoadedVerified
			st.LastScannedAt = &now
			if st.Joined {
				if curVer.ID > 0 && rp.CommonFP == curVer.Fingerprint {
					st.SyncStatus = "synced"
				} else {
					st.SyncStatus = "pending"
				}
			} else {
				st.SyncStatus = "unjoined"
			}
			_ = h.db.Save(&st).Error
		}

	case "env_scan_report":
		var rp struct {
			SyncStatus  string   `json:"sync_status"`
			DriftedVars []string `json:"drifted_vars"`
		}
		if json.Unmarshal(frame.Payload, &rp) == nil {
			var st model.AgentEnvState
			if err := h.db.Where("agent_id = ?", ac.agentID).First(&st).Error; err != nil {
				st = model.AgentEnvState{TenantID: ac.tenantID, AgentID: ac.agentID}
			}
			st.SyncStatus = rp.SyncStatus
			if st.SyncStatus == "" {
				st.SyncStatus = "synced"
			}
			b, _ := json.Marshal(rp.DriftedVars)
			st.DriftedVarsJSON = string(b)
			st.LastScannedAt = &now
			_ = h.db.Save(&st).Error
		}

	case "rpc_resp":
		if frame.ReqID != "" {
			h.rpcMu.Lock()
			ch, ok := h.rpcWaiters[frame.ReqID]
			h.rpcMu.Unlock()
			if ok {
				var err error
				if frame.Error != "" {
					err = errors.New(frame.Error)
				}
				select {
				case ch <- rpcResult{Payload: frame.Payload, Err: err}:
				default:
				}
			}
		}
	}
}

func (h *Hub) subscribeBrowser(agentID, sessionName string, bc *browserClient) {
	key := sessKey(agentID, sessionName)
	h.mu.Lock()
	if h.browsers[key] == nil {
		h.browsers[key] = make(map[*browserClient]struct{})
	}
	h.browsers[key][bc] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) unsubscribeBrowser(agentID, sessionName string, bc *browserClient) {
	key := sessKey(agentID, sessionName)
	h.mu.Lock()
	if set, ok := h.browsers[key]; ok {
		delete(set, bc)
		if len(set) == 0 {
			delete(h.browsers, key)
		}
	}
	h.mu.Unlock()
}

func (h *Hub) timedInputLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		var due []model.TimedInput
		_ = h.db.Where("status = ? AND execute_at <= ?", "pending", time.Now()).Limit(50).Find(&due).Error
		for _, item := range due {
			data := item.Content
			if item.SendEnter && !strings.HasSuffix(data, "\n") && !strings.HasSuffix(data, "\r") {
				data += "\r"
			}
			status := "sent"
			if err := h.SendPTYInput(item.TenantID, item.AgentID, item.SessionName, data); err != nil {
				status = "failed"
			}
			_ = h.db.Model(&model.TimedInput{}).Where("id = ?", item.ID).Update("status", status).Error
		}
	}
}

// EnsureSession creates a DB session record and sends session_create to the online agent if available.
func (h *Hub) EnsureSession(tenantID, ownerID, projectID, reqID uint64, agentID, name, workdir, initScript string, env map[string]string) (*model.TermSession, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "s-" + randomHex(4)
	}
	now := time.Now()
	initialState := "idle"
	if strings.TrimSpace(initScript) != "" {
		initialState = "working"
	}
	var sess model.TermSession
	err := h.db.Where("agent_id = ? AND name = ?", agentID, name).First(&sess).Error
	if err != nil {
		sess = model.TermSession{
			TenantID:      tenantID,
			AgentID:       agentID,
			Name:          name,
			OwnerID:       ownerID,
			ProjectID:     projectID,
			RequirementID: reqID,
			Workdir:       workdir,
			Status:        "active",
			CLIState:      initialState,
			CLIStateSince: &now,
			InitScript:    initScript,
		}
		if err := h.db.Create(&sess).Error; err != nil {
			return nil, err
		}
	} else {
		sess.Status = "active"
		sess.CLIState = initialState
		sess.CLIStateSince = &now
		if workdir != "" {
			sess.Workdir = workdir
		}
		if initScript != "" {
			sess.InitScript = initScript
		}
		_ = h.db.Save(&sess).Error
	}

	h.MarkSessionActivity(agentID, name)
	if h.IsAgentOnline(agentID) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = h.CallAgentRPC(ctx, agentID, "session_create", name, map[string]any{
			"workdir":     workdir,
			"init_script": initScript,
			"cols":        120,
			"rows":        32,
			"env":         env,
		})
		// 会话重建后再次刷新活跃时间戳与状态，防止被替换的旧进程滞后上报的 done 误判新会话已退出
		h.MarkSessionActivity(agentID, name)
		afterNow := time.Now()
		_ = h.db.Model(&model.TermSession{}).
			Where("agent_id = ? AND name = ?", agentID, name).
			Updates(map[string]any{"status": "active", "cli_state": initialState, "cli_state_since": afterNow}).Error
	} else {
		h.AppendOutput(tenantID, agentID, name, fmt.Sprintf("[AI自动化开发平台 WebTerm] 会话 %s 已登记（节点 %s 当前离线，上线后自动接入 PTY）\r\n", name, agentID))
	}
	return &sess, nil
}

// CloseSession destroys the remote PTY, marks the DB TermSession closed, clears running preset state,
// and notifies subscribed browsers so the UI updates immediately.
func (h *Hub) CloseSession(agentID, sessionName, reason string) {
	agentID = strings.TrimSpace(agentID)
	sessionName = strings.TrimSpace(sessionName)
	if agentID == "" || sessionName == "" {
		return
	}
	h.SetActivePreset(agentID, sessionName, 0)
	_ = h.SendFireAndForget(agentID, "session_close", sessionName, nil)
	now := time.Now()
	var tenantID uint64
	var cur model.TermSession
	if h.db.Select("tenant_id").Where("agent_id = ? AND name = ?", agentID, sessionName).First(&cur).Error == nil {
		tenantID = cur.TenantID
	}
	traceReason := strings.TrimSpace(reason)
	if traceReason == "" {
		traceReason = "会话已关闭"
	}
	if tenantID > 0 {
		h.AppendOutput(tenantID, agentID, sessionName, fmt.Sprintf("\r\n\x1b[90m[AI自动化开发平台] %s（%s）\x1b[0m\r\n", traceReason, now.Format("2006-01-02 15:04:05")))
	}
	_ = h.db.Model(&model.TermSession{}).
		Where("agent_id = ? AND name = ?", agentID, sessionName).
		Updates(map[string]any{
			"status":          "closed",
			"cli_state":       "done",
			"cli_state_since": now,
		}).Error
	h.broadcastToBrowsers(agentID, sessionName, map[string]any{
		"type":   "session_closed",
		"reason": traceReason,
	})
	if h.OnSessionClosed != nil {
		go h.OnSessionClosed(agentID, sessionName, traceReason)
	}
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
