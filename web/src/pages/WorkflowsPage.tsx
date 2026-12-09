import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Input,
  Modal,
  Popconfirm,
  Select,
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
import { IconDelete, IconEdit, IconHistory, IconPlus, IconRefresh, IconShield } from '@douyinfe/semi-icons';
import { BypassAuthReq, v1Api, WorkflowItem, WorkflowRevision, WorkflowRunItem } from '../api/v1';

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
  const [workflows, setWorkflows] = useState<WorkflowItem[]>([]);
  const [allowedVars, setAllowedVars] = useState<string[]>([]);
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
    launch_cmd: 'claude --dangerously-skip-permissions',
    model_name: 'opus',
    effort: 'high',
    prompt_template: '请处理项目 {{project_name}} 需求 #{{req_id}}：{{req_title}}\n\n{{req_body}}',
    enabled: true,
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
      const [wfs, rns, dc, bpr] = await Promise.all([
        v1Api.listWorkflows(),
        v1Api.listWorkflowRuns(),
        v1Api.getDevControl(),
        v1Api.listBypassRequests(),
      ]);
      setWorkflows(wfs.items || []);
      setAllowedVars(wfs.allowed_vars || []);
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

  const openEdit = (wf?: WorkflowItem) => {
    if (wf) {
      setEditTarget(wf);
      setForm({
        name: wf.name,
        kind: wf.kind,
        description: wf.description,
        launch_cmd: wf.launch_cmd,
        model_name: wf.model_name,
        effort: wf.effort,
        prompt_template: wf.prompt_template,
        enabled: wf.enabled,
        note: '',
      });
    } else {
      setEditTarget(null);
      setForm({
        name: '',
        kind: 'general',
        description: '',
        launch_cmd: 'claude --dangerously-skip-permissions',
        model_name: 'opus',
        effort: 'high',
        prompt_template: '请处理项目 {{project_name}} 需求 #{{req_id}}：{{req_title}}\n\n{{req_body}}',
        enabled: true,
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
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          <Button theme="solid" icon={<IconPlus />} onClick={() => openEdit()}>
            新建工作流模板
          </Button>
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
                  </Space>
                ),
              },
              { title: '类别', dataIndex: 'kind', render: (v) => <Tag>{v}</Tag> },
              { title: '模型 / 推理档', render: (_, r) => `${r.model_name} / ${r.effort}` },
              { title: '版本', dataIndex: 'version', render: (v) => `v${v}` },
              { title: '状态', dataIndex: 'enabled', render: (v) => <Tag color={v ? 'green' : 'grey'}>{v ? '启用' : '停用'}</Tag> },
              {
                title: '操作',
                width: 210,
                render: (_, r) => (
                  <Space>
                    <Button size="small" icon={<IconEdit />} onClick={() => openEdit(r)}>编辑</Button>
                    <Button size="small" icon={<IconHistory />} onClick={() => openRevs(r.id)}>历史</Button>
                    <Popconfirm title="删除此工作流？" onConfirm={() => v1Api.deleteWorkflow(r.id).then(load)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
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
              { title: '需求 #', dataIndex: 'requirement_id', width: 90 },
              { title: '节点 / 会话', render: (_, r) => `${r.agent_id || '待分配'} / ${r.session_name}` },
              { title: '泳道 / 段', render: (_, r) => `L${r.lane_no}-S${r.segment_no}`, width: 90 },
              {
                title: '状态',
                dataIndex: 'status',
                render: (v) => {
                  const m = RUN_STATUS_META[v] || { label: String(v), color: 'grey' as const };
                  return <Tag color={m.color}>{m.label}</Tag>;
                },
              },
              { title: '阻塞 / 备注', dataIndex: 'block_reason' },
              {
                title: '操作',
                width: 170,
                render: (_, r) => (
                  <Space>
                    {r.status <= 4 && (
                      <>
                        <Button size="small" onClick={() => v1Api.completeWorkflowRun(r.id).then(load)}>标记完成</Button>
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
      <Modal title={editTarget ? `编辑工作流（v${editTarget.version}）` : '新建工作流'} visible={editOpen} onOk={saveWorkflow} onCancel={() => setEditOpen(false)} width={680}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Space style={{ width: '100%' }}>
            <Input style={{ width: 260 }} value={form.name} onChange={(v) => setForm({ ...form, name: v })} placeholder="工作流名称 *" />
            <Select
              style={{ width: 170 }}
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
            <Switch checked={form.enabled} onChange={(v) => setForm({ ...form, enabled: v })} />
          </Space>
          <Input value={form.launch_cmd} onChange={(v) => setForm({ ...form, launch_cmd: v })} placeholder="CLI 启动命令" />
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
              支持的模板变量：{allowedVars.map((v) => `{{${v}}}`).join(' ')}
            </div>
            <TextArea rows={10} value={form.prompt_template} onChange={(v) => setForm({ ...form, prompt_template: v })} style={{ fontFamily: 'monospace' }} />
          </div>
          {editTarget && <Input value={form.note} onChange={(v) => setForm({ ...form, note: v })} placeholder="本次修改说明（记录到修订历史）" />}
        </Space>
      </Modal>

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
