package workflow

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ai-dev-platform/server/internal/llm"
	"ai-dev-platform/server/internal/model"
)

var (
	opAlertMu      sync.Mutex
	opAlertLastRun time.Time
	opAlertDedup   = map[string]time.Time{}
)

const (
	opAlertCheckInterval = 5 * time.Minute
	opAlertDedupWindow   = 30 * time.Minute
)

// EmitOperationalAlertDedup dispatches an operational IM alert immediately while respecting the 30m dedup window.
func (s *Service) EmitOperationalAlertDedup(tenantID uint64, dedupKey, level, title, body string) bool {
	if s == nil || s.OnOperationalAlert == nil || strings.TrimSpace(dedupKey) == "" {
		return false
	}
	now := time.Now()
	opAlertMu.Lock()
	if last, ok := opAlertDedup[dedupKey]; ok && now.Sub(last) < opAlertDedupWindow {
		opAlertMu.Unlock()
		return false
	}
	opAlertDedup[dedupKey] = now
	opAlertMu.Unlock()
	s.OnOperationalAlert(tenantID, level, title, body)
	return true
}

// ReconcileOperationalAlerts inspects LLM channel 429 spikes, channel low balances,
// offline shared test machines, and high node memory/disk usage (>85%), dispatching deduplicated
// alerts to IM channels via OnOperationalAlert.
func (s *Service) ReconcileOperationalAlerts(now time.Time) int {
	if s == nil || s.db == nil || s.OnOperationalAlert == nil {
		return 0
	}
	opAlertMu.Lock()
	if !opAlertLastRun.IsZero() && now.Sub(opAlertLastRun) < opAlertCheckInterval {
		opAlertMu.Unlock()
		return 0
	}
	opAlertLastRun = now
	opAlertMu.Unlock()

	shouldSend := func(key string) bool {
		opAlertMu.Lock()
		defer opAlertMu.Unlock()
		if last, ok := opAlertDedup[key]; ok && now.Sub(last) < opAlertDedupWindow {
			return false
		}
		opAlertDedup[key] = now
		return true
	}

	sent := 0
	// 1. Model channel 429/error spike (>30% over last 10m with >=5 calls) & low balance alert
	var channels []model.ModelChannel
	_ = s.db.Where("enabled = ?", true).Find(&channels).Error
	statsMap := llm.SnapshotChannelWindowStats()
	for _, ch := range channels {
		if st, ok := statsMap[ch.ID]; ok && st.Total10m >= 5 && st.ErrorRate > 0.30 {
			key := fmt.Sprintf("ch_err:%d", ch.ID)
			if shouldSend(key) {
				s.OnOperationalAlert(
					ch.TenantID, "warning",
					fmt.Sprintf("模型渠道异常告警：%s", ch.Name),
					fmt.Sprintf("- **渠道**：%s (`%s`)\n- **近 10 分钟请求**：%d 次，异常 %d 次（429 限流 %d 次，错误率 **%.1f%%**）\n- **最近报错**：%s\n- **建议**：检查上游配额或配置备选容灾渠道。",
						ch.Name, ch.Provider, st.Total10m, st.Err10m, st.Rate429, st.ErrorRate*100, fallbackStr(ch.LastErrorMsg, "无")),
				)
				sent++
			}
		}
		if ch.CooldownUntil != nil && ch.CooldownUntil.After(now) && strings.TrimSpace(ch.LastErrorMsg) != "" {
			lowErr := strings.ToLower(ch.LastErrorMsg)
			if strings.Contains(lowErr, "insufficient balance") || strings.Contains(lowErr, "billing_error") || strings.Contains(lowErr, "insufficient account balance") || strings.Contains(lowErr, "余额不足") {
				key := fmt.Sprintf("ch_billing_cool:%d", ch.ID)
				if shouldSend(key) {
					s.OnOperationalAlert(
						ch.TenantID, "critical",
						fmt.Sprintf("模型渠道余额耗尽告警：%s", ch.Name),
						fmt.Sprintf("- **渠道**：%s (`%s`)\n- **状态**：已自动冷却至 %s\n- **上游返回**：%s\n- **建议**：请立即充值或检查备选容灾渠道。",
							ch.Name, ch.Provider, ch.CooldownUntil.Format("15:04:05"), ch.LastErrorMsg),
					)
					sent++
				}
			}
		}
		if ch.BalanceAlertCNY > 0 && ch.BalanceCNY <= ch.BalanceAlertCNY {
			key := fmt.Sprintf("ch_bal:%d", ch.ID)
			if shouldSend(key) {
				s.OnOperationalAlert(
					ch.TenantID, "warning",
					fmt.Sprintf("模型渠道余额预警：%s", ch.Name),
					fmt.Sprintf("- **渠道**：%s\n- **当前余额**：¥%.2f（低于预警阈值 ¥%.2f）\n- 请及时充值，避免 AI 工作流中断。", ch.Name, ch.BalanceCNY, ch.BalanceAlertCNY),
				)
				sent++
			}
		}
	}

	// 2. Shared test nodes offline & online node memory/disk > 85%
	var nodes []model.AgentNode
	_ = s.db.Where("enabled = ?", true).Find(&nodes).Error
	for _, n := range nodes {
		online := s.termHub != nil && s.termHub.IsAgentOnline(n.AgentID)
		if n.IsShared && !online {
			key := fmt.Sprintf("shared_offline:%s", n.AgentID)
			if shouldSend(key) {
				s.OnOperationalAlert(
					n.TenantID, "critical",
					fmt.Sprintf("共享测试机离线告警：%s", fallbackStr(n.Name, n.AgentID)),
					fmt.Sprintf("- **节点**：%s (`%s`)\n- **公网地址**：%s\n- 该共享测试机当前已断开连接，可能影响团队在线联调验收，请及时排查 systemd 服务。",
						fallbackStr(n.Name, n.AgentID), n.AgentID, fallbackStr(n.PublicHost, "-")),
				)
				sent++
			}
			continue
		}
		if online && (n.MemPercent >= 85 || n.DiskPercent >= 85) {
			key := fmt.Sprintf("node_res:%s", n.AgentID)
			if shouldSend(key) {
				s.OnOperationalAlert(
					n.TenantID, "warning",
					fmt.Sprintf("执行节点资源高压告警：%s", fallbackStr(n.Name, n.AgentID)),
					fmt.Sprintf("- **节点**：%s (`%s`)\n- **内存占用**：%.1f%%\n- **磁盘占用**：%.1f%%\n- 建议清理旧构建缓存或扩容磁盘，防止构建失败。",
						fallbackStr(n.Name, n.AgentID), n.AgentID, n.MemPercent, n.DiskPercent),
				)
				sent++
			}
		}
	}
	return sent
}
