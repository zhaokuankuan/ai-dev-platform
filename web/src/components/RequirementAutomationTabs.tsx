import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Collapse,
  Empty,
  Input,
  InputNumber,
  Progress,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconBranch, IconCopy, IconPlay, IconPlus, IconRefresh, IconTerminal, IconTickCircle } from '@douyinfe/semi-icons';
import {
  AgentNode,
  BypassAuthReq,
  ComplexConfig,
  ComplexHandoff,
  ComplexModuleView,
  TakeoverItem,
  v1Api,
  WorkflowItem,
  WorkflowRunItem,
} from '../api/v1';
import { formatDateTime } from '../constants/requirement';
import { copyToClipboard } from '../utils/clipboard';

const RUN_STATUS_META: Record<number, { label: string; color: 'grey' | 'blue' | 'orange' | 'green' | 'red' }> = {
  1: { label: '排队中', color: 'grey' },
  2: { label: '启动中', color: 'blue' },
  3: { label: '运行中', color: 'blue' },
  4: { label: '需人工关注', color: 'orange' },
  5: { label: '已完成', color: 'green' },
  6: { label: '失败', color: 'red' },
  7: { label: '已重置', color: 'grey' },
};

function formatRunDuration(startedAt?: string, endedAt?: string, nowMs = Date.now()): string {
  if (!startedAt) return '-';
  const start = new Date(startedAt).getTime();
  if (Number.isNaN(start)) return '-';
  const end = endedAt ? new Date(endedAt).getTime() : nowMs;
  const sec = Math.max(0, Math.floor((end - start) / 1000));
  if (sec < 60) return `${sec}秒`;
  const min = Math.floor(sec / 60);
  const remSec = sec % 60;
  if (min < 60) return `${min}分${remSec}秒`;
  const hr = Math.floor(min / 60);
  const remMin = min % 60;
  return `${hr}小时${remMin}分`;
}

function stripAnsi(s: string): string {
  return (s || '').replace(/\x1B\[[0-?]*[ -/]*[@-~]/g, '').replace(/\x1B\][^\x07\x1B]*(?:\x07|\x1B\\)/g, '');
}

export const RequirementWorkflowPanel: React.FC<{ reqId: number; onChanged: () => void }> = ({ reqId, onChanged }) => {
  const navigate = useNavigate();
  const [runs, setRuns] = useState<WorkflowRunItem[]>([]);
  const [takeovers, setTakeovers] = useState<TakeoverItem[]>([]);
  const [workflows, setWorkflows] = useState<WorkflowItem[]>([]);
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [selWf, setSelWf] = useState<number | undefined>(undefined);
  const [selAgent, setSelAgent] = useState<string | undefined>(undefined);
  const [takeoverReason, setTakeoverReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [showLiveLog, setShowLiveLog] = useState(true);
  const [liveLogText, setLiveLogText] = useState('');
  const [liveLogLoading, setLiveLogLoading] = useState(false);

  const hasActiveRun = runs.some((r) => r.status === 2 || r.status === 3);
  const latestLogRun = runs.find((r) => (r.status === 2 || r.status === 3) && r.agent_id && r.session_name)
    || runs.find((r) => r.agent_id && r.session_name)
    || null;
  const canReadLatestLog = !!(
    latestLogRun?.agent_id &&
    agents.some((a) => a.agent_id === latestLogRun.agent_id && a.online)
  );

  const fetchLiveScreen = useCallback(async (quiet = false, force = false) => {
    if (!latestLogRun?.agent_id || !latestLogRun?.session_name) {
      setLiveLogText('');
      return;
    }
    if (!force && !canReadLatestLog) {
      setLiveLogText('');
      return;
    }
    if (!quiet) setLiveLogLoading(true);
    try {
      const res = await v1Api.readSessionScreen(latestLogRun.agent_id, latestLogRun.session_name, 90);
      setLiveLogText(stripAnsi(res.screen || ''));
    } catch {
      // ignore offline or foreign node
    } finally {
      if (!quiet) setLiveLogLoading(false);
    }
  }, [latestLogRun?.agent_id, latestLogRun?.session_name, canReadLatestLog]);

  useEffect(() => {
    if (!showLiveLog || !latestLogRun || !canReadLatestLog) return;
    fetchLiveScreen(false, false);
    if (!hasActiveRun) return;
    const t = window.setInterval(() => {
      setNowMs(Date.now());
      fetchLiveScreen(true, false);
    }, 3000);
    return () => window.clearInterval(t);
  }, [showLiveLog, latestLogRun, hasActiveRun, canReadLatestLog, fetchLiveScreen]);

  const load = useCallback(async () => {
    try {
      const [r, t, w, a] = await Promise.all([
        v1Api.listReqWorkflowRuns(reqId),
        v1Api.listTakeovers(reqId),
        v1Api.listWorkflows(),
        v1Api.listAgents(),
      ]);
      setRuns(r.items || []);
      setTakeovers(t.items || []);
      setWorkflows(w.items || []);
      setAgents(a.items || []);
    } catch {
      // ignore
    }
  }, [reqId]);

  useEffect(() => {
    load();
  }, [load]);

  const activeTk = takeovers.find((x) => x.active);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingTop: 12 }}>
      <Card title="启动自动化 AI 工作流" bodyStyle={{ padding: 12 }}>
        <Space wrap>
          <Select
            size="small"
            style={{ width: 180 }}
            placeholder="自动匹配工作流"
            showClear
            value={selWf}
            onChange={(v) => setSelWf(v ? Number(v) : undefined)}
            optionList={workflows.map((w) => ({ value: w.id, label: `${w.name} (${w.kind})` }))}
          />
          <Select
            size="small"
            style={{ width: 200 }}
            placeholder="自动选择我的在线节点"
            showClear
            value={selAgent}
            onChange={(v) => setSelAgent(v ? String(v) : undefined)}
            optionList={agents.map((a) => ({
              value: a.agent_id,
              label: `${a.name}${a.owner_nickname && !a.is_mine ? ` [${a.owner_nickname}]` : ''} (${a.online ? '在线' : '离线'})`,
            }))}
          />
          <Button
            size="small"
            theme="solid"
            icon={<IconPlay />}
            loading={busy}
            onClick={async () => {
              setBusy(true);
              try {
                const res = await v1Api.startReqWorkflow(reqId, { workflow_id: selWf, agent_id: selAgent });
                Toast.success(`已启动工作流 Run #${res.run.id}`);
                load();
                onChanged();
              } finally {
                setBusy(false);
              }
            }}
          >
            启动工作流
          </Button>
          <Button size="small" icon={<IconRefresh />} onClick={load} />
        </Space>
      </Card>

      {/* Embedded Real-time Terminal Log Preview (no need to jump away to WebTerm) */}
      {latestLogRun && (
        <Card
          title={
            <Space spacing={6}>
              <IconTerminal />
              <span>实时执行终端日志</span>
              <Tag size="small" color={hasActiveRun ? 'blue' : 'grey'} type={hasActiveRun ? 'solid' : 'light'}>
                {latestLogRun.session_name}
              </Tag>
            </Space>
          }
          headerExtraContent={
            <Space spacing={4}>
              <Button size="small" theme="borderless" icon={<IconRefresh />} loading={liveLogLoading} onClick={() => fetchLiveScreen(false)}>
                刷新
              </Button>
              <Button size="small" theme="borderless" onClick={() => setShowLiveLog((v) => !v)}>
                {showLiveLog ? '收起' : '展开'}
              </Button>
              <Button
                size="small"
                theme="light"
                type="primary"
                icon={<IconTerminal />}
                onClick={() =>
                  navigate(
                    `/exec?agent_id=${encodeURIComponent(latestLogRun.agent_id)}&session=${encodeURIComponent(latestLogRun.session_name)}`
                  )
                }
              >
                放大终端
              </Button>
            </Space>
          }
          bodyStyle={{ padding: showLiveLog ? 10 : 0 }}
        >
          {showLiveLog && (
            <pre
              style={{
                margin: 0,
                padding: '10px 12px',
                borderRadius: 8,
                background: '#0d1117',
                color: '#d1d5db',
                fontFamily: 'ui-monospace, Consolas, monospace',
                fontSize: 11.5,
                lineHeight: 1.5,
                maxHeight: 240,
                overflowY: 'auto',
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-all',
              }}
            >
              {liveLogText.trim() || '（终端暂无输出或节点当前离线；工作流运行中每 3 秒自动刷新日志）'}
            </pre>
          )}
        </Card>
      )}

      <Card title="人工接管与旁路会话" bodyStyle={{ padding: 12 }}>
        {activeTk ? (
          <Space vertical align="start" style={{ width: '100%' }}>
            <div>
              <Tag color="orange">当前生效中：{activeTk.kind === 'bypass' ? '旁路会话' : '人工接管'}</Tag>{' '}
              <span>接管人：{activeTk.owner_name} · 原因：{activeTk.reason || '-'}</span>
              {activeTk.session_name && <div style={{ fontSize: 12, marginTop: 4 }}>会话：<code>{activeTk.session_name}</code></div>}
            </div>
            <Space wrap>
              <Button size="small" theme="solid" onClick={() => v1Api.releaseTakeover(reqId, 'resume').then(() => { Toast.success('已释放接管并恢复 AI'); load(); onChanged(); })}>
                释放并恢复 AI
              </Button>
              <Button size="small" onClick={() => v1Api.releaseTakeover(reqId, 'restart').then(() => { Toast.success('已释放并重启新会话'); load(); onChanged(); })}>
                释放并重启
              </Button>
              <Button size="small" onClick={() => v1Api.releaseTakeover(reqId, 'keep_paused').then(() => { Toast.success('已释放并保持暂停'); load(); onChanged(); })}>
                仅释放保持暂停
              </Button>
            </Space>
          </Space>
        ) : (
          <Space wrap style={{ width: '100%' }}>
            <Input
              size="small"
              style={{ width: 240 }}
              value={takeoverReason}
              onChange={setTakeoverReason}
              placeholder="接管/旁路原因（如：修复依赖配置）"
            />
            <Button
              size="small"
              type="warning"
              onClick={() =>
                v1Api.startTakeover(reqId, { kind: 'human', reason: takeoverReason || '人工介入排查' }).then(() => {
                  Toast.success('已开启人工接管');
                  setTakeoverReason('');
                  load();
                  onChanged();
                })
              }
            >
              人工接管
            </Button>
            <Button
              size="small"
              onClick={() =>
                v1Api.startTakeover(reqId, { kind: 'bypass', reason: takeoverReason || '旁路调试验证', agent_id: selAgent }).then((res) => {
                  Toast.success(`已开启旁路会话 ${res.takeover.session_name}`);
                  setTakeoverReason('');
                  load();
                  onChanged();
                })
              }
            >
              开启旁路会话
            </Button>
          </Space>
        )}
      </Card>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 4 }}>
        <Space>
          <Typography.Title heading={6} style={{ margin: 0 }}>
            运行历史 ({runs.length})
          </Typography.Title>
          {hasActiveRun && (
            <Tag size="small" color="blue" type="solid">
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                <Spin size="small" style={{ transform: 'scale(0.65)', margin: -4 }} />
                工作流运行中
              </span>
            </Tag>
          )}
        </Space>
      </div>
      {runs.length === 0 ? (
        <Empty description="暂无工作流运行记录" />
      ) : (
        runs.map((r) => {
          const isRunning = r.status === 2 || r.status === 3;
          const stMeta = RUN_STATUS_META[r.status] || { label: `状态 ${r.status}`, color: 'grey' as const };
          const startStr = formatDateTime(r.started_at || r.created_at);
          const endStr = r.ended_at ? formatDateTime(r.ended_at) : isRunning ? '进行中' : '-';
          const durStr = formatRunDuration(r.started_at || r.created_at, r.ended_at, nowMs);
          return (
            <Card
              key={r.id}
              bodyStyle={{ padding: 10 }}
              style={isRunning ? { borderColor: 'var(--semi-color-primary)', background: 'var(--semi-color-primary-light-default)' } : undefined}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <Space wrap spacing={6}>
                  <strong>Run #{r.id}</strong>
                  {r.workflow_name && (
                    <Tag size="small" color="cyan" type="light">
                      {r.workflow_name}
                    </Tag>
                  )}
                  <Tag size="small" color={stMeta.color} type={isRunning ? 'solid' : 'light'}>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                      {isRunning && <Spin size="small" style={{ transform: 'scale(0.65)', margin: -4 }} />}
                      {stMeta.label}
                    </span>
                  </Tag>
                  <span style={{ fontSize: 12 }}>
                    {r.agent_id || '待分配'} / <code>{r.session_name}</code> (L{r.lane_no}-S{r.segment_no})
                  </span>
                </Space>
                <Space>
                  {r.agent_id && r.session_name && (
                    <Button
                      size="small"
                      type="primary"
                      theme={isRunning ? 'solid' : 'light'}
                      icon={<IconTerminal />}
                      onClick={() =>
                        navigate(
                          `/exec?agent_id=${encodeURIComponent(r.agent_id)}&session=${encodeURIComponent(r.session_name)}`
                        )
                      }
                    >
                      查看终端
                    </Button>
                  )}
                  {r.status === 1 && (
                    <Button
                      size="small"
                      theme="solid"
                      type="primary"
                      icon={<IconPlay />}
                      onClick={() =>
                        v1Api.forceStartWorkflowRun(r.id).then((res) => {
                          Toast.success(`已跳过排队立即启动 Run #${res.run.id}`);
                          load();
                          onChanged();
                        })
                      }
                    >
                      立即启动
                    </Button>
                  )}
                  {r.status <= 4 && (
                    <>
                      {r.status !== 1 && (
                        <Button size="small" onClick={() => v1Api.completeWorkflowRun(r.id).then(() => { load(); onChanged(); })}>
                          完结
                        </Button>
                      )}
                      <Button size="small" type="danger" onClick={() => v1Api.resetWorkflowRun(r.id).then(() => { load(); onChanged(); })}>
                        重置
                      </Button>
                    </>
                  )}
                </Space>
              </div>
              <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 6, display: 'flex', gap: 14, flexWrap: 'wrap' }}>
                <span>启动：{startStr}</span>
                <span>结束：{endStr}</span>
                <span>{isRunning ? `已运行：${durStr}` : `耗时：${durStr}`}</span>
              </div>
              {r.block_reason && <div style={{ fontSize: 12, color: 'var(--semi-color-danger)', marginTop: 4 }}>{r.block_reason}</div>}
            </Card>
          );
        })
      )}
    </div>
  );
};

export const RequirementComplexPanel: React.FC<{ reqId: number; onChanged: () => void }> = ({ reqId, onChanged }) => {
  const navigate = useNavigate();
  const [cfg, setCfg] = useState<ComplexConfig | null>(null);
  const [mods, setMods] = useState<ComplexModuleView[]>([]);
  const [handoffs, setHandoffs] = useState<(ComplexHandoff & { completed?: string[]; todo?: string[] })[]>([]);
  const [laneRuns, setLaneRuns] = useState<(WorkflowRunItem & { context_pct?: number; is_closing_lane?: boolean })[]>([]);
  const [bypassReqs, setBypassReqs] = useState<BypassAuthReq[]>([]);
  const [planText, setPlanText] = useState('后端接口与数据层\n前端交互与联调\n自动化测试与文档');
  const [hfSummary, setHfSummary] = useState('');
  const [hfNext, setHfNext] = useState('');

  const load = useCallback(async () => {
    try {
      const res = await v1Api.getComplexProgress(reqId);
      setCfg(res.config);
      setMods(res.modules || []);
      setHandoffs(res.handoffs || []);
      setLaneRuns(res.runs || []);
      setBypassReqs(res.bypass_requests || []);
    } catch {
      // ignore
    }
  }, [reqId]);

  useEffect(() => {
    load();
  }, [load]);

  const submitQuickPlan = async () => {
    const names = planText
      .split('\n')
      .map((s) => s.trim())
      .filter(Boolean);
    if (names.length === 0) return;
    const plan = names.map((name, idx) => ({
      name,
      lane_no: idx + 1,
      depends_on_idx: idx === 0 ? [] : [0],
      billing_points: 2,
      estimated_days: 1,
    }));
    await v1Api.submitComplexPlan(reqId, plan);
    Toast.success(`已创建 ${plan.length} 个并行泳道模块与 git worktree 规划`);
    load();
    onChanged();
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingTop: 12 }}>
      {cfg && (
        <Card title={`复杂功能并行编排（阶段：${cfg.phase_status}）`} bodyStyle={{ padding: 12 }}>
          <Space wrap>
            <span>最大并行泳道</span>
            <InputNumber
              size="small"
              style={{ width: 70 }}
              min={1}
              max={10}
              value={cfg.max_parallel_lanes}
              onChange={(v) => setCfg({ ...cfg, max_parallel_lanes: Number(v) })}
            />
            <span>上下文上限 %</span>
            <InputNumber
              size="small"
              style={{ width: 70 }}
              min={40}
              max={95}
              value={cfg.context_limit_pct}
              onChange={(v) => setCfg({ ...cfg, context_limit_pct: Number(v) })}
            />
            <Button size="small" onClick={() => v1Api.updateComplexConfig(reqId, cfg).then(() => Toast.success('并行参数已保存'))}>
              保存参数
            </Button>
            <Button
              size="small"
              theme="solid"
              icon={<IconBranch />}
              onClick={() =>
                v1Api.startComplexClosing(reqId).then(() => {
                  Toast.success('已启动独立收口线（合入与收尾回归）');
                  load();
                  onChanged();
                })
              }
            >
              启动独立收口线
            </Button>
          </Space>
        </Card>
      )}

      {/* P1.1: Bypass Auth Approval Cards inside Complex Panel */}
      {bypassReqs.filter((b) => b.status === 'pending').length > 0 && (
        <Card title="待审批高危权限（批准后自动续跑）" bodyStyle={{ padding: 12 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {bypassReqs
              .filter((b) => b.status === 'pending')
              .map((bp) => {
                let items: { key?: string; label?: string; reason?: string }[] = [];
                try {
                  const arr = JSON.parse(bp.items_json || '[]');
                  if (Array.isArray(arr)) items = arr;
                } catch {
                  // ignore
                }
                return (
                  <Banner
                    key={bp.id}
                    type="warning"
                    fullMode={false}
                    closeIcon={null}
                    title={`权限申请 #${bp.id} · 会话 ${bp.session_name || '-'}`}
                    description={
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 4 }}>
                        {items.map((it, idx) => (
                          <div key={idx} style={{ fontSize: 12 }}>
                            • <b>{it.label || it.key}</b>：{it.reason}
                          </div>
                        ))}
                        <Space>
                          <Button
                            size="small"
                            theme="solid"
                            onClick={async () => {
                              const keys = items.map((x) => String(x.key || '')).filter(Boolean);
                              const res = await v1Api.decideBypassRequest(bp.id, 'approved', keys, '批准并自动续跑');
                              Toast.success(res?.resumed_run_id ? `已批准并续跑 Run #${res.resumed_run_id}` : '已批准');
                              load();
                              onChanged();
                            }}
                          >
                            批准并自动续跑
                          </Button>
                          <Button
                            size="small"
                            type="danger"
                            theme="light"
                            onClick={async () => {
                              await v1Api.decideBypassRequest(bp.id, 'rejected', [], '人工拒绝');
                              Toast.info('已拒绝');
                              load();
                            }}
                          >
                            拒绝
                          </Button>
                        </Space>
                      </div>
                    }
                  />
                );
              })}
          </div>
        </Card>
      )}

      {/* P1.1: Live Parallel Lanes & Dedicated Closing Lane Status */}
      {laneRuns.length > 0 && (
        <Card title={`并行泳道 & 独立收口线实时状态 (${laneRuns.length})`} bodyStyle={{ padding: 12 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {laneRuns.map((r) => {
              const st = RUN_STATUS_META[r.status] || { label: `状态 ${r.status}`, color: 'grey' as const };
              const ctxPct = r.context_pct || 0;
              return (
                <div
                  key={r.id}
                  style={{
                    padding: '8px 10px',
                    borderRadius: 8,
                    border: '1px solid ' + (r.is_closing_lane ? '#7c3aed' : 'var(--semi-color-border)'),
                    background: r.is_closing_lane ? 'rgba(124, 58, 237, 0.06)' : 'var(--app-subtle-bg)',
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
                    <Space spacing={6} wrap>
                      {r.is_closing_lane ? (
                        <Tag size="small" color="purple" type="solid">独立收口线</Tag>
                      ) : (
                        <Tag size="small" color="blue" type="light">L{r.lane_no}-S{r.segment_no}</Tag>
                      )}
                      <b>Run #{r.id}</b>
                      <Tag size="small" color={st.color} type="light">{st.label}</Tag>
                      <code style={{ fontSize: 11.5 }}>{r.session_name || '-'}</code>
                    </Space>
                    {r.agent_id && r.session_name && (
                      <Button
                        size="small"
                        theme="light"
                        icon={<IconTerminal />}
                        onClick={() => navigate(`/exec?agent_id=${encodeURIComponent(r.agent_id)}&session=${encodeURIComponent(r.session_name)}`)}
                      >
                        看终端
                      </Button>
                    )}
                  </div>
                  {ctxPct > 0 && (
                    <div style={{ marginTop: 6, display: 'flex', alignItems: 'center', gap: 8 }}>
                      <span style={{ fontSize: 11.5, color: ctxPct >= 75 ? '#f59e0b' : 'var(--semi-color-text-2)', minWidth: 82 }}>
                        上下文 {ctxPct}%
                      </span>
                      <Progress percent={ctxPct} size="small" showInfo={false} style={{ flex: 1 }} />
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </Card>
      )}

      <Card title={`并行模块 DAG 泳道 (${mods.length})`} bodyStyle={{ padding: 12 }}>
        {mods.length === 0 ? (
          <Space vertical align="start" style={{ width: '100%' }}>
            <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>每行一个模块名，将自动建立 DAG 依赖关系与独立 git worktree 路径：</div>
            <TextArea rows={3} value={planText} onChange={setPlanText} />
            <Button size="small" theme="solid" icon={<IconPlus />} onClick={submitQuickPlan}>
              生成并行泳道计划
            </Button>
          </Space>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {mods.map((m) => (
              <div key={m.id} style={{ padding: 10, border: '1px solid var(--semi-color-border)', borderRadius: 6 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <Space>
                    <Tag color="blue" size="small">泳道 #{m.lane_no}</Tag>
                    <strong>{m.name}</strong>
                    {m.runnable ? (
                      <Tag size="small" color="green">可立即执行</Tag>
                    ) : m.progress >= 100 ? (
                      <Tag size="small" color="cyan">已完成</Tag>
                    ) : (
                      <Tag size="small" color="orange">等待上游 #{(m.blocked_by || []).join(',')}</Tag>
                    )}
                  </Space>
                  <Space>
                    <span style={{ fontSize: 12 }}>可供下游使用</span>
                    <Switch
                      size="small"
                      checked={m.downstream_ready}
                      onChange={(v) => v1Api.markComplexModuleAvailable(reqId, m.id, v).then(() => load())}
                    />
                  </Space>
                </div>
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', margin: '4px 0' }}>
                  Worktree: <code>{m.worktree_path || '-'}</code>
                </div>
                <Progress percent={m.progress} showInfo size="small" />
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card title={`分段接力交接记录 (${handoffs.length})`} bodyStyle={{ padding: 12 }}>
        <Space vertical align="start" style={{ width: '100%', marginBottom: 10 }}>
          <Input size="small" value={hfSummary} onChange={setHfSummary} placeholder="本段完成总结（上下文达阈值或分段切换时记录）" />
          <Space style={{ width: '100%' }}>
            <Input size="small" value={hfNext} onChange={setHfNext} placeholder="下一段启动第一步指引" style={{ flex: 1 }} />
            <Button
              size="small"
              onClick={async () => {
                if (!hfSummary.trim()) return;
                await v1Api.submitComplexHandoff(reqId, { summary: hfSummary, next_step: hfNext, reason: 'context_limit', context_pct: 82 });
                setHfSummary('');
                setHfNext('');
                Toast.success('分段交接已写入');
                load();
              }}
            >
              写入交接
            </Button>
          </Space>
        </Space>
        {handoffs.length === 0 ? (
          <Typography.Text type="tertiary" size="small">暂无分段交接记录</Typography.Text>
        ) : (
          <Collapse defaultActiveKey={[String(handoffs[0]?.id || '')]}>
            {handoffs.map((h) => (
              <Collapse.Panel
                key={String(h.id)}
                itemKey={String(h.id)}
                header={
                  <Space spacing={6} wrap>
                    <Tag size="small" color="blue">L{h.lane_no}-S{h.segment_no}</Tag>
                    <strong style={{ fontSize: 12.5 }}>{h.summary}</strong>
                    {h.context_pct > 0 && <Tag size="small" color={h.context_pct >= 80 ? 'orange' : 'grey'}>上下文 {h.context_pct}%</Tag>}
                    {h.commit_sha && (
                      <Tag
                        size="small"
                        color="cyan"
                        type="light"
                        onClick={(e) => {
                          e.stopPropagation();
                          void copyToClipboard(h.commit_sha, `已复制 Commit ${h.commit_sha.slice(0, 8)}`);
                        }}
                      >
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
                          <IconCopy size="extra-small" />
                          {h.commit_sha.slice(0, 8)}
                        </span>
                      </Tag>
                    )}
                  </Space>
                }
              >
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontSize: 12.5 }}>
                  <div style={{ color: 'var(--semi-color-text-2)' }}>
                    交接人：{h.created_by_name || '-'} · 时间：{formatDateTime(h.created_at)}
                    {h.branch_name ? ` · 分支：${h.branch_name}` : ''}
                  </div>
                  {h.completed && h.completed.length > 0 && (
                    <div>
                      <div style={{ fontWeight: 600, color: '#059669', marginBottom: 4 }}>本段已完成项：</div>
                      {h.completed.map((c, idx) => (
                        <div key={idx} style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 2 }}>
                          <IconTickCircle style={{ color: '#10b981' }} size="small" />
                          <span>{c}</span>
                        </div>
                      ))}
                    </div>
                  )}
                  {h.todo && h.todo.length > 0 && (
                    <div>
                      <div style={{ fontWeight: 600, color: '#d97706', marginBottom: 4 }}>待续跑事项：</div>
                      {h.todo.map((td, idx) => (
                        <div key={idx} style={{ marginBottom: 2 }}>• {td}</div>
                      ))}
                    </div>
                  )}
                  {h.next_step && (
                    <div style={{ padding: '6px 10px', borderRadius: 6, background: 'var(--app-subtle-bg)' }}>
                      <b>下一段首步指引：</b>{h.next_step}
                    </div>
                  )}
                </div>
              </Collapse.Panel>
            ))}
          </Collapse>
        )}
      </Card>
    </div>
  );
};
