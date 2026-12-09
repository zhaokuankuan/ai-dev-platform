package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"ai-dev-platform/agent/internal/tunnel"
)

type Credentials struct {
	ServerURL   string `json:"server_url"`
	AgentID     string `json:"agent_id"`
	DeviceToken string `json:"device_token"`
}

func main() {
	defaultState := filepath.Join(userHome(), ".aidev-agent")
	serverURL := flag.String("server", "http://localhost:8080", "AI自动化开发平台服务端地址")
	enrollCode := flag.String("enroll", "", "首次对接码 (EC-XXXX)")
	nodeName := flag.String("name", "", "节点显示名称（默认使用主机名）")
	stateDir := flag.String("state-dir", defaultState, "Agent 本地状态与配置目录")
	flag.Parse()

	if err := os.MkdirAll(*stateDir, 0o700); err != nil {
		log.Fatalf("创建状态目录失败: %v", err)
	}

	credPath := filepath.Join(*stateDir, "credentials.json")
	var creds Credentials
	if raw, err := os.ReadFile(credPath); err == nil {
		_ = json.Unmarshal(raw, &creds)
	}

	if *enrollCode != "" || creds.AgentID == "" || creds.DeviceToken == "" {
		if *enrollCode == "" {
			log.Fatalf("未检测到本地设备凭据，请使用 -enroll <对接码> 完成首次绑定")
		}
		enrolled, err := enroll(*serverURL, *enrollCode, *nodeName)
		if err != nil {
			log.Fatalf("节点对接失败: %v", err)
		}
		creds = *enrolled
		raw, _ := json.MarshalIndent(creds, "", "  ")
		_ = os.WriteFile(credPath, raw, 0o600)
		log.Printf("节点对接成功！AgentID=%s，凭据已保存至 %s", creds.AgentID, credPath)
	}

	if creds.ServerURL == "" {
		creds.ServerURL = *serverURL
	}

	fmt.Printf("=================================================\n")
	fmt.Printf(" AI自动化开发平台 执行节点 Agent (%s)\n", tunnel.AgentVersion)
	fmt.Printf(" AgentID : %s\n", creds.AgentID)
	fmt.Printf(" 控制面   : %s\n", creds.ServerURL)
	fmt.Printf(" 状态目录 : %s\n", *stateDir)
	fmt.Printf("=================================================\n")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := tunnel.NewClient(creds.ServerURL, creds.AgentID, creds.DeviceToken, *stateDir)
	client.Run(ctx)
}

func enroll(serverURL, code, name string) (*Credentials, error) {
	host, _ := os.Hostname()
	if strings.TrimSpace(name) == "" {
		name = host
	}
	body, _ := json.Marshal(map[string]string{
		"code":     code,
		"name":     name,
		"hostname": host,
		"os":       runtime.GOOS,
		"arch":     runtime.GOARCH,
		"version":  tunnel.AgentVersion,
	})
	endpoint := strings.TrimRight(serverURL, "/") + "/api/v1/term/enroll"
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Code int `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			AgentID     string `json:"agent_id"`
			DeviceToken string `json:"device_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Code != 0 || parsed.Data.AgentID == "" {
		return nil, fmt.Errorf("解析对接响应失败: %s", string(raw))
	}
	return &Credentials{
		ServerURL:   strings.TrimRight(serverURL, "/"),
		AgentID:     parsed.Data.AgentID,
		DeviceToken: parsed.Data.DeviceToken,
	}, nil
}

func userHome() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}
