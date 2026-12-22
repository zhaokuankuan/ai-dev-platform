package im

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"ai-dev-platform/server/internal/smartchat"
	"gorm.io/gorm"
)

type Service struct {
	db    *gorm.DB
	scSvc *smartchat.Service
	http  *http.Client
}

func NewService(db *gorm.DB, scSvc *smartchat.Service) *Service {
	return &Service{
		db:    db,
		scSvc: scSvc,
		http:  &http.Client{Timeout: 15 * time.Second},
	}
}

// SendWebhook sends a signed card/markdown notification to Feishu or DingTalk.
func (s *Service) SendWebhook(ctx context.Context, ch *model.IMChannel, title, bodyMD string) error {
	if strings.TrimSpace(ch.WebhookURL) == "" {
		return errors.New("未配置 Webhook URL")
	}
	targetURL := strings.TrimSpace(ch.WebhookURL)
	if ch.Keyword != "" && !strings.Contains(title+bodyMD, ch.Keyword) {
		title = fmt.Sprintf("[%s] %s", ch.Keyword, title)
	}
	// Apply @ mention replacement rules (e.g. "A 提的需求统一 @ B")
	if strings.TrimSpace(ch.MentionRulesJSON) != "" {
		var rules []model.IMMentionRule
		if json.Unmarshal([]byte(ch.MentionRulesJSON), &rules) == nil {
			for _, mr := range rules {
				from := strings.TrimSpace(mr.FromUserName)
				to := strings.TrimSpace(mr.ToMention)
				if from != "" && to != "" && strings.Contains(bodyMD, from) && !strings.Contains(bodyMD, to) {
					bodyMD += fmt.Sprintf("\n\n提醒：%s", to)
				}
			}
		}
	}

	var payload map[string]any
	switch ch.Platform {
	case "feishu":
		payload = map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"title":    map[string]any{"tag": "plain_text", "content": title},
					"template": "blue",
				},
				"elements": []any{
					map[string]any{"tag": "markdown", "content": bodyMD},
				},
			},
		}
		if ch.WebhookSecret != "" {
			ts := fmt.Sprintf("%d", time.Now().Unix())
			payload["timestamp"] = ts
			payload["sign"] = feishuSign(ts, ch.WebhookSecret)
		}
	case "dingtalk":
		if ch.WebhookSecret != "" {
			tsMs := time.Now().UnixMilli()
			sign := dingtalkSign(tsMs, ch.WebhookSecret)
			sep := "?"
			if strings.Contains(targetURL, "?") {
				sep = "&"
			}
			targetURL = fmt.Sprintf("%s%stimestamp=%d&sign=%s", targetURL, sep, tsMs, url.QueryEscape(sign))
		}
		payload = map[string]any{
			"msg_type": "markdown",
			"msgtype":  "markdown",
			"markdown": map[string]any{
				"title": title,
				"text":  fmt.Sprintf("### %s\n\n%s", title, bodyMD),
			},
		}
	default:
		return fmt.Errorf("不支持的 IM 平台: %s", ch.Platform)
	}

	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	now := time.Now()
	if err != nil {
		_ = s.db.Model(ch).Updates(map[string]any{"last_status": "error", "last_error": err.Error(), "last_active_at": &now}).Error
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(respBody))
		_ = s.db.Model(ch).Updates(map[string]any{"last_status": "error", "last_error": msg, "last_active_at": &now}).Error
		return errors.New(msg)
	}
	_ = s.db.Model(ch).Updates(map[string]any{"last_status": "ok", "last_error": "", "last_active_at": &now}).Error
	return nil
}

// RouteInboundBotMessage handles an @bot message from Feishu WS / DingTalk Stream (or local test),
// creates or reuses a SmartChat session, and sends the message tagged with via="feishu"|"dingtalk".
func (s *Service) RouteInboundBotMessage(ch *model.IMChannel, senderName, text string, chatID uint64) (*model.SmartChat, *model.SmartChatMessage, error) {
	if s.scSvc == nil {
		return nil, nil, errors.New("SmartChat 服务未初始化")
	}
	var chat model.SmartChat
	if chatID > 0 {
		if err := s.db.First(&chat, chatID).Error; err != nil {
			chatID = 0
		}
	}
	if chatID == 0 {
		title := fmt.Sprintf("[%s群聊] %s", map[string]string{"feishu": "飞书", "dingtalk": "钉钉"}[ch.Platform], ch.Name)
		chat = model.SmartChat{
			TenantID:      ch.TenantID,
			Title:         title,
			CreatorID:     ch.CreatedBy,
			Mode:          "api",
			State:         model.SmartChatStateIdle,
			Effort:        "medium",
			ReloadLimit:   5,
			LastMessageAt: time.Now(),
		}
		if err := s.db.Create(&chat).Error; err != nil {
			return nil, nil, err
		}
		if ch.DefaultChatProjectID > 0 {
			_ = s.db.Create(&model.SmartChatProject{
				TenantID:  ch.TenantID,
				ChatID:    chat.ID,
				ProjectID: ch.DefaultChatProjectID,
			}).Error
		}
	}
	if strings.TrimSpace(senderName) == "" {
		senderName = ch.Platform + "-user"
	}
	msg, err := s.scSvc.SendUserMessage(ch.TenantID, &chat, ch.CreatedBy, senderName, text, ch.Platform, "")
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	_ = s.db.Model(ch).Updates(map[string]any{"last_status": "connected", "last_error": "", "last_active_at": &now}).Error
	return &chat, msg, nil
}

// BroadcastOperationalAlert dispatches a platform-level operational alert (channel 429 spike,
// low balance, offline shared test node, high node resource usage) to enabled global IM webhook channels.
func (s *Service) BroadcastOperationalAlert(tenantID uint64, level, title, bodyMD string) int {
	if s == nil || s.db == nil {
		return 0
	}
	var channels []model.IMChannel
	if err := s.db.Where("tenant_id = ? AND owner_user_id = 0 AND enabled = ? AND webhook_url != ''", tenantID, true).
		Find(&channels).Error; err != nil || len(channels) == 0 {
		return 0
	}
	prefix := "⚠️ [运维告警] "
	if strings.EqualFold(level, "critical") {
		prefix = "🚨 [严重告警] "
	}
	fullTitle := prefix + strings.TrimSpace(title)
	sent := 0
	for i := range channels {
		ch := channels[i]
		go func(target model.IMChannel) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = s.SendWebhook(ctx, &target, fullTitle, bodyMD)
		}(ch)
		sent++
	}
	return sent
}

func feishuSign(timestamp, secret string) string {
	strToSign := timestamp + "\n" + secret
	h := hmac.New(sha256.New, []byte(strToSign))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func dingtalkSign(timestampMs int64, secret string) string {
	strToSign := fmt.Sprintf("%d\n%s", timestampMs, secret)
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(strToSign))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}
