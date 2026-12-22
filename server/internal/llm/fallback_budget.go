package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/server/internal/auth"
	"ai-dev-platform/server/internal/httpx"
	"ai-dev-platform/server/internal/model"
	"github.com/gin-gonic/gin"
)

// ChannelWindowStats tracks 10-minute rolling gateway request/error counts per channel
// for real-time health UI and IM alerting (429 spike detection).
type ChannelWindowStats struct {
	ChannelID uint64  `json:"channel_id"`
	Total10m  int     `json:"total_10m"`
	Err10m    int     `json:"err_10m"`
	Rate429   int     `json:"rate_429_10m"`
	ErrorRate float64 `json:"error_rate"`
}

type channelEvent struct {
	ts   time.Time
	code int
}

var (
	chStatsMu     sync.Mutex
	chStatsEvents = map[uint64][]channelEvent{}
)

// RecordChannelWindowEvent records a single upstream response status code into the 10-minute sliding window.
func RecordChannelWindowEvent(channelID uint64, statusCode int) {
	if channelID == 0 {
		return
	}
	now := time.Now()
	cutoff := now.Add(-10 * time.Minute)
	chStatsMu.Lock()
	defer chStatsMu.Unlock()
	evs := chStatsEvents[channelID]
	kept := evs[:0]
	for _, e := range evs {
		if e.ts.After(cutoff) {
			kept = append(kept, e)
		}
	}
	kept = append(kept, channelEvent{ts: now, code: statusCode})
	if len(kept) > 2000 {
		kept = kept[len(kept)-2000:]
	}
	chStatsEvents[channelID] = kept
}

// SnapshotChannelWindowStats returns rolling 10-minute stats for all observed channels.
func SnapshotChannelWindowStats() map[uint64]ChannelWindowStats {
	cutoff := time.Now().Add(-10 * time.Minute)
	chStatsMu.Lock()
	defer chStatsMu.Unlock()
	out := make(map[uint64]ChannelWindowStats, len(chStatsEvents))
	for cid, evs := range chStatsEvents {
		var tot, errCnt, cnt429 int
		kept := evs[:0]
		for _, e := range evs {
			if e.ts.After(cutoff) {
				kept = append(kept, e)
				tot++
				if e.code == 429 {
					cnt429++
					errCnt++
				} else if e.code == 0 || e.code == http.StatusPaymentRequired || e.code == http.StatusForbidden || e.code >= 500 {
					errCnt++
				}
			}
		}
		chStatsEvents[cid] = kept
		if tot > 0 {
			out[cid] = ChannelWindowStats{
				ChannelID: cid,
				Total10m:  tot,
				Err10m:    errCnt,
				Rate429:   cnt429,
				ErrorRate: float64(errCnt) / float64(tot),
			}
		}
	}
	return out
}

func hydrateChannelFields(ch *model.ModelChannel) {
	if ch == nil {
		return
	}
	if strings.TrimSpace(ch.ModelsJSON) != "" {
		_ = json.Unmarshal([]byte(ch.ModelsJSON), &ch.Models)
	}
	if ch.Models == nil {
		ch.Models = []string{}
	}
	if strings.TrimSpace(ch.FallbackChannelIDsJSON) != "" {
		_ = json.Unmarshal([]byte(ch.FallbackChannelIDsJSON), &ch.FallbackChannelIDs)
	}
	if ch.FallbackChannelIDs == nil {
		ch.FallbackChannelIDs = []uint64{}
	}
	if strings.TrimSpace(ch.FallbackModelMapJSON) != "" {
		_ = json.Unmarshal([]byte(ch.FallbackModelMapJSON), &ch.FallbackModelMap)
	}
	if ch.FallbackModelMap == nil {
		ch.FallbackModelMap = map[string]string{}
	}
}

type channelCandidate struct {
	Channel    model.ModelChannel
	ModelName  string
	IsFallback bool
}

func isRetryableUpstreamStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout ||
		code == 529 // Anthropic overloaded_error
}

// isBillingOrQuotaStatus detects upstream balance exhaustion / billing rejection (HTTP 402 or 403 billing_error)
// so the gateway can fail over to backup channels, cool down the exhausted channel, and fast-fail active runs.
func isBillingOrQuotaStatus(code int, errMsg string) bool {
	if code == http.StatusPaymentRequired {
		return true
	}
	if code != http.StatusForbidden {
		return false
	}
	low := strings.ToLower(errMsg)
	for _, kw := range []string{
		"insufficient balance",
		"insufficient account balance",
		"billing_error",
		"insufficient_quota",
		"quota exceeded",
		"balance is not enough",
		"credit balance is too low",
		"exceeded your current quota",
		"余额不足",
	} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func summarizeUpstreamErr(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "upstream error"
	}
	var obj struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(s), &obj) == nil {
		if m := strings.TrimSpace(obj.Error.Message); m != "" {
			s = m
		} else if m := strings.TrimSpace(obj.Message); m != "" {
			s = m
		}
	}
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// ResolveCandidateChannels builds an ordered primary + fallback candidate list.
// When sameProviderOnly is true (used by raw wire-protocol reverse proxy), only channels
// matching primary.Provider are included so OpenAI/Anthropic payloads are never mismatched.
// If primary is currently in cooldown and a healthy fallback exists, the cooling primary is moved to the tail.
func (s *Service) ResolveCandidateChannels(primary *model.ModelChannel, requestedModel string, sameProviderOnly bool) []channelCandidate {
	if primary == nil {
		return nil
	}
	hydrateChannelFields(primary)
	requestedModel = strings.TrimSpace(requestedModel)
	now := time.Now()

	cands := make([]channelCandidate, 0, 1+len(primary.FallbackChannelIDs))
	seen := map[uint64]bool{primary.ID: true}
	primaryCand := channelCandidate{
		Channel:    *primary,
		ModelName:  requestedModel,
		IsFallback: false,
	}
	if primaryCand.ModelName == "" && len(primary.Models) > 0 {
		primaryCand.ModelName = primary.Models[0]
	}

	var fallbacks []channelCandidate
	if s != nil && s.db != nil && len(primary.FallbackChannelIDs) > 0 {
		for _, fid := range primary.FallbackChannelIDs {
			if fid == 0 || seen[fid] {
				continue
			}
			seen[fid] = true
			var fb model.ModelChannel
			if err := s.db.Where("tenant_id = ? AND id = ? AND enabled = ?", primary.TenantID, fid, true).First(&fb).Error; err != nil {
				continue
			}
			if strings.TrimSpace(fb.BaseURL) == "" || strings.TrimSpace(fb.APIKey) == "" {
				continue
			}
			if sameProviderOnly && !strings.EqualFold(fb.Provider, primary.Provider) {
				continue
			}
			hydrateChannelFields(&fb)
			mappedModel := requestedModel
			if primary.FallbackModelMap != nil {
				if m, ok := primary.FallbackModelMap[requestedModel]; ok && strings.TrimSpace(m) != "" {
					mappedModel = strings.TrimSpace(m)
				} else if m, ok := primary.FallbackModelMap[strconv.FormatUint(fb.ID, 10)]; ok && strings.TrimSpace(m) != "" {
					mappedModel = strings.TrimSpace(m)
				} else if m, ok := primary.FallbackModelMap["*"]; ok && strings.TrimSpace(m) != "" {
					mappedModel = strings.TrimSpace(m)
				}
			}
			// If fallback channel doesn't support the requested model explicitly, pick its first configured model
			if len(fb.Models) > 0 && mappedModel != "" {
				hasExact := false
				for _, m := range fb.Models {
					if strings.EqualFold(strings.TrimSpace(m), mappedModel) {
						hasExact = true
						break
					}
				}
				if !hasExact {
					mappedModel = fb.Models[0]
				}
			} else if mappedModel == "" && len(fb.Models) > 0 {
				mappedModel = fb.Models[0]
			}
			fallbacks = append(fallbacks, channelCandidate{
				Channel:    fb,
				ModelName:  mappedModel,
				IsFallback: true,
			})
		}
	}

	primaryCooling := primary.CooldownUntil != nil && primary.CooldownUntil.After(now)
	var healthyFallbacks, coolingFallbacks []channelCandidate
	for _, fb := range fallbacks {
		if fb.Channel.CooldownUntil != nil && fb.Channel.CooldownUntil.After(now) {
			coolingFallbacks = append(coolingFallbacks, fb)
		} else {
			healthyFallbacks = append(healthyFallbacks, fb)
		}
	}

	if primaryCooling && len(healthyFallbacks) > 0 {
		cands = append(cands, healthyFallbacks...)
		cands = append(cands, primaryCand)
		cands = append(cands, coolingFallbacks...)
	} else {
		cands = append(cands, primaryCand)
		cands = append(cands, healthyFallbacks...)
		cands = append(cands, coolingFallbacks...)
	}
	return cands
}

// RecordChannelOutcome updates channel health counters, sliding 10-minute stats, and automatic cooldown state.
func (s *Service) RecordChannelOutcome(channelID uint64, statusCode int, errMsg string) {
	if channelID == 0 {
		return
	}
	RecordChannelWindowEvent(channelID, statusCode)
	if s == nil || s.db == nil {
		return
	}
	if statusCode >= 200 && statusCode < 300 {
		_ = s.db.Model(&model.ModelChannel{}).Where("id = ?", channelID).Updates(map[string]any{
			"recent_error_count": 0,
			"cooldown_until":     nil,
			"last_error_msg":     "",
		}).Error
		return
	}
	billingErr := isBillingOrQuotaStatus(statusCode, errMsg)
	if statusCode == 0 || isRetryableUpstreamStatus(statusCode) || billingErr {
		var ch model.ModelChannel
		if s.db.Select("id, recent_error_count").Where("id = ?", channelID).First(&ch).Error != nil {
			return
		}
		nextCnt := ch.RecentErrorCount + 1
		if len(errMsg) > 480 {
			errMsg = errMsg[:480]
		}
		upd := map[string]any{
			"recent_error_count": nextCnt,
			"last_error_msg":     strings.TrimSpace(errMsg),
		}
		// Immediately cool down on 429 rate-limit/quota exhaustion, 402/403 billing exhaustion, or after 3 consecutive 5xx/network errors
		if statusCode == http.StatusTooManyRequests || billingErr || nextCnt >= 3 {
			until := time.Now().Add(5 * time.Minute)
			upd["cooldown_until"] = &until
		}
		_ = s.db.Model(&model.ModelChannel{}).Where("id = ?", channelID).Updates(upd).Error
	}
}

// rewriteJSONModel replaces the top-level "model" key in a JSON request body cleanly when falling back.
func rewriteJSONModel(rawBody []byte, newModel string) []byte {
	newModel = strings.TrimSpace(newModel)
	if len(rawBody) == 0 || newModel == "" {
		return rawBody
	}
	var m map[string]any
	if err := json.Unmarshal(rawBody, &m); err != nil {
		return rawBody
	}
	m["model"] = newModel
	out, err := json.Marshal(m)
	if err != nil {
		return rawBody
	}
	return out
}

// BudgetCheckResult describes the outcome of pre-request budget circuit-breaker evaluation.
type BudgetCheckResult struct {
	Blocked  bool   `json:"blocked"`
	Reason   string `json:"reason"`
	PolicyID uint64 `json:"policy_id"`
	WarnMsg  string `json:"warn_msg"`
}

// CheckBudget evaluates all enabled BudgetPolicy rules matching the given tenant/project/requirement/user.
func (s *Service) CheckBudget(tenantID, projectID, reqID, userID uint64) BudgetCheckResult {
	if s == nil || s.db == nil {
		return BudgetCheckResult{}
	}
	var policies []model.BudgetPolicy
	if err := s.db.Where("tenant_id = ? AND enabled = ?", tenantID, true).Find(&policies).Error; err != nil || len(policies) == 0 {
		return BudgetCheckResult{}
	}
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())

	type aggRow struct {
		Tokens int64
		Cost   float64
	}
	queryAgg := func(where string, args ...any) aggRow {
		var r aggRow
		_ = s.db.Model(&model.TokenUsageRecord{}).
			Select("COALESCE(SUM(input_tokens + output_tokens + cache_read + cache_write5m + cache_write1h), 0) AS tokens, COALESCE(SUM(cost_cny), 0) AS cost").
			Where("tenant_id = ? AND "+where, append([]any{tenantID}, args...)...).
			Scan(&r).Error
		return r
	}

	var warnMsg string
	for _, pol := range policies {
		if pol.MaxTokens <= 0 && pol.MaxCostCNY <= 0 {
			continue
		}
		var usage aggRow
		scopeLabel := ""
		switch pol.ScopeType {
		case "requirement":
			if reqID == 0 || (pol.ScopeID > 0 && pol.ScopeID != reqID) {
				continue
			}
			usage = queryAgg("requirement_id = ?", reqID)
			scopeLabel = fmt.Sprintf("需求 #%d", reqID)
		case "project_daily":
			if projectID == 0 || (pol.ScopeID > 0 && pol.ScopeID != projectID) {
				continue
			}
			usage = queryAgg("project_id = ? AND recorded_at >= ?", projectID, dayStart)
			scopeLabel = fmt.Sprintf("项目 #%d 今日", projectID)
		case "user_monthly":
			if userID == 0 || (pol.ScopeID > 0 && pol.ScopeID != userID) {
				continue
			}
			usage = queryAgg("user_id = ? AND recorded_at >= ?", userID, monthStart)
			scopeLabel = fmt.Sprintf("用户 #%d 本月", userID)
		case "global_daily":
			usage = queryAgg("recorded_at >= ?", dayStart)
			scopeLabel = "全局今日"
		default:
			continue
		}

		tokenExceeded := pol.MaxTokens > 0 && usage.Tokens >= pol.MaxTokens
		costExceeded := pol.MaxCostCNY > 0 && usage.Cost >= pol.MaxCostCNY
		if tokenExceeded || costExceeded {
			reason := fmt.Sprintf("触发预算熔断策略「%s」（%s 已用 %d tokens / ¥%.2f，限额 %d tokens / ¥%.2f）",
				pol.Name, scopeLabel, usage.Tokens, usage.Cost, pol.MaxTokens, pol.MaxCostCNY)
			_ = s.db.Model(&model.BudgetPolicy{}).Where("id = ?", pol.ID).Update("last_triggered_at", &now).Error
			if pol.HardBlock {
				return BudgetCheckResult{Blocked: true, Reason: reason, PolicyID: pol.ID}
			}
			warnMsg = reason
			continue
		}

		warnPct := pol.WarnPercent
		if warnPct <= 0 || warnPct >= 100 {
			warnPct = 80
		}
		if (pol.MaxTokens > 0 && float64(usage.Tokens)/float64(pol.MaxTokens)*100 >= float64(warnPct)) ||
			(pol.MaxCostCNY > 0 && usage.Cost/pol.MaxCostCNY*100 >= float64(warnPct)) {
			warnMsg = fmt.Sprintf("预算预警「%s」：%s 已使用 %d tokens / ¥%.2f", pol.Name, scopeLabel, usage.Tokens, usage.Cost)
		}
	}
	return BudgetCheckResult{WarnMsg: warnMsg}
}

// ==================== Budget Policy & Cooldown HTTP Handlers ====================

func (h *Handler) ListBudgetPolicies(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var list []model.BudgetPolicy
	_ = h.db.Where("tenant_id = ?", p.User.TenantID).Order("enabled DESC, id DESC").Find(&list).Error
	httpx.OK(c, gin.H{"items": list})
}

func (h *Handler) CreateBudgetPolicy(c *gin.Context) {
	p := auth.MustPrincipal(c)
	var req struct {
		Name        string  `json:"name"`
		ScopeType   string  `json:"scope_type"`
		ScopeID     uint64  `json:"scope_id"`
		MaxTokens   int64   `json:"max_tokens"`
		MaxCostCNY  float64 `json:"max_cost_cny"`
		WarnPercent int     `json:"warn_percent"`
		HardBlock   *bool   `json:"hard_block"`
		Enabled     *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpx.BadRequest(c, "策略名称不能为空")
		return
	}
	switch req.ScopeType {
	case "requirement", "project_daily", "user_monthly", "global_daily":
	default:
		httpx.BadRequest(c, "作用范围须为 requirement / project_daily / user_monthly / global_daily")
		return
	}
	if req.MaxTokens <= 0 && req.MaxCostCNY <= 0 {
		httpx.BadRequest(c, "Token 上限与金额上限至少设置一项")
		return
	}
	warnPct := req.WarnPercent
	if warnPct <= 0 || warnPct > 99 {
		warnPct = 80
	}
	hardBlock := true
	if req.HardBlock != nil {
		hardBlock = *req.HardBlock
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	pol := model.BudgetPolicy{
		TenantID:    p.User.TenantID,
		Name:        strings.TrimSpace(req.Name),
		ScopeType:   req.ScopeType,
		ScopeID:     req.ScopeID,
		MaxTokens:   req.MaxTokens,
		MaxCostCNY:  req.MaxCostCNY,
		WarnPercent: warnPct,
		HardBlock:   hardBlock,
		Enabled:     enabled,
		CreatedBy:   p.User.ID,
	}
	if err := h.db.Create(&pol).Error; err != nil {
		httpx.InternalError(c, "创建预算策略失败")
		return
	}
	h.audit.Record(c, "模型接入", "创建预算熔断策略", fmt.Sprintf("新增策略「%s」(%s)", pol.Name, pol.ScopeType), auth.SensitiveConfig)
	httpx.OK(c, pol)
}

func (h *Handler) UpdateBudgetPolicy(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var pol model.BudgetPolicy
	if err := h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).First(&pol).Error; err != nil {
		httpx.NotFound(c, "预算策略不存在")
		return
	}
	var req struct {
		Name        *string  `json:"name"`
		ScopeType   *string  `json:"scope_type"`
		ScopeID     *uint64  `json:"scope_id"`
		MaxTokens   *int64   `json:"max_tokens"`
		MaxCostCNY  *float64 `json:"max_cost_cny"`
		WarnPercent *int     `json:"warn_percent"`
		HardBlock   *bool    `json:"hard_block"`
		Enabled     *bool    `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.BadRequest(c, "参数无效")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		pol.Name = strings.TrimSpace(*req.Name)
	}
	if req.ScopeType != nil {
		switch *req.ScopeType {
		case "requirement", "project_daily", "user_monthly", "global_daily":
			pol.ScopeType = *req.ScopeType
		}
	}
	if req.ScopeID != nil {
		pol.ScopeID = *req.ScopeID
	}
	if req.MaxTokens != nil {
		pol.MaxTokens = *req.MaxTokens
	}
	if req.MaxCostCNY != nil {
		pol.MaxCostCNY = *req.MaxCostCNY
	}
	if req.WarnPercent != nil && *req.WarnPercent > 0 && *req.WarnPercent < 100 {
		pol.WarnPercent = *req.WarnPercent
	}
	if req.HardBlock != nil {
		pol.HardBlock = *req.HardBlock
	}
	if req.Enabled != nil {
		pol.Enabled = *req.Enabled
	}
	_ = h.db.Save(&pol).Error
	httpx.OK(c, pol)
}

func (h *Handler) DeleteBudgetPolicy(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Where("tenant_id = ? AND id = ?", p.User.TenantID, id).Delete(&model.BudgetPolicy{}).Error
	httpx.OK(c, gin.H{"ok": true})
}

func (h *Handler) ClearChannelCooldown(c *gin.Context) {
	p := auth.MustPrincipal(c)
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	_ = h.db.Model(&model.ModelChannel{}).
		Where("tenant_id = ? AND id = ?", p.User.TenantID, id).
		Updates(map[string]any{"cooldown_until": nil, "recent_error_count": 0, "last_error_msg": ""}).Error
	h.audit.Record(c, "模型接入", "解除渠道冷却", fmt.Sprintf("手动解除渠道 #%d 冷却状态", id), "")
	httpx.OK(c, gin.H{"ok": true})
}
