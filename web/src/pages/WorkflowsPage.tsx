import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Input,
  Modal,
  Popconfirm,
  Select,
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
import { IconDelete, IconEdit, IconHistory, IconPlus, IconRefresh, IconShield, IconStar, IconTerminal } from '@douyinfe/semi-icons';
import { BypassAuthReq, ModelChannel, v1Api, WorkflowItem, WorkflowRevision, WorkflowRunItem } from '../api/v1';
import { formatDateTime } from '../constants/requirement';
import { useAuthStore } from '../stores/authStore';

const CLI_TOOL_LABELS: Record<string, string> = {
  agy: 'Antigravity CLI (agy)',
  codex: 'Codex CLI',
  claude: 'Claude Code',
  custom: '自定义命令',
};

const EFFORT_OPTIONS = [
  { value: 'low', label: 'low（低推理）' },
  { value: 'medium', label: 'medium（标准）' },
  { value: 'high', label: 'high（高推理）' },
  { value: 'xhigh', label: 'xhigh / max（极限）' },
];

const COMMON_LOCAL_MODELS = [
  'gpt-6.3-astra',
  'gemini-4-neon',
  'gemini-4-neon-high',
  'gemini-4-neon-xhigh',
  'gemini-4-neon-medium',
  'gemini-4-neon-low',
  'gemini-4-carbon-high',
  'gemini-4-hydrogen-high',
  'claude-sonnet-5-5',
  'claude-opus-5-5',
  'gpt-6.2-sol',
  'gpt-6.2-astra',
];

const RUN_STATUS_META: Record<number, { label: string; color: 'grey' | 'blue' | 'orange' | 'green' | 'red' }> = {
  1: { label: '排队中', color: 'grey' },
  2: { label: '启动中', color: 'blue' },
  3: { label: '运行中', color: 'blue' },
  4: { label: '需人工关注', color: 'orange' },
  5: { label: '已完成', color: 'green' },
  6: { label: '失败', color: 'red' },
  7: { label: '已重置', color: 'grey' },
};

export const WorkflowsPage: React.FC = () => {
  const navigate = useNavigate();
  const { hasPerm } = useAuthStore();
  const canManageWf = hasPerm('workflow:manage');
  const canDevControl = hasPerm('system:dev_control');
  const canModelManage = hasPerm('model:manage');
  const [workflows, setWorkflows] = useState<WorkflowItem[]>([]);
  const [allowedVars, setAllowedVars] = useState<string[]>([]);
  const [cliPresets, setCliPresets] = useState<Record<string, string>>({});
  const [channels, setChannels] = useState<ModelChannel[]>([]);
  const [runs, setRuns] = useState<WorkflowRunItem[]>([]);
  const [bypassReqs, setBypassReqs] = useState<BypassAuthReq[]>([]);
  const [devControl, setDevControl] = useState<{ mode: string; reason: string; updated_by_name: string }>({
    mode: 'enabled',
    reason: '',
    updated_by_name: '',
  });
  const [loading, setLoading] = useState(false);

  const [editOpen, setEditOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<WorkflowItem | null>(null);
  const [form, setForm] = useState({
    name: '',
    kind: 'general',
    description: '',
    cli_tool: 'codex',
    channel_id: 0,
    launch_cmd: '',
    model_name: 'gemini-4-neon',
    effort: 'high',
    prompt_template: '请处理项目 {{project_name}} 需求 #{{req_id}}：{{req_title}}\n\n{{req_body}}',
    require_plan_approval: false,
    enabled: true,
    is_default: false,
    note: '',
  });

  const [revOpen, setRevOpen] = useState(false);
  const [revWfId, setRevWfId] = useState<number>(0);
  const [revs, setRevs] = useState<WorkflowRevision[]>([]);

  const [dcOpen, setDcOpen] = useState(false);
  const [dcMode, setDcMode] = useState('enabled');
  const [dcReason, setDcReason] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [wfs, rns, dc, bpr, chs] = await Promise.all([
        v1Api.listWorkflows(),
        v1Api.listWorkflowRuns(),
        v1Api.getDevControl(),
        v1Api.listBypassRequests(),
        canModelManage ? v1Api.listModelChannels().catch(() => [] as ModelChannel[]) : Promise.resolve([] as ModelChannel[]),
      ]);
      setWorkflows(wfs.items || []);
      setAllowedVars(wfs.allowed_vars || []);
      setCliPresets(wfs.cli_presets || {});
      setChannels((chs || []).filter((c) => c.enabled));
      setRuns(rns.items || []);
      setDevControl(dc);
      setBypassReqs(bpr.items || []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const inferTool = (cmd?: string) => {
    const low = (cmd || '').toLowerCase();
    if (low.includes('agy.exe') || low.includes(' agy ') || low.trim().startsWith('agy ')) return 'agy';
    if (low.includes('claude')) return 'claude';
    if (low.includes('codex')) return 'codex';
    return 'custom';
  };

  const openEdit = (wf?: WorkflowItem) => {
    if (wf) {
      setEditTarget(wf);
      setForm({
        name: wf.name,
        kind: wf.kind,
        description: wf.description,
        cli_tool: wf.cli_tool || inferTool(wf.launch_cmd),
        channel_id: wf.channel_id || 0,
        launch_cmd: wf.launch_cmd,
        model_name: wf.model_name || '',
        effort: wf.effort || 'high',
        prompt_template: wf.prompt_template,
        require_plan_approval: !!wf.require_plan_approval,
        enabled: wf.enabled,
        is_default: !!wf.is_default,
        note: '',
      });
    } else {
      setEditTarget(null);
      setForm({
        name: '',
        kind: 'general',
        description: '',
        cli_tool: 'agy',
        channel_id: 0,
        launch_cmd: cliPresets.agy || '',
        model_name: 'gemini-4-neon',
        effort: 'high',
        prompt_template: '请处理项目 {{project_name}} 需求 #{{req_id}}：{{req_title}}\n\n{{req_body}}',
        require_plan_approval: false,
        enabled: true,
        is_default: false,
        note: '',
      });
    }
    setEditOpen(true);
  };

  const saveWorkflow = async () => {
    if (!form.name.trim()) {
      Toast.warning('请填写工作流名称');
      return;
    }
    if (editTarget) {
      await v1Api.updateWorkflow(editTarget.id, form);
      Toast.success('工作流已更新并留存修订版本');
    } else {
      await v1Api.createWorkflow(form);
      Toast.success('工作流已创建');
    }
    setEditOpen(false);
    load();
  };

  const setDefaultWorkflow = async (wf: WorkflowItem) => {
    await v1Api.updateWorkflow(wf.id, { is_default: true, enabled: true });
    Toast.success(`已将「${wf.name}」设为 ${wf.kind} 类别默认工作流`);
    load();
  };

  const openRevs = async (wfId: number) => {
    setRevWfId(wfId);
    const res = await v1Api.listWorkflowRevisions(wfId);
    setRevs(res.items || []);
    setRevOpen(true);
  };

  const decideBypass = async (req: BypassAuthReq, decision: 'approved' | 'rejected') => {
    let keys: string[] = [];
    if (decision === 'approved') {
      try {
        const arr = JSON.parse(req.items_json) as { key: string }[];
        keys = arr.map((x) => x.key);
      } catch {
        keys = [];
      }
    }
    await v1Api.decideBypassRequest(req.id, decision, keys, decision === 'approved' ? '管理员已批准' : '管理员拒绝');
    Toast.success(decision === 'approved' ? '已批准并下发至旁路会话' : '已驳回该扩权申请');
    load();
  };

  return (
    <div>
      <div className="page-toolbar">
        <Typography.Title heading={4} style={{ margin: 0 }}>
          AI 自动化工作流引擎与人工接管
        </Typography.Title>
        <Space>
          {canDevControl && (
            <Button
              type={devControl.mode === 'enabled' ? 'warning' : 'danger'}
              icon={<IconShield />}
              onClick={() => {
                setDcMode(devControl.mode);
                setDcReason(devControl.reason || '');
                setDcOpen(true);
              }}
            >
              全局总闸：{devControl.mode === 'enabled' ? '正常运行' : devControl.mode === 'draining' ? '排空中' : '已强制熔断'}
            </Button>
          )}
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          {canManageWf && (
            <Button theme="solid" icon={<IconPlus />} onClick={() => openEdit()}>
              新建工作流模板
            </Button>
          )}
        </Space>
      </div>

      {devControl.mode !== 'enabled' && (
        <Banner
          type="danger"
          fullMode={false}
          style={{ marginBottom: 14 }}
          description={`全局开发停止开关当前处于「${devControl.mode}」状态（原因：${devControl.reason || '无'}，操作人：${devControl.updated_by_name || '-'}）。`}
        />
      )}

      <Tabs type="line">
        <TabPane tab={`工作流模板 (${workflows.length})`} itemKey="templates">
          <Table
            rowKey="id"
            loading={loading}
            dataSource={workflows}
            pagination={false}
            columns={[
              {
                title: '名称',
                render: (_, r) => (
                  <Space>
                    <strong>{r.name}</strong>
                    {r.is_default && <Tag size="small" color="blue">默认</Tag>}
                    {r.require_plan_approval && <Tag size="small" color="orange">先审后写</Tag>}
                  </Space>
                ),
              },
              { title: '类别', dataIndex: 'kind', render: (v) => <Tag>{v}</Tag> },
              {
                title: '执行工具 / 渠道',
                render: (_, r) => {
                  const tool = r.cli_tool || inferTool(r.launch_cmd);
                  const ch = channels.find((c) => c.id === (r.channel_id || 0));
                  return (
                    <Space spacing={4}>
                      <Tag color={tool === 'agy' ? 'green' : tool === 'claude' ? 'purple' : tool === 'codex' ? 'cyan' : 'grey'}>
                        {CLI_TOOL_LABELS[tool] || tool}
                      </Tag>
                      <Tag size="small" color={ch ? 'blue' : 'white'}>
                        {ch ? ch.name : '本机CLI配置'}
                      </Tag>
                    </Space>
                  );
                },
              },
              { title: '模型 / 推理档', render: (_, r) => `${r.model_name || '默认'} / ${r.effort || '默认'}` },
              { title: '版本', dataIndex: 'version', render: (v) => `v${v}` },
              { title: '状态', dataIndex: 'enabled', render: (v) => <Tag color={v ? 'green' : 'grey'}>{v ? '启用' : '停用'}</Tag> },
              {
                title: '操作',
                width: 295,
                render: (_, r) => (
                  <Space spacing={6}>
                    {canManageWf && !r.is_default && (
                      <Button
                        size="small"
                        theme="light"
                        type="primary"
                        icon={<IconStar />}
                        onClick={() => setDefaultWorkflow(r)}
                      >
                        设为默认
                      </Button>
                    )}
                    {canManageWf && <Button size="small" icon={<IconEdit />} onClick={() => openEdit(r)}>编辑</Button>}
                    <Button size="small" icon={<IconHistory />} onClick={() => openRevs(r.id)}>历史</Button>
                    {canManageWf && (
                      <Popconfirm title="删除此工作流？" onConfirm={() => v1Api.deleteWorkflow(r.id).then(load)}>
                        <Button size="small" type="danger" icon={<IconDelete />} />
                      </Popconfirm>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>

        <TabPane tab={`运行监控 (${runs.length})`} itemKey="runs">
          <Table
            rowKey="id"
            dataSource={runs}
            pagination={{ pageSize: 15 }}
            columns={[
              { title: 'Run #', dataIndex: 'id', width: 80 },
              {
                title: '工作流 / 需求',
                render: (_, r) => (
                  <div>
                    <div style={{ fontWeight: 500 }}>
                      {r.requirement_title ? `#${r.requirement_id} ${r.requirement_title}` : `需求 #${r.requirement_id}`}
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                      {r.project_name ? `${r.project_name} · ` : ''}
                      {r.workflow_name || `工作流 #${r.workflow_id}`}
                    </div>
                  </div>
                ),
              },
              {
                title: '节点 / 会话',
                render: (_, r) =>
                  r.agent_id && r.session_name ? (
                    <Button
                      size="small"
                      theme="borderless"
                      type="primary"
                      icon={<IconTerminal />}
                      onClick={() =>
                        navigate(
                          `/exec?agent_id=${encodeURIComponent(r.agent_id)}&session=${encodeURIComponent(r.session_name)}`
                        )
                      }
                    >
                      {r.agent_id} / {r.session_name}
                    </Button>
                  ) : (
                    <span>{r.agent_id || '待分配'} / {r.session_name}</span>
                  ),
              },
              {
                title: '状态',
                dataIndex: 'status',
                width: 115,
                render: (v) => {
                  const m = RUN_STATUS_META[v] || { label: String(v), color: 'grey' as const };
                  const running = v === 2 || v === 3;
                  return (
                    <Tag color={m.color} type={running ? 'solid' : 'light'}>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                        {running && <Spin size="small" style={{ transform: 'scale(0.65)', margin: -4 }} />}
                        {m.label}
                      </span>
                    </Tag>
                  );
                },
              },
              {
                title: '起止时间',
                width: 195,
                render: (_, r) => (
                  <div style={{ fontSize: 12, lineHeight: 1.45 }}>
                    <div>启：{formatDateTime(r.started_at || r.created_at)}</div>
                    <div style={{ color: 'var(--semi-color-text-2)' }}>
                      止：{r.ended_at ? formatDateTime(r.ended_at) : r.status === 2 || r.status === 3 ? '运行中...' : '-'}
                    </div>
                  </div>
                ),
              },
              { title: '阻塞 / 备注', dataIndex: 'block_reason' },
              {
                title: '操作',
                width: 210,
                render: (_, r) => (
                  <Space>
                    {r.status === 1 && (
                      <Button
                        size="small"
                        theme="solid"
                        type="primary"
                        onClick={() =>
                          v1Api.forceStartWorkflowRun(r.id).then((res) => {
                            Toast.success(`已跳过排队启动 Run #${res.run.id}`);
                            load();
                          })
                        }
                      >
                        立即启动
                      </Button>
                    )}
                    {r.status <= 4 && (
                      <>
                        {r.status !== 1 && (
                          <Button size="small" onClick={() => v1Api.completeWorkflowRun(r.id).then(load)}>标记完成</Button>
                        )}
                        <Button size="small" type="danger" onClick={() => v1Api.resetWorkflowRun(r.id).then(load)}>重置</Button>
                      </>
                    )}
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>

        <TabPane tab={`旁路扩权审批 (${bypassReqs.filter((x) => x.status === 'pending').length})`} itemKey="bypass">
          <Table
            rowKey="id"
            dataSource={bypassReqs}
            pagination={false}
            columns={[
              { title: '申请 #', dataIndex: 'id', width: 80 },
              { title: '需求 #', dataIndex: 'requirement_id', width: 90 },
              { title: '旁路会话', dataIndex: 'session_name' },
              { title: '申请权限明细', dataIndex: 'items_json', render: (v) => <code style={{ fontSize: 12 }}>{v}</code> },
              {
                title: '状态',
                dataIndex: 'status',
                render: (v) => <Tag color={v === 'approved' ? 'green' : v === 'rejected' ? 'red' : 'orange'}>{v}</Tag>,
              },
              {
                title: '审批',
                width: 170,
                render: (_, r) =>
                  r.status === 'pending' ? (
                    <Space>
                      <Button size="small" theme="solid" onClick={() => decideBypass(r, 'approved')}>批准</Button>
                      <Button size="small" type="danger" onClick={() => decideBypass(r, 'rejected')}>驳回</Button>
                    </Space>
                  ) : (
                    <span>{r.decision_note || '-'}</span>
                  ),
              },
            ]}
          />
        </TabPane>
      </Tabs>

      {/* Create / Edit Workflow Modal */}
      {(() => {
        const selectedCh = channels.find((c) => c.id === form.channel_id);
        const chUsesGateway = !!selectedCh && form.cli_tool !== 'agy';
        const modelCandidates = Array.from(
          new Set([
            ...(selectedCh?.models || []),
            ...COMMON_LOCAL_MODELS,
            ...(form.model_name ? [form.model_name] : []),
          ])
        );
        return (
          <Modal
            title={editTarget ? `编辑工作流（v${editTarget.version}）` : '新建工作流'}
            visible={editOpen}
            onOk={saveWorkflow}
            onCancel={() => setEditOpen(false)}
            width={740}
          >
            <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
              <Space style={{ width: '100%' }} wrap>
                <Input
                  style={{ width: 240 }}
                  value={form.name}
                  onChange={(v) => setForm({ ...form, name: v })}
                  placeholder="工作流名称 *"
                />
                <Select
                  style={{ width: 175 }}
                  value={form.kind}
                  onChange={(v) => setForm({ ...form, kind: String(v) })}
                  optionList={[
                    { value: 'general', label: '通用开发 (general)' },
                    { value: 'complex', label: '复杂并行 (complex)' },
                    { value: 'auto_test', label: '自动化测试 (auto_test)' },
                    { value: 'query', label: '问题查询 (query)' },
                    { value: 'security_scan', label: '安全扫描 (security_scan)' },
                    { value: 'doc_gen', label: '文档生成 (doc_gen)' },
                  ]}
                />
                <Space spacing={6}>
                  <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>启用</span>
                  <Switch checked={form.enabled} onChange={(v) => setForm({ ...form, enabled: v })} />
                </Space>
                <Space spacing={6}>
                  <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>同类别默认</span>
                  <Switch
                    checked={form.is_default}
                    onChange={(v) => setForm({ ...form, is_default: v, enabled: v ? true : form.enabled })}
                  />
                </Space>
              </Space>

              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1.4fr', gap: 10, width: '100%' }}>
                <div>
                  <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>执行 CLI 工具</div>
                  <Select
                    style={{ width: '100%' }}
                    value={form.cli_tool}
                    onChange={(v) => {
                      const nextTool = String(v);
                      const nextCmd =
                        nextTool === 'agy' || nextTool === 'codex' || nextTool === 'claude'
                          ? cliPresets[nextTool] || form.launch_cmd
                          : form.launch_cmd;
                      setForm({
                        ...form,
                        cli_tool: nextTool,
                        channel_id: nextTool === 'agy' ? 0 : form.channel_id,
                        launch_cmd: nextCmd,
                      });
                    }}
                    optionList={[
                      { value: 'agy', label: 'Antigravity CLI (agy.exe · 原生 Gemini 4)' },
                      { value: 'codex', label: 'Codex CLI (codex.cmd)' },
                      { value: 'claude', label: 'Claude Code (claude.cmd)' },
                      { value: 'custom', label: '自定义命令 (custom)' },
                    ]}
                  />
                </div>
                <div>
                  <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    模型渠道（联动「模型接入」）
                  </div>
                  <Select
                    style={{ width: '100%' }}
                    value={form.channel_id}
                    onChange={(v) => {
                      const nextId = Number(v) || 0;
                      const ch = channels.find((c) => c.id === nextId);
                      const nextModel =
                        ch && ch.models?.length && !ch.models.includes(form.model_name)
                          ? ch.models[0]
                          : form.model_name;
                      setForm({ ...form, channel_id: nextId, model_name: nextModel });
                    }}
                    optionList={[
                      { value: 0, label: '使用节点本机 CLI 默认配置（~/.codex 或 ~/.claude）' },
                      ...channels.map((c) => ({
                        value: c.id,
                        label: `${c.name}${c.is_default ? ' [默认]' : ''} (${c.base_url})`,
                      })),
                    ]}
                  />
                </div>
              </div>

              {chUsesGateway && (
                <Banner
                  type="info"
                  fullMode={false}
                  closeIcon={null}
                  style={{ width: '100%' }}
                  description="已启用平台统一 LLM 网关代理：工作流运行时将通过平台受鉴权网关自动转发至所选渠道（支持云端 127.0.0.1 渠道），仅向节点下发本次运行的临时受限凭证，不暴露主 API Key、研发电脑无需执行 codex login，并自动按人/项目计量 Token 消耗。"
                />
              )}

              <div style={{ display: 'grid', gridTemplateColumns: '1.4fr 1fr', gap: 10, width: '100%' }}>
                <div>
                  <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    模型名称（注入 AIDEV_MODEL，支持手动输入）
                  </div>
                  <Select
                    style={{ width: '100%' }}
                    filter
                    allowCreate
                    value={form.model_name}
                    onChange={(v) => setForm({ ...form, model_name: String(v || '') })}
                    optionList={modelCandidates.map((m) => ({ value: m, label: m }))}
                    placeholder="如 gpt-6.3-astra / gemini-4-neon / claude-sonnet-5-5"
                  />
                </div>
                <div>
                  <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    推理档位（注入 AIDEV_EFFORT）
                  </div>
                  <Select
                    style={{ width: '100%' }}
                    value={form.effort}
                    onChange={(v) => setForm({ ...form, effort: String(v || '') })}
                    optionList={EFFORT_OPTIONS}
                  />
                </div>
              </div>

              <Space style={{ width: '100%' }}>
                <Switch
                  checked={form.require_plan_approval}
                  onChange={(v) => setForm({ ...form, require_plan_approval: v })}
                />
                <span style={{ fontSize: 12.5 }}>
                  开启「先审后写 (Plan Approval)」模式：AI 先只读产出实施方案并通过 MCP 提交，等待人工批准后再进入第二阶段编码
                </span>
              </Space>

              <div style={{ width: '100%' }}>
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    marginBottom: 4,
                  }}
                >
                  <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    CLI 启动命令（已自动注入 AIDEV_MODEL / AIDEV_EFFORT / AIDEV_BASE_URL / AIDEV_API_KEY / AIDEV_PROMPT_B64）
                  </span>
                  {(form.cli_tool === 'agy' || form.cli_tool === 'codex' || form.cli_tool === 'claude') &&
                    cliPresets[form.cli_tool] && (
                    <Button
                      size="small"
                      type="tertiary"
                      onClick={() => setForm({ ...form, launch_cmd: cliPresets[form.cli_tool] })}
                    >
                      重置为 {CLI_TOOL_LABELS[form.cli_tool]} 标准命令
                    </Button>
                  )}
                </div>
                <TextArea
                  rows={3}
                  value={form.launch_cmd}
                  onChange={(v) => setForm({ ...form, launch_cmd: v })}
                  placeholder="CLI 启动命令"
                  style={{ fontFamily: 'monospace', fontSize: 12 }}
                />
              </div>

              <Space style={{ width: '100%' }}>
                <Switch
                  checked={form.require_plan_approval}
                  onChange={(v) => setForm({ ...form, require_plan_approval: v })}
                />
                <span style={{ fontSize: 12.5 }}>
                  开启「先审后写 (Plan Approval)」模式：AI 先只读产出实施方案并通过 MCP 提交，等待人工批准后再进入第二阶段编码
                </span>
              </Space>

              <div style={{ width: '100%' }}>
                <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                  支持的模板变量：{allowedVars.map((v) => `{{${v}}}`).join(' ')}
                </div>
                <TextArea
                  rows={8}
                  value={form.prompt_template}
                  onChange={(v) => setForm({ ...form, prompt_template: v })}
                  style={{ fontFamily: 'monospace' }}
                />
              </div>
              {editTarget && (
                <Input
                  value={form.note}
                  onChange={(v) => setForm({ ...form, note: v })}
                  placeholder="本次修改说明（记录到修订历史）"
                />
              )}
            </Space>
          </Modal>
        );
      })()}

      {/* Revisions Modal */}
      <Modal title="提示词修订历史与回滚" visible={revOpen} onCancel={() => setRevOpen(false)} footer={null} width={640}>
        {revs.map((rv) => (
          <Card key={rv.id} style={{ marginBottom: 10 }} bodyStyle={{ padding: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 6 }}>
              <Space>
                <Tag color="blue">v{rv.version}</Tag>
                <span>{rv.changed_by_name}</span>
                <span style={{ color: 'var(--semi-color-text-2)', fontSize: 12 }}>{rv.note}</span>
              </Space>
              <Button
                size="small"
                onClick={async () => {
                  await v1Api.restoreWorkflowRevision(revWfId, rv.id);
                  Toast.success(`已回滚至 v${rv.version}`);
                  setRevOpen(false);
                  load();
                }}
              >
                还原此版本
              </Button>
            </div>
            <pre style={{ fontSize: 12, background: 'var(--app-subtle-bg)', padding: 8, borderRadius: 6, maxHeight: 140, overflow: 'auto', margin: 0 }}>
              {rv.prompt_template}
            </pre>
          </Card>
        ))}
      </Modal>

      {/* Global Dev Kill-Switch Modal */}
      <Modal
        title="全局 AI 开发停止总闸 (Kill-Switch)"
        visible={dcOpen}
        onCancel={() => setDcOpen(false)}
        onOk={async () => {
          await v1Api.setDevControl(dcMode, dcReason);
          Toast.success('全局总闸状态已更新');
          setDcOpen(false);
          load();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Select
            style={{ width: '100%' }}
            value={dcMode}
            onChange={(v) => setDcMode(String(v))}
            optionList={[
              { value: 'enabled', label: '正常运行 (enabled) - 允许调度新任务' },
              { value: 'draining', label: '温和排空 (draining) - 停止新派发，等待在跑任务自然完成' },
              { value: 'forced_off', label: '强制熔断 (forced_off) - 立即中止所有在跑工作流并释放锁' },
            ]}
          />
          <Input value={dcReason} onChange={setDcReason} placeholder="切换原因（记入系统审计日志）" />
        </Space>
      </Modal>
    </div>
  );
};
