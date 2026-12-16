import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Empty,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconBranch,
  IconCloud,
  IconDelete,
  IconDesktop,
  IconFolder,
  IconRefresh,
  IconSave,
  IconSync,
} from '@douyinfe/semi-icons';
import {
  api,
  ProjectItem,
  ProjectWorkspacesResponse,
  ProjectWorkspaceSyncResult,
} from '../api/client';
import { formatDateTime } from '../constants/requirement';

function joinPreviewPath(base: string, rel: string): string {
  const b = base.trim().replace(/[\\/]+$/, '');
  const r = rel.trim().replace(/^[\\/]+|[\\/]+$/g, '');
  if (!b) return r;
  if (!r) return b;
  const isWin = b.includes('\\') || /^[A-Za-z]:/.test(b);
  const sep = isWin ? '\\' : '/';
  return `${b}${sep}${isWin ? r.replace(/\//g, '\\') : r.replace(/\\/g, '/')}`;
}

interface PanelProps {
  projectId: number;
  projectName?: string;
  onChanged?: () => void;
}

export const ProjectWorkspacePanel: React.FC<PanelProps> = ({ projectId, onChanged }) => {
  const [data, setData] = useState<ProjectWorkspacesResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [syncRes, setSyncRes] = useState<ProjectWorkspaceSyncResult | null>(null);

  const [agentId, setAgentId] = useState('');
  const [localWorkdir, setLocalWorkdir] = useState('');
  const [autoSyncGit, setAutoSyncGit] = useState(true);
  const [autoPushGit, setAutoPushGit] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.listProjectWorkspaces(projectId);
      setData(res);
      if (res.my_workspace) {
        setAgentId(res.my_workspace.agent_id || '');
        setLocalWorkdir(res.my_workspace.local_workdir || '');
        setAutoSyncGit(res.my_workspace.auto_sync_git !== false);
        setAutoPushGit(!!res.my_workspace.auto_push_git);
      } else {
        const myOnline = res.available_agents.find((a) => a.is_mine && a.online);
        const myFirst = res.available_agents.find((a) => a.is_mine);
        const defaultAllowed = res.default_agent_id && res.available_agents.some((a) => a.agent_id === res.default_agent_id)
          ? res.default_agent_id
          : '';
        const anyOnline = res.available_agents.find((a) => a.online);
        setAgentId(myOnline?.agent_id || myFirst?.agent_id || defaultAllowed || anyOnline?.agent_id || '');
        setLocalWorkdir(res.default_workdir || '');
        setAutoSyncGit(true);
        setAutoPushGit(!!res.git_url);
      }
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    setSyncRes(null);
    load();
  }, [load]);

  const isMulti = data?.repo_mode === 'multi' || (data?.repo_count || 0) > 0;
  const isRemoteGit =
    data?.source_mode === 'remote_git' ||
    (data?.source_mode !== 'local_only' &&
      (!!data?.git_url || (isMulti && (data?.repos || []).some((r) => !!r.git_url))));

  const handleSave = async () => {
    if (!agentId.trim()) {
      Toast.warning('请选择您的执行节点（Agent）');
      return;
    }
    if (!localWorkdir.trim()) {
      Toast.warning(isMulti ? '请填写您本机的多仓库父目录路径' : '请填写您本机的项目代码目录路径');
      return;
    }
    setSaving(true);
    try {
      await api.saveMyProjectWorkspace(projectId, {
        agent_id: agentId.trim(),
        local_workdir: localWorkdir.trim(),
        auto_sync_git: autoSyncGit,
        auto_push_git: autoPushGit,
      });
      Toast.success('个人工作区已保存，后续开发/Diff/提交将自动路由至您的本机节点');
      await load();
      onChanged?.();
    } finally {
      setSaving(false);
    }
  };

  const handleSync = async () => {
    if (!agentId.trim() || !localWorkdir.trim()) {
      Toast.warning('请先选择执行节点并填写本机代码目录');
      return;
    }
    setSyncing(true);
    setSyncRes(null);
    try {
      // Save binding first if not yet saved or changed so last_synced_at persists cleanly
      await api.saveMyProjectWorkspace(projectId, {
        agent_id: agentId.trim(),
        local_workdir: localWorkdir.trim(),
        auto_sync_git: autoSyncGit,
        auto_push_git: autoPushGit,
      });
      const res = await api.syncMyProjectWorkspace(projectId, {
        agent_id: agentId.trim(),
        local_workdir: localWorkdir.trim(),
        auto_pull: true,
      });
      setSyncRes(res);
      if (res.multi_repo && (res.failed_count || 0) > 0) {
        Toast.warning(res.message);
      } else {
        Toast.success(res.message || '远端代码已克隆 / 同步至本机目录');
      }
      await load();
      onChanged?.();
    } finally {
      setSyncing(false);
    }
  };

  const handleUnbind = async () => {
    await api.deleteMyProjectWorkspace(projectId);
    Toast.success('已解绑个人工作区，恢复使用项目默认节点与目录');
    setSyncRes(null);
    await load();
    onChanged?.();
  };

  if (loading && !data) {
    return (
      <div style={{ textAlign: 'center', padding: 48 }}>
        <Spin size="large" />
      </div>
    );
  }

  if (!data) {
    return <Empty description="无法加载工作区信息" />;
  }

  const selectedAgent = data.available_agents.find((a) => a.agent_id === agentId);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <Banner
        type="info"
        fullMode={false}
        description="多人分布式协作模式：项目配置维护全团队共享的远端 Git 地址与默认分支；每位研发人员只需在此绑定自己的本机执行节点（Agent）与本地代码目录，互不干扰且可真并行开发。"
      />

      {/* Shared Remote Git Truth */}
      <div
        style={{
          padding: '10px 14px',
          borderRadius: 8,
          background: 'var(--semi-color-fill-0)',
          border: '1px solid var(--semi-color-border)',
          display: 'flex',
          flexDirection: 'column',
          gap: 6,
          fontSize: 12.5,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
          <Space spacing={6} wrap>
            {isRemoteGit ? <IconCloud /> : <IconFolder />}
            <b>项目源码定义（全项目公共）</b>
            <Tag size="small" color={isMulti ? 'indigo' : 'blue'} type="light">
              {isMulti ? `多独立仓库 · ${data.repo_count} 仓` : '单代码仓库'}
            </Tag>
            <Tag size="small" color={isRemoteGit ? 'teal' : 'orange'} type="light">
              {isRemoteGit ? '公用远端 Git 协同' : '仅本地目录开发'}
            </Tag>
            {!isMulti && (
              <Tag size="small" color="cyan" type="light" prefixIcon={<IconBranch />}>
                {data.default_branch || 'main'}
              </Tag>
            )}
          </Space>
          <Button size="small" theme="borderless" icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新状态
          </Button>
        </div>
        {isRemoteGit ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', color: 'var(--semi-color-text-1)' }}>
            <span style={{ color: 'var(--semi-color-text-2)' }}>远端 Git：</span>
            {data.git_url ? (
              <Typography.Text copyable style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12 }}>
                {data.git_url}
              </Typography.Text>
            ) : isMulti ? (
              <Typography.Text type="secondary" size="small">
                各子仓库独立维护远端 Git 地址（共 {data.repo_count} 个子仓，支持一键批量克隆/同步）
              </Typography.Text>
            ) : (
              <Typography.Text type="warning" size="small">
                尚未填写远端 Git 地址（请在「编辑项目」中补充）
              </Typography.Text>
            )}
          </div>
        ) : (
          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
            当前项目为「仅本地目录开发」模式，未托管远端 Git
            {data.default_workdir ? (
              <>
                {' '}· 项目默认目录：<span style={{ fontFamily: 'ui-monospace, Consolas, monospace' }}>{data.default_workdir}</span>
              </>
            ) : null}
            （后续如需团队跨机协作，管理员可在「编辑项目」切换为公用远端 Git）
          </div>
        )}
      </div>

      {/* My Personal Workspace Form */}
      <Card
        title={
          <Space spacing={6}>
            <IconDesktop />
            <span>我的本机工作区绑定</span>
            {data.my_workspace ? (
              <Tag size="small" color="green" type="light">
                已绑定
              </Tag>
            ) : (
              <Tag size="small" color="grey" type="light">
                未绑定（当前走项目默认配置）
              </Tag>
            )}
          </Space>
        }
        bodyStyle={{ padding: 14 }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.35fr', gap: 12 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>我的执行节点（Agent） *</div>
              <Select
                style={{ width: '100%' }}
                filter
                placeholder={
                  data.available_agents.length > 0
                    ? '选择您名下的执行节点（仅展示本人终端）'
                    : '您名下暂无接入节点，请先在「执行节点」上线终端'
                }
                value={agentId || undefined}
                onChange={(v) => setAgentId(String(v || ''))}
                optionList={data.available_agents.map((a) => ({
                  value: a.agent_id,
                  label: `${a.name}${a.is_mine ? ' [我的节点]' : a.owner_nickname ? ` [${a.owner_nickname}]` : ''} · ${a.online ? '在线' : '离线'}${a.os ? ` (${a.os})` : ''}`,
                }))}
              />
              {data.available_agents.length === 0 && (
                <div style={{ fontSize: 11.5, color: 'var(--semi-color-warning)', marginTop: 4 }}>
                  您名下尚未接入执行节点（不可选择他人节点），请前往「我的执行节点」下载客户端并使用本人对接码上线
                </div>
              )}
              {selectedAgent && !selectedAgent.online && (
                <div style={{ fontSize: 11.5, color: 'var(--semi-color-danger)', marginTop: 4 }}>
                  该节点当前离线，请先在您的开发机启动 aidev-agent 客户端
                </div>
              )}
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>
                {isMulti ? '我的本机多仓库总父目录 *' : '我的本机代码仓库目录 *'}
              </div>
              <Input
                prefix={<IconFolder />}
                value={localWorkdir}
                onChange={setLocalWorkdir}
                placeholder={
                  isMulti
                    ? '如：E:\\git\\rayall 或 /Users/me/code/rayall'
                    : '如：E:\\git\\smart-cs 或 /Users/me/code/smart-cs'
                }
              />
            </div>
          </div>

          {isMulti && data.repos.length > 0 && localWorkdir.trim() && (
            <div
              style={{
                padding: '8px 10px',
                borderRadius: 6,
                background: 'var(--semi-color-fill-0)',
                fontSize: 11.5,
                color: 'var(--semi-color-text-2)',
              }}
            >
              <div style={{ marginBottom: 4, fontWeight: 500, color: 'var(--semi-color-text-1)' }}>
                多仓库相对路径自动映射预览（按父目录 + 子仓相对路径解析，无需逐仓重填）：
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 2, fontFamily: 'ui-monospace, Consolas, monospace' }}>
                {data.repos.slice(0, 4).map((rp) => (
                  <div key={rp.id}>
                    • {rp.name} → {joinPreviewPath(localWorkdir, rp.relative_path || rp.code || rp.name)}
                  </div>
                ))}
                {data.repos.length > 4 && <div>... 共 {data.repos.length} 个启用子仓库</div>}
              </div>
            </div>
          )}

          {isRemoteGit && (
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 18, paddingTop: 2 }}>
              <Space spacing={8}>
                <Switch checked={autoSyncGit} onChange={setAutoSyncGit} size="small" />
                <Tooltip content="每次启动工作流建分支/Worktree 前，自动 git fetch origin 并基于 origin/默认分支 切出需求分支，避免基于旧代码开发">
                  <span style={{ fontSize: 12.5 }}>开工前自动拉取远端最新基线 (git fetch)</span>
                </Tooltip>
              </Space>
              <Space spacing={8}>
                <Switch checked={autoPushGit} onChange={setAutoPushGit} size="small" />
                <Tooltip content="开发验收合并回默认分支后自动 git push origin，确保其他同事与公共测试环境立刻同步到最新代码">
                  <span style={{ fontSize: 12.5 }}>交付合并后自动推送远端 (git push)</span>
                </Tooltip>
              </Space>
            </div>
          )}

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8, paddingTop: 4 }}>
            <Space wrap>
              <Button theme="solid" icon={<IconSave />} loading={saving} onClick={handleSave}>
                保存我的工作区
              </Button>
              {isRemoteGit && (
                <Tooltip
                  content={
                    selectedAgent && !selectedAgent.online
                      ? '所选节点当前离线，无法执行远程克隆/同步'
                      : '目录不存在时自动 git clone 远端代码；已存在时自动 git fetch 并安全快进拉取默认分支'
                  }
                >
                  <Button
                    theme="light"
                    type="secondary"
                    icon={<IconSync />}
                    loading={syncing}
                    disabled={!agentId || !localWorkdir.trim() || (selectedAgent ? !selectedAgent.online : false)}
                    onClick={handleSync}
                  >
                    {isMulti ? '一键克隆 / 同步全部子仓' : '一键克隆 / 同步远端代码'}
                  </Button>
                </Tooltip>
              )}
            </Space>
            {data.my_workspace && (
              <Popconfirm
                title="确认解绑个人工作区？"
                content="解绑后不删除任何本地文件，仅恢复使用项目默认节点与目录。"
                onConfirm={handleUnbind}
              >
                <Button size="small" type="danger" theme="borderless" icon={<IconDelete />}>
                  解绑恢复默认
                </Button>
              </Popconfirm>
            )}
          </div>

          {data.my_workspace?.last_sync_msg && !syncRes && (
            <Typography.Text type="tertiary" size="small">
              最近同步（{data.my_workspace.last_synced_at ? formatDateTime(data.my_workspace.last_synced_at) : '-'}）：
              {data.my_workspace.last_sync_msg}
            </Typography.Text>
          )}

          {syncRes && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <Banner
                type={syncRes.multi_repo && (syncRes.failed_count || 0) > 0 ? 'warning' : 'success'}
                fullMode={false}
                description={syncRes.message}
              />
              {syncRes.multi_repo && syncRes.results && syncRes.results.length > 0 && (
                <div style={{ maxHeight: 200, overflowY: 'auto', border: '1px solid var(--semi-color-border)', borderRadius: 6 }}>
                  <Table
                    size="small"
                    pagination={false}
                    rowKey="repo_id"
                    dataSource={syncRes.results}
                    columns={[
                      { title: '仓库', dataIndex: 'repo_name', width: 140 },
                      {
                        title: '状态',
                        width: 85,
                        render: (_, r) =>
                          r.error ? (
                            <Tag size="small" color="red">失败</Tag>
                          ) : r.cloned ? (
                            <Tag size="small" color="green">已克隆</Tag>
                          ) : (
                            <Tag size="small" color="blue">已同步</Tag>
                          ),
                      },
                      {
                        title: '详情',
                        render: (_, r) => (
                          <span style={{ fontSize: 12, color: r.error ? 'var(--semi-color-danger)' : 'var(--semi-color-text-1)' }}>
                            {r.error || r.message}
                          </span>
                        ),
                      },
                    ]}
                  />
                </div>
              )}
            </div>
          )}
        </div>
      </Card>

      {/* Team Workspaces Overview */}
      <div>
        <div style={{ fontSize: 12.5, fontWeight: 600, marginBottom: 8 }}>
          团队成员本机工作区一览（共 {data.workspaces.length} 人已绑定）
        </div>
        {data.workspaces.length === 0 ? (
          <Empty description="暂无成员绑定个人工作区（当前所有成员默认共用项目配置的节点与目录）" />
        ) : (
          <Table
            size="small"
            rowKey="user_id"
            pagination={false}
            dataSource={data.workspaces}
            columns={[
              {
                title: '成员',
                width: 130,
                render: (_, w) => (
                  <Space spacing={4}>
                    <b>{w.nickname || w.username}</b>
                    {w.is_mine && (
                      <Tag size="small" color="blue" type="light">
                        我
                      </Tag>
                    )}
                  </Space>
                ),
              },
              {
                title: '执行节点',
                width: 170,
                render: (_, w) => (
                  <Tag size="small" color={w.agent_online ? 'green' : 'red'} type="light">
                    {w.agent_name} ({w.agent_online ? '在线' : '离线'})
                  </Tag>
                ),
              },
              {
                title: '本机代码目录',
                render: (_, w) => (
                  <Tooltip content={w.local_workdir}>
                    <span style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12 }}>
                      {w.local_workdir}
                    </span>
                  </Tooltip>
                ),
              },
              {
                title: 'Git 策略',
                width: 140,
                render: (_, w) => (
                  <Space spacing={4} wrap>
                    {w.auto_sync_git && (
                      <Tag size="small" color="cyan" type="light">
                        自动拉取
                      </Tag>
                    )}
                    {w.auto_push_git && (
                      <Tag size="small" color="purple" type="light">
                        自动推送
                      </Tag>
                    )}
                    {!w.auto_sync_git && !w.auto_push_git && (
                      <Tag size="small" color="grey" type="light">
                        手动同步
                      </Tag>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        )}
      </div>
    </div>
  );
};

interface ModalProps {
  project: ProjectItem | null;
  onClose: () => void;
  onChanged?: () => void;
}

export const ProjectWorkspaceModal: React.FC<ModalProps> = ({ project, onClose, onChanged }) => (
  <Modal
    title={project ? `本机工作区与远端同步：${project.name}` : '本机工作区'}
    visible={!!project}
    onCancel={onClose}
    footer={null}
    width={780}
    bodyStyle={{ maxHeight: '78vh', overflowY: 'auto' }}
  >
    {project && <ProjectWorkspacePanel projectId={project.id} projectName={project.name} onChanged={onChanged} />}
  </Modal>
);
