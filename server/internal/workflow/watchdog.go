package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
)

const (
	// DefaultParallelMaxConcurrentRuns is the default per-node concurrency cap for worktree / parallel projects.
	DefaultParallelMaxConcurrentRuns = 50
	// DefaultStaleOutputTimeout automatically releases a workflow run to Attention when its terminal has no output for 15 minutes.
	DefaultStaleOutputTimeout = 15 * time.Minute
	// DefaultOfflineGracePeriod releases a running workflow after its bound agent stays offline for 2 minutes.
	DefaultOfflineGracePeriod = 2 * time.Minute
	// DefaultWatchdogInterval controls background stale-run polling cadence.
	DefaultWatchdogInterval = 30 * time.Second
	// DefaultClosedSessionGrace avoids false positives right as a session is being initialized.
	DefaultClosedSessionGrace = 10 * time.Second
	// DefaultExitedProcessGrace gives in-flight MCP update_progress(100) calls a brief window after PTY exit.
	DefaultExitedProcessGrace = 5 * time.Second
	// DefaultTerminalExitGrace is the quiet period after a definitive CLI exit/OOM/403 marker in terminal logs
	// before Watchdog releases the run to Attention (much faster than the 15m silent timeout).
	DefaultTerminalExitGrace = 20 * time.Second
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func (s *Service) terminalExitGrace() time.Duration {
	if s.TerminalExitGrace > 0 {
		return s.TerminalExitGrace
	}
	return DefaultTerminalExitGrace
}

// detectFatalTerminalExit inspects the tail of a run's terminal output (recorded after run start)
// for definitive CLI crash or process exit markers when output has gone quiet.
func detectFatalTerminalExit(rawTail string) (reason string, action string, ok bool) {
	if strings.TrimSpace(rawTail) == "" {
		return "", "", false
	}
	clean := ansiEscapeRe.ReplaceAllString(rawTail, "")
	if len(clean) > 1200 {
		clean = clean[len(clean)-1200:]
	}
	low := strings.ToLower(clean)
	if strings.Contains(clean, "ERR_MEMORY_ALLOCATION_FAILED") && (strings.Contains(clean, "Node.js v") || strings.Contains(clean, "node:internal")) {
		return "执行节点本机内存/虚拟提交内存不足（ERR_MEMORY_ALLOCATION_FAILED），已自动转为待介入并释放并发槽位（请减少同时运行的并行任务数后重试）", "workflow_oom_failed", true
	}
	if strings.Contains(low, "[ai] failed to authenticate. api error: 403") ||
		(strings.Contains(low, "insufficient account balance") && (strings.Contains(clean, "[DONE] status=") || strings.Contains(clean, "[AIDEV_WF_EXIT"))) ||
		(strings.Contains(low, "insufficient balance") && strings.Contains(low, "billing_error") && (strings.Contains(clean, "[DONE] status=") || strings.Contains(clean, "[AIDEV_WF_EXIT"))) {
		return "上游模型渠道余额不足或计费受限 (HTTP 403)，已自动转为待介入并释放并发槽位", "workflow_billing_failed", true
	}
	hasExitMarker := strings.Contains(clean, "[AIDEV_WF_EXIT") || strings.Contains(clean, "[DONE] status=")
	if hasExitMarker {
		if strings.Contains(low, "paging file is too small") || strings.Contains(low, "fatal error: out of memory") || strings.Contains(low, "cannot allocate memory") {
			return "执行节点本机内存/虚拟提交内存不足（OOM），AI 进程已退出，已自动转为待介入并释放并发槽位", "workflow_oom_failed", true
		}
		return "工作流 AI CLI 进程已退出但未汇报完成，已自动转为待介入并释放并发槽位（请查看终端日志或点击重试）", "workflow_process_exited", true
	}
	return "", "", false
}

func (s *Service) staleOutputTimeout() time.Duration {
	if s.StaleOutputTimeout > 0 {
		return s.StaleOutputTimeout
	}
	return DefaultStaleOutputTimeout
}

func (s *Service) offlineGracePeriod() time.Duration {
	if s.OfflineGracePeriod > 0 {
		return s.OfflineGracePeriod
	}
	return DefaultOfflineGracePeriod
}

func (s *Service) watchdogInterval() time.Duration {
	if s.WatchdogInterval > 0 {
		return s.WatchdogInterval
	}
	return DefaultWatchdogInterval
}

// StartWatchdog launches the background goroutine that continuously detects closed sessions,
// long-offline agents, and runs with 15+ minutes of zero terminal output, transitioning them
// to Attention and unblocking queued workflow runs.
func (s *Service) StartWatchdog(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	interval := s.watchdogInterval()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				s.CheckAndReleaseStaleRuns(now)
				s.ReconcileTestEnvHealth(now)
				s.RunRetentionAndBackup(now, s.DBDriver, s.DBDSN, false)
				s.ReconcileOperationalAlerts(now)
			}
		}
	}()
}

// OnTermSessionClosed releases any still-active workflow run whose terminal session was manually
// closed or destroyed before reporting completion, unblocking queued runs immediately.
func (s *Service) OnTermSessionClosed(agentID, sessionName, reason string) {
	agentID = strings.TrimSpace(agentID)
	sessionName = strings.TrimSpace(sessionName)
	if s == nil || s.db == nil || agentID == "" || sessionName == "" {
		return
	}
	var activeRuns []model.WorkflowRun
	if err := s.db.Where("agent_id = ? AND session_name = ? AND status IN ?", agentID, sessionName, []int{model.WfRunStarting, model.WfRunRunning}).
		Find(&activeRuns).Error; err != nil || len(activeRuns) == 0 {
		return
	}
	msg := "关联终端会话已关闭，已自动转为待介入并释放并发槽位"
	if r := strings.TrimSpace(reason); r != "" {
		msg = fmt.Sprintf("关联终端会话已关闭（%s），已自动转为待介入并释放并发槽位", r)
	}
	now := time.Now()
	freedProjects := make(map[string][2]uint64)
	for i := range activeRuns {
		if s.releaseRunToAttention(&activeRuns[i], 2, msg, "workflow_session_closed", now, false) && activeRuns[i].ProjectID > 0 {
			k := fmt.Sprintf("%d:%d", activeRuns[i].TenantID, activeRuns[i].ProjectID)
			freedProjects[k] = [2]uint64{activeRuns[i].TenantID, activeRuns[i].ProjectID}
		}
	}
	for _, tp := range freedProjects {
		go s.DispatchNextQueued(tp[0], tp[1])
	}
}

// OnTermCLIState watches for terminal shell exit ("done") and releases still-running workflow runs
// after a brief grace window (so an in-flight MCP completion call finishes first).
func (s *Service) OnTermCLIState(agentID, sessionName, state string) {
	if s == nil || s.db == nil || state != "done" {
		return
	}
	agentID = strings.TrimSpace(agentID)
	sessionName = strings.TrimSpace(sessionName)
	if agentID == "" || sessionName == "" {
		return
	}
	eventAt := time.Now()
	grace := s.ExitedProcessGrace
	if grace <= 0 {
		grace = DefaultExitedProcessGrace
	}
	time.Sleep(grace)

	// 保护 1：若在宽限期内同名会话已被新 Run 重建/恢复运行或产生新输出，说明本次 done 来自被替换的旧进程，绝不误杀新 Run。
	quietTol := 500 * time.Millisecond
	if half := grace / 2; half < quietTol {
		quietTol = half
	}
	activityCutoff := eventAt.Add(quietTol)
	if s.termHub != nil {
		if lastOut, ok := s.termHub.LastActivityAt(agentID, sessionName); ok && lastOut.After(activityCutoff) {
			return
		}
	}
	var sess model.TermSession
	if err := s.db.Select("status, cli_state, cli_state_since").
		Where("agent_id = ? AND name = ?", agentID, sessionName).
		Order("id DESC").First(&sess).Error; err == nil {
		if sess.Status == "active" && sess.CLIState == "working" {
			return
		}
		if sess.Status == "active" && sess.CLIState != "" && sess.CLIState != "done" && sess.CLIStateSince != nil && sess.CLIStateSince.After(eventAt) {
			return
		}
	}
	var laterLog model.TermLogRecord
	if err := s.db.Select("recorded_at").
		Where("agent_id = ? AND session_name = ? AND direction = ? AND recorded_at > ?", agentID, sessionName, "out", activityCutoff).
		Order("id DESC").First(&laterLog).Error; err == nil && laterLog.RecordedAt.After(activityCutoff) {
		return
	}

	var activeRuns []model.WorkflowRun
	if err := s.db.Where("agent_id = ? AND session_name = ? AND status IN ?", agentID, sessionName, []int{model.WfRunStarting, model.WfRunRunning}).
		Find(&activeRuns).Error; err != nil || len(activeRuns) == 0 {
		return
	}
	now := time.Now()
	msg := "工作流终端进程已退出但未汇报完成，已自动转为待介入并释放并发槽位（请查看终端日志或点击重试）"
	freedProjects := make(map[string][2]uint64)
	for i := range activeRuns {
		run := &activeRuns[i]
		// 保护 2：不释放启动时间晚于本次 done 事件的新 Run
		runStart := run.CreatedAt
		if run.StartedAt != nil && !run.StartedAt.IsZero() {
			runStart = *run.StartedAt
		}
		if runStart.After(eventAt) {
			continue
		}
		if s.releaseRunToAttention(run, 2, msg, "workflow_process_exited", now, true) && run.ProjectID > 0 {
			k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
			freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
		}
	}
	for _, tp := range freedProjects {
		go s.DispatchNextQueued(tp[0], tp[1])
	}
}

// CheckAndReleaseStaleRuns inspects all active workflow runs and automatically transitions stuck,
// closed-session, long-offline, or silent (15m+ no terminal output) runs to Attention, freeing slots
// and dispatching queued runs.
func (s *Service) CheckAndReleaseStaleRuns(now time.Time) int {
	if s == nil || s.db == nil {
		return 0
	}
	released := s.cleanupOrphanedActiveRuns(0, 0)

	var activeRuns []model.WorkflowRun
	if err := s.db.Where("status IN ?", []int{model.WfRunStarting, model.WfRunRunning}).
		Find(&activeRuns).Error; err != nil || len(activeRuns) == 0 {
		return released
	}

	staleTimeout := s.staleOutputTimeout()
	offlineGrace := s.offlineGracePeriod()
	closedGrace := DefaultClosedSessionGrace
	if s.ClosedSessionGrace > 0 {
		closedGrace = s.ClosedSessionGrace
	}

	freedProjects := make(map[string][2]uint64)
	for i := range activeRuns {
		run := &activeRuns[i]
		baseStart := run.CreatedAt
		if run.StartedAt != nil && !run.StartedAt.IsZero() {
			baseStart = *run.StartedAt
		}
		if baseStart.IsZero() {
			baseStart = now
		}

		agentID := strings.TrimSpace(run.AgentID)
		sessName := strings.TrimSpace(run.SessionName)

		var sess model.TermSession
		hasSess := false
		if agentID != "" && sessName != "" {
			if err := s.db.Where("agent_id = ? AND name = ?", agentID, sessName).Order("id DESC").First(&sess).Error; err == nil {
				hasSess = true
			}
		}

		// 1. Bound session is already closed
		// Protect runs still in WfRunStarting (Git/Worktree/session setup) and ignore stale closed sessions
		// whose updated_at predates this run's start time (left over from a prior run on the same session_name).
		if run.Status == model.WfRunStarting {
			if now.Sub(baseStart) >= 3*time.Minute {
				if s.releaseRunToAttention(run, 2, "工作流启动阶段超过 3 分钟未就绪，已自动转为待介入并释放并发槽位", "workflow_start_timeout", now, true) {
					released++
					k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
					freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
				}
			}
			continue
		}
		if hasSess && sess.Status == "closed" && now.Sub(baseStart) >= closedGrace {
			if sess.UpdatedAt.IsZero() || !sess.UpdatedAt.Before(baseStart.Add(-1*time.Second)) {
				if s.releaseRunToAttention(run, 2, "关联终端会话已关闭，已自动转为待介入并释放并发槽位", "workflow_session_closed", now, false) {
					released++
					k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
					freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
				}
				continue
			}
		}

		// 2. Bound agent has been offline past grace window
		if agentID != "" && s.termHub != nil && !s.termHub.IsAgentOnline(agentID) {
			offlineRef := baseStart
			var node model.AgentNode
			if err := s.db.Select("last_seen_at").Where("tenant_id = ? AND agent_id = ?", run.TenantID, agentID).First(&node).Error; err == nil {
				if node.LastSeenAt != nil && node.LastSeenAt.After(offlineRef) {
					offlineRef = *node.LastSeenAt
				}
			}
			if now.Sub(offlineRef) >= offlineGrace {
				mins := int(offlineGrace.Minutes())
				if mins < 1 {
					mins = 1
				}
				reason := fmt.Sprintf("执行节点 %s 已离线超过 %d 分钟，已自动转为待介入并释放并发槽位（节点上线后可重试）", agentID, mins)
				if s.releaseRunToAttention(run, 2, reason, "workflow_agent_offline", now, true) {
					released++
					k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
					freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
				}
				continue
			}
		}

		// 3. Stale terminal: zero output for >= StaleOutputTimeout (default 15 minutes)
		lastActivity := baseStart
		if s.termHub != nil && agentID != "" && sessName != "" {
			if t, ok := s.termHub.LastActivityAt(agentID, sessName); ok && t.After(lastActivity) {
				lastActivity = t
			}
		}
		// Also check persisted term_log_records so a recent server restart never causes false timeout
		if agentID != "" && sessName != "" {
			var lastLog model.TermLogRecord
			if err := s.db.Select("recorded_at").
				Where("agent_id = ? AND session_name = ? AND direction = ?", agentID, sessName, "out").
				Order("id DESC").First(&lastLog).Error; err == nil && lastLog.RecordedAt.After(lastActivity) {
				lastActivity = lastLog.RecordedAt
			}
		}
		// Also check recent LLM gateway token_usage_records for this requirement (since run start),
		// so quiet/batch CLIs actively making model calls are never false-positive killed.
		if run.RequirementID > 0 {
			var lastTok model.TokenUsageRecord
			if err := s.db.Select("recorded_at").
				Where("tenant_id = ? AND requirement_id = ? AND recorded_at >= ?", run.TenantID, run.RequirementID, baseStart).
				Order("recorded_at DESC").First(&lastTok).Error; err == nil && lastTok.RecordedAt.After(lastActivity) {
				lastActivity = lastTok.RecordedAt
			}
		}
		// 3a. Fast-fail when CLI emitted a definitive exit / OOM / 403-billing crash marker and has stayed quiet past TerminalExitGrace
		exitGrace := s.terminalExitGrace()
		if agentID != "" && sessName != "" && now.Sub(lastActivity) >= exitGrace {
			var tailRecs []model.TermLogRecord
			_ = s.db.Select("content").
				Where("agent_id = ? AND session_name = ? AND direction = ? AND recorded_at >= ?", agentID, sessName, "out", baseStart.Add(-2*time.Second)).
				Order("id DESC").Limit(6).Find(&tailRecs).Error
			if len(tailRecs) > 0 {
				var sb strings.Builder
				for j := len(tailRecs) - 1; j >= 0; j-- {
					sb.WriteString(tailRecs[j].Content)
				}
				if exitReason, exitAction, matched := detectFatalTerminalExit(sb.String()); matched {
					if s.releaseRunToAttention(run, 2, exitReason, exitAction, now, true) {
						released++
						k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
						freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
					}
					continue
				}
			}
		}

		// 3b. Stale terminal: zero output for >= StaleOutputTimeout (default 15 minutes)
		if now.Sub(lastActivity) >= staleTimeout {
			mins := int(staleTimeout.Minutes())
			if mins < 1 {
				mins = 1
			}
			reason := fmt.Sprintf("终端与模型网关已连续 %d 分钟无任何活跃输出（疑似卡死或进程已结束未完结），已自动转为待介入并释放并发槽位", mins)
			if s.releaseRunToAttention(run, 2, reason, "workflow_stale_timeout", now, true) {
				released++
				k := fmt.Sprintf("%d:%d", run.TenantID, run.ProjectID)
				freedProjects[k] = [2]uint64{run.TenantID, run.ProjectID}
			}
		}
	}

	for _, tp := range freedProjects {
		s.DispatchNextQueued(tp[0], tp[1])
	}
	return released
}

// ReconcileTestEnvHealth continuously monitors active projects whose test environment is
// marked healthy/starting/offline so stale green lights immediately flip to offline/unhealthy
// when a hosting agent disconnects or the test service process crashes.
func (s *Service) ReconcileTestEnvHealth(now time.Time) int {
	if s == nil || s.db == nil || s.termHub == nil {
		return 0
	}
	var projects []model.Project
	if err := s.db.Where(
		"status = ? AND test_status IN ? AND (test_health_url != '' OR test_env_url != '')",
		model.ProjectStatusActive,
		[]string{"healthy", "starting", "offline"},
	).Find(&projects).Error; err != nil || len(projects) == 0 {
		return 0
	}
	updated := 0
	for i := range projects {
		p := projects[i]
		hostAgent := strings.TrimSpace(p.TestAgentID)
		if hostAgent == "" {
			hostAgent = strings.TrimSpace(p.PreferredAgentID)
		}
		if hostAgent == "" {
			continue
		}
		online := s.termHub.IsAgentOnline(hostAgent)
		if !online {
			if p.TestStatus != "offline" {
				lbl := s.agentDisplayLabel(p.TenantID, hostAgent)
				msg := fmt.Sprintf("测试承载节点「%s」已离线，服务不可达", lbl)
				_ = s.db.Model(&model.Project{}).Where("id = ?", p.ID).Updates(map[string]any{
					"test_agent_id":   hostAgent,
					"test_status":     "offline",
					"test_status_msg": msg,
					"test_checked_at": &now,
				}).Error
				updated++
			}
			continue
		}

		// Node is online:
		// 1) If previously offline -> probe immediately to recover accurate live state
		// 2) If healthy -> re-probe every 45s to catch crashed/exited processes
		// 3) If stuck in starting > 110s -> settle via a probe
		shouldProbe := false
		switch p.TestStatus {
		case "offline":
			shouldProbe = true
		case "healthy":
			shouldProbe = p.TestCheckedAt == nil || now.Sub(*p.TestCheckedAt) >= 45*time.Second
		case "starting":
			shouldProbe = p.TestCheckedAt != nil && now.Sub(*p.TestCheckedAt) >= 110*time.Second
		}
		if shouldProbe {
			updated++
			go func(tenantID, projID uint64, aid string) {
				_, _ = s.CheckTestEnvHealthOnAgent(tenantID, 0, projID, 0, aid)
			}(p.TenantID, p.ID, hostAgent)
		}
	}
	return updated
}

func (s *Service) releaseRunToAttention(run *model.WorkflowRun, blockKind int, reason, logAction string, now time.Time, closeSession bool) bool {
	if run == nil {
		return false
	}
	res := s.db.Model(&model.WorkflowRun{}).
		Where("id = ? AND status IN ?", run.ID, []int{model.WfRunStarting, model.WfRunRunning}).
		Updates(map[string]any{
			"status":       model.WfRunAttention,
			"block_kind":   blockKind,
			"block_reason": reason,
			"ended_at":     &now,
		})
	if res.Error != nil || res.RowsAffected == 0 {
		return false
	}
	if run.TempMCPKeyID > 0 {
		_ = s.db.Model(&model.MCPKey{}).Where("id = ?", run.TempMCPKeyID).Update("enabled", false).Error
	}
	// Close the bound terminal session when watchdog/exit releases the run so WebTerm never retains zombie active tabs.
	if closeSession && strings.TrimSpace(run.AgentID) != "" && strings.TrimSpace(run.SessionName) != "" {
		var newerActive int64
		_ = s.db.Model(&model.WorkflowRun{}).
			Where("agent_id = ? AND session_name = ? AND id != ? AND status IN ?",
				run.AgentID, run.SessionName, run.ID, []int{model.WfRunStarting, model.WfRunRunning}).
			Count(&newerActive).Error
		if newerActive == 0 {
			if s.termHub != nil {
				s.termHub.CloseSession(run.AgentID, run.SessionName, fmt.Sprintf("工作流 Run #%d 已自动转为待介入并关闭终端会话", run.ID))
			} else {
				_ = s.db.Model(&model.TermSession{}).
					Where("agent_id = ? AND name = ? AND status != ?", run.AgentID, run.SessionName, "closed").
					Updates(map[string]any{
						"status":          "closed",
						"cli_state":       "done",
						"cli_state_since": now,
					}).Error
			}
		}
	}
	if run.RequirementID > 0 {
		_ = s.db.Model(&model.Requirement{}).Where("id = ?", run.RequirementID).Update("ai_locked", false).Error
		var reqStatus int
		var r model.Requirement
		if s.db.Select("status").First(&r, run.RequirementID).Error == nil {
			reqStatus = r.Status
		}
		_ = s.db.Create(&model.RequirementLog{
			TenantID:      run.TenantID,
			RequirementID: run.RequirementID,
			ProjectID:     run.ProjectID,
			Action:        logAction,
			FromStatus:    reqStatus,
			ToStatus:      reqStatus,
			Note:          fmt.Sprintf("工作流 Run #%d：%s", run.ID, reason),
			CreatedByName: "并发巡检卫士",
			CreatedAt:     now,
		}).Error
	}
	return true
}

// HandleBudgetBlocked stops runaway active workflow runs immediately when a hard budget policy
// circuit-breaker fires at the LLM gateway, preventing infinite 429 retry loops and freeing slots.
func (s *Service) HandleBudgetBlocked(tenantID, projectID, reqID, userID uint64, reason string) {
	if s == nil || s.db == nil || reqID == 0 {
		return
	}
	var activeRuns []model.WorkflowRun
	if err := s.db.Where("tenant_id = ? AND requirement_id = ? AND status IN ?", tenantID, reqID, []int{model.WfRunStarting, model.WfRunRunning}).
		Find(&activeRuns).Error; err != nil || len(activeRuns) == 0 {
		return
	}
	now := time.Now()
	freed := false
	for i := range activeRuns {
		if s.releaseRunToAttention(&activeRuns[i], 2, reason, "workflow_budget_blocked", now, true) {
			freed = true
		}
	}
	if freed && projectID > 0 {
		go s.DispatchNextQueued(tenantID, projectID)
	}
	if strings.Contains(reason, "余额不足") || strings.Contains(reason, "计费受限") {
		go s.EmitOperationalAlertDedup(
			tenantID,
			fmt.Sprintf("ch_billing_blocked:%d", tenantID),
			"critical",
			"上游模型渠道余额不足/计费受限告警",
			fmt.Sprintf("- **触发原因**：%s\n- **影响需求**：#%d\n- **平台动作**：已立即将受影响的工作流转为「待介入」并释放并发槽位，请及时补充上游渠道余额或检查备选容灾渠道。", reason, reqID),
		)
	}
}
