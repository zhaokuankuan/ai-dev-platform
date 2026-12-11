import React, { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Checkbox,
  Input,
  Modal,
  Select,
  SideSheet,
  Space,
  Switch,
  TabPane,
  Table,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconDelete, IconEdit, IconPlay, IconPlus, IconRefresh, IconSetting, IconStop, IconUserGroup } from '@douyinfe/semi-icons';
import {
  api,
  FeatureCategory,
  FuncArea,
  PermissionNode,
  ProjectItem,
  ProjectMemberView,
  ProjectStackTemplate,
} from '../api/client';
import { v1Api, WorkflowItem } from '../api/v1';
import { formatDateTime } from '../constants/requirement';
import { ProjectEnvironmentsPanel } from '../components/ProjectEnvironmentsPanel';

const TEST_STATUS_META: Record<string, { label: string; color: 'green' | 'blue' | 'red' | 'grey' }> = {
  healthy: { label: '测试环境运行中', color: 'green' },
  starting: { label: '测试环境启动中', color: 'blue' },
  unhealthy: { label: '测试环境异常', color: 'red' },
  stopped: { label: '测试环境已停止', color: 'grey' },
};

export const ProjectsPage: React.FC = () => {
  const [items, setItems] = useState<ProjectItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [keyword, setKeyword] = useState('');

  // Project create/edit modal
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ProjectItem | null>(null);
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  const [desc, setDesc] = useState('');
  const [gitUrl, setGitUrl] = useState('');
  const [branch, setBranch] = useState('main');
  const [workdir, setWorkdir] = useState('');
  const [enableRelease, setEnableRelease] = useState(true);
  const [skipReview, setSkipReview] = useState(false);
  const [autoWorkflow, setAutoWorkflow] = useState(false);
  const [autoStartDev, setAutoStartDev] = useState(false);
  const [autoDeployTest, setAutoDeployTest] = useState(false);
  const [autoSmokeTest, setAutoSmokeTest] = useState(false);
  const [testStartCmd, setTestStartCmd] = useState('');
  const [testStopCmd, setTestStopCmd] = useState('');
  const [testEnvUrl, setTestEnvUrl] = useState('');
  const [testHealthUrl, setTestHealthUrl] = useState('');
  const [testSessionName, setTestSessionName] = useState('');
  const [gitBranchIsolate, setGitBranchIsolate] = useState(false);
  const [concurrencyMode, setConcurrencyMode] = useState('serial');
  const [techStack, setTechStack] = useState('custom');
  const [codingRules, setCodingRules] = useState('');
  const [defaultWorkflowId, setDefaultWorkflowId] = useState<number>(0);
  const [deployingId, setDeployingId] = useState<number | null>(null);
  const [templates, setTemplates] = useState<ProjectStackTemplate[]>([]);
  const [workflows, setWorkflows] = useState<WorkflowItem[]>([]);

  // Project config & members drawer
  const [manageProj, setManageProj] = useState<ProjectItem | null>(null);
  const [members, setMembers] = useState<ProjectMemberView[]>([]);
  const [candidates, setCandidates] = useState<{ id: number; username: string; nickname: string }[]>([]);
  const [projectRoles, setProjectRoles] = useState<{ id: number; name: string }[]>([]);
  const [permTree, setPermTree] = useState<PermissionNode[]>([]);
  const [addUserIds, setAddUserIds] = useState<number[]>([]);
  const [addRoleId, setAddRoleId] = useState<number>(0);

  const [featureCats, setFeatureCats] = useState<FeatureCategory[]>([]);
  const [funcAreas, setFuncAreas] = useState<FuncArea[]>([]);
  const [newFcName, setNewFcName] = useState('');
  const [newFcReviewers, setNewFcReviewers] = useState<number[]>([]);
  const [newFaName, setNewFaName] = useState('');

  // Extra perms modal
  const [extraTarget, setExtraTarget] = useState<ProjectMemberView | null>(null);
  const [extraSelected, setExtraSelected] = useState<string[]>([]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.listProjects({ keyword: keyword.trim() || undefined });
      setItems(res.items);
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, [keyword]);

  useEffect(() => {
    load();
    api.projectTemplates().then((r) => setTemplates(r.items || [])).catch(() => {});
    v1Api.listWorkflows().then((r) => setWorkflows(r.items || [])).catch(() => {});
  }, [load]);

  const applyTemplate = (key: string) => {
    setTechStack(key);
    const tpl = templates.find((t) => t.key === key);
    if (!tpl) return;
    const wd = workdir.trim();
    const fill = (s: string) => (wd ? s.replace(/\{\{workdir\}\}/g, wd) : s);
    setTestStartCmd(fill(tpl.test_start_cmd));
    setTestStopCmd(fill(tpl.test_stop_cmd));
    setTestEnvUrl(tpl.test_env_url);
    setTestHealthUrl(tpl.test_health_url);
    setConcurrencyMode(tpl.concurrency_mode || 'serial');
    setCodingRules(tpl.coding_rules);
    setAutoDeployTest(true);
    Toast.success(`已一键套用「${tpl.name}」配置模板`);
  };

  const openCreate = () => {
    setEditing(null);
    setName('');
    setCode('');
    setDesc('');
    setGitUrl('');
    setBranch('main');
    setWorkdir('');
    setEnableRelease(true);
    setSkipReview(false);
    setAutoWorkflow(false);
    setAutoStartDev(false);
    setAutoDeployTest(false);
    setAutoSmokeTest(false);
    setTestStartCmd('');
    setTestStopCmd('');
    setTestEnvUrl('');
    setTestHealthUrl('');
    setTestSessionName('');
    setGitBranchIsolate(false);
    setConcurrencyMode('serial');
    setTechStack('custom');
    setCodingRules('');
    setDefaultWorkflowId(0);
    setFormOpen(true);
  };

  const openEdit = (p: ProjectItem) => {
    setEditing(p);
    setName(p.name);
    setCode(p.code);
    setDesc(p.description);
    setGitUrl(p.git_url);
    setBranch(p.default_branch || 'main');
    setWorkdir(p.local_workdir || '');
    setEnableRelease(p.enable_release_stage);
    setSkipReview(p.skip_review);
    setAutoWorkflow(p.auto_workflow);
    setAutoStartDev(!!p.auto_start_dev);
    setAutoDeployTest(!!p.auto_deploy_test);
    setAutoSmokeTest(!!p.auto_smoke_test);
    setTestStartCmd(p.test_start_cmd || '');
    setTestStopCmd(p.test_stop_cmd || '');
    setTestEnvUrl(p.test_env_url || '');
    setTestHealthUrl(p.test_health_url || '');
    setTestSessionName(p.test_session_name || '');
    setGitBranchIsolate(!!p.git_branch_isolate);
    setConcurrencyMode(p.concurrency_mode || 'serial');
    setTechStack(p.tech_stack || 'custom');
    setCodingRules(p.coding_rules || '');
    setDefaultWorkflowId(p.default_workflow_id || 0);
    setFormOpen(true);
  };

  const handleSaveProject = async () => {
    if (!name.trim()) {
      Toast.warning('请填写项目名称');
      return;
    }
    const payload = {
      name: name.trim(),
      code: code.trim(),
      description: desc.trim(),
      git_url: gitUrl.trim(),
      default_branch: branch.trim() || 'main',
      local_workdir: workdir.trim(),
      enable_release_stage: enableRelease,
      skip_review: skipReview,
      auto_workflow: autoWorkflow,
      auto_start_dev: autoStartDev,
      auto_deploy_test: autoDeployTest,
      auto_smoke_test: autoSmokeTest,
      test_start_cmd: testStartCmd.trim(),
      test_stop_cmd: testStopCmd.trim(),
      test_env_url: testEnvUrl.trim(),
      test_health_url: testHealthUrl.trim(),
      test_session_name: testSessionName.trim(),
      git_branch_isolate: gitBranchIsolate,
      concurrency_mode: concurrencyMode,
      tech_stack: techStack,
      coding_rules: codingRules.trim(),
      default_workflow_id: defaultWorkflowId,
    };
    if (editing) {
      await api.updateProject(editing.id, payload);
      Toast.success('项目配置已保存');
    } else {
      await api.createProject(payload);
      Toast.success('项目已创建');
    }
    setFormOpen(false);
    load();
  };

  const loadManageData = useCallback(async (pid: number) => {
    const [mems, roles, tree, fcs, fas] = await Promise.all([
      api.listMembers(pid),
      api.roleOptions(2),
      api.permissionTree(),
      api.listFeatureCategories(pid),
      api.listFuncAreas(pid),
    ]);
    setMembers(mems);
    setProjectRoles(roles);
    setPermTree(tree);
    setFeatureCats(fcs);
    setFuncAreas(fas);
    api.assignableUsers(pid).then(setCandidates).catch(() => setCandidates([]));
  }, []);

  const openManage = (p: ProjectItem) => {
    setManageProj(p);
    loadManageData(p.id);
  };

  const projectScopedLeaves = permTree.flatMap((g) => (g.children || []).filter((c) => c.scope === 2));

  return (
    <div>
      <div className="page-toolbar">
        <Space>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            项目管理
          </Typography.Title>
          <Input
            style={{ width: 220 }}
            placeholder="搜索项目名/标识"
            showClear
            value={keyword}
            onChange={setKeyword}
            onEnterPress={load}
          />
        </Space>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          <Button theme="solid" icon={<IconPlus />} onClick={openCreate}>
            新建项目
          </Button>
        </Space>
      </div>

      <Table
        loading={loading}
        rowKey="id"
        dataSource={items}
        pagination={false}
        columns={[
          { title: 'ID', dataIndex: 'id', width: 65, render: (v) => `#${v}` },
          {
            title: '项目名称',
            dataIndex: 'name',
            render: (t, r) => (
              <div>
                <Space>
                  <b>{t}</b>
                  {r.code && <Tag size="small" type="light">{r.code}</Tag>}
                  <Tag size="small" color={r.status === 1 ? 'green' : 'grey'}>
                    {r.status === 1 ? '进行中' : '已归档'}
                  </Tag>
                </Space>
                {r.description && (
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 2 }}>{r.description}</div>
                )}
              </div>
            ),
          },
          {
            title: '代码仓库 / 分支',
            render: (_, r) => (
              <div style={{ fontSize: 12 }}>
                <div>{r.git_url || r.local_workdir || '未配置'}</div>
                <Typography.Text type="tertiary" size="small">默认分支：{r.default_branch}</Typography.Text>
              </div>
            ),
          },
          {
            title: '流程开关',
            width: 210,
            render: (_, r) => (
              <Space wrap spacing={4}>
                {r.enable_release_stage && <Tag size="small" color="purple">待上线环节</Tag>}
                {r.skip_review && <Tag size="small" color="orange">需求免审</Tag>}
                {r.auto_workflow && <Tag size="small" color="cyan">自动工作流</Tag>}
                {r.auto_start_dev && <Tag size="small" color="green">自动进开发</Tag>}
                {r.auto_deploy_test && <Tag size="small" color="teal">自动启测试环境</Tag>}
                {r.auto_smoke_test && <Tag size="small" color="lime">自动冒烟门禁</Tag>}
                {r.concurrency_mode === 'worktree' ? (
                  <Tag size="small" color="indigo">Worktree并行</Tag>
                ) : (
                  <Tag size="small" color="grey">串行排队</Tag>
                )}
                {r.test_status && TEST_STATUS_META[r.test_status] && (
                  <Tag size="small" color={TEST_STATUS_META[r.test_status].color} type="solid">
                    {TEST_STATUS_META[r.test_status].label}
                  </Tag>
                )}
              </Space>
            ),
          },
          {
            title: '成员 / 需求',
            width: 120,
            render: (_, r) => `${r.member_count || 0} 人 / ${r.req_count || 0} 条`,
          },
          { title: '创建时间', dataIndex: 'created_at', width: 145, render: (v) => formatDateTime(v) },
          {
            title: '操作',
            width: 310,
            render: (_, r) => (
              <Space spacing={4} wrap>
                {r.test_start_cmd && (
                  <Button
                    size="small"
                    icon={<IconPlay />}
                    type="secondary"
                    theme="light"
                    loading={deployingId === r.id}
                    onClick={async () => {
                      setDeployingId(r.id);
                      try {
                        const res = await api.deployTestEnv(r.id);
                        Toast.success(`已触发测试环境启动（会话 ${res.session_name}），正在自动健康探测`);
                        load();
                      } finally {
                        setDeployingId(null);
                      }
                    }}
                  >
                    启测试
                  </Button>
                )}
                {r.test_stop_cmd && (
                  <Button
                    size="small"
                    icon={<IconStop />}
                    type="warning"
                    theme="borderless"
                    onClick={async () => {
                      await api.stopTestEnv(r.id);
                      Toast.success('已发送停止测试环境命令');
                      load();
                    }}
                  >
                    停测试
                  </Button>
                )}
                <Button size="small" icon={<IconUserGroup />} theme="light" onClick={() => openManage(r)}>
                  治理与发布
                </Button>
                <Button size="small" icon={<IconEdit />} theme="borderless" onClick={() => openEdit(r)}>
                  编辑
                </Button>
                {r.status === 1 ? (
                  <Button
                    size="small"
                    type="warning"
                    theme="borderless"
                    onClick={async () => {
                      await api.archiveProject(r.id);
                      Toast.success('项目已归档');
                      load();
                    }}
                  >
                    归档
                  </Button>
                ) : (
                  <Button
                    size="small"
                    theme="borderless"
                    onClick={async () => {
                      await api.unarchiveProject(r.id);
                      Toast.success('已恢复为进行中');
                      load();
                    }}
                  >
                    恢复
                  </Button>
                )}
              </Space>
            ),
          },
        ]}
      />

      {/* Create / Edit Project Modal */}
      <Modal
        title={editing ? `编辑项目「${editing.name}」` : '新建项目'}
        visible={formOpen}
        onCancel={() => setFormOpen(false)}
        onOk={handleSaveProject}
        width={700}
        bodyStyle={{ maxHeight: '72vh', overflowY: 'auto' }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {templates.length > 0 && (
            <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-primary-light-default)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
              <span style={{ fontSize: 12, fontWeight: 600 }}>技术栈一键初始化模板（自动填充测试启停脚本、健康检查与开发规范）</span>
              <Select
                size="small"
                style={{ width: 280 }}
                placeholder="选择技术栈模板一键套用"
                value={techStack !== 'custom' ? techStack : undefined}
                onChange={(v) => applyTemplate(String(v))}
                optionList={templates.map((t) => ({ value: t.key, label: t.name }))}
              />
            </div>
          )}
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>项目名称 *</div>
              <Input value={name} onChange={setName} placeholder="如：智能客服中台" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>项目标识（英文）</div>
              <Input value={code} onChange={setCode} placeholder="如：smart-cs" />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>项目描述</div>
            <TextArea rows={2} value={desc} onChange={setDesc} />
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>Git 仓库地址（支持 GitLab/GitHub/Gitee）</div>
              <Input value={gitUrl} onChange={setGitUrl} placeholder="https://git.example.com/group/repo.git" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>默认分支</div>
              <Input value={branch} onChange={setBranch} placeholder="main" />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>节点默认代码目录（可选）</div>
            <Input value={workdir} onChange={setWorkdir} placeholder="如：/data/projects/smart-cs 或 D:\repos\smart-cs" />
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 16, paddingTop: 6 }}>
            <Space>
              <Switch checked={enableRelease} onChange={setEnableRelease} />
              <span>启用「待上线」流程环节</span>
            </Space>
            <Space>
              <Switch checked={skipReview} onChange={setSkipReview} />
              <span>需求免审直通开发待审</span>
            </Space>
            <Space>
              <Switch checked={autoWorkflow} onChange={setAutoWorkflow} />
              <span>进入开发自动触发工作流</span>
            </Space>
            <Space>
              <Switch checked={autoStartDev} onChange={setAutoStartDev} />
              <span>开发待审自动进入开发</span>
            </Space>
            <Space>
              <Switch checked={autoDeployTest} onChange={setAutoDeployTest} />
              <span>开发完成自动启动/重启测试环境</span>
            </Space>
            <Space>
              <Switch checked={autoSmokeTest} onChange={setAutoSmokeTest} />
              <span>测试环境就绪自动执行冒烟回归</span>
            </Space>
            <Space>
              <Switch checked={gitBranchIsolate} onChange={setGitBranchIsolate} />
              <span>开工自动切需求分支 (feat/req-ID)</span>
            </Space>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>同项目并发防冲突策略</div>
              <Select
                style={{ width: '100%' }}
                value={concurrencyMode}
                onChange={(v) => setConcurrencyMode(String(v))}
                optionList={[
                  { value: 'serial', label: '串行排队（推荐，防多需求互相覆盖）' },
                  { value: 'worktree', label: 'Git Worktree 隔离并行' },
                  { value: 'parallel', label: '自由并行（不排队）' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>项目专属默认工作流（可选）</div>
              <Select
                style={{ width: '100%' }}
                value={defaultWorkflowId}
                onChange={(v) => setDefaultWorkflowId(Number(v) || 0)}
                optionList={[
                  { value: 0, label: '使用全局默认工作流' },
                  ...workflows.map((w) => ({ value: w.id, label: `#${w.id} ${w.name} (${w.model_name || '默认'})` })),
                ]}
              />
            </div>
          </div>
          <div
            style={{
              marginTop: 4,
              padding: 12,
              borderRadius: 8,
              background: 'var(--semi-color-fill-0)',
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div style={{ fontSize: 12, fontWeight: 600 }}>测试环境自动启动与健康探测配置</div>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 10 }}>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境访问地址</div>
                <Input value={testEnvUrl} onChange={setTestEnvUrl} placeholder="http://127.0.0.1:9000/login" />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>健康探测 URL（留空同访问地址）</div>
                <Input value={testHealthUrl} onChange={setTestHealthUrl} placeholder="http://127.0.0.1:9000/login" />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>测试终端会话名（可选）</div>
                <Input value={testSessionName} onChange={setTestSessionName} placeholder="ai-im-test" />
              </div>
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境启动/重启命令（支持 {'{{workdir}}'} 变量，建议后台启动）</div>
              <TextArea rows={2} value={testStartCmd} onChange={setTestStartCmd} placeholder="chcp 65001 >nul && powershell ..." />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境停止命令（可选）</div>
              <TextArea rows={2} value={testStopCmd} onChange={setTestStopCmd} placeholder="chcp 65001 >nul && powershell ..." />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>项目级开发规范 / 架构约束（自动注入到每次 AI 工作流 Prompt）</div>
            <TextArea
              rows={3}
              value={codingRules}
              onChange={setCodingRules}
              placeholder="如：使用 Python 标准库 + SQLite；每次改动必须补充 unittest；端口固定 9000；完成后调用 submit_test_report"
            />
          </div>
        </div>
      </Modal>

      {/* Project Members, Roles, Feature Categories & Func Areas Drawer */}
      <SideSheet
        title={manageProj ? `项目治理：${manageProj.name}` : '项目治理'}
        visible={!!manageProj}
        onCancel={() => setManageProj(null)}
        width={760}
      >
        {manageProj && (
          <Tabs type="line">
            <TabPane tab={`成员与双层权限 (${members.length})`} itemKey="members">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div style={{ display: 'flex', gap: 8 }}>
                  <Select
                    multiple
                    filter
                    style={{ flex: 1 }}
                    placeholder="选择要加入项目的成员"
                    value={addUserIds}
                    onChange={(v) => setAddUserIds(v as number[])}
                    optionList={candidates.map((u) => ({ value: u.id, label: `${u.nickname} (${u.username})` }))}
                  />
                  <Select
                    style={{ width: 150 }}
                    value={addRoleId}
                    onChange={(v) => setAddRoleId(Number(v))}
                    optionList={[
                      { value: 0, label: '沿用全局角色' },
                      ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                    ]}
                  />
                  <Button
                    theme="solid"
                    disabled={addUserIds.length === 0}
                    onClick={async () => {
                      await api.addMembers(manageProj.id, addUserIds, addRoleId);
                      Toast.success('成员已添加');
                      setAddUserIds([]);
                      loadManageData(manageProj.id);
                      load();
                    }}
                  >
                    添加成员
                  </Button>
                </div>

                <Table
                  size="small"
                  rowKey="user_id"
                  pagination={false}
                  dataSource={members}
                  columns={[
                    { title: '成员', render: (_, m) => <b>{m.nickname}</b> },
                    { title: '全局角色', dataIndex: 'global_role_name' },
                    {
                      title: '项目角色覆盖',
                      width: 170,
                      render: (_, m) => (
                        <Select
                          size="small"
                          style={{ width: 150 }}
                          value={m.project_role_id}
                          onChange={async (v) => {
                            await api.setMemberRole(manageProj.id, m.user_id, Number(v));
                            Toast.success('项目角色已更新');
                            loadManageData(manageProj.id);
                          }}
                          optionList={[
                            { value: 0, label: '沿用全局角色' },
                            ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                          ]}
                        />
                      ),
                    },
                    {
                      title: '补充权限（只加不减）',
                      render: (_, m) => (
                        <Button
                          size="small"
                          icon={<IconSetting />}
                          theme="light"
                          onClick={() => {
                            setExtraTarget(m);
                            setExtraSelected(m.extra_perms || []);
                          }}
                        >
                          已叠加 {m.extra_perms?.length || 0} 项
                        </Button>
                      ),
                    },
                    {
                      title: '操作',
                      width: 70,
                      render: (_, m) => (
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.removeMember(manageProj.id, m.user_id);
                            Toast.success('已移出项目');
                            loadManageData(manageProj.id);
                            load();
                          }}
                        />
                      ),
                    },
                  ]}
                />
              </div>
            </TabPane>

            <TabPane tab={`功能分类与审核收敛 (${featureCats.length})`} itemKey="fc">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 12 }}>
                <Typography.Text type="tertiary" size="small">
                  为某个功能分类配置专属审核人后，归属该分类的需求仅审核人名单内成员可审。
                </Typography.Text>
                <div style={{ display: 'flex', gap: 8 }}>
                  <Input placeholder="分类名，如：核心交易" value={newFcName} onChange={setNewFcName} style={{ width: 180 }} />
                  <Select
                    multiple
                    placeholder="专属审核人（可选）"
                    style={{ flex: 1 }}
                    value={newFcReviewers}
                    onChange={(v) => setNewFcReviewers(v as number[])}
                    optionList={members.map((m) => ({ value: m.user_id, label: m.nickname }))}
                  />
                  <Button
                    theme="solid"
                    disabled={!newFcName.trim()}
                    onClick={async () => {
                      await api.createFeatureCategory(manageProj.id, { name: newFcName.trim(), reviewer_ids: newFcReviewers });
                      setNewFcName('');
                      setNewFcReviewers([]);
                      loadManageData(manageProj.id);
                    }}
                  >
                    添加
                  </Button>
                </div>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={featureCats}
                  columns={[
                    { title: '分类名称', dataIndex: 'name' },
                    {
                      title: '专属审核人',
                      render: (_, fc) =>
                        fc.reviewer_ids?.length
                          ? fc.reviewer_ids.map((id) => members.find((m) => m.user_id === id)?.nickname || `#${id}`).join('、')
                          : '跟随项目「需求审核」权限',
                    },
                    {
                      title: '操作',
                      width: 70,
                      render: (_, fc) => (
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.deleteFeatureCategory(manageProj.id, fc.id);
                            loadManageData(manageProj.id);
                          }}
                        />
                      ),
                    },
                  ]}
                />
              </div>
            </TabPane>

            <TabPane tab={`功能区统计分类 (${funcAreas.length})`} itemKey="fa">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div style={{ display: 'flex', gap: 8 }}>
                  <Input placeholder="新增功能区（建议对应系统一级菜单）" value={newFaName} onChange={setNewFaName} style={{ flex: 1 }} />
                  <Button
                    theme="solid"
                    disabled={!newFaName.trim()}
                    onClick={async () => {
                      await api.createFuncArea(manageProj.id, { name: newFaName.trim() });
                      setNewFaName('');
                      loadManageData(manageProj.id);
                    }}
                  >
                    新增功能区
                  </Button>
                </div>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={funcAreas}
                  columns={[
                    { title: '功能区名称', dataIndex: 'name' },
                    {
                      title: '类型',
                      render: (_, fa) => (fa.is_system ? <Tag size="small">系统默认</Tag> : <Tag size="small" color="blue">自定义</Tag>),
                    },
                    {
                      title: '操作',
                      width: 70,
                      render: (_, fa) => (
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          disabled={fa.is_system}
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.deleteFuncArea(manageProj.id, fa.id);
                            loadManageData(manageProj.id);
                          }}
                        />
                      ),
                    },
                  ]}
                />
              </div>
            </TabPane>
            <TabPane tab="环境与发布流水线" itemKey="environments">
              <ProjectEnvironmentsPanel projectId={manageProj.id} />
            </TabPane>
          </Tabs>
        )}
      </SideSheet>

      {/* Extra Perms Modal */}
      <Modal
        title={extraTarget ? `项目补充权限：${extraTarget.nickname}` : '项目补充权限'}
        visible={!!extraTarget}
        onCancel={() => setExtraTarget(null)}
        onOk={async () => {
          if (!manageProj || !extraTarget) return;
          await api.setMemberExtraPerms(manageProj.id, extraTarget.user_id, extraSelected);
          Toast.success('补充权限已保存');
          setExtraTarget(null);
          loadManageData(manageProj.id);
        }}
        width={620}
      >
        <Typography.Text type="tertiary" size="small" style={{ display: 'block', marginBottom: 12 }}>
          补充权限在成员的项目角色或全局角色之上叠加（只加不减）。
        </Typography.Text>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, maxHeight: 380, overflowY: 'auto' }}>
          {projectScopedLeaves.map((leaf) => (
            <Checkbox
              key={leaf.key}
              checked={extraSelected.includes(leaf.key)}
              onChange={(e) => {
                if (e.target.checked) setExtraSelected([...extraSelected, leaf.key]);
                else setExtraSelected(extraSelected.filter((k) => k !== leaf.key));
              }}
            >
              {leaf.title}
            </Checkbox>
          ))}
        </div>
      </Modal>
    </div>
  );
};
