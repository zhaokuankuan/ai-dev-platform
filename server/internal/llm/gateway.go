package llm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

// RegisterGatewayRoutes registers the authenticated streaming LLM gateway under /api/v1/llm-gateway/:channel_id/*subpath
// so remote developer CLI nodes (Codex / Claude / OpenAI-compatible tools) can access server-side channels
// (including 127.0.0.1 upstream proxies like Sub2API) using short-lived scoped MCP keys without ever exposing
// upstream master API keys or requiring per-laptop CLI login.
func (h *Handler) RegisterGatewayRoutes(apiV1 *gin.RouterGroup) {
	apiV1.Any("/llm-gateway/:channel_id/*subpath", h.HandleGatewayProxy)
}

func extractGatewayToken(c *gin.Context) string {
	if authz := strings.TrimSpace(c.GetHeader("Authorization")); authz != "" {
		if len(authz) > 7 && strings.EqualFold(authz[:7], "bearer ") {
			return strings.TrimSpace(authz[7:])
		}
		return authz
	}
	if k := strings.TrimSpace(c.GetHeader("x-api-key")); k != "" {
		return k
	}
	if k := strings.TrimSpace(c.GetHeader("x-goog-api-key")); k != "" {
		return k
	}
	return ""
}

func (h *Handler) authenticateGatewayKey(raw string) (*model.MCPKey, uint64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, 0, errors.New("缺少网关访问凭证（Authorization / x-api-key）")
	}
	sum := sha256.Sum256([]byte(raw))
	hashHex := hex.EncodeToString(sum[:])

	var key model.MCPKey
	if err := h.db.Where("key_hash = ?", hashHex).First(&key).Error; err != nil {
		return nil, 0, errors.New("网关访问凭证无效")
	}
	if !key.Enabled {
		return nil, 0, errors.New("网关访问凭证已禁用")
	}
	if key.ExpiresAt != nil && key.ExpiresAt.Before(time.Now()) {
		return nil, 0, errors.New("网关访问凭证已过期")
	}
	now := time.Now()
	_ = h.db.Model(&model.MCPKey{}).Where("id = ?", key.ID).Update("last_used_at", now).Error

	var projectID uint64
	if strings.TrimSpace(key.ProjectIDsJSON) != "" {
		var pids []uint64
		if json.Unmarshal([]byte(key.ProjectIDsJSON), &pids) == nil && len(pids) > 0 {
			projectID = pids[0]
		}
	}
	if projectID == 0 && key.BoundReqID > 0 {
		var req model.Requirement
		if h.db.Select("project_id").Where("id = ?", key.BoundReqID).First(&req).Error == nil {
			projectID = req.ProjectID
		}
	}
	return &key, projectID, nil
}

// JoinGatewayUpstreamURL cleanly joins a channel BaseURL with a proxied subpath while deduplicating /v1.
func JoinGatewayUpstreamURL(baseURL, subpath, rawQuery string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return "", errors.New("渠道 BaseURL 为空")
	}
	sp := "/" + strings.TrimLeft(strings.TrimSpace(subpath), "/")
	if strings.HasSuffix(strings.ToLower(base), "/v1") &&
		(strings.EqualFold(sp, "/v1") || strings.HasPrefix(strings.ToLower(sp), "/v1/")) {
		sp = sp[3:]
		if sp == "" {
			sp = "/"
		}
	}
	target := base + sp
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("上游渠道地址非法")
	}
	return target, nil
}

func buildStreamingGatewayClient(proxyURL string) *http.Client {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 180 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
		DisableCompression:    true, // preserve raw SSE / UTF-8 stream for instant flushing & passive metering
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	} else {
		// Bypass host HTTP_PROXY for local loopback upstream proxies (e.g. 127.0.0.1:18080)
		tr.Proxy = nil
	}
	return &http.Client{
		Transport: tr,
		Timeout:   0, // rely on request context cancellation so multi-minute SSE streams never time out mid-stream
	}
}

var gatewayHopHeaders = map[string]bool{
	"connection":          true,
	"keep-alive":          true,
	"proxy-authenticate":  true,
	"proxy-authorization": true,
	"te":                  true,
	"trailers":            true,
	"transfer-encoding":   true,
	"upgrade":             true,
	"host":                true,
	"content-length":      true,
	"accept-encoding":     true,
	"authorization":       true,
	"x-api-key":           true,
	"x-goog-api-key":      true,
}

func (h *Handler) HandleGatewayProxy(c *gin.Context) {
	if c.Request.Method == http.MethodOptions {
		c.Status(http.StatusNoContent)
		return
	}
	key, projectID, err := h.authenticateGatewayKey(extractGatewayToken(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": gin.H{
				"message": err.Error(),
				"type":    "authentication_error",
				"code":    "invalid_api_key",
			},
		})
		return
	}

	chID, err := strconv.ParseUint(strings.TrimSpace(c.Param("channel_id")), 10, 64)
	if err != nil || chID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"message": "无效的模型渠道 ID",
				"type":    "invalid_request_error",
			},
		})
		return
	}

	var ch model.ModelChannel
	if err := h.db.Where("tenant_id = ? AND id = ? AND enabled = ?", key.TenantID, chID, true).First(&ch).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": gin.H{
				"message": "模型渠道不存在或未启用",
				"type":    "invalid_request_error",
			},
		})
		return
	}
	if strings.TrimSpace(ch.BaseURL) == "" || strings.TrimSpace(ch.APIKey) == "" {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": gin.H{
				"message": "该模型渠道尚未完整配置 BaseURL 或 API Key",
				"type":    "server_error",
			},
		})
		return
	}

	subpath := c.Param("subpath")
	isAnthropicReq := strings.EqualFold(ch.Provider, "anthropic") || strings.Contains(strings.ToLower(subpath), "/messages")
	isCountTokensReq := c.Request.Method == http.MethodPost && strings.HasSuffix(strings.ToLower(strings.TrimRight(subpath, "/")), "/count_tokens")

	var rawBody []byte
	if c.Request.Body != nil {
		rawBody, _ = io.ReadAll(io.LimitReader(c.Request.Body, 16*1024*1024))
	}

	var reqMeta struct {
		Model string `json:"model"`
	}
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &reqMeta)
	}

	// 预算熔断检查：在转发至上游大模型前阻断超额消费并通知工作流及时释放槽位
	var budRes BudgetCheckResult
	if !isCountTokensReq && h.svc != nil {
		budRes = h.svc.CheckBudget(key.TenantID, projectID, key.BoundReqID, key.UserID)
		if budRes.Blocked {
			if h.svc.OnBudgetBlocked != nil {
				go h.svc.OnBudgetBlocked(key.TenantID, projectID, key.BoundReqID, key.UserID, budRes.Reason)
			}
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"message": budRes.Reason,
					"type":    "budget_exceeded",
					"code":    "budget_exceeded",
				},
			})
			return
		}
	}

	var candidates []channelCandidate
	if h.svc != nil {
		candidates = h.svc.ResolveCandidateChannels(&ch, reqMeta.Model, true)
	}
	if len(candidates) == 0 {
		candidates = []channelCandidate{{Channel: ch, ModelName: strings.TrimSpace(reqMeta.Model)}}
	}

	var (
		resp          *http.Response
		respBodyRead  io.Reader
		usedCand      channelCandidate
		lastDialErr   error
	)
	for idx, cand := range candidates {
		upstreamURL, uErr := JoinGatewayUpstreamURL(cand.Channel.BaseURL, subpath, c.Request.URL.RawQuery)
		if uErr != nil {
			lastDialErr = uErr
			if idx < len(candidates)-1 {
				continue
			}
			c.JSON(http.StatusBadGateway, gin.H{
				"error": gin.H{"message": uErr.Error(), "type": "server_error"},
			})
			return
		}

		candModel := strings.TrimSpace(cand.ModelName)
		candBody := rawBody
		if len(candBody) > 0 && candModel != "" && candModel != strings.TrimSpace(reqMeta.Model) {
			candBody = rewriteJSONModel(candBody, candModel)
		}

		// When Claude Code CLI calls a Gemini model via Anthropic /v1/messages on an upstream aggregator
		// (e.g. Sub2API Antigravity), Google rejects Claude Code's default system boilerplate and
		// Anthropic-only beta fields with 429 RESOURCE_EXHAUSTED.
		isGeminiViaAnthropic := isAnthropicReq && strings.Contains(strings.ToLower(candModel), "gemini")
		if isGeminiViaAnthropic && len(candBody) > 0 && !isCountTokensReq {
			candBody = sanitizeClaudeRequestForGemini(candBody)
		}

		var bodyReader io.Reader
		if len(candBody) > 0 {
			bodyReader = bytes.NewReader(candBody)
		}
		upReq, rErr := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, upstreamURL, bodyReader)
		if rErr != nil {
			lastDialErr = rErr
			if idx < len(candidates)-1 {
				continue
			}
			c.JSON(http.StatusBadGateway, gin.H{
				"error": gin.H{"message": "构造上游请求失败", "type": "server_error"},
			})
			return
		}

		for k, vals := range c.Request.Header {
			lk := strings.ToLower(k)
			if gatewayHopHeaders[lk] {
				continue
			}
			if isGeminiViaAnthropic && (lk == "anthropic-beta" || lk == "x-app" || strings.HasPrefix(lk, "x-claude-")) {
				continue
			}
			for _, v := range vals {
				upReq.Header.Add(k, v)
			}
		}
		if upReq.Header.Get("Content-Type") == "" && len(candBody) > 0 {
			upReq.Header.Set("Content-Type", "application/json")
		}
		if isAnthropicReq {
			upReq.Header.Set("x-api-key", strings.TrimSpace(cand.Channel.APIKey))
			upReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cand.Channel.APIKey))
			if upReq.Header.Get("anthropic-version") == "" {
				upReq.Header.Set("anthropic-version", "2023-06-01")
			}
		} else {
			upReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cand.Channel.APIKey))
		}

		client := buildStreamingGatewayClient(cand.Channel.ProxyURL)
		curResp, dErr := client.Do(upReq)
		if dErr != nil {
			lastDialErr = dErr
			if h.svc != nil {
				h.svc.RecordChannelOutcome(cand.Channel.ID, 0, dErr.Error())
			}
			if idx < len(candidates)-1 && c.Request.Context().Err() == nil {
				continue
			}
			c.JSON(http.StatusBadGateway, gin.H{
				"error": gin.H{
					"message": fmt.Sprintf("平台网关连接上游渠道失败：%v", dErr),
					"type":    "server_error",
				},
			})
			return
		}

		// 若上游返回 429/502/503/504/529 或 402/403 余额不足（billing_error），记录渠道错误并在未吐出字节前自动切到备选渠道；
		// 若全部备选渠道均因余额/计费受限失败，立即通知工作流转为待介入，避免任务继续假挂在「运行中」。
		isRetryable := isRetryableUpstreamStatus(curResp.StatusCode)
		maybeBilling := curResp.StatusCode == http.StatusPaymentRequired || curResp.StatusCode == http.StatusForbidden
		if !isCountTokensReq && (isRetryable || maybeBilling) {
			snippetBytes, _ := io.ReadAll(io.LimitReader(curResp.Body, 1024))
			snippet := strings.TrimSpace(string(snippetBytes))
			billingErr := isBillingOrQuotaStatus(curResp.StatusCode, snippet)
			if isRetryable || billingErr {
				if h.svc != nil {
					h.svc.RecordChannelOutcome(cand.Channel.ID, curResp.StatusCode, snippet)
				}
				if idx < len(candidates)-1 {
					_, _ = io.Copy(io.Discard, io.LimitReader(curResp.Body, 4096))
					_ = curResp.Body.Close()
					continue
				}
				if billingErr && h.svc != nil && h.svc.OnBudgetBlocked != nil && key.BoundReqID > 0 {
					reason := fmt.Sprintf("上游模型渠道「%s」余额不足或计费受限 (HTTP %d：%s)，已自动转为待介入并释放并发槽位", cand.Channel.Name, curResp.StatusCode, summarizeUpstreamErr(snippet))
					go h.svc.OnBudgetBlocked(key.TenantID, projectID, key.BoundReqID, key.UserID, reason)
				}
			} else if h.svc != nil {
				h.svc.RecordChannelOutcome(cand.Channel.ID, curResp.StatusCode, snippet)
			}
			resp = curResp
			respBodyRead = io.MultiReader(bytes.NewReader(snippetBytes), curResp.Body)
			usedCand = cand
			break
		}

		if h.svc != nil && !isCountTokensReq {
			h.svc.RecordChannelOutcome(cand.Channel.ID, curResp.StatusCode, "")
		}
		resp = curResp
		respBodyRead = curResp.Body
		usedCand = cand
		break
	}
	if resp == nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"error": gin.H{
				"message": fmt.Sprintf("所有可用模型渠道均不可达：%v", lastDialErr),
				"type":    "server_error",
			},
		})
		return
	}
	defer resp.Body.Close()

	// Graceful fallback for Claude CLI /v1/messages/count_tokens when upstream aggregator does not implement count_tokens
	if isCountTokensReq && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
		_, _ = io.Copy(io.Discard, io.LimitReader(respBodyRead, 4096))
		est := len(rawBody) / 4
		if est < 1 {
			est = 1
		}
		c.JSON(http.StatusOK, gin.H{"input_tokens": est})
		return
	}

	for k, vals := range resp.Header {
		if gatewayHopHeaders[strings.ToLower(k)] {
			continue
		}
		for _, v := range vals {
			c.Writer.Header().Add(k, v)
		}
	}
	c.Writer.Header().Set("X-AIDev-Channel-Used", strconv.FormatUint(usedCand.Channel.ID, 10))
	if usedCand.Channel.ID != ch.ID {
		c.Writer.Header().Set("X-AIDev-Fallback-From", strconv.FormatUint(ch.ID, 10))
	}
	if budRes.WarnMsg != "" {
		c.Writer.Header().Set("X-AIDev-Budget-Warn", "1")
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	isSSE := strings.Contains(ct, "text/event-stream")
	if isSSE {
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("X-Accel-Buffering", "no")
	}
	c.Status(resp.StatusCode)

	trackerProvider := strings.ToLower(strings.TrimSpace(usedCand.Channel.Provider))
	if isAnthropicReq {
		trackerProvider = "anthropic"
	}
	flusher, canFlush := c.Writer.(http.Flusher)
	trackModel := strings.TrimSpace(usedCand.ModelName)
	if trackModel == "" {
		trackModel = strings.TrimSpace(reqMeta.Model)
	}
	tracker := &gatewayUsageTracker{
		modelName: trackModel,
		reqBytes:  len(rawBody),
		provider:  trackerProvider,
		isSSE:     isSSE,
	}

	buf := make([]byte, 32*1024)
	for {
		n, rErr := respBodyRead.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = c.Writer.Write(chunk)
			if canFlush {
				flusher.Flush()
			}
			tracker.Observe(chunk)
		}
		if rErr != nil {
			break
		}
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 && c.Request.Method == http.MethodPost && h.svc != nil {
		modelName, u := tracker.Finalize()
		if modelName != "" && (u.InputTokens+u.OutputTokens+u.CacheRead+u.CacheWrite5m+u.CacheWrite1h) > 0 {
			go h.svc.RecordUsage(context.Background(), key.TenantID, projectID, key.BoundReqID, key.UserID, "cli_gateway", modelName, u)
		}
	}
}

type gatewayUsageTracker struct {
	modelName  string
	provider   string
	isSSE      bool
	reqBytes   int
	respBytes  int
	sseCarry   string
	jsonBuf    bytes.Buffer
	usage      Usage
	hasExact   bool
	outputText int
}

func (t *gatewayUsageTracker) Observe(chunk []byte) {
	t.respBytes += len(chunk)
	if !t.isSSE {
		if t.jsonBuf.Len() < 256*1024 {
			remain := 256*1024 - t.jsonBuf.Len()
			if len(chunk) > remain {
				t.jsonBuf.Write(chunk[:remain])
			} else {
				t.jsonBuf.Write(chunk)
			}
		}
		return
	}
	t.sseCarry += string(chunk)
	lastNL := strings.LastIndex(t.sseCarry, "\n")
	if lastNL < 0 {
		if len(t.sseCarry) > 512*1024 {
			t.sseCarry = ""
		}
		return
	}
	complete := t.sseCarry[:lastNL+1]
	t.sseCarry = t.sseCarry[lastNL+1:]
	for _, line := range strings.Split(complete, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		t.parsePayload([]byte(payload))
	}
}

func (t *gatewayUsageTracker) parsePayload(data []byte) {
	var evt struct {
		Type     string `json:"type"`
		Model    string `json:"model"`
		Delta    any    `json:"delta"`
		Response *struct {
			Model string `json:"model"`
			Usage *struct {
				InputTokens        int64 `json:"input_tokens"`
				OutputTokens       int64 `json:"output_tokens"`
				PromptTokens       int64 `json:"prompt_tokens"`
				CompletionTokens   int64 `json:"completion_tokens"`
				InputTokensDetails *struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		} `json:"response"`
		Message *struct {
			Model string `json:"model"`
			Usage *struct {
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
		Usage *struct {
			InputTokens         int64 `json:"input_tokens"`
			OutputTokens        int64 `json:"output_tokens"`
			PromptTokens        int64 `json:"prompt_tokens"`
			CompletionTokens    int64 `json:"completion_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			InputTokensDetails *struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &evt) != nil {
		return
	}
	if evt.Model != "" {
		t.modelName = evt.Model
	}
	if s, ok := evt.Delta.(string); ok {
		t.outputText += len(s)
	}
	if evt.Response != nil {
		if evt.Response.Model != "" {
			t.modelName = evt.Response.Model
		}
		if u := evt.Response.Usage; u != nil {
			inTok := u.InputTokens
			if inTok == 0 {
				inTok = u.PromptTokens
			}
			outTok := u.OutputTokens
			if outTok == 0 {
				outTok = u.CompletionTokens
			}
			var cached int64
			if u.InputTokensDetails != nil {
				cached = u.InputTokensDetails.CachedTokens
			}
			nonCached := inTok - cached
			if nonCached < 0 {
				nonCached = inTok
			}
			if inTok+outTok > 0 {
				t.usage = Usage{InputTokens: nonCached, OutputTokens: outTok, CacheRead: cached}
				t.hasExact = true
			}
		}
	}
	if evt.Message != nil {
		if evt.Message.Model != "" {
			t.modelName = evt.Message.Model
		}
		if u := evt.Message.Usage; u != nil && (u.InputTokens+u.OutputTokens+u.CacheReadInputTokens+u.CacheCreationInputTokens) > 0 {
			t.usage.InputTokens = u.InputTokens
			if u.OutputTokens > t.usage.OutputTokens {
				t.usage.OutputTokens = u.OutputTokens
			}
			t.usage.CacheRead = u.CacheReadInputTokens
			t.usage.CacheWrite5m = u.CacheCreationInputTokens
			t.hasExact = true
		}
	}
	if u := evt.Usage; u != nil {
		inTok := u.InputTokens
		if inTok == 0 {
			inTok = u.PromptTokens
		}
		outTok := u.OutputTokens
		if outTok == 0 {
			outTok = u.CompletionTokens
		}
		cached := u.CacheReadInputTokens
		if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens > cached {
			cached = u.PromptTokensDetails.CachedTokens
		}
		if u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens > cached {
			cached = u.InputTokensDetails.CachedTokens
		}
		if inTok+outTok+cached+u.CacheCreationInputTokens > 0 {
			if inTok > 0 {
				nonCached := inTok
				if t.provider != "anthropic" && cached > 0 && inTok >= cached {
					nonCached = inTok - cached
				}
				t.usage.InputTokens = nonCached
			}
			if outTok > 0 {
				t.usage.OutputTokens = outTok
			}
			if cached > 0 {
				t.usage.CacheRead = cached
			}
			if u.CacheCreationInputTokens > 0 {
				t.usage.CacheWrite5m = u.CacheCreationInputTokens
			}
			t.hasExact = true
		}
	}
}

func (t *gatewayUsageTracker) Finalize() (string, Usage) {
	if !t.isSSE && t.jsonBuf.Len() > 0 {
		t.parsePayload(t.jsonBuf.Bytes())
	}
	if !t.hasExact && (t.reqBytes > 0 || t.respBytes > 0) {
		estIn := int64(t.reqBytes / 4)
		if estIn < 1 && t.reqBytes > 0 {
			estIn = 1
		}
		outBytes := t.outputText
		if outBytes == 0 {
			outBytes = t.respBytes / 6
		}
		estOut := int64(outBytes / 4)
		if estOut < 1 && t.respBytes > 0 {
			estOut = 1
		}
		t.usage = Usage{InputTokens: estIn, OutputTokens: estOut}
	}
	return t.modelName, t.usage
}

// sanitizeClaudeRequestForGemini cleans Claude Code CLI-specific boilerplate and Anthropic-only beta fields
// when routing /v1/messages traffic to a Gemini model (e.g. gemini-4-neon on Sub2API Antigravity),
// preventing upstream 429 RESOURCE_EXHAUSTED rejections while preserving all tool definitions and messages.
func sanitizeClaudeRequestForGemini(raw []byte) []byte {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return raw
	}
	// Drop Anthropic-only beta controls that Gemini/Antigravity converters do not need
	delete(payload, "context_management")
	delete(payload, "output_config")
	delete(payload, "metadata")
	if th, ok := payload["thinking"].(map[string]any); ok {
		if tp, _ := th["type"].(string); strings.EqualFold(tp, "adaptive") {
			delete(payload, "thinking")
		}
	}
	// Cap excessive max_tokens if higher than typical Gemini output limits
	if mt, ok := payload["max_tokens"].(float64); ok && mt > 16384 {
		payload["max_tokens"] = 16384
	}
	// Replace Claude Code's default system boilerplate if detected; otherwise flatten cleanly
	if sysVal, exists := payload["system"]; exists {
		var sb strings.Builder
		switch sv := sysVal.(type) {
		case string:
			sb.WriteString(sv)
		case []any:
			for _, item := range sv {
				if m, ok := item.(map[string]any); ok {
					if txt, _ := m["text"].(string); strings.TrimSpace(txt) != "" {
						if sb.Len() > 0 {
							sb.WriteString("\n\n")
						}
						sb.WriteString(txt)
					}
				}
			}
		}
		sysStr := sb.String()
		if strings.Contains(sysStr, "Claude Agent SDK") ||
			strings.Contains(sysStr, "C2 frameworks") ||
			strings.Contains(sysStr, "You are Claude Code") {
			payload["system"] = "You are a senior full-stack software engineer working autonomously in a local git repository. Use the provided tools to read code, implement changes cleanly, run automated tests, and report results via the platform MCP HTTP API."
		} else if sysStr != "" {
			payload["system"] = sysStr
		}
	}
	// Recursively strip cache_control fields from messages/tools
	stripKeyRecursive(payload, "cache_control")
	cleaned, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return cleaned
}

func stripKeyRecursive(v any, key string) {
	switch cur := v.(type) {
	case map[string]any:
		delete(cur, key)
		for _, child := range cur {
			stripKeyRecursive(child, key)
		}
	case []any:
		for _, child := range cur {
			stripKeyRecursive(child, key)
		}
	}
}
