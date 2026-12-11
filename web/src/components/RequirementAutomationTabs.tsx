import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Button,
  Card,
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
import { IconBranch, IconPlay, IconPlus, IconRefresh, IconTerminal } from '@douyinfe/semi-icons';
import {
  AgentNode,
  ComplexConfig,
  ComplexHandoff,
  ComplexModuleView,
  TakeoverItem,
  v1Api,
  WorkflowItem,
  WorkflowRunItem,
} from '../api/v1';
import { formatDateTime } from '../constants/requirement';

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

  const hasActiveRun = runs.some((r) => r.status === 2 || r.status === 3);
  useEffect(() => {
    if (!hasActiveRun) return;
    const t = window.setInterval(() => setNowMs(Date.now()), 5000);
    return () => window.clearInterval(t);
  }, [hasActiveRun]);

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
            style={{ width: 170 }}
            placeholder="自动调度最佳节点"
            showClear
            value={selAgent}
            onChange={(v) => setSelAgent(v ? String(v) : undefined)}
            optionList={agents.map((a) => ({ value: a.agent_id, label: `${a.name} (${a.online ? '在线' : '离线'})` }))}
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
                  {r.status <= 4 && (
                    <>
                      <Button size="small" onClick={() => v1Api.completeWorkflowRun(r.id).then(() => { load(); onChanged(); })}>
                        完结
                      </Button>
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
  const [cfg, setCfg] = useState<ComplexConfig | null>(null);
  const [mods, setMods] = useState<ComplexModuleView[]>([]);
  const [handoffs, setHandoffs] = useState<ComplexHandoff[]>([]);
  const [planText, setPlanText] = useState('后端接口与数据层\n前端交互与联调\n自动化测试与文档');
  const [hfSummary, setHfSummary] = useState('');
  const [hfNext, setHfNext] = useState('');

  const load = useCallback(async () => {
    try {
      const res = await v1Api.getComplexProgress(reqId);
      setCfg(res.config);
      setMods(res.modules || []);
      setHandoffs(res.handoffs || []);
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
              onClick={() => v1Api.startComplexClosing(reqId).then(() => { Toast.success('已进入合入收尾阶段'); load(); })}
            >
              触发合入收尾
            </Button>
          </Space>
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
        {handoffs.map((h) => (
          <div key={h.id} style={{ padding: '6px 0', borderTop: '1px solid var(--semi-color-border)', fontSize: 12 }}>
            <Tag size="small">L{h.lane_no}-S{h.segment_no}</Tag>{' '}
            <strong>{h.summary}</strong>
            {h.next_step && <div style={{ color: 'var(--semi-color-text-2)' }}>下一步：{h.next_step}</div>}
          </div>
        ))}
      </Card>
    </div>
  );
};
