import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import {
  Button,
  Card,
  Empty,
  Select,
  Space,
  Spin,
  TabPane,
  Tabs,
  Tag,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconApps,
  IconArrowLeft,
  IconBolt,
  IconBranch,
  IconDesktop,
  IconExternalOpen,
  IconFile,
  IconFolder,
  IconPlay,
  IconRefresh,
  IconTerminal,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import { api, ProjectItem } from '../api/client';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';
import { ProjectReadinessBar } from '../components/ProjectReadinessBar';
import { ImportDecomposeWizardModal } from '../components/ImportDecomposeWizardModal';
import { ProjectWorkspaceModal, ProjectWorkspacePanel } from '../components/ProjectWorkspaceModal';
import { ProjectReposTab } from '../components/ProjectReposTab';
import { DashboardPage } from './DashboardPage';
import { PlanningPage } from './PlanningPage';
import { QACenterPage } from './QACenterPage';
import { WebTermPage } from './WebTermPage';

const STATUS_META: Record<number, { label: string; color: 'green' | 'grey' }> = {
  1: { label: '进行中', color: 'green' },
  2: { label: '已归档', color: 'grey' },
};

const VALID_VIEWS = ['board', 'planning', 'qa', 'terminal', 'overview'] as const;
type WorkbenchView = (typeof VALID_VIEWS)[number];

export const ProjectWorkspacePage: React.FC = () => {
  const { projectId: rawId } = useParams<{ projectId: string }>();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { setSelectedProjectId } = useUIStore();
  const { hasPerm } = useAuthStore();

  const projectId = Number(rawId || 0);
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshTick, setRefreshTick] = useState(0);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [wsModalOpen, setWsModalOpen] = useState(false);
  const [testActionLoading, setTestActionLoading] = useState(false);

  const canBoard = hasPerm('dashboard:view') || hasPerm('requirement:view');
  const canPlanning = hasPerm('planning:view');
  const canManagePlanning = hasPerm('planning:manage');
  const canQA = hasPerm('qa:view');
  const canTerm = hasPerm('term:list');

  const defaultView: WorkbenchView = canBoard
    ? 'board'
    : canPlanning
      ? 'planning'
      : canQA
        ? 'qa'
        : canTerm
          ? 'terminal'
          : 'overview';

  const qView = searchParams.get('view') as WorkbenchView | null;
  const activeView: WorkbenchView =
    qView && (VALID_VIEWS as readonly string[]).includes(qView) ? qView : defaultView;

  const setActiveView = (next: WorkbenchView) => {
    const p = new URLSearchParams(searchParams);
    p.set('view', next);
    setSearchParams(p, { replace: true });
  };

  const loadProjects = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.listProjects();
      setProjects(res.items || []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadProjects();
  }, [loadProjects]);

  const project = useMemo(
    () => projects.find((p) => p.id === projectId) || null,
    [projects, projectId]
  );

  useEffect(() => {
    if (project?.id) {
      setSelectedProjectId(project.id);
    }
  }, [project?.id, setSelectedProjectId]);

  const handleStartTestEnv = async () => {
    if (!project) return;
    setTestActionLoading(true);
    try {
      await api.deployTestEnv(project.id, 0, '工作台一键启动测试环境');
      Toast.success('已向执行节点下发测试环境启动指令');
      await loadProjects();
    } finally {
      setTestActionLoading(false);
    }
  };

  if (loading && !project) {
    return (
      <div style={{ padding: 64, textAlign: 'center' }}>
        <Spin size="large" tip="正在加载项目工作台..." />
      </div>
    );
  }

  if (!project) {
    return (
      <Card style={{ marginTop: 24, padding: 36, textAlign: 'center' }}>
        <Empty
          title="未找到该项目或暂无访问权限"
          description={`项目 #${projectId || '?'} 不存在，或您尚未加入该项目。`}
        >
          <Button theme="solid" icon={<IconArrowLeft />} onClick={() => navigate('/projects')}>
            返回项目列表
          </Button>
        </Empty>
      </Card>
    );
  }

  const stMeta = STATUS_META[project.status] || { label: '进行中', color: 'green' as const };
  const isMultiRepo = project.repo_mode === 'multi' || (project.repo_count || 0) > 0;
  const testHealthy = project.test_status === 'healthy' && !!project.test_env_url;

  return (
    <div>
      {/* P2 Pinned Unified Project Workbench Header */}
      <div
        className="page-toolbar"
        style={{
          marginBottom: 10,
          padding: '10px 14px',
          borderRadius: 10,
          border: '1px solid var(--app-border)',
          background: 'var(--app-surface-bg)',
        }}
      >
        <Space wrap spacing={8}>
          <Tooltip content="返回项目管理列表">
            <Button size="small" theme="light" icon={<IconArrowLeft />} onClick={() => navigate('/projects')}>
              项目列表
            </Button>
          </Tooltip>
          <Select
            style={{ width: 220 }}
            filter
            value={project.id}
            onChange={(v) => {
              const nextId = Number(v);
              if (nextId && nextId !== project.id) {
                navigate(`/projects/${nextId}?view=${activeView}`);
              }
            }}
            optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
          />
          <Tag size="small" color={stMeta.color} type="light">
            {stMeta.label}
          </Tag>
          {isMultiRepo ? (
            <Tag size="small" color="violet" type="light">
              多仓库 · {project.repo_count || 0} 仓
            </Tag>
          ) : (
            project.default_branch && (
              <Tag size="small" color="cyan" type="light">
                {project.default_branch}
              </Tag>
            )
          )}
          {project.test_env_url && (
            <Tooltip
              content={
                project.preferred_agent_id
                  ? `团队共享测试环境（运行于 ${project.preferred_agent_name || project.preferred_agent_id} · 全员免本地代码访问）：${project.test_env_url}`
                  : `本机测试环境（仅服务所在电脑可访问）：${project.test_env_url}`
              }
            >
              <Tag
                size="small"
                color={testHealthy ? 'green' : project.test_status === 'unhealthy' ? 'red' : project.test_status === 'starting' ? 'blue' : 'grey'}
                type={testHealthy ? 'solid' : 'light'}
                style={{ cursor: 'pointer' }}
                onClick={() => {
                  if (project.test_env_url) {
                    window.open(project.test_env_url, '_blank', 'noopener,noreferrer');
                  }
                }}
              >
                {project.preferred_agent_id ? '共享测试' : '本机测试'}·
                {testHealthy
                  ? '运行中 ↗'
                  : project.test_status === 'starting'
                    ? '启动中...'
                    : project.test_status === 'unhealthy'
                      ? '异常 ↗'
                      : '打开 ↗'}
              </Tag>
            </Tooltip>
          )}
        </Space>

        <Space wrap spacing={8}>
          {canManagePlanning && (
            <Button
              size="small"
              theme="solid"
              type="primary"
              icon={<IconBolt />}
              onClick={() => setWizardOpen(true)}
            >
              导入并拆解
            </Button>
          )}
          <Button
            size="small"
            theme="light"
            icon={<IconDesktop />}
            onClick={() => setWsModalOpen(true)}
          >
            我的工作区
          </Button>
          {project.test_env_url && (
            <Button
              size="small"
              theme="solid"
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
              theme="light"
              type={testHealthy ? 'tertiary' : 'warning'}
              icon={<IconPlay />}
              loading={testActionLoading}
              onClick={handleStartTestEnv}
            >
              {testHealthy ? '重启测试环境' : '启动测试环境'}
            </Button>
          )}
          <Button
            size="small"
            icon={<IconRefresh />}
            loading={loading}
            onClick={() => {
              loadProjects();
              setRefreshTick((n) => n + 1);
            }}
          >
            刷新
          </Button>
        </Space>
      </div>

      {/* P1 Pre-Flight 3-Item Environment Readiness Bar */}
      <ProjectReadinessBar
        project={project}
        onWorkspaceChanged={() => {
          loadProjects();
          setRefreshTick((n) => n + 1);
        }}
      />

      {/* P2 Single-Project Horizontal Workbench Tabs */}
      <Tabs
        type="button"
        activeKey={activeView}
        onChange={(k) => setActiveView(k as WorkbenchView)}
        tabBarStyle={{ marginBottom: 12 }}
      >
        {canBoard && (
          <TabPane
            itemKey="board"
            tab={
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <IconApps size="small" />
                需求看板
              </span>
            }
          >
            <DashboardPage key={`board-${project.id}-${refreshTick}`} embeddedProjectId={project.id} />
          </TabPane>
        )}

        {canPlanning && (
          <TabPane
            itemKey="planning"
            tab={
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <IconFile size="small" />
                全景文档与史诗
              </span>
            }
          >
            <PlanningPage key={`plan-${project.id}-${refreshTick}`} embeddedProjectId={project.id} />
          </TabPane>
        )}

        {canQA && (
          <TabPane
            itemKey="qa"
            tab={
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <IconTickCircle size="small" />
                质量与自测
              </span>
            }
          >
            <QACenterPage key={`qa-${project.id}-${refreshTick}`} embeddedProjectId={project.id} />
          </TabPane>
        )}

        {canTerm && (
          <TabPane
            itemKey="terminal"
            tab={
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <IconTerminal size="small" />
                实时终端
              </span>
            }
          >
            <WebTermPage key={`term-${project.id}`} embeddedProjectId={project.id} />
          </TabPane>
        )}

        <TabPane
          itemKey="overview"
          tab={
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <IconFolder size="small" />
              工作区与仓库
            </span>
          }
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <Card title="项目基础信息" bodyStyle={{ padding: '12px 16px' }}>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))',
                  gap: 12,
                  fontSize: 13,
                }}
              >
                <div>
                  <Typography.Text type="tertiary" size="small">项目简介</Typography.Text>
                  <div style={{ marginTop: 4 }}>{project.description || '暂无描述'}</div>
                </div>
                <div>
                  <Typography.Text type="tertiary" size="small">工程结构 & 源码模式</Typography.Text>
                  <div style={{ marginTop: 4 }}>
                    <Space wrap spacing={6}>
                      <Tag size="small" color={isMultiRepo ? 'violet' : 'blue'} type="light">
                        {isMultiRepo ? `多独立仓库 · ${project.repo_count || 0} 仓` : '单代码仓库'}
                      </Tag>
                      <Tag
                        size="small"
                        color={project.source_mode === 'remote_git' || !!project.git_url ? 'teal' : 'orange'}
                        type="light"
                      >
                        {project.source_mode === 'remote_git' || !!project.git_url ? '公用远端 Git 协同' : '仅本地目录开发'}
                      </Tag>
                    </Space>
                    {!isMultiRepo && project.git_url && (
                      <div style={{ marginTop: 4, wordBreak: 'break-all', fontSize: 12 }}>
                        <code>{project.git_url}</code>
                      </div>
                    )}
                  </div>
                </div>
                <div>
                  <Typography.Text type="tertiary" size="small">{isMultiRepo ? '测试环境地址' : '主干分支 / 测试地址'}</Typography.Text>
                  <div style={{ marginTop: 4 }}>
                    <Space wrap spacing={6}>
                      {!isMultiRepo && (
                        <Tag size="small" color="cyan" type="light">
                          <IconBranch size="small" style={{ marginRight: 3 }} />
                          {project.default_branch || 'main'}
                        </Tag>
                      )}
                      {project.test_env_url ? (
                        <a href={project.test_env_url} target="_blank" rel="noreferrer">
                          {project.test_env_url}
                        </a>
                      ) : (
                        <Typography.Text type="tertiary" size="small">未配置测试环境</Typography.Text>
                      )}
                    </Space>
                  </div>
                </div>
              </div>
            </Card>

            <Card title="我的本机工作区 & 团队映射" bodyStyle={{ padding: '14px 16px' }}>
              <ProjectWorkspacePanel
                projectId={project.id}
                projectName={project.name}
                onChanged={loadProjects}
              />
            </Card>

            {isMultiRepo && (
              <Card title={`多仓库代码工程清单 (${project.repo_count || 0})`} bodyStyle={{ padding: '14px 16px' }}>
                <ProjectReposTab project={project} onChanged={loadProjects} />
              </Card>
            )}
          </div>
        </TabPane>
      </Tabs>

      {/* Modals */}
      <ImportDecomposeWizardModal
        visible={wizardOpen}
        projects={projects}
        defaultProjectId={project.id}
        onClose={() => setWizardOpen(false)}
        onCompleted={() => {
          loadProjects();
          setRefreshTick((n) => n + 1);
          setActiveView('board');
        }}
      />

      <ProjectWorkspaceModal
        project={wsModalOpen ? project : null}
        onClose={() => setWsModalOpen(false)}
        onChanged={() => {
          loadProjects();
          setRefreshTick((n) => n + 1);
        }}
      />
    </div>
  );
};
