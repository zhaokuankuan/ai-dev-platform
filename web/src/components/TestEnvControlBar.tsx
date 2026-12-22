import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Button, Modal, Popover, Space, Spin, Tag, Toast, Tooltip, Typography } from '@douyinfe/semi-ui';
import {
  IconExternalOpen,
  IconPlay,
  IconRefresh,
  IconStop,
  IconTerminal,
} from '@douyinfe/semi-icons';
import { api, ProjectItem } from '../api/client';
import { v1Api } from '../api/v1';

export interface TestEnvControlBarProps {
  project: ProjectItem | null | undefined;
  requirementId?: number;
  reasonPrefix?: string;
  variant?: 'inline' | 'compact' | 'card';
  onRefresh?: () => void | Promise<unknown>;
  showStop?: boolean;
  showProbe?: boolean;
  showLogButton?: boolean;
  highlightCard?: boolean;
}

function formatRelativeTime(iso?: string): string {
  if (!iso) return '';
  const ts = new Date(iso).getTime();
  if (Number.isNaN(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 15) return '刚刚';
  if (diffSec < 60) return `${diffSec}秒前`;
  const min = Math.floor(diffSec / 60);
  if (min < 60) return `${min}分钟前`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}小时前`;
  return `${Math.floor(hr / 24)}天前`;
}

function getStatusMeta(status?: string): {
  label: string;
  color: 'green' | 'blue' | 'red' | 'grey' | 'amber';
  dot: string;
} {
  switch (status) {
    case 'healthy':
      return { label: '运行中', color: 'green', dot: '#10b981' };
    case 'starting':
      return { label: '启动中...', color: 'blue', dot: '#3b82f6' };
    case 'unhealthy':
      return { label: '服务异常', color: 'red', dot: '#ef4444' };
    case 'offline':
      return { label: '节点离线', color: 'amber', dot: '#f59e0b' };
    case 'stopped':
      return { label: '已停止', color: 'grey', dot: '#9ca3af' };
    default:
      return { label: '未探测', color: 'grey', dot: '#9ca3af' };
  }
}

export const TestEnvControlBar: React.FC<TestEnvControlBarProps> = ({
  project,
  requirementId,
  reasonPrefix = '一键启动/重启测试环境',
  variant = 'inline',
  onRefresh,
  showStop = false,
  showProbe = false,
  showLogButton = true,
  highlightCard = false,
}) => {
  const navigate = useNavigate();
  const [busy, setBusy] = useState<'start' | 'stop' | 'probe' | null>(null);
  const [localStarting, setLocalStarting] = useState(false);
  const [logOpen, setLogOpen] = useState(false);
  const [logText, setLogText] = useState('');
  const [logLoading, setLogLoading] = useState(false);
  const prevStatusRef = useRef<string | undefined>(project?.test_status);
  const lastTriggeredRef = useRef<{ agentId?: string; session?: string }>({});

  const status = localStarting && project?.test_status !== 'healthy' && project?.test_status !== 'unhealthy' && project?.test_status !== 'offline'
    ? 'starting'
    : project?.test_status || 'unknown';
  const isStarting = status === 'starting';
  const isHealthy = status === 'healthy';
  const isOffline = status === 'offline';

  const effectiveAgentId =
    lastTriggeredRef.current.agentId ||
    project?.test_agent_id ||
    project?.preferred_agent_id ||
    project?.my_workspace_agent_id ||
    '';
  const effectiveAgentName =
    project?.test_agent_name ||
    project?.preferred_agent_name ||
    project?.my_workspace_agent_name ||
    effectiveAgentId;
  const effectiveAgentOnline =
    project?.test_agent_id || project?.preferred_agent_id
      ? Boolean(project?.test_agent_online ?? project?.preferred_agent_online)
      : project?.my_workspace_agent_id
        ? Boolean(project?.my_workspace_agent_online)
        : undefined;
  const effectiveSession =
    lastTriggeredRef.current.session ||
    project?.test_session_name ||
    (project?.code ? `${project.code}-test` : project?.id ? `p${project.id}-test` : '');
  const isSharedNode = Boolean(project?.preferred_agent_id);
  const isLocalUrl = Boolean(project?.test_env_url && /\/\/(127\.0\.0\.1|localhost)(:|\/|$)/i.test(project.test_env_url));

  // Detect transitions out of `starting` and notify user automatically
  useEffect(() => {
    const prev = prevStatusRef.current;
    const cur = project?.test_status;
    if (cur && cur !== 'starting') {
      setLocalStarting(false);
    }
    if (prev === 'starting' && cur && cur !== 'starting') {
      if (cur === 'healthy') {
        Toast.success(`「${project?.name}」测试环境已就绪，可直接点击打开`);
      } else if (cur === 'unhealthy') {
        Toast.warning({
          content: `「${project?.name}」测试环境启动未就绪，可点击「实时日志」或状态徽标查看报错`,
          duration: 5,
        });
      } else if (cur === 'offline') {
        Toast.warning(`「${project?.name}」测试承载节点离线，请先上线节点`);
      }
    }
    prevStatusRef.current = cur;
  }, [project?.test_status, project?.name]);

  // Auto-poll parent refresh every 3s while status is `starting` (up to ~105s)
  useEffect(() => {
    if (!isStarting || !onRefresh || !project?.id) return;
    let ticks = 0;
    const timer = window.setInterval(() => {
      ticks += 1;
      if (ticks > 35) {
        window.clearInterval(timer);
        setLocalStarting(false);
        return;
      }
      Promise.resolve(onRefresh()).catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [isStarting, onRefresh, project?.id]);

  const fetchLiveLogs = useCallback(async () => {
    if (!effectiveAgentId || !effectiveSession) return;
    setLogLoading(true);
    try {
      const res = await v1Api.readSessionScreen(effectiveAgentId, effectiveSession, 80);
      setLogText(res.screen || '（终端暂无输出，请稍候刷新或点击下方进入完整终端）');
    } catch {
      setLogText('（暂无法读取终端日志，可能承载节点离线或尚未建立该测试会话）');
    } finally {
      setLogLoading(false);
    }
  }, [effectiveAgentId, effectiveSession]);

  // Refresh inline log modal every 2.5s while open
  useEffect(() => {
    if (!logOpen) return;
    fetchLiveLogs();
    const timer = window.setInterval(() => {
      fetchLiveLogs();
    }, 2500);
    return () => window.clearInterval(timer);
  }, [logOpen, fetchLiveLogs]);

  if (!project || (!project.test_env_url && !project.test_start_cmd)) {
    return null;
  }

  const meta = getStatusMeta(status);
  const relChecked = formatRelativeTime(project.test_checked_at);

  const handleStart = async () => {
    if (busy || isStarting) return;
    setBusy('start');
    try {
      const res = await api.deployTestEnv(project.id, requirementId, reasonPrefix);
      lastTriggeredRef.current = { agentId: res.agent_id, session: res.session_name };
      setLocalStarting(true);
      prevStatusRef.current = 'starting';
      Toast.success(`已向节点触发测试环境启动（会话 ${res.session_name}），页面将每 3 秒自动刷新状态`);
      await Promise.resolve(onRefresh?.());
    } finally {
      setBusy(null);
    }
  };

  const handleStop = async () => {
    if (busy) return;
    setBusy('stop');
    try {
      await api.stopTestEnv(project.id, requirementId);
      setLocalStarting(false);
      Toast.success('已发送停止测试环境指令');
      await Promise.resolve(onRefresh?.());
    } finally {
      setBusy(null);
    }
  };

  const handleProbe = async () => {
    if (busy) return;
    setBusy('probe');
    try {
      const res = await api.checkTestHealth(project.id, requirementId);
      if (res.healthy) {
        Toast.success(`测试环境健康：${res.test_status_msg}`);
      } else if (res.test_status === 'offline') {
        Toast.warning(res.test_status_msg || '测试承载节点当前离线');
      } else {
        Toast.error(`测试环境异常：${(res.test_status_msg || '').split('\n')[0]}`);
      }
      await Promise.resolve(onRefresh?.());
    } finally {
      setBusy(null);
    }
  };

  const openTerminal = () => {
    const q = new URLSearchParams();
    if (effectiveAgentId) q.set('agent_id', effectiveAgentId);
    if (effectiveSession) q.set('session', effectiveSession);
    navigate(`/exec?${q.toString()}`);
  };

  const statusPopoverContent = (
    <div style={{ width: 340, maxWidth: '85vw', display: 'flex', flexDirection: 'column', gap: 8, padding: 2 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
        <strong style={{ fontSize: 13 }}>测试环境运行态</strong>
        <Tag size="small" type="solid" color={meta.color}>
          {meta.label}
        </Tag>
      </div>
      <div style={{ fontSize: 12, color: 'var(--semi-color-text-1)', display: 'flex', flexDirection: 'column', gap: 4 }}>
        <div>
          承载节点：
          {effectiveAgentName ? (
            <span>
              <strong>{effectiveAgentName}</strong>{' '}
              {effectiveAgentOnline !== undefined && (
                <Tag size="small" color={effectiveAgentOnline ? 'green' : 'amber'} type="light">
                  {effectiveAgentOnline ? '在线' : '离线'}
                </Tag>
              )}
              {isSharedNode && (
                <>
                  {' '}
                  <Tag size="small" color="teal" type="light">共享测试机</Tag>
                </>
              )}
            </span>
          ) : (
            <span style={{ color: 'var(--semi-color-text-2)' }}>未绑定（按触发者本人节点）</span>
          )}
        </div>
        {project.test_env_url && (
          <div style={{ wordBreak: 'break-all' }}>
            访问地址：<code>{project.test_env_url}</code>
          </div>
        )}
        {project.test_health_url && project.test_health_url !== project.test_env_url && (
          <div style={{ wordBreak: 'break-all' }}>
            探活端点：<code>{project.test_health_url}</code>
          </div>
        )}
        {relChecked && (
          <div style={{ color: 'var(--semi-color-text-2)' }}>最近探测：{relChecked}（系统每 45 秒自动巡检）</div>
        )}
      </div>
      {project.test_status_msg && (
        <pre
          style={{
            margin: 0,
            padding: '6px 8px',
            borderRadius: 6,
            background: status === 'unhealthy' || status === 'offline' ? 'rgba(239,68,68,0.08)' : 'var(--semi-color-fill-0)',
            border: '1px solid var(--semi-color-border)',
            fontSize: 11,
            maxHeight: 150,
            overflow: 'auto',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
          }}
        >
          {project.test_status_msg}
        </pre>
      )}
      <Space spacing={6} wrap>
        {(project.test_health_url || project.test_env_url) && (
          <Button size="small" theme="light" icon={<IconRefresh />} loading={busy === 'probe'} onClick={handleProbe}>
            立即探测
          </Button>
        )}
        {effectiveAgentId && effectiveSession && (
          <Button size="small" theme="light" icon={<IconTerminal />} onClick={() => setLogOpen(true)}>
            实时日志
          </Button>
        )}
        {effectiveSession && (
          <Button size="small" theme="borderless" onClick={openTerminal}>
            进入终端 ↗
          </Button>
        )}
      </Space>
    </div>
  );

  const statusBadge = (
    <Popover content={statusPopoverContent} trigger="hover" position="bottomLeft" showArrow>
      <Tag
        size="small"
        color={meta.color}
        type={isHealthy || status === 'unhealthy' || isStarting ? 'solid' : 'light'}
        style={{ cursor: 'pointer', display: 'inline-flex', alignItems: 'center', gap: 5 }}
      >
        {isStarting ? (
          <Spin size="small" style={{ width: 11, height: 11 }} />
        ) : (
          <span
            style={{
              width: 6,
              height: 6,
              borderRadius: '50%',
              background: isHealthy || status === 'unhealthy' ? '#fff' : meta.dot,
              display: 'inline-block',
            }}
          />
        )}
        <span>
          {effectiveAgentName
            ? `${effectiveAgentName}${effectiveAgentOnline === false ? '(离线)' : ''} · ${meta.label}`
            : `测试环境 · ${meta.label}`}
          {relChecked && variant !== 'compact' ? ` (${relChecked})` : ''}
        </span>
      </Tag>
    </Popover>
  );

  const openButton = project.test_env_url && (
    <Tooltip
      content={
        isOffline
          ? `承载节点「${effectiveAgentName}」离线，暂时无法打开`
          : isHealthy
            ? `${isSharedNode ? '团队共享测试环境（免本地代码）' : '本机测试环境'}：${project.test_env_url}`
            : `服务当前状态为「${meta.label}」，建议先点击启动测试；点击仍可尝试打开 ${project.test_env_url}`
      }
    >
      <Button
        size="small"
        theme={isHealthy ? 'solid' : 'light'}
        type={isHealthy ? 'secondary' : 'tertiary'}
        disabled={isOffline}
        icon={<IconExternalOpen />}
        onClick={() => window.open(project.test_env_url, '_blank', 'noopener,noreferrer')}
      >
        {variant === 'compact' ? '打开测试' : isSharedNode ? '打开共享测试' : '打开测试环境'}
      </Button>
    </Tooltip>
  );

  const startButton = project.test_start_cmd && (
    <Button
      size="small"
      theme={variant === 'card' || !isHealthy ? 'light' : 'borderless'}
      type={status === 'unhealthy' || isOffline ? 'warning' : 'primary'}
      icon={<IconPlay />}
      loading={busy === 'start' || isStarting}
      disabled={busy !== null || isStarting}
      onClick={handleStart}
    >
      {isStarting ? '启动探测中' : isHealthy ? '重启测试' : '启动测试'}
    </Button>
  );

  const logModal = (
    <Modal
      title={`测试环境实时日志 · ${project.name}${effectiveSession ? ` (${effectiveSession})` : ''}`}
      visible={logOpen}
      onCancel={() => setLogOpen(false)}
      width={780}
      footer={
        <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%' }}>
          <Space spacing={6}>
            <Tag size="small" color={meta.color} type="solid">
              {meta.label}
            </Tag>
            {effectiveAgentName && (
              <Tag size="small" color={effectiveAgentOnline ? 'green' : 'amber'} type="light">
                节点：{effectiveAgentName} ({effectiveAgentOnline ? '在线' : '离线'})
              </Tag>
            )}
          </Space>
          <Space spacing={8}>
            <Button icon={<IconRefresh />} loading={logLoading} onClick={fetchLiveLogs}>
              刷新日志
            </Button>
            {effectiveSession && (
              <Button theme="solid" type="primary" icon={<IconTerminal />} onClick={openTerminal}>
                进入完整 WebTerm
              </Button>
            )}
          </Space>
        </div>
      }
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        {project.test_status_msg && (status === 'unhealthy' || status === 'offline') && (
          <Banner
            type={status === 'offline' ? 'warning' : 'danger'}
            fullMode={false}
            description={project.test_status_msg.split('\n')[0]}
          />
        )}
        <pre
          style={{
            margin: 0,
            padding: 12,
            borderRadius: 8,
            background: '#0d1117',
            color: '#e6edf3',
            fontSize: 12,
            lineHeight: 1.5,
            minHeight: 260,
            maxHeight: 420,
            overflow: 'auto',
            whiteSpace: 'pre-wrap',
            wordBreak: 'break-word',
          }}
        >
          {logText || '正在加载实时终端输出...'}
        </pre>
      </div>
    </Modal>
  );

  if (variant === 'card') {
    return (
      <>
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 8,
            padding: '10px 12px',
            borderRadius: 8,
            background:
              status === 'unhealthy'
                ? 'rgba(245, 63, 63, 0.08)'
                : isOffline
                  ? 'rgba(245, 158, 11, 0.08)'
                  : highlightCard || isHealthy
                    ? 'rgba(0, 180, 42, 0.08)'
                    : 'var(--semi-color-fill-0)',
            border:
              status === 'unhealthy'
                ? '1px solid rgba(245, 63, 63, 0.35)'
                : isOffline
                  ? '1px solid rgba(245, 158, 11, 0.35)'
                  : highlightCard || isHealthy
                    ? '1px solid rgba(0, 180, 42, 0.25)'
                    : '1px solid var(--semi-color-border)',
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
            <Space spacing={6} wrap>
              {statusBadge}
              {isSharedNode ? (
                <Tag size="small" color="teal" type="light">共享测试机</Tag>
              ) : (
                isLocalUrl && (
                  <Tooltip content="未配置共享测试机，当前地址仅服务所在电脑本机可打开；多人验收请配置「远端 Git + 共享测试机」。">
                    <Tag size="small" color="amber" type="light">仅本机 (127.0.0.1)</Tag>
                  </Tooltip>
                )
              )}
              {project.auto_deploy_test && (
                <Tag size="small" color="cyan" type="light">开发完自动启测试</Tag>
              )}
              {project.test_env_url && (
                <Typography.Text size="small" type="secondary">
                  {project.test_env_url}
                </Typography.Text>
              )}
            </Space>
            <Space spacing={6} wrap>
              {openButton}
              {startButton}
              {showStop && project.test_stop_cmd && status !== 'stopped' && (
                <Button
                  size="small"
                  type="warning"
                  theme="borderless"
                  icon={<IconStop />}
                  loading={busy === 'stop'}
                  disabled={busy !== null}
                  onClick={handleStop}
                >
                  停止
                </Button>
              )}
              {showProbe && (project.test_health_url || project.test_env_url) && (
                <Button
                  size="small"
                  theme="borderless"
                  icon={<IconRefresh />}
                  loading={busy === 'probe'}
                  disabled={busy !== null}
                  onClick={handleProbe}
                >
                  探测
                </Button>
              )}
              {showLogButton && effectiveAgentId && effectiveSession && (
                <Button size="small" theme="borderless" icon={<IconTerminal />} onClick={() => setLogOpen(true)}>
                  实时日志
                </Button>
              )}
            </Space>
          </div>
          {(status === 'unhealthy' || isOffline) && project.test_status_msg && (
            <pre
              style={{
                margin: 0,
                padding: '6px 8px',
                borderRadius: 6,
                background: 'var(--semi-color-bg-1)',
                border: '1px solid var(--semi-color-border)',
                fontSize: 11,
                maxHeight: 140,
                overflow: 'auto',
                whiteSpace: 'pre-wrap',
                wordBreak: 'break-word',
              }}
            >
              {project.test_status_msg}
            </pre>
          )}
        </div>
        {logModal}
      </>
    );
  }

  return (
    <>
      <Space spacing={6} wrap>
        {statusBadge}
        {openButton}
        {startButton}
        {showProbe && (project.test_health_url || project.test_env_url) && (
          <Tooltip content="立即探测测试环境健康状态">
            <Button
              size="small"
              theme="borderless"
              icon={<IconRefresh />}
              loading={busy === 'probe'}
              disabled={busy !== null}
              onClick={handleProbe}
            />
          </Tooltip>
        )}
        {showLogButton && (isStarting || status === 'unhealthy' || variant === 'inline') && effectiveAgentId && effectiveSession && (
          <Tooltip content="原地查看测试服务实时终端输出">
            <Button
              size="small"
              theme="borderless"
              type={status === 'unhealthy' ? 'danger' : 'tertiary'}
              icon={<IconTerminal />}
              onClick={() => setLogOpen(true)}
            >
              {variant === 'compact' ? '' : '日志'}
            </Button>
          </Tooltip>
        )}
      </Space>
      {logModal}
    </>
  );
};
