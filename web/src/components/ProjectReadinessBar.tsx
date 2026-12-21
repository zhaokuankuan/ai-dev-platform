import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Space, Tag, Toast, Tooltip, Typography } from '@douyinfe/semi-ui';
import {
  IconAlertTriangle,
  IconDesktop,
  IconExternalOpen,
  IconPlay,
  IconRefresh,
  IconServer,
  IconSetting,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import { api, ProjectItem } from '../api/client';
import { AgentNode, v1Api } from '../api/v1';
import { ProjectWorkspaceModal } from './ProjectWorkspaceModal';

interface Props {
  project: ProjectItem | null;
  onWorkspaceChanged?: () => void;
  onOpenProjectSettings?: () => void;
}

export const ProjectReadinessBar: React.FC<Props> = ({
  project,
  onWorkspaceChanged,
  onOpenProjectSettings,
}) => {
  const navigate = useNavigate();
  const [myAgents, setMyAgents] = useState<AgentNode[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [wsOpen, setWsOpen] = useState(false);
  const [startingTest, setStartingTest] = useState(false);

  const loadAgents = useCallback(async () => {
    try {
      const res = await v1Api.listAgents();
      setMyAgents(res.items || []);
    } catch {
      setMyAgents([]);
    } finally {
      setLoaded(true);
    }
  }, []);

  useEffect(() => {
    loadAgents();
  }, [loadAgents, project?.id]);

  if (!project || !loaded) return null;

  const onlineAgents = myAgents.filter((a) => a.online && a.enabled);
  const nodeReady = onlineAgents.length > 0;
  const workspaceReady = Boolean(project.my_workspace_dir || project.local_workdir);
  const testReady = Boolean(project.test_start_cmd || project.test_env_url);
  const isSharedTestEnv = Boolean(project.preferred_agent_id);
  const isLocalOnlyUrl = Boolean(project.test_env_url && /\/\/(127\.0\.0\.1|localhost)(:|\/|$)/i.test(project.test_env_url));
  const allReady = nodeReady && workspaceReady && testReady;

  if (allReady) {
    return (
      <>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 8,
            padding: '6px 12px',
            borderRadius: 8,
            marginBottom: 12,
            background: 'rgba(16, 185, 129, 0.08)',
            border: '1px solid rgba(16, 185, 129, 0.28)',
            fontSize: 12,
          }}
        >
          <Space spacing={8} wrap>
            <IconTickCircle style={{ color: '#10b981' }} />
            <span style={{ fontWeight: 600, color: '#059669' }}>开工环境就绪</span>
            <Tag size="small" color="green" type="light">
              我的终端在线：{onlineAgents.map((a) => a.name).join('、')}
            </Tag>
            <Tooltip content={project.my_workspace_dir || project.local_workdir}>
              <Tag size="small" color="blue" type="light">
                工作区：{project.my_workspace_dir || project.local_workdir}
              </Tag>
            </Tooltip>
            <Tag
              size="small"
              color={
                project.test_status === 'healthy'
                  ? 'green'
                  : project.test_status === 'starting'
                    ? 'blue'
                    : project.test_status === 'unhealthy'
                      ? 'red'
                      : 'cyan'
              }
              type="light"
            >
              {isSharedTestEnv ? `共享测试机(${project.preferred_agent_name || project.preferred_agent_id})：` : '测试环境：'}
              {project.test_status === 'healthy'
                ? '运行中'
                : project.test_status === 'starting'
                  ? '启动中...'
                  : project.test_status === 'unhealthy'
                    ? '待重启'
                    : '已配置'}
            </Tag>
            {!isSharedTestEnv && isLocalOnlyUrl && (
              <Tooltip content="当前测试地址为 127.0.0.1（仅启动服务的电脑本机可打开）；如需让团队全员免拉代码直接验收，请在项目设置中绑定「共享测试机 + 远端 Git」。">
                <Tag size="small" color="amber" type="light">仅本机可访问</Tag>
              </Tooltip>
            )}
          </Space>
          <Space spacing={4} wrap>
            {project.test_env_url && (
              <Button
                size="small"
                theme="light"
                type="secondary"
                icon={<IconExternalOpen />}
                onClick={() => window.open(project.test_env_url, '_blank', 'noopener,noreferrer')}
              >
                打开测试环境
              </Button>
            )}
            {project.test_start_cmd && (
              <Button
                size="small"
                theme="borderless"
                type="primary"
                icon={<IconPlay />}
                loading={startingTest}
                onClick={async () => {
                  setStartingTest(true);
                  try {
                    const res = await api.deployTestEnv(project.id, undefined, '环境就绪条一键启动/重启测试环境');
                    Toast.success(`已触发测试环境启动/重启（会话 ${res.session_name}），正在自动探测状态`);
                    onWorkspaceChanged?.();
                  } finally {
                    setStartingTest(false);
                  }
                }}
              >
                {project.test_status === 'healthy' ? '重启测试' : '启动测试'}
              </Button>
            )}
            <Button size="small" theme="borderless" icon={<IconDesktop />} onClick={() => setWsOpen(true)}>
              切换工作区
            </Button>
            <Button size="small" theme="borderless" icon={<IconRefresh />} onClick={loadAgents} />
          </Space>
        </div>
        <ProjectWorkspaceModal
          project={wsOpen ? project : null}
          onClose={() => setWsOpen(false)}
          onChanged={() => {
            loadAgents();
            onWorkspaceChanged?.();
          }}
        />
      </>
    );
  }

  return (
    <>
      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          gap: 8,
          padding: '10px 14px',
          borderRadius: 10,
          marginBottom: 12,
          background: 'rgba(245, 158, 11, 0.08)',
          border: '1px solid rgba(245, 158, 11, 0.35)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
          <Space spacing={6}>
            <IconAlertTriangle style={{ color: '#d97706' }} />
            <strong style={{ fontSize: 13 }}>开工前 3 项环境体检（就绪后自动收起）</strong>
          </Space>
          <Button size="small" theme="borderless" icon={<IconRefresh />} onClick={loadAgents}>
            重新检测
          </Button>
        </div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10 }}>
          {/* 1. Agent Node */}
          <div
            style={{
              padding: '8px 10px',
              borderRadius: 8,
              background: 'var(--app-surface-bg)',
              border: '1px solid var(--app-border)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
            }}
          >
            <div style={{ minWidth: 0 }}>
              <div style={{ fontSize: 12, fontWeight: 600, display: 'flex', alignItems: 'center', gap: 5 }}>
                <IconServer size="small" style={{ color: nodeReady ? '#10b981' : '#ef4444' }} />
                <span>① 我的执行节点</span>
                <Tag size="small" color={nodeReady ? 'green' : 'red'} type="light">
                  {nodeReady ? `${onlineAgents.length} 在线` : '未在线'}
                </Tag>
              </div>
              <Typography.Text type="tertiary" size="small" ellipsis={{ showTooltip: true }} style={{ display: 'block', marginTop: 2 }}>
                {nodeReady ? onlineAgents.map((a) => a.name).join('、') : '需在本人电脑上线 aidev-agent'}
              </Typography.Text>
            </div>
            {!nodeReady && (
              <Button size="small" theme="solid" type="primary" onClick={() => navigate('/nodes')}>
                去接入
              </Button>
            )}
          </div>

          {/* 2. Personal Workspace */}
          <div
            style={{
              padding: '8px 10px',
              borderRadius: 8,
              background: 'var(--app-surface-bg)',
              border: '1px solid var(--app-border)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
            }}
          >
            <div style={{ minWidth: 0 }}>
              <div style={{ fontSize: 12, fontWeight: 600, display: 'flex', alignItems: 'center', gap: 5 }}>
                <IconDesktop size="small" style={{ color: workspaceReady ? '#10b981' : '#f59e0b' }} />
                <span>② 本机代码工作区</span>
                <Tag size="small" color={workspaceReady ? 'green' : 'orange'} type="light">
                  {project.my_workspace_dir ? '已绑定' : workspaceReady ? '默认目录' : '未绑定'}
                </Tag>
              </div>
              <Typography.Text type="tertiary" size="small" ellipsis={{ showTooltip: true }} style={{ display: 'block', marginTop: 2 }}>
                {project.my_workspace_dir || project.local_workdir || '绑定本机目录后可一键克隆与开发'}
              </Typography.Text>
            </div>
            {!project.my_workspace_dir && (
              <Button size="small" theme="light" type="primary" onClick={() => setWsOpen(true)}>
                去绑定
              </Button>
            )}
          </div>

          {/* 3. Test Environment */}
          <div
            style={{
              padding: '8px 10px',
              borderRadius: 8,
              background: 'var(--app-surface-bg)',
              border: '1px solid var(--app-border)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
            }}
          >
            <div style={{ minWidth: 0 }}>
              <div style={{ fontSize: 12, fontWeight: 600, display: 'flex', alignItems: 'center', gap: 5, flexWrap: 'wrap' }}>
                <IconPlay size="small" style={{ color: testReady ? '#10b981' : '#6b7280' }} />
                <span>③ {isSharedTestEnv ? '共享测试环境' : '自动化测试环境'}</span>
                <Tag size="small" color={isSharedTestEnv && project.preferred_agent_online ? 'green' : testReady ? 'cyan' : 'grey'} type="light">
                  {isSharedTestEnv
                    ? project.preferred_agent_online
                      ? '共享机在线 · 免本地代码'
                      : '共享机离线'
                    : testReady
                      ? '已配置'
                      : '可选'}
                </Tag>
              </div>
              <Typography.Text type="tertiary" size="small" ellipsis={{ showTooltip: true }} style={{ display: 'block', marginTop: 2 }}>
                {project.test_env_url || (testReady ? '已配置启动脚本' : '配置后支持开发完自动启测试')}
              </Typography.Text>
            </div>
            <Space spacing={4}>
              {isSharedTestEnv && project.test_env_url && (
                <Button
                  size="small"
                  theme="light"
                  type="secondary"
                  icon={<IconExternalOpen />}
                  onClick={() => window.open(project.test_env_url, '_blank', 'noopener,noreferrer')}
                >
                  打开
                </Button>
              )}
              {isSharedTestEnv && project.test_start_cmd && (
                <Button
                  size="small"
                  theme="borderless"
                  type="primary"
                  icon={<IconPlay />}
                  loading={startingTest}
                  onClick={async () => {
                    setStartingTest(true);
                    try {
                      const res = await api.deployTestEnv(project.id, undefined, '共享测试环境一键启动/重启');
                      Toast.success(`已触发共享测试环境启动/重启（会话 ${res.session_name}）`);
                      onWorkspaceChanged?.();
                    } finally {
                      setStartingTest(false);
                    }
                  }}
                >
                  启动
                </Button>
              )}
              {!testReady && onOpenProjectSettings && (
                <Button size="small" theme="borderless" icon={<IconSetting />} onClick={onOpenProjectSettings}>
                  配置
                </Button>
              )}
            </Space>
          </div>
        </div>
      </div>

      <ProjectWorkspaceModal
        project={wsOpen ? project : null}
        onClose={() => setWsOpen(false)}
        onChanged={() => {
          loadAgents();
          onWorkspaceChanged?.();
        }}
      />
    </>
  );
};
