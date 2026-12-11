import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  Button,
  Card,
  Empty,
  Input,
  InputNumber,
  Modal,
  Select,
  SideSheet,
  Space,
  Spin,
  Switch,
  TabPane,
  Table,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconClear,
  IconClock,
  IconDelete,
  IconFile,
  IconFolder,
  IconPlus,
  IconRefresh,
  IconSend,
  IconTerminal,
} from '@douyinfe/semi-icons';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { getStoredToken } from '../api/client';
import { AgentNode, PresetItem, TermSession, TimedInputItem, v1Api } from '../api/v1';

const CLI_STATE_META: Record<string, { label: string; color: 'green' | 'orange' | 'red' | 'blue' | 'grey' }> = {
  working: { label: '运行中', color: 'blue' },
  asking: { label: '待确认', color: 'red' },
  waiting: { label: '等待输入', color: 'orange' },
  error: { label: '异常', color: 'red' },
  idle: { label: '空闲', color: 'grey' },
  done: { label: '已完成', color: 'green' },
};

const TIMED_STATUS_META: Record<string, { label: string; color: 'orange' | 'green' | 'grey' | 'red' }> = {
  pending: { label: '待执行', color: 'orange' },
  sent: { label: '已发送', color: 'green' },
  cancelled: { label: '已取消', color: 'grey' },
  failed: { label: '发送失败', color: 'red' },
};

function renderCliStateTag(s: TermSession) {
  const isWorkflowRunning = !!(s.active_run_id && (s.cli_state === 'working' || s.cli_state === 'idle'));
  const key = isWorkflowRunning ? 'working' : s.cli_state || 'idle';
  const meta = CLI_STATE_META[key] || { label: key || '空闲', color: 'grey' as const };
  const spinning = key === 'working';
  return (
    <Tag size="small" color={meta.color} type={spinning ? 'solid' : 'light'} style={{ flexShrink: 0 }}>
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
        {spinning && <Spin size="small" style={{ transform: 'scale(0.65)', margin: -4 }} />}
        {meta.label}
      </span>
    </Tag>
  );
}

export const WebTermPage: React.FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [sessions, setSessions] = useState<TermSession[]>([]);
  const [pipeline, setPipeline] = useState<TermSession[]>([]);
  const [presets, setPresets] = useState<PresetItem[]>([]);
  const [timedInputs, setTimedInputs] = useState<TimedInputItem[]>([]);
  const [activeSess, setActiveSess] = useState<TermSession | null>(null);
  const [wsStatus, setWsStatus] = useState<'disconnected' | 'connecting' | 'connected'>('disconnected');
  const [runningPresetId, setRunningPresetId] = useState<number | null>(null);
  const [sendingPresetId, setSendingPresetId] = useState<number | null>(null);

  // Create session modal
  const [createOpen, setCreateOpen] = useState(false);
  const [newAgent, setNewAgent] = useState('');
  const [newName, setNewName] = useState('');
  const [newWorkdir, setNewWorkdir] = useState('');
  const [newInit, setNewInit] = useState('');

  // Preset modal
  const [presetOpen, setPresetOpen] = useState(false);
  const [presetForm, setPresetForm] = useState({ kind: 'snippet', group_name: '默认', name: '', content: '' });

  // Timed input modal
  const [timedOpen, setTimedOpen] = useState(false);
  const [timedContent, setTimedContent] = useState('');
  const [timedDelay, setTimedDelay] = useState(10);
  const [timedEnter, setTimedEnter] = useState(true);

  // Remote File Browser drawer
  const [fsOpen, setFsOpen] = useState(false);
  const [fsPath, setFsPath] = useState('.');
  const [fsParent, setFsParent] = useState('.');
  const [fsItems, setFsItems] = useState<{ name: string; path: string; is_dir: boolean; size: number }[]>([]);
  const [fsFileView, setFsFileView] = useState<{ path: string; content: string } | null>(null);

  const termContainerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  const qAgent = searchParams.get('agent_id') || '';
  const qSess = searchParams.get('session') || '';
  const qReq = Number(searchParams.get('req_id') || 0);

  const selectSession = useCallback(
    (s: TermSession) => {
      setActiveSess(s);
      setSearchParams({ agent_id: s.agent_id, session: s.name }, { replace: true });
    },
    [setSearchParams]
  );

  const loadAll = useCallback(async () => {
    try {
      const [ag, ss, pl, pr, ti] = await Promise.all([
        v1Api.listAgents(),
        v1Api.listSessions(),
        v1Api.termPipeline(),
        v1Api.listPresets(),
        v1Api.listTimedInputs(),
      ]);
      const items = ss.items || [];
      setAgents(ag.items || []);
      setSessions(items);
      setPipeline(pl.items || []);
      setPresets(pr.items || []);
      setTimedInputs(ti.items || []);
      if (!newAgent && ag.items?.length) setNewAgent(ag.items[0].agent_id);
      if (items.length > 0) {
        let matched: TermSession | undefined;
        if (qAgent && qSess) {
          matched = items.find((x) => x.agent_id === qAgent && x.name === qSess);
        }
        if (!matched && qSess) {
          matched = items.find((x) => x.name === qSess);
        }
        if (!matched && qReq > 0) {
          matched =
            items.find((x) => x.requirement_id === qReq && x.active_run_id) ||
            items.find((x) => x.requirement_id === qReq);
        }
        if (matched) {
          setActiveSess(matched);
        } else if (!activeSess) {
          setActiveSess(items[0]);
        } else {
          // Keep current activeSess metadata refreshed (e.g. cli_state / active_run_id / display_name)
          const updated = items.find((x) => x.agent_id === activeSess.agent_id && x.name === activeSess.name);
          if (updated) setActiveSess(updated);
        }
      }
    } catch {
      // ignore
    }
  }, [activeSess, newAgent, qAgent, qReq, qSess]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const activeAgentId = activeSess?.agent_id || '';
  const activeSessName = activeSess?.name || '';

  // Mount xterm.js & connect WebSocket when active session identity changes
  useEffect(() => {
    if (!activeAgentId || !activeSessName || !termContainerRef.current) return;
    setRunningPresetId(null);

    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    if (termRef.current) {
      termRef.current.dispose();
      termRef.current = null;
    }

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: 'Consolas, "Cascadia Code", Menlo, monospace',
      theme: { background: '#111827', foreground: '#f3f4f6' },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(termContainerRef.current);
    fit.fit();
    termRef.current = term;
    fitRef.current = fit;

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const tok = getStoredToken();
    const wsURL = `${proto}//${window.location.host}/api/v1/term/ws/${encodeURIComponent(activeAgentId)}/${encodeURIComponent(activeSessName)}?token=${encodeURIComponent(tok)}`;
    setWsStatus('connecting');
    const ws = new WebSocket(wsURL);
    wsRef.current = ws;

    ws.onopen = () => {
      setWsStatus('connected');
      ws.send(JSON.stringify({ type: 'pty_resize', cols: term.cols, rows: term.rows }));
    };
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'pty_out' && typeof msg.data === 'string') {
          term.write(msg.data);
        } else if (msg.type === 'preset_state') {
          setRunningPresetId(msg.running && msg.preset_id ? Number(msg.preset_id) : null);
        } else if (msg.type === 'cli_state' && typeof msg.state === 'string') {
          const nextState = msg.state;
          setSessions((prev) =>
            prev.map((s) => (s.agent_id === activeAgentId && s.name === activeSessName ? { ...s, cli_state: nextState } : s))
          );
          setPipeline((prev) =>
            prev.map((s) => (s.agent_id === activeAgentId && s.name === activeSessName ? { ...s, cli_state: nextState } : s))
          );
          if (nextState === 'idle' || nextState === 'done' || nextState === 'error') {
            setRunningPresetId(null);
          }
        }
      } catch {
        term.write(String(ev.data));
      }
    };
    ws.onclose = () => setWsStatus('disconnected');

    const disp = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'pty_in', data }));
      }
    });

    const onResize = () => {
      fit.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'pty_resize', cols: term.cols, rows: term.rows }));
      }
    };
    window.addEventListener('resize', onResize);

    return () => {
      window.removeEventListener('resize', onResize);
      disp.dispose();
      ws.close();
      term.dispose();
    };
  }, [activeAgentId, activeSessName]);

  const handleCreateSession = async () => {
    if (!newAgent) {
      Toast.warning('请先在「节点与规则中心」对接一台 Agent 节点');
      return;
    }
    const created = await v1Api.createSession({
      agent_id: newAgent,
      name: newName.trim() || undefined,
      workdir: newWorkdir.trim() || undefined,
      init_script: newInit.trim() || undefined,
    });
    setCreateOpen(false);
    setNewName('');
    setActiveSess(created);
    loadAll();
  };

  const loadFS = async (agentId: string, dir: string) => {
    try {
      const res = await v1Api.fsList(agentId, dir);
      setFsPath(res.path);
      setFsParent(res.parent);
      setFsItems(res.items || []);
      setFsFileView(null);
    } catch {
      // handled
    }
  };

  return (
    <div style={{ display: 'flex', gap: 12, height: 'calc(100vh - 96px)' }}>
      {/* Left Sidebar: Sessions & Pipeline */}
      <div
        style={{
          width: 280,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          background: 'var(--semi-color-bg-1)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        <div style={{ padding: 10, borderBottom: '1px solid var(--semi-color-border)' }}>
          <Space style={{ width: '100%', justifyContent: 'space-between' }}>
            <Button theme="solid" size="small" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>
              新建终端会话
            </Button>
            <Button size="small" icon={<IconRefresh />} onClick={loadAll} />
          </Space>
        </div>

        <Tabs size="small" style={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
          <TabPane tab={`会话 (${sessions.length})`} itemKey="sessions">
            <div style={{ padding: 8, overflowY: 'auto', maxHeight: 'calc(100vh - 210px)' }}>
              {sessions.length === 0 ? (
                <Empty description="暂无活跃终端会话" style={{ marginTop: 28 }} />
              ) : (
                sessions.map((s) => (
                  <div
                    key={`${s.agent_id}:${s.name}`}
                    onClick={() => selectSession(s)}
                    style={{
                      padding: '8px 10px',
                      borderRadius: 6,
                      cursor: 'pointer',
                      marginBottom: 4,
                      border:
                        activeSess?.agent_id === s.agent_id && activeSess?.name === s.name
                          ? '1px solid var(--semi-color-primary)'
                          : '1px solid transparent',
                      background:
                        activeSess?.agent_id === s.agent_id && activeSess?.name === s.name
                          ? 'var(--semi-color-primary-light-default)'
                          : 'transparent',
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 6 }}>
                      <span
                        title={s.display_name || s.name}
                        style={{
                          fontWeight: 500,
                          fontSize: 13,
                          lineHeight: 1.35,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          display: '-webkit-box',
                          WebkitLineClamp: 2,
                          WebkitBoxOrient: 'vertical',
                        }}
                      >
                        <IconTerminal style={{ marginRight: 4, verticalAlign: 'middle' }} />
                        {s.display_name || s.name}
                      </span>
                      {renderCliStateTag(s)}
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 3 }}>
                      {s.project_name ? `${s.project_name} · ` : ''}
                      {s.workflow_name ? `${s.workflow_name} · ` : ''}
                      <code>{s.name}</code>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-3)', marginTop: 1 }}>
                      节点: {s.agent_id} {s.workdir ? `· ${s.workdir}` : ''}
                    </div>
                  </div>
                ))
              )}
            </div>
          </TabPane>

          <TabPane tab={`流水线 (${pipeline.length})`} itemKey="pipeline">
            <div style={{ padding: 8, overflowY: 'auto', maxHeight: 'calc(100vh - 210px)' }}>
              {pipeline.map((s) => (
                <div key={s.id} style={{ marginBottom: 6, cursor: 'pointer' }} onClick={() => selectSession(s)}>
                  <Card bodyStyle={{ padding: 8 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 6 }}>
                      <strong
                        title={s.display_name || s.name}
                        style={{
                          fontSize: 12,
                          lineHeight: 1.35,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          display: '-webkit-box',
                          WebkitLineClamp: 2,
                          WebkitBoxOrient: 'vertical',
                        }}
                      >
                        {s.display_name || s.name}
                      </strong>
                      {renderCliStateTag(s)}
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 3 }}>
                      {s.project_name ? `${s.project_name} · ` : ''}
                      <code>{s.name}</code>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-3)' }}>节点: {s.agent_id}</div>
                  </Card>
                </div>
              ))}
            </div>
          </TabPane>

          <TabPane tab={`定时 (${timedInputs.filter((x) => x.status === 'pending').length})`} itemKey="timed">
            <div style={{ padding: 8 }}>
              {timedInputs.map((ti) => {
                const tm = TIMED_STATUS_META[ti.status] || { label: ti.status, color: 'grey' as const };
                return (
                  <Card key={ti.id} style={{ marginBottom: 6 }} bodyStyle={{ padding: 8 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                      <Tag size="small" color={tm.color}>
                        {tm.label}
                      </Tag>
                      {ti.status === 'pending' && (
                        <Button size="small" type="danger" theme="borderless" onClick={() => v1Api.cancelTimedInput(ti.id).then(loadAll)}>
                          取消
                        </Button>
                      )}
                    </div>
                    <div style={{ fontSize: 12, marginTop: 4 }}>{ti.content}</div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>{ti.session_name}</div>
                  </Card>
                );
              })}
            </div>
          </TabPane>
        </Tabs>
      </div>

      {/* Main Terminal Panel */}
      <div
        style={{
          flex: 1,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          background: 'var(--semi-color-bg-1)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            padding: '8px 12px',
            borderBottom: '1px solid var(--semi-color-border)',
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            flexWrap: 'wrap',
            gap: 8,
          }}
        >
          <Space wrap>
            <strong>
              {activeSess
                ? `${activeSess.display_name || activeSess.name}`
                : '未选择会话'}
            </strong>
            {activeSess && (
              <Tag size="small" color="white">
                {activeSess.agent_id} / {activeSess.name}
              </Tag>
            )}
            {activeSess && renderCliStateTag(activeSess)}
            {activeSess && (
              <Tag size="small" color={wsStatus === 'connected' ? 'green' : wsStatus === 'connecting' ? 'orange' : 'grey'}>
                {wsStatus === 'connected' ? 'WSS 已连接' : wsStatus === 'connecting' ? '连接中...' : '未连接'}
              </Tag>
            )}
          </Space>

          {activeSess && (
            <Space wrap>
              <Button
                size="small"
                icon={<IconFolder />}
                onClick={() => {
                  setFsOpen(true);
                  loadFS(activeSess.agent_id, activeSess.workdir || '.');
                }}
              >
                远端文件浏览
              </Button>
              <Button size="small" icon={<IconClock />} onClick={() => setTimedOpen(true)}>
                定时输入
              </Button>
              <Button size="small" icon={<IconClear />} onClick={() => v1Api.clearSession(activeSess.agent_id, activeSess.name)}>
                清屏
              </Button>
              <Button size="small" icon={<IconRefresh />} onClick={() => v1Api.restartSession(activeSess.agent_id, activeSess.name)}>
                重启
              </Button>
              <Button
                size="small"
                type="danger"
                icon={<IconDelete />}
                onClick={async () => {
                  await v1Api.closeSession(activeSess.agent_id, activeSess.name);
                  setActiveSess(null);
                  loadAll();
                }}
              >
                关闭
              </Button>
            </Space>
          )}
        </div>

        {/* Presets Quick Strip */}
        <div
          style={{
            padding: '6px 12px',
            borderBottom: '1px solid var(--semi-color-border)',
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            overflowX: 'auto',
          }}
        >
          <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)', flexShrink: 0 }}>预设脚本/片段:</span>
          {presets.map((pr) => {
            const isRunning = runningPresetId === pr.id || sendingPresetId === pr.id;
            return (
              <Button
                key={pr.id}
                size="small"
                theme={isRunning ? 'solid' : 'light'}
                type={isRunning ? 'primary' : 'tertiary'}
                icon={<IconSend />}
                loading={isRunning}
                disabled={!activeSess}
                onClick={async () => {
                  if (!activeSess) return;
                  setSendingPresetId(pr.id);
                  try {
                    const res = await v1Api.sendPreset(pr.id, activeSess.agent_id, activeSess.name, true);
                    if ((res as { sent?: boolean })?.sent !== false) {
                      setRunningPresetId(pr.id);
                      Toast.success(`已投递预设「${pr.name}」`);
                    }
                  } finally {
                    setSendingPresetId(null);
                  }
                }}
              >
                {isRunning ? `${pr.name}（运行中）` : pr.name}
              </Button>
            );
          })}
          <Button size="small" theme="borderless" icon={<IconPlus />} onClick={() => setPresetOpen(true)}>
            新建预设
          </Button>
        </div>

        {/* xterm.js Canvas */}
        <div style={{ flex: 1, background: '#111827', padding: 8, overflow: 'hidden' }}>
          {activeSess ? (
            <div ref={termContainerRef} style={{ width: '100%', height: '100%' }} />
          ) : (
            <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', color: '#9ca3af' }}>
              <Space vertical>
                <div>请选择左侧会话或点击「新建终端会话」接入远端节点 PTY</div>
                <div style={{ fontSize: 12 }}>提示：可在「节点与规则中心」生成对接码并运行 aidev-agent.exe 上线本机节点</div>
              </Space>
            </div>
          )}
        </div>
      </div>

      {/* Create Session Modal */}
      <Modal title="新建远端终端会话" visible={createOpen} onOk={handleCreateSession} onCancel={() => setCreateOpen(false)} width={480}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div>目标节点 *</div>
            <Select
              style={{ width: '100%' }}
              value={newAgent || undefined}
              onChange={(v) => setNewAgent(String(v))}
              optionList={agents.map((a) => ({ value: a.agent_id, label: `${a.name} (${a.online ? '在线' : '离线'}) - ${a.agent_id}` }))}
            />
          </div>
          <div style={{ width: '100%' }}>
            <div>会话名称（留空自动生成）</div>
            <Input value={newName} onChange={setNewName} placeholder="例如：dev-main" />
          </div>
          <div style={{ width: '100%' }}>
            <div>工作目录（可选）</div>
            <Input value={newWorkdir} onChange={setNewWorkdir} placeholder="例如：D:\dp 或 /workspace/app" />
          </div>
          <div style={{ width: '100%' }}>
            <div>启动初始化命令（可选）</div>
            <Input value={newInit} onChange={setNewInit} placeholder="例如：claude 或 git status" />
          </div>
        </Space>
      </Modal>

      {/* Preset Modal */}
      <Modal
        title="新增预设脚本 / 安全片段"
        visible={presetOpen}
        onCancel={() => setPresetOpen(false)}
        onOk={async () => {
          if (!presetForm.name.trim() || !presetForm.content.trim()) {
            Toast.warning('名称和内容必填');
            return;
          }
          await v1Api.createPreset(presetForm);
          setPresetOpen(false);
          setPresetForm({ kind: 'snippet', group_name: '默认', name: '', content: '' });
          loadAll();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Select
            style={{ width: 160 }}
            value={presetForm.kind}
            onChange={(v) => setPresetForm({ ...presetForm, kind: String(v) })}
            optionList={[
              { value: 'snippet', label: '常用/敏感片段' },
              { value: 'script', label: '启动脚本' },
            ]}
          />
          <Input value={presetForm.name} onChange={(v) => setPresetForm({ ...presetForm, name: v })} placeholder="预设名称（如：运行单测）" />
          <TextArea rows={4} value={presetForm.content} onChange={(v) => setPresetForm({ ...presetForm, content: v })} placeholder="输入要投递的命令或敏感文本" />
        </Space>
      </Modal>

      {/* Timed Input Modal */}
      <Modal
        title="新建定时输入任务"
        visible={timedOpen}
        onCancel={() => setTimedOpen(false)}
        onOk={async () => {
          if (!activeSess || !timedContent.trim()) return;
          await v1Api.createTimedInput({
            agent_id: activeSess.agent_id,
            session_name: activeSess.name,
            content: timedContent,
            send_enter: timedEnter,
            delay_seconds: timedDelay,
          });
          Toast.success(`将在 ${timedDelay} 秒后投递至终端`);
          setTimedOpen(false);
          setTimedContent('');
          loadAll();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div>延迟秒数</div>
          <InputNumber value={timedDelay} min={1} onChange={(v) => setTimedDelay(Number(v))} />
          <div>投递文本</div>
          <TextArea rows={3} value={timedContent} onChange={setTimedContent} placeholder="到点自动发送给终端的指令" />
          <Space>
            <span>自动发送回车</span>
            <Switch checked={timedEnter} onChange={setTimedEnter} />
          </Space>
        </Space>
      </Modal>

      {/* Remote File Browser Drawer */}
      <SideSheet title={`远端文件浏览 (${activeSess?.agent_id || ''})`} visible={fsOpen} onCancel={() => setFsOpen(false)} width={640}>
        <Space style={{ marginBottom: 10, width: '100%' }}>
          <Input value={fsPath} onChange={setFsPath} style={{ flex: 1 }} />
          <Button onClick={() => activeSess && loadFS(activeSess.agent_id, fsPath)}>打开</Button>
          <Button onClick={() => activeSess && loadFS(activeSess.agent_id, fsParent)}>上级目录</Button>
        </Space>
        {fsFileView ? (
          <div>
            <Space style={{ marginBottom: 8, justifyContent: 'space-between', width: '100%' }}>
              <code>{fsFileView.path}</code>
              <Space>
                <Button
                  size="small"
                  theme="solid"
                  onClick={async () => {
                    if (!activeSess) return;
                    await v1Api.fsWrite(activeSess.agent_id, fsFileView.path, fsFileView.content);
                    Toast.success('文件已保存至远端节点');
                  }}
                >
                  保存修改
                </Button>
                <Button size="small" onClick={() => setFsFileView(null)}>返回目录</Button>
              </Space>
            </Space>
            <TextArea
              rows={20}
              value={fsFileView.content}
              onChange={(v) => setFsFileView({ ...fsFileView, content: v })}
              style={{ fontFamily: 'monospace' }}
            />
          </div>
        ) : (
          <Table
            rowKey="path"
            size="small"
            pagination={false}
            dataSource={fsItems}
            columns={[
              {
                title: '名称',
                render: (_, r) => (
                  <Button
                    theme="borderless"
                    size="small"
                    icon={r.is_dir ? <IconFolder /> : <IconFile />}
                    onClick={async () => {
                      if (!activeSess) return;
                      if (r.is_dir) loadFS(activeSess.agent_id, r.path);
                      else {
                        const f = await v1Api.fsRead(activeSess.agent_id, r.path);
                        setFsFileView({ path: f.path, content: f.content });
                      }
                    }}
                  >
                    {r.name}
                  </Button>
                ),
              },
              { title: '大小', dataIndex: 'size', width: 100, render: (v, r) => (r.is_dir ? '-' : `${v} B`) },
            ]}
          />
        )}
      </SideSheet>
    </div>
  );
};
