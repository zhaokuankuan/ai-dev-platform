package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/agent/internal/collector"
	agentfs "ai-dev-platform/agent/internal/fs"
	"ai-dev-platform/agent/internal/gitops"
	"ai-dev-platform/agent/internal/pty"
	"ai-dev-platform/agent/internal/syncer"
	"ai-dev-platform/agent/internal/testrunner"
	"github.com/gorilla/websocket"
)

const AgentVersion = "1.1.0-pty"

type Frame struct {
	Type        string          `json:"type"`
	ReqID       string          `json:"req_id,omitempty"`
	SessionName string          `json:"session_name,omitempty"`
	Data        string          `json:"data,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Cols        int             `json:"cols,omitempty"`
	Rows        int             `json:"rows,omitempty"`
	Error       string          `json:"error,omitempty"`
}

type Client struct {
	ServerURL   string
	AgentID     string
	DeviceToken string
	StateDir    string

	ptyMgr    *pty.Manager
	syncer    *syncer.Syncer
	collector *collector.Collector

	connMu sync.Mutex
	conn   *websocket.Conn
}

func NewClient(serverURL, agentID, deviceToken, stateDir string) *Client {
	c := &Client{
		ServerURL:   strings.TrimRight(serverURL, "/"),
		AgentID:     agentID,
		DeviceToken: deviceToken,
		StateDir:    stateDir,
		syncer:      syncer.New(stateDir),
		collector:   collector.NewWithStateDir(stateDir),
	}
	c.ptyMgr = pty.NewManager(
		func(sess, data string) {
			_ = c.sendFrame(Frame{Type: "pty_out", SessionName: sess, Data: data})
		},
		func(sess, state string) {
			b, _ := json.Marshal(map[string]string{"state": state})
			_ = c.sendFrame(Frame{Type: "cli_state", SessionName: sess, Payload: b})
		},
	)
	return c
}

func (c *Client) sendFrame(f Frame) error {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("disconnected")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return c.conn.WriteJSON(f)
}

func (c *Client) wsEndpoint() string {
	wsURL := c.ServerURL
	if strings.HasPrefix(wsURL, "https://") {
		wsURL = "wss://" + strings.TrimPrefix(wsURL, "https://")
	} else if strings.HasPrefix(wsURL, "http://") {
		wsURL = "ws://" + strings.TrimPrefix(wsURL, "http://")
	}
	return fmt.Sprintf("%s/api/v1/term/agent-ws?agent_id=%s&token=%s",
		wsURL, url.QueryEscape(c.AgentID), url.QueryEscape(c.DeviceToken))
}

func (c *Client) Run(ctx context.Context) {
	defer c.ptyMgr.CloseAll()
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.connectAndServe(ctx)
		if ctx.Err() != nil {
			return
		}
		log.Printf("[tunnel] 连接中断: %v，%s 后重连...", err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (c *Client) connectAndServe(ctx context.Context) error {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, c.wsEndpoint(), nil)
	if err != nil {
		return err
	}
	c.connMu.Lock()
	c.conn = conn
	c.connMu.Unlock()
	defer func() {
		c.connMu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.connMu.Unlock()
		_ = conn.Close()
	}()

	log.Printf("[tunnel] 已连接至平台控制面: %s (agent=%s)", c.ServerURL, c.AgentID)
	c.sendHeartbeat()

	stopTick := make(chan struct{})
	defer close(stopTick)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopTick:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.sendHeartbeat()
				m := c.collector.SampleMetrics(c.ptyMgr.Count())
				mb, _ := json.Marshal(m)
				_ = c.sendFrame(Frame{Type: "metrics", Payload: mb})
				if toks := c.collector.CollectClaudeJSONL(); len(toks) > 0 {
					tb, _ := json.Marshal(toks)
					_ = c.sendFrame(Frame{Type: "token_batch", Payload: tb})
				}
			}
		}
	}()

	for {
		var frame Frame
		if err := conn.ReadJSON(&frame); err != nil {
			return err
		}
		go c.handleFrame(frame)
	}
}

func (c *Client) sendHeartbeat() {
	host, _ := os.Hostname()
	b, _ := json.Marshal(map[string]any{
		"hostname":  host,
		"os":        runtime.GOOS,
		"arch":      runtime.GOARCH,
		"version":   AgentVersion,
		"pty_count": c.ptyMgr.Count(),
	})
	_ = c.sendFrame(Frame{Type: "heartbeat", Payload: b})
}

func (c *Client) replyRPC(reqID string, data any, err error) {
	if reqID == "" {
		return
	}
	f := Frame{Type: "rpc_resp", ReqID: reqID}
	if err != nil {
		f.Error = err.Error()
	} else if data != nil {
		b, _ := json.Marshal(data)
		f.Payload = b
	}
	_ = c.sendFrame(f)
}

func (c *Client) handleFrame(f Frame) {
	switch f.Type {
	case "session_create":
		var p struct {
			Workdir    string            `json:"workdir"`
			InitScript string            `json:"init_script"`
			Env        map[string]string `json:"env"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		err := c.ptyMgr.Create(f.SessionName, p.Workdir, p.InitScript, p.Env)
		c.replyRPC(f.ReqID, map[string]any{"ok": err == nil}, err)

	case "session_restart":
		err := c.ptyMgr.Restart(f.SessionName)
		c.replyRPC(f.ReqID, map[string]any{"ok": err == nil}, err)

	case "session_close":
		c.ptyMgr.Close(f.SessionName)
		c.replyRPC(f.ReqID, map[string]any{"ok": true}, nil)

	case "pty_in":
		_ = c.ptyMgr.Write(f.SessionName, f.Data)

	case "pty_resize":
		c.ptyMgr.Resize(f.SessionName, f.Cols, f.Rows)

	case "fs_list":
		var p struct{ Path string `json:"path"` }
		_ = json.Unmarshal(f.Payload, &p)
		res, err := agentfs.List(p.Path)
		c.replyRPC(f.ReqID, res, err)

	case "fs_read":
		var p struct{ Path string `json:"path"` }
		_ = json.Unmarshal(f.Payload, &p)
		res, err := agentfs.Read(p.Path)
		c.replyRPC(f.ReqID, res, err)

	case "fs_write":
		var p struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := agentfs.Write(p.Path, p.Content)
		c.replyRPC(f.ReqID, res, err)

	case "fs_mkdir":
		var p struct{ Path string `json:"path"` }
		_ = json.Unmarshal(f.Payload, &p)
		res, err := agentfs.Mkdir(p.Path)
		c.replyRPC(f.ReqID, res, err)

	case "worktree_create":
		var p struct {
			RepoDir      string          `json:"repo_dir"`
			WorktreePath string          `json:"worktree_path"`
			Branch       string          `json:"branch"`
			BaseBranch   string          `json:"base_branch"`
			FetchOrigin  bool            `json:"fetch_origin"`
			GitAuth      *gitops.GitAuth `json:"git_auth"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := gitops.CreateWorktreeWithAuth(p.RepoDir, p.WorktreePath, p.Branch, p.BaseBranch, p.FetchOrigin, p.GitAuth)
		c.replyRPC(f.ReqID, res, err)

	case "git_status_diff":
		var p struct {
			RepoDir       string `json:"repo_dir"`
			WorktreeDir   string `json:"worktree_dir"`
			DefaultBranch string `json:"default_branch"`
			MaxDiffBytes  int    `json:"max_diff_bytes"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := gitops.StatusAndDiff(p.RepoDir, p.WorktreeDir, p.DefaultBranch, p.MaxDiffBytes)
		c.replyRPC(f.ReqID, res, err)

	case "git_init_repo":
		var p struct {
			RepoDir       string `json:"repo_dir"`
			DefaultBranch string `json:"default_branch"`
			ProjectName   string `json:"project_name"`
			GitURL        string `json:"git_url"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := gitops.InitRepo(p.RepoDir, p.DefaultBranch, p.ProjectName, p.GitURL)
		c.replyRPC(f.ReqID, res, err)

	case "git_commit_push":
		go func(fr Frame) {
			var p struct {
				RepoDir          string          `json:"repo_dir"`
				WorktreeDir      string          `json:"worktree_dir"`
				SourceBranch     string          `json:"source_branch"`
				Message          string          `json:"message"`
				Push             bool            `json:"push"`
				MergeTo          string          `json:"merge_to"`
				CleanupWorktree  bool            `json:"cleanup_worktree"`
				GitAuth          *gitops.GitAuth `json:"git_auth"`
				PreMergeCheckCmd string          `json:"pre_merge_check_cmd"`
			}
			_ = json.Unmarshal(fr.Payload, &p)
			res, err := gitops.CommitAndPushWithOpts(p.RepoDir, p.WorktreeDir, p.SourceBranch, p.Message, p.Push, p.MergeTo, p.CleanupWorktree, p.GitAuth, p.PreMergeCheckCmd)
			c.replyRPC(fr.ReqID, res, err)
		}(f)

	case "git_ensure_branch":
		var p struct {
			RepoDir     string          `json:"repo_dir"`
			Branch      string          `json:"branch"`
			BaseBranch  string          `json:"base_branch"`
			FetchOrigin bool            `json:"fetch_origin"`
			GitAuth     *gitops.GitAuth `json:"git_auth"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := gitops.EnsureBranchWithAuth(p.RepoDir, p.Branch, p.BaseBranch, p.FetchOrigin, p.GitAuth)
		c.replyRPC(f.ReqID, res, err)

	case "git_clone_or_sync":
		go func(fr Frame) {
			var p struct {
				RepoDir       string          `json:"repo_dir"`
				GitURL        string          `json:"git_url"`
				DefaultBranch string          `json:"default_branch"`
				AutoPull      bool            `json:"auto_pull"`
				GitAuth       *gitops.GitAuth `json:"git_auth"`
			}
			_ = json.Unmarshal(fr.Payload, &p)
			res, err := gitops.CloneOrSyncRepoWithAuth(p.RepoDir, p.GitURL, p.DefaultBranch, p.AutoPull, p.GitAuth)
			c.replyRPC(fr.ReqID, res, err)
		}(f)

	case "http_health_check":
		var p struct {
			URL        string `json:"url"`
			TimeoutSec int    `json:"timeout_sec"`
			Workdir    string `json:"workdir"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		res, err := gitops.HealthCheck(p.URL, p.TimeoutSec, p.Workdir)
		c.replyRPC(f.ReqID, res, err)

	case "run_api_suite":
		go func(fr Frame) {
			var p testrunner.APISuiteReq
			_ = json.Unmarshal(fr.Payload, &p)
			res, err := testrunner.RunAPISuite(p)
			c.replyRPC(fr.ReqID, res, err)
		}(f)

	case "run_test_cmd":
		go func(fr Frame) {
			var p testrunner.TestCmdReq
			_ = json.Unmarshal(fr.Payload, &p)
			res, err := testrunner.RunTestCmd(p)
			c.replyRPC(fr.ReqID, res, err)
		}(f)

	case "run_e2e_playwright":
		go func(fr Frame) {
			var p testrunner.E2EReq
			_ = json.Unmarshal(fr.Payload, &p)
			res, err := testrunner.RunE2EPlaywright(p)
			c.replyRPC(fr.ReqID, res, err)
		}(f)

	case "sync_rules":
		var p struct {
			Fingerprint string `json:"fingerprint"`
			CommonMD    string `json:"common_md"`
			LocalMD     string `json:"local_md"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		if err := c.syncer.SyncRules(p.CommonMD, p.LocalMD, p.Fingerprint); err == nil {
			rp, _ := json.Marshal(map[string]any{
				"common_fp":       p.Fingerprint,
				"local_content":   p.LocalMD,
				"common_content":  p.CommonMD,
				"loaded_verified": true,
			})
			_ = c.sendFrame(Frame{Type: "rule_scan_report", Payload: rp})
		}

	case "sync_skills":
		var p struct {
			Name    string   `json:"name"`
			SkillMD string   `json:"skill_md"`
			Targets []string `json:"targets"`
			Enabled bool     `json:"enabled"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		_ = c.syncer.SyncSkill(p.Name, p.SkillMD, p.Targets, p.Enabled)

	case "sync_env":
		var p struct {
			Files map[string]map[string]string `json:"files"`
		}
		_ = json.Unmarshal(f.Payload, &p)
		if err := c.syncer.SyncEnv(p.Files); err == nil {
			rp, _ := json.Marshal(map[string]any{"sync_status": "synced", "drifted_vars": []string{}})
			_ = c.sendFrame(Frame{Type: "env_scan_report", Payload: rp})
		}
	}
}
