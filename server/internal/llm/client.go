package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/store"
	"gorm.io/gorm"
)

type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type Usage struct {
	InputTokens  int64
	OutputTokens int64
	CacheRead    int64
	CacheWrite5m int64
	CacheWrite1h int64
}

type StreamResult struct {
	Content   string
	ModelName string
	Usage     Usage
	CostCNY   float64
	Duration  time.Duration
}

type Service struct {
	db        *gorm.DB
	telemetry store.TelemetryStore
}

func NewService(db *gorm.DB, telemetry store.TelemetryStore) *Service {
	return &Service{db: db, telemetry: telemetry}
}

func (s *Service) ResolveChannel(tenantID, channelID uint64) (*model.ModelChannel, error) {
	var ch model.ModelChannel
	if channelID > 0 {
		if err := s.db.Where("tenant_id = ? AND id = ? AND enabled = ?", tenantID, channelID, true).First(&ch).Error; err == nil {
			_ = json.Unmarshal([]byte(ch.ModelsJSON), &ch.Models)
			return &ch, nil
		}
	}
	// Prefer enabled default channel, then any non-mock enabled channel, then mock
	if err := s.db.Where("tenant_id = ? AND enabled = ? AND is_default = ?", tenantID, true, true).Order("id DESC").First(&ch).Error; err == nil {
		_ = json.Unmarshal([]byte(ch.ModelsJSON), &ch.Models)
		return &ch, nil
	}
	if err := s.db.Where("tenant_id = ? AND enabled = ?", tenantID, true).Order("id DESC").First(&ch).Error; err != nil {
		return nil, errors.New("未找到可用的模型渠道，请先在「模型接入」页面配置")
	}
	_ = json.Unmarshal([]byte(ch.ModelsJSON), &ch.Models)
	return &ch, nil
}

func (s *Service) CalculateCostCNY(tenantID uint64, modelName string, u Usage) float64 {
	var price model.ModelPrice
	err := s.db.Where("tenant_id = ? AND model_name = ?", tenantID, modelName).First(&price).Error
	if err != nil {
		// Prefix match fallback
		var all []model.ModelPrice
		_ = s.db.Where("tenant_id = ?", tenantID).Find(&all).Error
		matched := false
		lower := strings.ToLower(modelName)
		for _, p := range all {
			if strings.Contains(lower, strings.ToLower(p.ModelName)) {
				price = p
				matched = true
				break
			}
		}
		if !matched {
			return 0
		}
	}
	raw := (float64(u.InputTokens)*price.InputPerM +
		float64(u.OutputTokens)*price.OutputPerM +
		float64(u.CacheRead)*price.CacheReadPerM +
		float64(u.CacheWrite5m)*price.CacheWrite5mPerM +
		float64(u.CacheWrite1h)*price.CacheWrite1hPerM) / 1_000_000.0
	if strings.EqualFold(price.Currency, "USD") {
		fx := price.USDToCNY
		if fx <= 0 {
			fx = 7.25
		}
		raw *= fx
	}
	return math.Round(raw*10000) / 10000
}

func (s *Service) RecordUsage(ctx context.Context, tenantID, projectID, reqID, userID uint64, source, modelName string, u Usage) float64 {
	cost := s.CalculateCostCNY(tenantID, modelName, u)
	_ = s.telemetry.RecordTokenUsage(ctx, &model.TokenUsageRecord{
		TenantID:      tenantID,
		ProjectID:     projectID,
		RequirementID: reqID,
		Source:        source,
		ModelName:     modelName,
		InputTokens:   u.InputTokens,
		OutputTokens:  u.OutputTokens,
		CacheRead:     u.CacheRead,
		CacheWrite5m:  u.CacheWrite5m,
		CacheWrite1h:  u.CacheWrite1h,
		CostCNY:       cost,
		UserID:        userID,
		RecordedAt:    time.Now(),
	})
	return cost
}

func (s *Service) StreamChat(
	ctx context.Context,
	ch *model.ModelChannel,
	modelName string,
	messages []ChatMessage,
	onDelta func(chunk string),
) (*StreamResult, error) {
	if modelName == "" && len(ch.Models) > 0 {
		modelName = ch.Models[0]
	}
	start := time.Now()
	switch ch.Provider {
	case "openai":
		return s.callOpenAIStream(ctx, ch, modelName, messages, start, onDelta)
	case "anthropic":
		return s.callAnthropic(ctx, ch, modelName, messages, start, onDelta)
	default:
		return s.callBuiltinDemo(ctx, modelName, messages, start, onDelta)
	}
}

func buildHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	tr := &http.Transport{}
	if strings.TrimSpace(proxyURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func (s *Service) callOpenAIStream(
	ctx context.Context,
	ch *model.ModelChannel,
	modelName string,
	messages []ChatMessage,
	start time.Time,
	onDelta func(chunk string),
) (*StreamResult, error) {
	endpoint := strings.TrimRight(ch.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		if !strings.HasSuffix(endpoint, "/v1") {
			endpoint += "/v1"
		}
		endpoint += "/chat/completions"
	}
	payload := map[string]any{
		"model":          modelName,
		"messages":       messages,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if ch.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+ch.APIKey)
	}
	client := buildHTTPClient(ch.ProxyURL, 5*time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("上游模型接口返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var sb strings.Builder
	var usage Usage
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if len(ev.Choices) > 0 && ev.Choices[0].Delta.Content != "" {
			chunk := ev.Choices[0].Delta.Content
			sb.WriteString(chunk)
			if onDelta != nil {
				onDelta(chunk)
			}
		}
		if ev.Usage != nil {
			usage.InputTokens = ev.Usage.PromptTokens
			usage.OutputTokens = ev.Usage.CompletionTokens
		}
	}
	content := sb.String()
	if usage.InputTokens == 0 {
		usage = estimateUsage(messages, content)
	}
	cost := s.CalculateCostCNY(ch.TenantID, modelName, usage)
	return &StreamResult{Content: content, ModelName: modelName, Usage: usage, CostCNY: cost, Duration: time.Since(start)}, nil
}

func (s *Service) callAnthropic(
	ctx context.Context,
	ch *model.ModelChannel,
	modelName string,
	messages []ChatMessage,
	start time.Time,
	onDelta func(chunk string),
) (*StreamResult, error) {
	endpoint := strings.TrimRight(ch.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/v1/messages") {
		endpoint += "/v1/messages"
	}
	var sysParts []string
	var apiMsgs []map[string]string
	for _, m := range messages {
		if m.Role == "system" {
			sysParts = append(sysParts, m.Content)
		} else {
			apiMsgs = append(apiMsgs, map[string]string{"role": m.Role, "content": m.Content})
		}
	}
	payload := map[string]any{
		"model":      modelName,
		"max_tokens": 16384,
		"system":     strings.Join(sysParts, "\n\n"),
		"messages":   apiMsgs,
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", ch.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	client := buildHTTPClient(ch.ProxyURL, 5*time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Anthropic 接口返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	var sb strings.Builder
	for _, c := range res.Content {
		sb.WriteString(c.Text)
	}
	text := sb.String()
	if onDelta != nil && text != "" {
		onDelta(text)
	}
	u := Usage{
		InputTokens:  res.Usage.InputTokens,
		OutputTokens: res.Usage.OutputTokens,
		CacheRead:    res.Usage.CacheReadInputTokens,
		CacheWrite5m: res.Usage.CacheCreationInputTokens,
	}
	cost := s.CalculateCostCNY(ch.TenantID, modelName, u)
	return &StreamResult{Content: text, ModelName: modelName, Usage: u, CostCNY: cost, Duration: time.Since(start)}, nil
}

// callBuiltinDemo provides a transparent, zero-key interactive assistant for local evaluation
// so SmartChat SSE streaming, tool modes, and draft extraction work immediately out of the box.
func (s *Service) callBuiltinDemo(
	ctx context.Context,
	modelName string,
	messages []ChatMessage,
	start time.Time,
	onDelta func(chunk string),
) (*StreamResult, error) {
	lastUser := ""
	sysHint := ""
	for _, m := range messages {
		if m.Role == "user" {
			lastUser = m.Content
		}
		if m.Role == "system" {
			sysHint = m.Content
		}
	}
	shortTitle := strings.TrimSpace(strings.Split(lastUser, "\n")[0])
	if runes := []rune(shortTitle); len(runes) > 36 {
		shortTitle = string(runes[:36])
	}
	if shortTitle == "" {
		shortTitle = "智能需求整理"
	}

	var reply string
	if strings.Contains(sysHint, "【实时进展数据】") {
		idx := strings.Index(sysHint, "【实时进展数据】")
		reply = fmt.Sprintf("### 项目进展分析报告\n\n基于平台实时数据已为你整理如下进展摘要：\n\n%s\n\n#### 行动建议\n1. 优先推动「待测试」与「待上线」积压需求完成验收闭环。\n2. 关注返工次数较多的功能区，建议补充自动化回归测试。\n\n> 当前由 **内置本地演示引擎** 响应；如需真实大模型深度分析，请在「模型接入」页面配置 OpenAI / Anthropic / DeepSeek 渠道并设为默认。", sysHint[idx:])
	} else {
		reply = fmt.Sprintf("### 需求分析与交付拆解：%s\n\n已结合您提供的业务描述与平台上下文完成梳理：\n\n1. **核心目标**：%s\n2. **建议交付拆分**：\n   - 明确数据模型、接口契约与双层 RBAC 权限校验点\n   - 实现核心业务逻辑与边界异常处理，并补充单元测试\n   - 完成前端交互与看板状态联动验收\n3. **右侧已自动生成结构化需求草稿**，您可以直接编辑点数/工期、点击「查重」检测相似需求，确认无误后一键正式录入项目看板。\n\n> 提示：当前运行在 **内置本地演示引擎**；在「模型接入」页面添加真实 API Key（OpenAI / Anthropic / DeepSeek / OpenRouter）并设为默认后，将自动切换真实流式大模型。", shortTitle, lastUser)
	}

	// Stream realistically in small chunks so SSE streaming & Stop button are genuinely exercisable
	runes := []rune(reply)
	step := 14
	for i := 0; i < len(runes); i += step {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		if onDelta != nil {
			onDelta(string(runes[i:end]))
		}
		time.Sleep(18 * time.Millisecond)
	}
	u := estimateUsage(messages, reply)
	return &StreamResult{
		Content:   reply,
		ModelName: modelName,
		Usage:     u,
		CostCNY:   0,
		Duration:  time.Since(start),
	}, nil
}

func estimateUsage(msgs []ChatMessage, out string) Usage {
	var inChars int
	for _, m := range msgs {
		inChars += len([]rune(m.Content))
	}
	outChars := len([]rune(out))
	return Usage{
		InputTokens:  int64(math.Max(16, float64(inChars)*1.3)),
		OutputTokens: int64(math.Max(16, float64(outChars)*1.3)),
	}
}
