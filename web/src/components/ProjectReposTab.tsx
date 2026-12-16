import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Empty,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  TextArea,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconBranch,
  IconDelete,
  IconEdit,
  IconFile,
  IconFolder,
  IconPlay,
  IconPlus,
  IconRefresh,
  IconSearch,
} from '@douyinfe/semi-icons';
import { api, ProjectItem, ProjectRepo } from '../api/client';

const ROLE_META: Record<string, { label: string; color: 'purple' | 'blue' | 'cyan' | 'teal' | 'orange' }> = {
  gateway: { label: '网关 BFF', color: 'purple' },
  service: { label: '业务微服务', color: 'blue' },
  frontend: { label: '前端工程', color: 'cyan' },
  sdk: { label: '底座/SDK', color: 'teal' },
  infra: { label: '基础底座', color: 'orange' },
};

interface Props {
  project: ProjectItem;
  onChanged?: () => void;
  onInspectBaseline?: (repoId: number) => void;
}

export const ProjectReposTab: React.FC<Props> = ({ project, onChanged, onInspectBaseline }) => {
  const [repos, setRepos] = useState<ProjectRepo[]>([]);
  const [groupCounts, setGroupCounts] = useState<{ name: string; count: number }[]>([]);
  const [loading, setLoading] = useState(false);
  const [groupFilter, setGroupFilter] = useState<string>('all');
  const [keyword, setKeyword] = useState('');

  // Parent directory scanner
  const [scanDir, setScanDir] = useState(project.local_workdir || '');
  const [scanning, setScanning] = useState(false);
  const [scanned, setScanned] = useState<ProjectRepo[] | null>(null);
  const [selectedScanCodes, setSelectedScanCodes] = useState<string[]>([]);
  const [importing, setImporting] = useState(false);

  // Add/Edit Repo modal
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<ProjectRepo | null>(null);
  const [form, setForm] = useState({
    name: '',
    code: '',
    group_name: 'default',
    role_tag: 'service',
    git_url: '',
    default_branch: 'main',
    relative_path: '',
    local_workdir: '',
    tech_stack: 'Go',
    build_cmd: '',
    deploy_cmd: '',
    restart_cmd: '',
    coding_rules: '',
    enabled: true,
  });

  // Command exec result modal
  const [execResult, setExecResult] = useState<{
    repo_name: string;
    command: string;
    exit_code: number;
    output_log: string;
    duration_ms: number;
  } | null>(null);
  const [execBusyKey, setExecBusyKey] = useState('');

  useEffect(() => {
    setScanDir(project.local_workdir || '');
  }, [project.id, project.local_workdir]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.listProjectRepos(project.id);
      setRepos(res.items || []);
      setGroupCounts(res.group_counts || []);
    } finally {
      setLoading(false);
    }
  }, [project.id]);

  useEffect(() => {
    load();
  }, [load]);

  const filteredRepos = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return repos.filter((r) => {
      if (groupFilter !== 'all' && (r.group_name || 'default') !== groupFilter) return false;
      if (!kw) return true;
      return (
        r.name.toLowerCase().includes(kw) ||
        r.code.toLowerCase().includes(kw) ||
        (r.tech_stack || '').toLowerCase().includes(kw) ||
        (r.git_url || '').toLowerCase().includes(kw)
      );
    });
  }, [repos, groupFilter, keyword]);

  const handleScan = async () => {
    if (!scanDir.trim()) {
      Toast.warning('请填写要扫描的多仓库父目录路径（如 E:\\git\\rayall）');
      return;
    }
    setScanning(true);
    try {
      const res = await api.scanProjectParentRepos(project.id, {
        parent_dir: scanDir.trim(),
        preferred_agent_id: project.preferred_agent_id,
      });
      const items = res.items || [];
      setScanned(items);
      const newOnes = items.filter((i) => !i.already_imported).map((i) => i.code || i.name);
      setSelectedScanCodes(newOnes.length > 0 ? newOnes : items.map((i) => i.code || i.name));
      if (items.length === 0) {
        Toast.warning(res.message || '该目录下未发现包含 .git 的子仓库');
      } else {
        Toast.success(`扫描完成：共发现 ${items.length} 个独立 Git 仓库（节点 ${res.agent_id}）`);
      }
    } finally {
      setScanning(false);
    }
  };

  const handleBatchImport = async () => {
    if (!scanned || selectedScanCodes.length === 0) {
      Toast.warning('请至少勾选一个仓库');
      return;
    }
    const chosen = scanned.filter((it) => selectedScanCodes.includes(it.code || it.name));
    setImporting(true);
    try {
      const res = await api.batchImportProjectRepos(project.id, {
        parent_dir: scanDir.trim(),
        repos: chosen,
      });
      Toast.success(`批量导入成功：新增 ${res.created} 个、更新 ${res.updated} 个，当前共 ${res.total} 个仓库`);
      setScanned(null);
      load();
      onChanged?.();
    } finally {
      setImporting(false);
    }
  };

  const openCreate = () => {
    setEditing(null);
    setForm({
      name: '',
      code: '',
      group_name: 'default',
      role_tag: 'service',
      git_url: '',
      default_branch: 'main',
      relative_path: '',
      local_workdir: scanDir ? `${scanDir.replace(/[\\/]$/, '')}\\` : '',
      tech_stack: 'Go',
      build_cmd: '',
      deploy_cmd: '',
      restart_cmd: '',
      coding_rules: '',
      enabled: true,
    });
    setModalOpen(true);
  };

  const openEdit = (r: ProjectRepo) => {
    setEditing(r);
    setForm({
      name: r.name,
      code: r.code,
      group_name: r.group_name || 'default',
      role_tag: r.role_tag || 'service',
      git_url: r.git_url || '',
      default_branch: r.default_branch || 'main',
      relative_path: r.relative_path || '',
      local_workdir: r.local_workdir || '',
      tech_stack: r.tech_stack || '',
      build_cmd: r.build_cmd || '',
      deploy_cmd: r.deploy_cmd || '',
      restart_cmd: r.restart_cmd || '',
      coding_rules: r.coding_rules || '',
      enabled: r.enabled,
    });
    setModalOpen(true);
  };

  const handleSaveRepo = async () => {
    if (!form.name.trim() || (!form.local_workdir.trim() && !form.git_url.trim())) {
      Toast.warning('请填写仓库名称，并至少填写本地目录或 Git 远端地址');
      return;
    }
    if (editing) {
      await api.updateProjectRepo(project.id, editing.id, form);
      Toast.success(`仓库「${form.name}」配置已更新`);
    } else {
      await api.createProjectRepo(project.id, form);
      Toast.success(`已新增模块仓库「${form.name}」`);
    }
    setModalOpen(false);
    load();
    onChanged?.();
  };

  const handleExec = async (repo: ProjectRepo, action: 'build' | 'deploy' | 'restart') => {
    const key = `${repo.id}:${action}`;
    setExecBusyKey(key);
    try {
      const res = await api.execProjectRepoCmd(project.id, repo.id, { action });
      setExecResult(res);
      if (res.exit_code === 0) Toast.success(`${repo.name} ${action} 执行成功`);
      else Toast.warning(`${repo.name} ${action} 退出码 ${res.exit_code}`);
    } finally {
      setExecBusyKey('');
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14, paddingTop: 12 }}>
      <Banner
        type="info"
        fullMode={false}
        description="支持单项目纳管多个独立 Git 仓库（Multi-Repo 微服务集群）。录入需求时勾选涉及的 1~N 个仓库，AI 工作流自动同步切同名分支、注入各自 CLAUDE.md、按仓库交集真并行、并支持验收时多仓联动一键提交与合并。"
      />

      {/* Parent Directory One-Click Scanner */}
      <Card
        title={
          <Space spacing={6}>
            <IconFolder />
            <span>父目录一键扫描并批量导入子仓库</span>
          </Space>
        }
        bodyStyle={{ padding: 12 }}
      >
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          <Input
            style={{ flex: 1, minWidth: 260 }}
            placeholder="输入节点上的多仓库父目录（如 E:\git\rayall 或 /data/workspace）"
            value={scanDir}
            onChange={setScanDir}
          />
          <Button theme="solid" icon={<IconSearch />} loading={scanning} onClick={handleScan}>
            扫描节点子仓库
          </Button>
          <Button icon={<IconPlus />} onClick={openCreate}>
            手动添加单个仓库
          </Button>
        </div>

        {scanned && (
          <div style={{ marginTop: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <Space>
                <Tag color="green" type="solid">扫描发现 {scanned.length} 个 Git 仓库</Tag>
                <Typography.Text size="small" type="secondary">
                  已选 {selectedScanCodes.length} 个（支持增量更新已有仓库元数据）
                </Typography.Text>
              </Space>
              <Space>
                <Button
                  size="small"
                  theme="borderless"
                  onClick={() =>
                    setSelectedScanCodes(
                      selectedScanCodes.length === scanned.length ? [] : scanned.map((s) => s.code || s.name)
                    )
                  }
                >
                  {selectedScanCodes.length === scanned.length ? '取消全选' : '全选'}
                </Button>
                <Button size="small" onClick={() => setScanned(null)}>收起预览</Button>
                <Button
                  size="small"
                  theme="solid"
                  type="primary"
                  loading={importing}
                  disabled={selectedScanCodes.length === 0}
                  onClick={handleBatchImport}
                >
                  一键导入选中 ({selectedScanCodes.length})
                </Button>
              </Space>
            </div>

            <div style={{ maxHeight: 280, overflowY: 'auto', border: '1px solid var(--app-border)', borderRadius: 8 }}>
              <Table
                size="small"
                pagination={false}
                rowKey={(r) => r?.code || r?.name || ''}
                dataSource={scanned}
                columns={[
                  {
                    title: '',
                    width: 40,
                    render: (_, r) => {
                      const code = r.code || r.name;
                      return (
                        <Checkbox
                          checked={selectedScanCodes.includes(code)}
                          onChange={(e) => {
                            if (e.target.checked) setSelectedScanCodes((p) => Array.from(new Set([...p, code])));
                            else setSelectedScanCodes((p) => p.filter((x) => x !== code));
                          }}
                        />
                      );
                    },
                  },
                  {
                    title: '仓库 / 模块',
                    render: (_, r) => (
                      <Space spacing={5}>
                        <b>{r.name}</b>
                        {r.already_imported && <Tag size="small" color="grey">已纳管</Tag>}
                        {r.has_claude_md && <Tag size="small" color="green" type="light">CLAUDE.md</Tag>}
                      </Space>
                    ),
                  },
                  { title: '分组', dataIndex: 'group_name', width: 95, render: (v) => <Tag size="small" type="light">{v || 'default'}</Tag> },
                  {
                    title: '分支',
                    dataIndex: 'default_branch',
                    width: 85,
                    render: (v) => <Tag size="small" color={v === 'master' ? 'orange' : 'cyan'} type="light">{v}</Tag>,
                  },
                  { title: '技术栈', dataIndex: 'tech_stack', width: 105 },
                ]}
              />
            </div>
          </div>
        )}
      </Card>

      {/* Managed Repos Filter & Table */}
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <Space wrap spacing={6}>
          <Tag
            color={groupFilter === 'all' ? 'blue' : 'grey'}
            type={groupFilter === 'all' ? 'solid' : 'light'}
            style={{ cursor: 'pointer' }}
            onClick={() => setGroupFilter('all')}
          >
            全部 ({repos.length})
          </Tag>
          {groupCounts.map((g) => (
            <Tag
              key={g.name}
              color={groupFilter === g.name ? 'blue' : 'grey'}
              type={groupFilter === g.name ? 'solid' : 'light'}
              style={{ cursor: 'pointer' }}
              onClick={() => setGroupFilter(g.name)}
            >
              {g.name} ({g.count})
            </Tag>
          ))}
        </Space>
        <Space>
          <Input
            size="small"
            prefix={<IconSearch />}
            style={{ width: 190 }}
            placeholder="搜模块名/技术栈"
            showClear
            value={keyword}
            onChange={setKeyword}
          />
          <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading} />
        </Space>
      </div>

      {filteredRepos.length === 0 ? (
        <Empty description="尚未纳管子仓库，请在上方输入父目录一键扫描导入" />
      ) : (
        <Table
          size="small"
          rowKey="id"
          loading={loading}
          pagination={false}
          dataSource={filteredRepos}
          columns={[
            {
              title: '模块仓库',
              width: 185,
              render: (_, r) => {
                const rm = ROLE_META[r.role_tag] || ROLE_META.service;
                return (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                    <Space spacing={5}>
                      <b>{r.name}</b>
                      <Tag size="small" color={rm.color} type="light">{rm.label}</Tag>
                    </Space>
                    <Space spacing={4}>
                      {r.group_name && <Tag size="small" color="grey" type="light">{r.group_name}</Tag>}
                      {r.tech_stack && <Tag size="small" color="indigo" type="light">{r.tech_stack}</Tag>}
                      {r.has_claude_md && <Tag size="small" color="green" type="light">CLAUDE.md</Tag>}
                    </Space>
                  </div>
                );
              },
            },
            {
              title: '默认分支',
              dataIndex: 'default_branch',
              width: 90,
              render: (v) => (
                <Tag size="small" color={v === 'master' ? 'orange' : 'cyan'} type="light" prefixIcon={<IconBranch />}>
                  {v || 'main'}
                </Tag>
              ),
            },
            {
              title: '相对路径 / Git 地址',
              render: (_, r) => {
                const rel = r.relative_path || r.code || r.name;
                return (
                  <div style={{ fontSize: 11.5, fontFamily: 'ui-monospace, Consolas, monospace', maxWidth: 240 }}>
                    {rel && (
                      <Tooltip content={`多机相对路径：${rel}（与每位研发的父目录自动拼接）`}>
                        <div style={{ color: 'var(--semi-color-primary)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          ./{rel}
                        </div>
                      </Tooltip>
                    )}
                    <Tooltip content={r.local_workdir}>
                      <div style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{r.local_workdir}</div>
                    </Tooltip>
                    {r.git_url && (
                      <Tooltip content={r.git_url}>
                        <div style={{ color: 'var(--semi-color-text-2)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          {r.git_url}
                        </div>
                      </Tooltip>
                    )}
                  </div>
                );
              },
            },
            {
              title: '操作',
              width: 190,
              render: (_, r) => (
                <Space spacing={3} wrap>
                  {onInspectBaseline && (
                    <Tooltip content="查看该仓库 CLAUDE.md 与 Git Diff">
                      <Button size="small" theme="light" icon={<IconFile />} onClick={() => onInspectBaseline(r.id)}>
                        基准
                      </Button>
                    </Tooltip>
                  )}
                  {r.deploy_cmd && (
                    <Tooltip content={`执行部署：${r.deploy_cmd}`}>
                      <Button
                        size="small"
                        theme="light"
                        type="secondary"
                        icon={<IconPlay />}
                        loading={execBusyKey === `${r.id}:deploy`}
                        onClick={() => handleExec(r, 'deploy')}
                      >
                        部署
                      </Button>
                    </Tooltip>
                  )}
                  <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEdit(r)} />
                  <Popconfirm
                    title={`移出子仓库「${r.name}」？（仅从平台移除，不删除本地文件）`}
                    onConfirm={async () => {
                      await api.deleteProjectRepo(project.id, r.id);
                      Toast.success('已移出');
                      load();
                      onChanged?.();
                    }}
                  >
                    <Button size="small" type="danger" theme="borderless" icon={<IconDelete />} />
                  </Popconfirm>
                </Space>
              ),
            },
          ]}
        />
      )}

      {/* Create / Edit Repo Modal */}
      <Modal
        title={editing ? `编辑子仓库：${editing.name}` : '手动添加子仓库'}
        visible={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={handleSaveRepo}
        width={620}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>仓库名称 *</div>
              <Input value={form.name} onChange={(v) => setForm({ ...form, name: v })} placeholder="如 webapps" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>所属分组</div>
              <Input value={form.group_name} onChange={(v) => setForm({ ...form, group_name: v })} placeholder="如 rayone / opflow" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>模块角色</div>
              <Select
                style={{ width: '100%' }}
                value={form.role_tag}
                onChange={(v) => setForm({ ...form, role_tag: String(v) })}
                optionList={Object.entries(ROLE_META).map(([k, m]) => ({ value: k, label: m.label }))}
              />
            </div>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>本地绝对路径 *</div>
              <Input value={form.local_workdir} onChange={(v) => setForm({ ...form, local_workdir: v })} placeholder="E:\git\rayall\webapps" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>默认分支</div>
              <Input value={form.default_branch} onChange={(v) => setForm({ ...form, default_branch: v })} placeholder="main / master" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>技术栈</div>
              <Input value={form.tech_stack} onChange={(v) => setForm({ ...form, tech_stack: v })} placeholder="Go / Python / Java" />
            </div>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>相对路径（多机映射用，自动与研发父目录拼接）</div>
              <Input value={form.relative_path} onChange={(v) => setForm({ ...form, relative_path: v })} placeholder="留空自动提取，如 webapps 或 rayone/gateway" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>Git 远端地址</div>
              <Input value={form.git_url} onChange={(v) => setForm({ ...form, git_url: v })} placeholder="git@... 或 https://..." />
            </div>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>构建命令（可选，支持 {'{{workdir}}'}）</div>
              <Input value={form.build_cmd} onChange={(v) => setForm({ ...form, build_cmd: v })} placeholder="如 bash build.sh" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>部署 / 同步命令（可选）</div>
              <Input value={form.deploy_cmd} onChange={(v) => setForm({ ...form, deploy_cmd: v })} placeholder="如 python .tools/upload.py" />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>重启服务命令（可选）</div>
            <Input value={form.restart_cmd} onChange={(v) => setForm({ ...form, restart_cmd: v })} placeholder="如 python .tools/run.py" />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>模块专属规范补充（可选，与 CLAUDE.md 一同注入 AI）</div>
            <TextArea rows={2} value={form.coding_rules} onChange={(v) => setForm({ ...form, coding_rules: v })} />
          </div>
          <Space>
            <Switch checked={form.enabled} onChange={(v) => setForm({ ...form, enabled: v })} />
            <span style={{ fontSize: 12 }}>启用该仓库</span>
          </Space>
        </div>
      </Modal>

      <Modal
        title={execResult ? `仓库执行结果：${execResult.repo_name} (Exit ${execResult.exit_code})` : '执行结果'}
        visible={!!execResult}
        onCancel={() => setExecResult(null)}
        footer={null}
        width={720}
      >
        {execResult && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <div style={{ fontSize: 12, fontFamily: 'monospace', color: 'var(--semi-color-text-2)' }}>
              $ {execResult.command} · 耗时 {(execResult.duration_ms / 1000).toFixed(2)}s
            </div>
            <pre style={{ margin: 0, padding: 12, borderRadius: 8, background: '#11161d', color: '#e5e9f0', maxHeight: 380, overflow: 'auto', fontSize: 12, whiteSpace: 'pre-wrap' }}>
              {execResult.output_log || '（无输出）'}
            </pre>
          </div>
        )}
      </Modal>
    </div>
  );
};
