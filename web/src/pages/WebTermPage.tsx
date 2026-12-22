import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  Button,
  Card,
  Empty,
  Input,
  Modal,
  Popconfirm,
  Select,
  SideSheet,
  Space,
  Spin,
  TabPane,
  Table,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconClear,
  IconCode,
  IconDelete,
  IconFile,
  IconFolder,
  IconPlay,
  IconPlus,
  IconRefresh,
  IconSend,
  IconStop,
  IconTerminal,
} from '@douyinfe/semi-icons';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { api, getStoredToken, ProjectItem } from '../api/client';
import { AgentNode, PresetItem, TermSession, v1Api } from '../api/v1';

const CLI_STATE_META: Record<string, { label: string; color: 'green' | 'orange' | 'red' | 'blue' | 'grey'; tip: string }> = {
  working: { label: '运行中', color: 'blue', tip: '当前终端正在执行 AI 工作流或命令' },
  asking: { label: '待确认', color: 'red', tip: '终端正在等待人工确认' },
  waiting: { label: '等待输入', color: 'orange', tip: '终端正在等待交互输入' },
  error: { label: '异常', color: 'red', tip: '上一条命令或任务出现异常' },
  idle: { label: '空闲', color: 'grey', tip: '终端进程在线且未关闭，可继续输入命令或手动关闭' },
  done: { label: '已完成', color: 'green', tip: '任务已执行完成' },
  closed: { label: '已关闭', color: 'grey', tip: '终端进程已销毁关闭' },
};

const TEST_STATUS_LABEL: Record<string, { label: string; color: 'green' | 'orange' | 'red' | 'grey' }> = {
  healthy: { label: '运行中', color: 'green' },
  starting: { label: '启动中...', color: 'orange' },
  unhealthy: { label: '异常', color: 'red' },
  stopped: { label: '已停止', color: 'grey' },
};

function renderCliStateTag(s: TermSession) {
  const isClosed = s.status === 'closed';
  const isWorkflowRunning = !isClosed && !!(s.active_run_id && (s.cli_state === 'working' || s.cli_state === 'idle'));
  const key = isClosed ? 'closed' : isWorkflowRunning ? 'working' : s.cli_state || 'idle';
  const meta = CLI_STATE_META[key] || { label: key || '空闲', color: 'grey' as const, tip: '' };
  const spinning = key === 'working';
  return (
    <Tooltip content={meta.tip || meta.label}>
      <Tag size="small" color={meta.color} type={spinning ? 'solid' : 'light'} style={{ flexShrink: 0 }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
          {spinning && <Spin size="small" style={{ transform: 'scale(0.65)', margin: -4 }} />}
          {meta.label}
        </span>
      </Tag>
    </Tooltip>
  );
}

function normPath(p?: string) {
  return (p || '').trim().replace(/\//g, '\\').replace(/\\+$/, '').toLowerCase();
}

function extractPortTag(url?: string): string {
  if (!url) return '';
  try {
    const u = new URL(url);
    return u.port ? ` (${u.port})` : '';
  } catch {
    return '';
  }
}

function psSingleQuote(val: string): string {
  return `'${val.replace(/'/g, "''")}'`;
}

function formatShortTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

type BusyAction = null | 'clear' | 'restart' | 'close' | 'pty_script' | 'test_start' | 'test_stop';
type BuiltinKey = null | 'git_status' | 'auto_test' | 'view_logs';

interface WebTermPageProps {
  embeddedProjectId?: number;
}

export const WebTermPage: React.FC<WebTermPageProps> = ({ embeddedProjectId }) => {
  const [searchParams, setSearchParams] = useSearchParams();
  const [onlyCurrentProject, setOnlyCurrentProject] = useState<boolean>(!!embeddedProjectId);
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [sessions, setSessions] = useState<TermSession[]>([]);
  const [pipeline, setPipeline] = useState<TermSession[]>([]);
  const [presets, setPresets] = useState<PresetItem[]>([]);
  const [activeSess, setActiveSess] = useState<TermSession | null>(null);
  const [sessionFilter, setSessionFilter] = useState<'all' | 'active' | 'closed'>('all');
  const [wsStatus, setWsStatus] = useState<'disconnected' | 'connecting' | 'connected'>('disconnected');

  // Mutual-exclusion action state
  const [busyAction, setBusyAction] = useState<BusyAction>(null);
  const [runningBuiltinKey, setRunningBuiltinKey] = useState<BuiltinKey>(null);
  const [runningPresetId, setRunningPresetId] = useState<number | null>(null);
  const ptyGuardTimerRef = useRef<number | null>(null);

  // Create session modal
  const [createOpen, setCreateOpen] = useState(false);
  const [newAgent, setNewAgent] = useState('');
  const [newProjectId, setNewProjectId] = useState<number>(embeddedProjectId || 0);
  const [newName, setNewName] = useState('');
  const [newWorkdir, setNewWorkdir] = useState('');
  const [newInit, setNewInit] = useState('');

  // Preset modal
  const [presetOpen, setPresetOpen] = useState(false);
  const [presetForm, setPresetForm] = useState({
    project_id: 0,
    kind: 'script',
    group_name: '项目脚本',
    name: '',
    content: '',
  });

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
      if (!embeddedProjectId) {
        setSearchParams({ agent_id: s.agent_id, session: s.name }, { replace: true });
      }
    },
    [embeddedProjectId, setSearchParams]
  );

  useEffect(() => {
    if (embeddedProjectId) {
      setNewProjectId(embeddedProjectId);
    }
  }, [embeddedProjectId]);

  const projectScopedSessions = useMemo(() => {
    if (!embeddedProjectId || !onlyCurrentProject) return sessions;
    return sessions.filter((s) => s.project_id === embeddedProjectId);
  }, [sessions, embeddedProjectId, onlyCurrentProject]);

  const activeSessionCount = useMemo(
    () => projectScopedSessions.filter((s) => s.status !== 'closed').length,
    [projectScopedSessions]
  );
  const closedSessionCount = useMemo(
    () => projectScopedSessions.filter((s) => s.status === 'closed').length,
    [projectScopedSessions]
  );

  const filteredSessions = useMemo(() => {
    if (sessionFilter === 'active') return projectScopedSessions.filter((s) => s.status !== 'closed');
    if (sessionFilter === 'closed') return projectScopedSessions.filter((s) => s.status === 'closed');
    return projectScopedSessions;
  }, [projectScopedSessions, sessionFilter]);

  const filteredPipeline = useMemo(() => {
    if (!embeddedProjectId || !onlyCurrentProject) return pipeline;
    return pipeline.filter((s) => s.project_id === embeddedProjectId);
  }, [pipeline, embeddedProjectId, onlyCurrentProject]);

  const loadAll = useCallback(async () => {
    try {
      const [ag, ps, ss, pl, pr] = await Promise.all([
        v1Api.listAgents(),
        api.myProjects().catch(() => [] as ProjectItem[]),
        v1Api.listSessions(),
        v1Api.termPipeline(),
        v1Api.listPresets(),
      ]);
      const items = ss.items || [];
      setAgents(ag.items || []);
      setProjects(ps || []);
      setSessions(items);
      setPipeline(pl.items || []);
      setPresets(pr.items || []);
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
        setActiveSess((prev) => {
          if (matched) return matched;
          if (!prev) return items[0];
          const updated = items.find((x) => x.agent_id === prev.agent_id && x.name === prev.name);
          return updated || items[0];
        });
      } else {
        setActiveSess(null);
      }
    } catch {
      // ignore
    }
  }, [newAgent, qAgent, qReq, qSess]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  // Resolve the Project linked to the currently active terminal session
  const activeProject = useMemo<ProjectItem | null>(() => {
    if (!activeSess || projects.length === 0) return null;
    if (activeSess.project_id > 0) {
      const byId = projects.find((p) => p.id === activeSess.project_id);
      if (byId) return byId;
    }
    const wd = normPath(activeSess.workdir);
    if (wd) {
      const byPath = projects.find((p) => {
        const pw = normPath(p.local_workdir);
        return pw && (wd === pw || wd.startsWith(pw + '\\'));
      });
      if (byPath) return byPath;
    }
    return null;
  }, [activeSess, projects]);

  const effectiveWorkdir = activeSess?.workdir || activeProject?.local_workdir || '';
  const visibleCustomPresets = useMemo(() => {
    const pid = activeProject?.id || 0;
    return presets.filter((pr) => !pr.project_id || pr.project_id === pid);
  }, [presets, activeProject]);

  // Derived mutual-exclusion state flags
  const isSessionClosed = !activeSess || activeSess.status === 'closed';
  const isSessionClosedRef = useRef(isSessionClosed);
  useEffect(() => {
    isSessionClosedRef.current = isSessionClosed;
    if (termRef.current) {
      termRef.current.options.disableStdin = isSessionClosed;
      termRef.current.options.cursorBlink = !isSessionClosed;
    }
  }, [isSessionClosed]);
  const isCliBusy =
    !isSessionClosed &&
    !!activeSess &&
    (activeSess.cli_state === 'working' ||
      activeSess.cli_state === 'asking' ||
      activeSess.cli_state === 'waiting' ||
      !!(activeSess.active_run_id && activeSess.cli_state === 'idle'));
  const isSessionCtrlLocked = busyAction === 'restart' || busyAction === 'close' || busyAction === 'clear';
  const isPtyRunning = busyAction === 'pty_script' || runningPresetId !== null || runningBuiltinKey !== null;
  const isPtyActionsLocked = isSessionClosed || isCliBusy || isPtyRunning || isSessionCtrlLocked;

  const isTestStarting = busyAction === 'test_start' || activeProject?.test_status === 'starting';
  const isTestStopping = busyAction === 'test_stop';
  const isTestOpLocked = isTestStarting || isTestStopping;
  const isTestStopped = activeProject?.test_status === 'stopped';
  const hasTestStart = !!activeProject?.test_start_cmd;
  const hasTestStop = !!activeProject?.test_stop_cmd;
  const portSuffix = extractPortTag(activeProject?.test_env_url);

  // Auto-refresh test status every 3s while starting so WebTerm toolbar flips from 启动中 -> 运行中/异常 automatically
  useEffect(() => {
    if (activeProject?.test_status !== 'starting') return;
    let ticks = 0;
    const timer = window.setInterval(() => {
      ticks += 1;
      if (ticks > 35) {
        window.clearInterval(timer);
        return;
      }
      api.listProjects().then((r) => setProjects(r.items || [])).catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [activeProject?.id, activeProject?.test_status]);

  const ptyLockReason = isSessionClosed
    ? '当前终端会话已关闭'
    : isSessionCtrlLocked
      ? '正在执行会话控制操作，请等待状态恢复'
      : isCliBusy || isPtyRunning
        ? '当前终端正在执行任务，恢复空闲后可点击'
        : '';

  const clearPtyRunning = useCallback(() => {
    if (ptyGuardTimerRef.current) {
      window.clearTimeout(ptyGuardTimerRef.current);
      ptyGuardTimerRef.current = null;
    }
    setRunningPresetId(null);
    setRunningBuiltinKey(null);
    setBusyAction((prev) => (prev === 'pty_script' ? null : prev));
  }, []);

  // Poll live status while any task / test-env deployment is in progress so buttons recover automatically
  useEffect(() => {
    if (!isCliBusy && !isPtyRunning && !isTestStarting && !isTestStopping) return;
    const timer = window.setInterval(() => {
      loadAll();
    }, 3000);
    return () => window.clearInterval(timer);
  }, [isCliBusy, isPtyRunning, isTestStarting, isTestStopping, loadAll]);

  const activeAgentId = activeSess?.agent_id || '';
  const activeSessName = activeSess?.name || '';

  // Mount xterm.js & connect WebSocket when active session identity changes
  useEffect(() => {
    if (!activeAgentId || !activeSessName || !termContainerRef.current) return;
    clearPtyRunning();

    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
    if (termRef.current) {
      termRef.current.dispose();
      termRef.current = null;
    }

    const term = new Terminal({
      cursorBlink: !isSessionClosedRef.current,
      disableStdin: isSessionClosedRef.current,
      scrollback: 5000,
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
          const running = !!(msg.running && msg.preset_id);
          setRunningPresetId(running ? Number(msg.preset_id) : null);
          if (!running) {
            setBusyAction((prev) => (prev === 'pty_script' ? null : prev));
          }
        } else if (msg.type === 'cli_state' && typeof msg.state === 'string') {
          const nextState = msg.state;
          setSessions((prev) =>
            prev.map((s) => (s.agent_id === activeAgentId && s.name === activeSessName ? { ...s, cli_state: nextState } : s))
          );
          setPipeline((prev) =>
            prev.map((s) => (s.agent_id === activeAgentId && s.name === activeSessName ? { ...s, cli_state: nextState } : s))
          );
          setActiveSess((prev) =>
            prev && prev.agent_id === activeAgentId && prev.name === activeSessName ? { ...prev, cli_state: nextState } : prev
          );
          if (nextState === 'idle' || nextState === 'done' || nextState === 'error') {
            clearPtyRunning();
          }
        } else if (msg.type === 'session_closed') {
          clearPtyRunning();
          setSessions((prev) =>
            prev.map((s) =>
              s.agent_id === activeAgentId && s.name === activeSessName
                ? { ...s, status: 'closed', cli_state: 'done', active_run_id: 0 }
                : s
            )
          );
          setActiveSess((prev) =>
            prev && prev.agent_id === activeAgentId && prev.name === activeSessName
              ? { ...prev, status: 'closed', cli_state: 'done', active_run_id: 0 }
              : prev
          );
          Toast.info(msg.reason || '当前终端会话已关闭（历史日志已保留）');
          loadAll();
        }
      } catch {
        term.write(String(ev.data));
      }
    };
    ws.onclose = () => setWsStatus('disconnected');

    const disp = term.onData((data) => {
      if (isSessionClosedRef.current) return;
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
  }, [activeAgentId, activeSessName, clearPtyRunning, loadAll]);

  const handleCreateSession = async () => {
    if (!newAgent) {
      Toast.warning('请先在「节点与规则中心」对接一台 Agent 节点');
      return;
    }
    const created = await v1Api.createSession({
      agent_id: newAgent,
      project_id: newProjectId || undefined,
      name: newName.trim() || undefined,
      workdir: newWorkdir.trim() || undefined,
      init_script: newInit.trim() || undefined,
    });
    setCreateOpen(false);
    setNewName('');
    setNewProjectId(0);
    setNewWorkdir('');
    setNewInit('');
    selectSession(created);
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

  // Run a dynamic project-linked PTY command with mutual-exclusion lock & automatic unlock
  const runBuiltinPtyScript = async (key: Exclude<BuiltinKey, null>, label: string, cmd: string) => {
    if (!activeSess || isPtyActionsLocked) return;
    setBusyAction('pty_script');
    setRunningBuiltinKey(key);
    if (ptyGuardTimerRef.current) window.clearTimeout(ptyGuardTimerRef.current);
    // Safety auto-release for fast commands that finish before agent state poll flips working->idle
    ptyGuardTimerRef.current = window.setTimeout(() => {
      setRunningBuiltinKey((cur) => (cur === key ? null : cur));
      setBusyAction((cur) => (cur === 'pty_script' ? null : cur));
    }, 8000);
    try {
      const res = (await v1Api.sendSessionInput(activeSess.agent_id, activeSess.name, cmd, true)) as { sent?: boolean };
      if (res?.sent === false) {
        clearPtyRunning();
        Toast.error(`发送「${label}」失败，请确认节点在线`);
      } else {
        Toast.success(`已向终端投递「${label}」`);
      }
    } catch {
      clearPtyRunning();
    }
  };

  const handleGitStatus = () => {
    const dir = effectiveWorkdir;
    const cmd = dir
      ? `chcp 65001 >nul && pushd "${dir}" && git status -s && git diff --stat && popd`
      : `chcp 65001 >nul && git status -s && git diff --stat`;
    runBuiltinPtyScript('git_status', '查看仓库改动', cmd);
  };

  const handleAutoTest = () => {
    const dir = effectiveWorkdir;
    const psDir = dir ? `Set-Location ${psSingleQuote(dir)}; ` : '';
    const cmd = `chcp 65001 >nul && powershell -NoProfile -Command "${psDir}if(Test-Path 'go.mod'){ Write-Host '[TEST] go test ./...'; go test -v ./... } elseif(Test-Path 'package.json'){ Write-Host '[TEST] npm test'; npm test } elseif(Test-Path 'pom.xml'){ Write-Host '[TEST] mvn test'; mvn test } elseif((Test-Path 'pytest.ini') -or (Test-Path 'pyproject.toml')){ Write-Host '[TEST] pytest'; pytest } else { Write-Host '[TEST] python -m unittest -v'; python -m unittest -v }"`;
    runBuiltinPtyScript('auto_test', '运行自动化自测', cmd);
  };

  const handleViewLogs = () => {
    const dir = effectiveWorkdir || activeProject?.test_workdir || activeProject?.local_workdir;
    if (!dir) {
      Toast.warning('当前会话未绑定工作目录，无法定位测试服务日志');
      return;
    }
    const activeNode = agents.find((a) => a.agent_id === activeSess?.agent_id);
    const isUnix =
      activeNode?.os === 'linux' ||
      activeNode?.os === 'darwin' ||
      dir.startsWith('/');
    if (isUnix) {
      const esc = dir.replace(/'/g, `'\\''`);
      const cmd = `bash -lc 'cd '\''${esc}'\'' 2>/dev/null || exit 0; for f in test_server.log test_server.err.log test_frontend.log test_frontend.err.log; do if [ -f "$f" ]; then echo "--- $f ---"; tail -n 30 "$f"; fi; done'`;
      runBuiltinPtyScript('view_logs', '查看测试服务日志', cmd);
      return;
    }
    const cmd = `chcp 65001 >nul && powershell -NoProfile -Command "$d=${psSingleQuote(dir)}; foreach($f in @('test_server.log','test_server.err.log','test_frontend.log','test_frontend.err.log')){ $p=Join-Path $d $f; if(Test-Path $p){ Write-Host ('--- ' + $f + ' ---'); Get-Content $p -Tail 25 -Encoding UTF8 } }"`;
    runBuiltinPtyScript('view_logs', '查看测试服务日志', cmd);
  };

  const handleDeployProjectTestEnv = async () => {
    if (!activeProject || isTestOpLocked || !hasTestStart) return;
    setBusyAction('test_start');
    try {
      await api.deployTestEnv(activeProject.id, activeSess?.requirement_id || undefined, '远端终端快捷启动/重启测试环境');
      Toast.success(`已触发「${activeProject.name}」启动/重启测试环境`);
      await loadAll();
    } finally {
      setBusyAction((cur) => (cur === 'test_start' ? null : cur));
    }
  };

  const handleStopProjectTestEnv = async () => {
    if (!activeProject || isTestOpLocked || !hasTestStop || isTestStopped) return;
    setBusyAction('test_stop');
    try {
      await api.stopTestEnv(activeProject.id, activeSess?.requirement_id || undefined);
      Toast.success(`已停止「${activeProject.name}」测试环境`);
      await loadAll();
    } finally {
      setBusyAction((cur) => (cur === 'test_stop' ? null : cur));
    }
  };

  const handleClearSession = async () => {
    if (!activeSess || isPtyActionsLocked) return;
    setBusyAction('clear');
    try {
      await v1Api.clearSession(activeSess.agent_id, activeSess.name);
      termRef.current?.clear();
    } finally {
      setBusyAction(null);
    }
  };

  const handleRestartSession = async () => {
    if (!activeSess || isSessionCtrlLocked || isCliBusy || isPtyRunning) return;
    const wasClosed = activeSess.status === 'closed';
    setBusyAction('restart');
    try {
      await v1Api.restartSession(activeSess.agent_id, activeSess.name);
      if (!wasClosed) {
        termRef.current?.clear();
      }
      Toast.success(wasClosed ? '已重新打开终端会话' : '已发送终端重启指令');
      await loadAll();
    } finally {
      setBusyAction(null);
    }
  };

  const handleCloseSession = async () => {
    if (!activeSess || isSessionClosed || isSessionCtrlLocked) return;
    setBusyAction('close');
    try {
      await v1Api.closeSession(activeSess.agent_id, activeSess.name);
      Toast.success(`已关闭会话「${activeSess.display_name || activeSess.name}」（执行痕迹已保留）`);
      setActiveSess((prev) => (prev ? { ...prev, status: 'closed', cli_state: 'done', active_run_id: 0 } : prev));
      await loadAll();
    } finally {
      setBusyAction(null);
    }
  };

  const testStatusMeta = activeProject?.test_status ? TEST_STATUS_LABEL[activeProject.test_status] : undefined;

  return (
    <div style={{ display: 'flex', gap: 12, height: embeddedProjectId ? 'calc(100vh - 240px)' : 'calc(100vh - 96px)', minHeight: 460 }}>
      {/* Left Sidebar: Sessions & Pipeline (Timed Input removed) */}
      <div
        style={{
          width: 280,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          background: 'var(--semi-color-bg-1)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
          flexShrink: 0,
        }}
      >
        <div style={{ padding: 10, borderBottom: '1px solid var(--semi-color-border)' }}>
          <Space style={{ width: '100%', justifyContent: 'space-between' }}>
            <Button theme="solid" size="small" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>
              新建终端会话
            </Button>
            <Tooltip content="刷新会话与状态">
              <Button size="small" icon={<IconRefresh />} onClick={loadAll} />
            </Tooltip>
          </Space>
          {embeddedProjectId && (
            <div style={{ marginTop: 8, display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12 }}>
              <span style={{ color: 'var(--semi-color-text-2)' }}>仅看当前项目会话</span>
              <Button
                size="small"
                theme="light"
                onClick={() => setOnlyCurrentProject((v) => !v)}
              >
                {onlyCurrentProject ? '仅本项目' : '全部会话'}
              </Button>
            </div>
          )}
        </div>

        <Tabs size="small" style={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
          <TabPane tab={`会话 (${projectScopedSessions.length})`} itemKey="sessions">
            <div
              style={{
                padding: '6px 8px 4px',
                display: 'flex',
                gap: 4,
                borderBottom: '1px solid var(--semi-color-border)',
              }}
            >
              {(
                [
                  { key: 'all', label: `全部 ${projectScopedSessions.length}` },
                  { key: 'active', label: `活跃 ${activeSessionCount}` },
                  { key: 'closed', label: `已关闭 ${closedSessionCount}` },
                ] as const
              ).map((opt) => {
                const selected = sessionFilter === opt.key;
                return (
                  <button
                    key={opt.key}
                    type="button"
                    onClick={() => setSessionFilter(opt.key)}
                    style={{
                      flex: 1,
                      padding: '3px 6px',
                      fontSize: 11.5,
                      fontWeight: selected ? 600 : 400,
                      borderRadius: 5,
                      border: selected ? '1px solid var(--semi-color-primary)' : '1px solid transparent',
                      background: selected ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-fill-0)',
                      color: selected ? 'var(--semi-color-primary)' : 'var(--semi-color-text-2)',
                      cursor: 'pointer',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>
            <div style={{ padding: 8, overflowY: 'auto', maxHeight: embeddedProjectId ? 'calc(100vh - 418px)' : 'calc(100vh - 248px)' }}>
              {filteredSessions.length === 0 ? (
                <Empty
                  description={
                    sessionFilter === 'active'
                      ? '暂无活跃终端会话'
                      : sessionFilter === 'closed'
                        ? '暂无已关闭的历史会话'
                        : embeddedProjectId && onlyCurrentProject
                          ? '本项目暂无终端会话记录'
                          : '暂无终端会话记录'
                  }
                  style={{ marginTop: 28 }}
                />
              ) : (
                filteredSessions.map((s) => {
                  const isClosedRow = s.status === 'closed';
                  const isSelected = activeSess?.agent_id === s.agent_id && activeSess?.name === s.name;
                  const timeStr = formatShortTime(s.cli_state_since || s.updated_at);
                  return (
                    <div
                      key={`${s.agent_id}:${s.name}`}
                      onClick={() => selectSession(s)}
                      style={{
                        padding: '8px 10px',
                        borderRadius: 6,
                        cursor: 'pointer',
                        marginBottom: 5,
                        opacity: isClosedRow && !isSelected ? 0.78 : 1,
                        border: isSelected
                          ? '1px solid var(--semi-color-primary)'
                          : isClosedRow
                            ? '1px dashed var(--semi-color-border)'
                            : '1px solid transparent',
                        background: isSelected
                          ? 'var(--semi-color-primary-light-default)'
                          : isClosedRow
                            ? 'var(--semi-color-fill-0)'
                            : 'transparent',
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 6 }}>
                        <span
                          title={s.display_name || s.name}
                          style={{
                            fontWeight: isClosedRow ? 400 : 500,
                            fontSize: 13,
                            lineHeight: 1.35,
                            color: isClosedRow && !isSelected ? 'var(--semi-color-text-1)' : 'var(--semi-color-text-0)',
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
                      <div
                        style={{
                          fontSize: 11,
                          color: 'var(--semi-color-text-3)',
                          marginTop: 2,
                          display: 'flex',
                          justifyContent: 'space-between',
                          gap: 6,
                        }}
                      >
                        <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          节点: {s.agent_id} {s.workdir ? `· ${s.workdir}` : ''}
                        </span>
                        {timeStr && <span style={{ flexShrink: 0 }}>{timeStr}</span>}
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </TabPane>

          <TabPane tab={`流水线 (${filteredPipeline.length})`} itemKey="pipeline">
            <div style={{ padding: 8, overflowY: 'auto', maxHeight: embeddedProjectId ? 'calc(100vh - 380px)' : 'calc(100vh - 210px)' }}>
              {filteredPipeline.length === 0 ? (
                <Empty description="暂无活跃流水线" style={{ marginTop: 28 }} />
              ) : (
                filteredPipeline.map((s) => (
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
                ))
              )}
            </div>
          </TabPane>
        </Tabs>
      </div>

      {/* Main Terminal Panel */}
      <div
        style={{
          flex: 1,
          minWidth: 0,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          background: 'var(--semi-color-bg-1)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
        }}
      >
        {/* Row 1: Session Info & Lifecycle Controls (mutually exclusive) */}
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
            <strong>{activeSess ? `${activeSess.display_name || activeSess.name}` : '未选择会话'}</strong>
            {activeSess && (
              <Tag size="small" color="white">
                {activeSess.agent_id} / {activeSess.name}
              </Tag>
            )}
            {activeSess && renderCliStateTag(activeSess)}
            {activeSess &&
              (isSessionClosed ? (
                <Tag size="small" color="grey" type="light">
                  历史只读回看
                </Tag>
              ) : (
                <Tag size="small" color={wsStatus === 'connected' ? 'green' : wsStatus === 'connecting' ? 'orange' : 'grey'}>
                  {wsStatus === 'connected' ? 'WSS 已连接' : wsStatus === 'connecting' ? '连接中...' : '未连接'}
                </Tag>
              ))}
          </Space>

          {activeSess && (
            <Space wrap>
              <Button
                size="small"
                icon={<IconFolder />}
                disabled={busyAction === 'close'}
                onClick={() => {
                  setFsOpen(true);
                  loadFS(activeSess.agent_id, effectiveWorkdir || '.');
                }}
              >
                远端文件浏览
              </Button>
              <Tooltip content={ptyLockReason || '清空当前终端屏幕缓冲区'}>
                <span>
                  <Button
                    size="small"
                    icon={<IconClear />}
                    loading={busyAction === 'clear'}
                    disabled={isPtyActionsLocked}
                    onClick={handleClearSession}
                  >
                    清屏
                  </Button>
                </span>
              </Tooltip>
              <Tooltip
                content={
                  isCliBusy || isPtyRunning
                    ? '当前会话正在执行任务，恢复空闲后可重启'
                    : isSessionCtrlLocked
                      ? '正在执行会话控制操作...'
                      : isSessionClosed
                        ? '重新打开该已关闭的终端 PTY 会话'
                        : '重启当前终端 PTY 会话'
                }
              >
                <span>
                  <Button
                    size="small"
                    icon={<IconRefresh />}
                    loading={busyAction === 'restart'}
                    disabled={isSessionCtrlLocked || isCliBusy || isPtyRunning}
                    onClick={handleRestartSession}
                  >
                    {isSessionClosed ? '重新打开' : '重启'}
                  </Button>
                </span>
              </Tooltip>
              <Tooltip content={isSessionClosed ? '当前会话已关闭' : isSessionCtrlLocked ? '操作执行中...' : '关闭并销毁该终端会话'}>
                <span>
                  {isCliBusy ? (
                    <Popconfirm
                      title="当前会话正在运行任务，确认强制关闭？"
                      content="关闭将立即终止正在执行的进程。"
                      onConfirm={handleCloseSession}
                    >
                      <Button
                        size="small"
                        type="danger"
                        icon={<IconDelete />}
                        loading={busyAction === 'close'}
                        disabled={isSessionClosed || isSessionCtrlLocked}
                      >
                        关闭
                      </Button>
                    </Popconfirm>
                  ) : (
                    <Button
                      size="small"
                      type="danger"
                      icon={<IconDelete />}
                      loading={busyAction === 'close'}
                      disabled={isSessionClosed || isSessionCtrlLocked}
                      onClick={handleCloseSession}
                    >
                      关闭
                    </Button>
                  )}
                </span>
              </Tooltip>
            </Space>
          )}
        </div>

        {/* Row 2: Project-Linked Action Strip + Project-Scoped Custom Presets (mutually exclusive) */}
        <div
          style={{
            padding: '6px 12px',
            borderBottom: '1px solid var(--semi-color-border)',
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            overflowX: 'auto',
            flexWrap: 'wrap',
          }}
        >
          <Space spacing={6} style={{ flexShrink: 0 }}>
            <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>项目联动脚本:</span>
            {activeProject ? (
              <Tag size="small" color="blue" type="light">
                {activeProject.name}
              </Tag>
            ) : (
              <Tag size="small" color="grey" type="light">
                通用目录
              </Tag>
            )}
            {testStatusMeta && (
              <Tag size="small" color={testStatusMeta.color} type="light">
                测试环境:{testStatusMeta.label}
              </Tag>
            )}
          </Space>

          {/* 1. Git Status (bound to session/project workdir) */}
          <Tooltip content={ptyLockReason || `查看 ${effectiveWorkdir || '当前目录'} 的 Git 仓库改动`}>
            <span>
              <Button
                size="small"
                theme={runningBuiltinKey === 'git_status' ? 'solid' : 'light'}
                type={runningBuiltinKey === 'git_status' ? 'primary' : 'tertiary'}
                icon={<IconCode />}
                loading={runningBuiltinKey === 'git_status'}
                disabled={isPtyActionsLocked}
                onClick={handleGitStatus}
              >
                查看仓库改动
              </Button>
            </span>
          </Tooltip>

          {/* 2. Stack-aware Automated Self-Test */}
          <Tooltip content={ptyLockReason || `自动识别 ${activeProject?.name || '当前目录'} 技术栈并运行单元测试`}>
            <span>
              <Button
                size="small"
                theme={runningBuiltinKey === 'auto_test' ? 'solid' : 'light'}
                type={runningBuiltinKey === 'auto_test' ? 'primary' : 'tertiary'}
                icon={<IconSend />}
                loading={runningBuiltinKey === 'auto_test'}
                disabled={isPtyActionsLocked}
                onClick={handleAutoTest}
              >
                运行项目自测
              </Button>
            </span>
          </Tooltip>

          {/* 3. Start / Restart Project Test Environment (mutually exclusive with Stop) */}
          <Tooltip
            content={
              !activeProject
                ? '当前会话未关联项目'
                : !hasTestStart
                  ? `项目「${activeProject.name}」未配置测试环境启动命令`
                  : isTestStarting
                    ? '测试环境正在启动并执行健康检查，完成后自动恢复可操作'
                    : isTestStopping
                      ? '正在停止测试环境，请等待状态恢复'
                      : `按项目配置启动/重启「${activeProject.name}」测试环境`
            }
          >
            <span>
              <Button
                size="small"
                theme={isTestStarting ? 'solid' : 'light'}
                type={isTestStarting ? 'primary' : 'secondary'}
                icon={<IconPlay />}
                loading={isTestStarting}
                disabled={!activeProject || !hasTestStart || isTestOpLocked}
                onClick={handleDeployProjectTestEnv}
              >
                {isTestStarting ? `启动测试中${portSuffix}` : `启动/重启测试环境${portSuffix}`}
              </Button>
            </span>
          </Tooltip>

          {/* 4. Stop Project Test Environment (mutually exclusive with Start & disabled when already stopped) */}
          <Tooltip
            content={
              !activeProject
                ? '当前会话未关联项目'
                : !hasTestStop
                  ? `项目「${activeProject.name}」未配置测试环境停止命令`
                  : isTestStarting
                    ? '测试环境正在启动中，待启动完成后可停止'
                    : isTestStopping
                      ? '正在停止测试环境...'
                      : isTestStopped
                        ? '测试环境当前已停止'
                        : `按项目配置停止「${activeProject.name}」测试环境`
            }
          >
            <span>
              <Button
                size="small"
                theme={isTestStopping ? 'solid' : 'light'}
                type={isTestStopping ? 'danger' : 'tertiary'}
                icon={<IconStop />}
                loading={isTestStopping}
                disabled={!activeProject || !hasTestStop || isTestOpLocked || isTestStopped}
                onClick={handleStopProjectTestEnv}
              >
                {isTestStopping ? `停止中${portSuffix}` : `停止测试环境${portSuffix}`}
              </Button>
            </span>
          </Tooltip>

          {/* 5. View Project Test Logs */}
          <Tooltip content={ptyLockReason || `查看 ${activeProject?.local_workdir || effectiveWorkdir || '项目目录'} 的测试服务日志`}>
            <span>
              <Button
                size="small"
                theme={runningBuiltinKey === 'view_logs' ? 'solid' : 'light'}
                type={runningBuiltinKey === 'view_logs' ? 'primary' : 'tertiary'}
                icon={<IconFile />}
                loading={runningBuiltinKey === 'view_logs'}
                disabled={isPtyActionsLocked || !effectiveWorkdir}
                onClick={handleViewLogs}
              >
                查看测试日志
              </Button>
            </span>
          </Tooltip>

          {/* Project-Scoped Custom Presets */}
          {visibleCustomPresets.map((pr) => {
            const isThisRunning = runningPresetId === pr.id;
            return (
              <span key={pr.id} style={{ display: 'inline-flex', alignItems: 'center', gap: 2 }}>
                <Tooltip content={ptyLockReason || `投递自定义预设：${pr.name}`}>
                  <span>
                    <Button
                      size="small"
                      theme={isThisRunning ? 'solid' : 'light'}
                      type={isThisRunning ? 'primary' : 'tertiary'}
                      icon={<IconSend />}
                      loading={isThisRunning}
                      disabled={isPtyActionsLocked}
                      onClick={async () => {
                        if (!activeSess || isPtyActionsLocked) return;
                        setBusyAction('pty_script');
                        setRunningPresetId(pr.id);
                        try {
                          const res = (await v1Api.sendPreset(pr.id, activeSess.agent_id, activeSess.name, true)) as {
                            sent?: boolean;
                          };
                          if (res?.sent === false) {
                            clearPtyRunning();
                            Toast.error(`投递预设「${pr.name}」失败`);
                          } else {
                            Toast.success(`已投递预设「${pr.name}」`);
                            if (ptyGuardTimerRef.current) window.clearTimeout(ptyGuardTimerRef.current);
                            ptyGuardTimerRef.current = window.setTimeout(() => clearPtyRunning(), 12000);
                          }
                        } catch {
                          clearPtyRunning();
                        }
                      }}
                    >
                      {isThisRunning ? `${pr.name}（运行中）` : pr.name}
                    </Button>
                  </span>
                </Tooltip>
                <Popconfirm
                  title={`删除自定义预设「${pr.name}」？`}
                  onConfirm={() => v1Api.deletePreset(pr.id).then(loadAll)}
                >
                  <Button
                    size="small"
                    theme="borderless"
                    type="tertiary"
                    icon={<IconDelete size="extra-small" />}
                    disabled={isThisRunning}
                    style={{ padding: '0 4px', minWidth: 20 }}
                    aria-label={`删除预设 ${pr.name}`}
                  />
                </Popconfirm>
              </span>
            );
          })}

          <Button
            size="small"
            theme="borderless"
            icon={<IconPlus />}
            onClick={() => {
              setPresetForm({
                project_id: activeProject?.id || 0,
                kind: 'script',
                group_name: activeProject?.name || '通用',
                name: '',
                content: '',
              });
              setPresetOpen(true);
            }}
          >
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
            <div>关联项目（可选，自动联动目录与项目脚本）</div>
            <Select
              style={{ width: '100%' }}
              showClear
              placeholder="不关联项目（通用终端）"
              value={newProjectId || undefined}
              onChange={(v) => {
                const pid = Number(v) || 0;
                setNewProjectId(pid);
                const proj = projects.find((p) => p.id === pid);
                if (proj?.local_workdir) setNewWorkdir(proj.local_workdir);
              }}
              optionList={projects.map((p) => ({ value: p.id, label: `${p.name}${p.local_workdir ? ` (${p.local_workdir})` : ''}` }))}
            />
          </div>
          <div style={{ width: '100%' }}>
            <div>会话名称（留空自动生成）</div>
            <Input value={newName} onChange={setNewName} placeholder="例如：dev-main" />
          </div>
          <div style={{ width: '100%' }}>
            <div>工作目录（可选）</div>
            <Input value={newWorkdir} onChange={setNewWorkdir} placeholder="例如：E:\git\smart-cs 或 /workspace/app" />
          </div>
          <div style={{ width: '100%' }}>
            <div>启动初始化命令（可选）</div>
            <Input value={newInit} onChange={setNewInit} placeholder="例如：claude 或 git status" />
          </div>
        </Space>
      </Modal>

      {/* Preset Modal (Project-Scoped + Dynamic Variables) */}
      <Modal
        title="新增自定义预设脚本 / 片段"
        visible={presetOpen}
        onCancel={() => setPresetOpen(false)}
        onOk={async () => {
          if (!presetForm.name.trim() || !presetForm.content.trim()) {
            Toast.warning('名称和内容必填');
            return;
          }
          await v1Api.createPreset(presetForm);
          Toast.success('自定义预设已保存');
          setPresetOpen(false);
          setPresetForm({ project_id: 0, kind: 'script', group_name: '项目脚本', name: '', content: '' });
          loadAll();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>适用项目</div>
              <Select
                style={{ width: '100%' }}
                value={presetForm.project_id}
                onChange={(v) => setPresetForm({ ...presetForm, project_id: Number(v) || 0 })}
                optionList={[
                  { value: 0, label: '全部项目通用' },
                  ...projects.map((p) => ({ value: p.id, label: p.name })),
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>类型</div>
              <Select
                style={{ width: '100%' }}
                value={presetForm.kind}
                onChange={(v) => setPresetForm({ ...presetForm, kind: String(v) })}
                optionList={[
                  { value: 'script', label: '快捷脚本' },
                  { value: 'snippet', label: '常用片段' },
                ]}
              />
            </div>
          </div>
          <Input
            value={presetForm.name}
            onChange={(v) => setPresetForm({ ...presetForm, name: v })}
            placeholder="预设名称（如：编译构建）"
          />
          <TextArea
            rows={4}
            value={presetForm.content}
            onChange={(v) => setPresetForm({ ...presetForm, content: v })}
            placeholder="支持动态变量：{{workdir}}（当前工作目录）、{{project_name}}、{{test_env_url}}"
          />
          <Typography.Text type="tertiary" size="small">
            投递时会自动按当前终端会话所属项目替换 {'{{workdir}}'} 等变量，不再写死路径。
          </Typography.Text>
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
                <Button size="small" onClick={() => setFsFileView(null)}>
                  返回目录
                </Button>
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
