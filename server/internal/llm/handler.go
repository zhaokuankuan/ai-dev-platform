package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	db    *gorm.DB
	svc   *Service
	audit *auth.AuditLogger
}

func NewHandler(db *gorm.DB, svc *Service, audit *auth.AuditLogger) *Handler {
	return &Handler{db: db, svc: svc, audit: audit}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/model-channels", h.ListChannels)
	rg.POST("/model-channels", auth.RequireGlobalPerm(auth.PermModelAccess), h.CreateChannel)
	rg.PUT("/model-channels/:id", auth.RequireGlobalPerm(auth.PermModelAccess), h.UpdateChannel)
	rg.DELETE("/model-channels/:id", auth.RequireGlobalPerm(auth.PermModelAccess), h.DeleteChannel)
	rg.POST("/model-channels/test", auth.RequireGlobalPerm(auth.PermModelAccess), h.TestChannel)
	rg.POST("/model-channels/:id/clear-cooldown", auth.RequireGlobalPerm(auth.PermModelAccess), h.ClearChannelCooldown)

	rg.GET("/budget-policies", h.ListBudgetPolicies)
	rg.POST("/budget-policies", auth.RequireGlobalPerm(auth.PermModelAccess), h.CreateBudgetPolicy)
	rg.PUT("/budget-policies/:id", auth.RequireGlobalPerm(auth.PermModelAccess), h.UpdateBudgetPolicy)
	rg.DELETE("/budget-policies/:id", auth.RequireGlobalPerm(auth.PermModelAccess), h.DeleteBudgetPolicy)

	rg.GET("/model-prices", h.ListPrices)
	rg.POST("/model-prices", auth.RequireGlobalPerm(auth.PermModelAccess), h.UpsertPrice)
	rg.POST("/model-prices/recalculate", auth.RequireGlobalPerm(auth.PermModelAccess), h.RecalculatePrices)
	rg.DELETE("/model-prices/:id", auth.RequireGlobalPerm(auth.PermModelAccess), h.DeletePrice)
}

// RegisterProxyRoutes exposes an optional built-in LLM reverse proxy gateway at /proxy/v1/*
// so CLI nodes can route API Key traffic through the platform for exact token metering.
func (h *Handler) RegisterProxyRoutes(r *gin.Engine, authSvc *auth.Service) {
	pg := r.Group("/proxy/v1")
	pg.POST("/chat/completions", h.ProxyOpenAI(authSvc))
	pg.POST("/messages", h.ProxyAnthropic(authSvc))
}

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "****" + k[len(k)-4:]
}

func (h *Handler) ListChannels(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var list []model.ModelChannel
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("is_default DESC, id DESC").Find(&list).Error
	statsMap := SnapshotChannelWindowStats()
	now := time.Now()
	type view struct {
		model.ModelChannel
		APIKeySet  bool               `json:"api_key_set"`
		APIKeyMask string             `json:"api_key_mask"`
		InCooldown bool               `json:"in_cooldown"`
		Stats      ChannelWindowStats `json:"stats"`
	}
	out := make([]view, 0, len(list))
	for _, ch := range list {
		hydrateChannelFields(&ch)
		st := statsMap[ch.ID]
		st.ChannelID = ch.ID
		out = append(out, view{
			ModelChannel: ch,
			APIKeySet:    ch.APIKey != "",
			APIKeyMask:   maskKey(ch.APIKey),
			InCooldown:   ch.CooldownUntil != nil && ch.CooldownUntil.After(now),
			Stats:        st,
		})
	}
	httpx.OK(c, out)
}

func (h *Handler) CreateChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name            string   `json:"name"`
		Provider        string   `json:"provider"`
		BaseURL         string   `json:"base_url"`
		APIKey          string   `json:"api_key"`
		Models          []string `json:"models"`
		ProxyURL        string   `json:"proxy_url"`
		Enabled         *bool    `json:"enabled"`
		IsDefault       bool     `json:"is_default"`
		BalanceCNY         float64           `json:"balance_cny"`
		BalanceAlertCNY    float64           `json:"balance_alert_cny"`
		FallbackChannelIDs []uint64          `json:"fallback_channel_ids"`
		FallbackModelMap   map[string]string `json:"fallback_model_map"`
		Remark             string            `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "渠道名称不能为空")
		return
	}
	if req.Provider != "openai" && req.Provider != "anthropic" && req.Provider != "builtin_mock" {
		httpx.BadRequest(c, "渠道类型须为 openai、anthropic 或 builtin_mock")
		return
	}
	if len(req.Models) == 0 {
		httpx.BadRequest(c, "请至少填写一个可用模型名称")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.IsDefault {
		_ = h.db.Model(&model.ModelChannel{}).Where("tenant_id = ?", p.User.TenantID).Update("is_default", false).Error
	}
	mb, _ := json.Marshal(req.Models)
	fbIDsBytes, _ := json.Marshal(req.FallbackChannelIDs)
	if len(req.FallbackChannelIDs) == 0 {
		fbIDsBytes = []byte("[]")
	}
	fbMapBytes, _ := json.Marshal(req.FallbackModelMap)
	if len(req.FallbackModelMap) == 0 {
		fbMapBytes = []byte("{}")
	}
	ch := model.ModelChannel{
		TenantID:               p.User.TenantID,
		Name:                   strings.TrimSpace(req.Name),
		Provider:               req.Provider,
		BaseURL:                strings.TrimSpace(req.BaseURL),
		APIKey:                 strings.TrimSpace(req.APIKey),
		ModelsJSON:             string(mb),
		Models:                 req.Models,
		ProxyURL:               strings.TrimSpace(req.ProxyURL),
		Enabled:                enabled,
		IsDefault:              req.IsDefault,
		BalanceCNY:             req.BalanceCNY,
		BalanceAlertCNY:        req.BalanceAlertCNY,
		FallbackChannelIDsJSON: string(fbIDsBytes),
		FallbackChannelIDs:     req.FallbackChannelIDs,
		FallbackModelMapJSON:   string(fbMapBytes),
		FallbackModelMap:       req.FallbackModelMap,
		Remark:                 strings.TrimSpace(req.Remark),
		CreatedBy:              p.User.ID,
	}
	if err := h.db.Create(&ch).Error; err != nil {
		httpx.InternalError(c, "创建渠道失败")
		return
	}
	h.audit.Record(c, "模型接入", "创建模型渠道", fmt.Sprintf("新增 %s 渠道「%s」", ch.Provider, ch.Name), auth.SensitiveConfig)
	httpx.OK(c, ch)
}

func (h *Handler) UpdateChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var ch model.ModelChannel
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&ch).Error; err != nil {
		httpx.NotFound(c, "渠道不存在")
		return
	}
	var req struct {
		Name            *string  `json:"name"`
		BaseURL         *string  `json:"base_url"`
		APIKey          *string  `json:"api_key"`
		Models          []string `json:"models"`
		ProxyURL        *string  `json:"proxy_url"`
		Enabled         *bool    `json:"enabled"`
		IsDefault       *bool    `json:"is_default"`
		BalanceCNY         *float64          `json:"balance_cny"`
		BalanceAlertCNY    *float64          `json:"balance_alert_cny"`
		FallbackChannelIDs *[]uint64         `json:"fallback_channel_ids"`
		FallbackModelMap   map[string]string `json:"fallback_model_map"`
		Remark             *string           `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		ch.Name = strings.TrimSpace(*req.Name)
	}
	if req.BaseURL != nil {
		ch.BaseURL = strings.TrimSpace(*req.BaseURL)
	}
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		ch.APIKey = strings.TrimSpace(*req.APIKey)
	}
	if req.Models != nil && len(req.Models) > 0 {
		mb, _ := json.Marshal(req.Models)
		ch.ModelsJSON = string(mb)
		ch.Models = req.Models
	}
	if req.ProxyURL != nil {
		ch.ProxyURL = strings.TrimSpace(*req.ProxyURL)
	}
	if req.Enabled != nil {
		ch.Enabled = *req.Enabled
	}
	if req.IsDefault != nil {
		if *req.IsDefault {
			_ = h.db.Model(&model.ModelChannel{}).Where("tenant_id = ? AND id != ?", p.User.TenantID, ch.ID).Update("is_default", false).Error
		}
		ch.IsDefault = *req.IsDefault
	}
	if req.BalanceCNY != nil {
		ch.BalanceCNY = *req.BalanceCNY
	}
	if req.BalanceAlertCNY != nil {
		ch.BalanceAlertCNY = *req.BalanceAlertCNY
	}
	if req.FallbackChannelIDs != nil {
		cleaned := make([]uint64, 0, len(*req.FallbackChannelIDs))
		for _, fid := range *req.FallbackChannelIDs {
			if fid > 0 && fid != ch.ID {
				cleaned = append(cleaned, fid)
			}
		}
		b, _ := json.Marshal(cleaned)
		ch.FallbackChannelIDsJSON = string(b)
		ch.FallbackChannelIDs = cleaned
	}
	if req.FallbackModelMap != nil {
		b, _ := json.Marshal(req.FallbackModelMap)
		ch.FallbackModelMapJSON = string(b)
		ch.FallbackModelMap = req.FallbackModelMap
	}
	if req.Remark != nil {
		ch.Remark = strings.TrimSpace(*req.Remark)
	}
	_ = h.db.Save(&ch).Error
	hydrateChannelFields(&ch)
	h.audit.Record(c, "模型接入", "更新模型渠道", fmt.Sprintf("更新渠道「%s」(#%d)", ch.Name, ch.ID), auth.SensitiveConfig)
	httpx.OK(c, ch)
}

func (h *Handler) DeleteChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).Delete(&model.ModelChannel{}).Error
	h.audit.Record(c, "模型接入", "删除模型渠道", fmt.Sprintf("删除模型渠道 #%d", id), auth.SensitiveDelete)
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) TestChannel(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		ChannelID uint64 `json:"channel_id"`
		Provider  string `json:"provider"`
		BaseURL   string `json:"base_url"`
		APIKey    string `json:"api_key"`
		ModelName string `json:"model_name"`
		ProxyURL  string `json:"proxy_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数错误")
		return
	}
	ch := &model.ModelChannel{
		TenantID: p.User.TenantID,
		Provider: req.Provider,
		BaseURL:  strings.TrimSpace(req.BaseURL),
		APIKey:   strings.TrimSpace(req.APIKey),
		ProxyURL: strings.TrimSpace(req.ProxyURL),
	}
	if req.ChannelID > 0 {
		var saved model.ModelChannel
		if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, req.ChannelID).First(&saved).Error; err == nil {
			_ = json.Unmarshal([]byte(saved.ModelsJSON), &saved.Models)
			if ch.Provider == "" {
				ch.Provider = saved.Provider
			}
			if ch.BaseURL == "" {
				ch.BaseURL = saved.BaseURL
			}
			if ch.APIKey == "" {
				ch.APIKey = saved.APIKey
			}
			if req.ModelName == "" && len(saved.Models) > 0 {
				req.ModelName = saved.Models[0]
			}
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	res, err := h.svc.StreamChat(ctx, ch, req.ModelName, []ChatMessage{
		{Role: "user", Content: "请仅回复 OK"},
	}, nil)
	if err != nil {
		httpx.BadRequest(c, "连通测试失败："+err.Error())
		return
	}
	httpx.OK(c, gin.H{
		"ok":         true,
		"latency_ms": res.Duration.Milliseconds(),
		"reply":      strings.TrimSpace(res.Content),
	})
}

func (h *Handler) ListPrices(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var list []model.ModelPrice
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("model_name ASC").Find(&list).Error
	httpx.OK(c, list)
}

func (h *Handler) UpsertPrice(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req model.ModelPrice
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.ModelName) == "" {
		httpx.BadRequest(c, "模型名不能为空")
		return
	}
	req.ModelName = strings.TrimSpace(req.ModelName)
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if req.USDToCNY <= 0 {
		req.USDToCNY = 7.25
	}
	if req.CacheWrite1hPerM <= 0 && req.InputPerM > 0 {
		req.CacheWrite1hPerM = req.InputPerM * 2
	}
	var existing model.ModelPrice
	if err := h.db.Where("tenant_id = ? AND model_name = ?", p.User.TenantID, req.ModelName).First(&existing).Error; err == nil {
		existing.InputPerM = req.InputPerM
		existing.OutputPerM = req.OutputPerM
		existing.CacheReadPerM = req.CacheReadPerM
		existing.CacheWrite5mPerM = req.CacheWrite5mPerM
		existing.CacheWrite1hPerM = req.CacheWrite1hPerM
		existing.Currency = req.Currency
		existing.USDToCNY = req.USDToCNY
		existing.Source = "manual"
		_ = h.db.Save(&existing).Error
		httpx.OK(c, existing)
		return
	}
	req.TenantID = p.User.TenantID
	req.Source = "manual"
	_ = h.db.Create(&req).Error
	httpx.OK(c, req)
}

func (h *Handler) DeletePrice(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).Delete(&model.ModelPrice{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) RecalculatePrices(c *gin.Context) {
	p := auth.MustPrincipal(c)
	updated, err := h.svc.RecalculateUsageCosts(p.User.TenantID)
	if err != nil {
		httpx.InternalError(c, "重算费用失败："+err.Error())
		return
	}
	h.audit.Record(c, "模型接入", "重算历史Token费用", fmt.Sprintf("按当前价目表重算 %d 条历史计量记录", updated), auth.SensitiveConfig)
	httpx.OK(c, gin.H{"updated_count": updated})
}

// ==================== Built-in LLM Reverse Proxy Gateway ====================

func (h *Handler) ProxyOpenAI(authSvc *auth.Service) gin.HandlerFunc {
	return h.proxyHandler(authSvc, "openai", "/v1/chat/completions")
}

func (h *Handler) ProxyAnthropic(authSvc *auth.Service) gin.HandlerFunc {
	return h.proxyHandler(authSvc, "anthropic", "/v1/messages")
}

func (h *Handler) proxyHandler(authSvc *auth.Service, provider, suffix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 10*1024*1024))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "read body failed"})
			return
		}
		var meta struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(rawBody, &meta)

		var ch model.ModelChannel
		if err := h.db.Where("tenant_id = ? AND provider = ? AND enabled = ?", model.DefaultTenantID, provider, true).
			Order("is_default DESC, id DESC").First(&ch).Error; err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": fmt.Sprintf("未配置启用的 %s 渠道", provider)})
			return
		}

		projectID, _ := strconv.ParseUint(c.GetHeader("X-Project-ID"), 10, 64)
		reqID, _ := strconv.ParseUint(c.GetHeader("X-Requirement-ID"), 10, 64)
		var userID uint64
		if authz := c.GetHeader("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			if claims, err := authSvc.ParseToken(strings.TrimSpace(authz[7:])); err == nil {
				userID = claims.UserID
			}
		}

		endpoint := strings.TrimRight(ch.BaseURL, "/")
		if !strings.HasSuffix(endpoint, suffix) {
			endpoint += suffix
		}
		upReq, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, endpoint, bytes.NewReader(rawBody))
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
		upReq.Header.Set("Content-Type", "application/json")
		if provider == "anthropic" {
			upReq.Header.Set("x-api-key", ch.APIKey)
			upReq.Header.Set("anthropic-version", "2023-06-01")
		} else {
			upReq.Header.Set("Authorization", "Bearer "+ch.APIKey)
		}

		client := buildHTTPClient(ch.ProxyURL, 5*time.Minute)
		resp, err := client.Do(upReq)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(resp.Body)

		// Extract usage when JSON response contains usage block
		var parsed struct {
			Model string `json:"model"`
			Usage struct {
				PromptTokens        int64 `json:"prompt_tokens"`
				CompletionTokens    int64 `json:"completion_tokens"`
				PromptTokensDetails *struct {
					CachedTokens int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				PromptCacheHitTokens     int64 `json:"prompt_cache_hit_tokens"`
				PromptCacheMissTokens    int64 `json:"prompt_cache_miss_tokens"`
				InputTokens              int64 `json:"input_tokens"`
				OutputTokens             int64 `json:"output_tokens"`
				CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
				CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
				CacheCreation            *struct {
					Ephemeral5mInputTokens int64 `json:"ephemeral_5m_input_tokens"`
					Ephemeral1hInputTokens int64 `json:"ephemeral_1h_input_tokens"`
				} `json:"cache_creation"`
			} `json:"usage"`
		}
		if json.Unmarshal(respBytes, &parsed) == nil {
			var u Usage
			if provider == "anthropic" {
				cw5m := parsed.Usage.CacheCreationInputTokens
				var cw1h int64
				if parsed.Usage.CacheCreation != nil && (parsed.Usage.CacheCreation.Ephemeral5mInputTokens > 0 || parsed.Usage.CacheCreation.Ephemeral1hInputTokens > 0) {
					cw5m = parsed.Usage.CacheCreation.Ephemeral5mInputTokens
					cw1h = parsed.Usage.CacheCreation.Ephemeral1hInputTokens
				}
				u = Usage{
					InputTokens:  parsed.Usage.InputTokens,
					OutputTokens: parsed.Usage.OutputTokens,
					CacheRead:    parsed.Usage.CacheReadInputTokens,
					CacheWrite5m: cw5m,
					CacheWrite1h: cw1h,
				}
			} else {
				cached := parsed.Usage.CacheReadInputTokens
				if parsed.Usage.PromptTokensDetails != nil && parsed.Usage.PromptTokensDetails.CachedTokens > cached {
					cached = parsed.Usage.PromptTokensDetails.CachedTokens
				}
				if parsed.Usage.PromptCacheHitTokens > cached {
					cached = parsed.Usage.PromptCacheHitTokens
				}
				nonCached := parsed.Usage.PromptTokens
				if parsed.Usage.PromptCacheMissTokens > 0 {
					nonCached = parsed.Usage.PromptCacheMissTokens
				} else if cached > 0 {
					nonCached = parsed.Usage.PromptTokens - cached
					if nonCached < 0 {
						nonCached = 0
					}
				}
				u = Usage{
					InputTokens:  nonCached,
					OutputTokens: parsed.Usage.CompletionTokens,
					CacheRead:    cached,
					CacheWrite5m: parsed.Usage.CacheCreationInputTokens,
				}
			}
			if u.InputTokens+u.OutputTokens+u.CacheRead+u.CacheWrite5m+u.CacheWrite1h > 0 {
				mName := parsed.Model
				if mName == "" {
					mName = meta.Model
				}
				h.svc.RecordUsage(c.Request.Context(), model.DefaultTenantID, projectID, reqID, userID, "llm_proxy", mName, u)
			}
		}

		ct := resp.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/json"
		}
		c.Data(resp.StatusCode, ct, respBytes)
	}
}
