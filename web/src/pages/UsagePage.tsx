import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Progress,
  Select,
  Space,
  Switch,
  TabPane,
  Table,
  Tabs,
  Tag,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconDelete, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { BudgetPolicyItem, EfficiencyAnalytics, MaintenanceStatus, PlanQuotaItem, v1Api } from '../api/v1';
import { useAuthStore } from '../stores/authStore';

const SOURCE_LABELS: Record<string, string> = {
  api_engine: '平台内置 AI 引擎',
  llm_proxy: 'LLM 反向代理',
  cli_jsonl: '节点 CLI 采集',
};

export const UsagePage: React.FC = () => {
  const { hasPerm } = useAuthStore();
  const canManageBudget = hasPerm('model:manage');
  const canMaint = hasPerm('system:settings');
  const [days, setDays] = useState(30);
  const [dim, setDim] = useState('model');
  const [overview, setOverview] = useState<Awaited<ReturnType<typeof v1Api.usageOverview>> | null>(null);
  const [series, setSeries] = useState<{ date: string; api_engine: number; llm_proxy: number; cli_jsonl: number; total_tokens: number; cost_cny: number }[]>([]);
  const [dimRows, setDimRows] = useState<
    {
      key: string;
      label: string;
      input_tokens: number;
      output_tokens: number;
      cache_read: number;
      cache_write: number;
      total_tokens: number;
      cost_cny: number;
      records?: number;
      cache_hit_pct?: number;
    }[]
  >([]);
  const [quotas, setQuotas] = useState<PlanQuotaItem[]>([]);
  const [apiPref, setApiPref] = useState({
    enabled: true,
    force_api: false,
    enter_threshold_pct: 92,
    exit_threshold_pct: 80,
    active_now: false,
  });
  const [max5h, setMax5h] = useState(0);
  const [loading, setLoading] = useState(false);
  const [policies, setPolicies] = useState<BudgetPolicyItem[]>([]);
  const [polModal, setPolModal] = useState(false);
  const [polForm, setPolForm] = useState({
    name: '',
    scope_type: 'requirement' as BudgetPolicyItem['scope_type'],
    scope_id: 0,
    max_tokens: 2000000,
    max_cost_cny: 30,
    warn_percent: 80,
    hard_block: true,
    enabled: true,
  });
  const [maint, setMaint] = useState<MaintenanceStatus | null>(null);
  const [maintBusy, setMaintBusy] = useState(false);
  const [eff, setEff] = useState<EfficiencyAnalytics | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [ov, sr, dr, ql, ap, bp, ef] = await Promise.all([
        v1Api.usageOverview(days),
        v1Api.usageSeries(Math.min(days, 14)),
        v1Api.usageByDimension(dim, days),
        v1Api.listPlanLimits(),
        v1Api.getAPIPrefer(),
        v1Api.listBudgetPolicies().catch(() => ({ items: [] })),
        v1Api.getEfficiencyAnalytics(days).catch(() => null),
      ]);
      setOverview(ov);
      setSeries(sr.items || []);
      setDimRows(dr.items || []);
      setQuotas(ql.items || []);
      if (ap.policy) setApiPref(ap.policy);
      setMax5h(ap.max_5h_pct || 0);
      setPolicies(bp.items || []);
      setEff(ef);
      if (canMaint) {
        v1Api.getMaintenanceStatus().then(setMaint).catch(() => {});
      }
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [days, dim, canMaint]);

  useEffect(() => {
    load();
  }, [load]);

  const maxTok = Math.max(1, ...series.map((s) => s.total_tokens));

  return (
    <div>
      <div className="page-toolbar">
        <Space>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            三源 Token 计量与订阅额度调度
          </Typography.Title>
          <Tag color={overview?.clickhouse_enabled ? 'green' : 'blue'}>
            遥测存储：{overview?.clickhouse_enabled ? 'ClickHouse' : 'SQLite WAL (可无缝切换 ClickHouse)'}
          </Tag>
        </Space>
        <Space>
          <Select
            value={days}
            style={{ width: 120 }}
            onChange={(v) => setDays(Number(v))}
            optionList={[
              { value: 7, label: '近 7 天' },
              { value: 14, label: '近 14 天' },
              { value: 30, label: '近 30 天' },
              { value: 90, label: '近 90 天' },
            ]}
          />
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
        </Space>
      </div>

      {/* Billing Formula & Dedup Notice */}
      <Banner
        type="info"
        fullMode={false}
        closeIcon={null}
        style={{ marginBottom: 14 }}
        description="精确四类分档计费：非缓存输入 + 缓存命中(折价) + 5m/1h缓存写 + 输出，自动按模型价目表与汇率折算 CNY；平台内置 AI（智能会话 / PRD 融合 / 文档导入 / AI 拆解 / QA 生成）已统一汇总入「平台内置 AI 引擎」，节点 CLI 已启用 message.id 幂等去重。"
      />

      {/* KPI Strip */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 12, marginBottom: 16 }}>
        <Card>
          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>总 Token 消耗（近 {days} 天）</div>
          <Typography.Title heading={3} style={{ margin: '6px 0 0' }}>
            {(overview?.total.total_tokens || 0).toLocaleString()}
          </Typography.Title>
          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
            入 {(overview?.total.input_tokens || 0).toLocaleString()} / 出 {(overview?.total.output_tokens || 0).toLocaleString()} · {overview?.total.records || 0} 次
          </div>
        </Card>
        <Card>
          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>折算人民币费用</div>
          <Typography.Title heading={3} style={{ margin: '6px 0 0', color: 'var(--semi-color-primary)' }}>
            ¥ {(overview?.total.cost_cny || 0).toFixed(4)}
          </Typography.Title>
          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
            缓存命中 {(overview?.total.cache_hit_pct || 0).toFixed(1)}%
            {(overview?.total.cache_saved_cny || 0) > 0 && ` · 省 ¥${(overview?.total.cache_saved_cny || 0).toFixed(2)}`}
          </div>
        </Card>
        {(overview?.by_source || []).map((src) => (
          <Card key={src.source}>
            <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>{SOURCE_LABELS[src.source] || src.source}</div>
            <Typography.Title heading={3} style={{ margin: '6px 0 0' }}>
              {src.total_tokens.toLocaleString()}
            </Typography.Title>
            <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
              ¥ {src.cost_cny.toFixed(4)} · {src.records} 次调用
            </div>
          </Card>
        ))}
      </div>

      <Tabs type="line">
        <TabPane tab="每日趋势与维度下钻" itemKey="trend">
          <Card title="近 14 日 Token 消耗趋势" style={{ marginBottom: 14 }}>
            <div style={{ display: 'flex', alignItems: 'flex-end', gap: 8, height: 150, paddingTop: 12 }}>
              {series.map((pt) => {
                const h = Math.max(4, Math.round((pt.total_tokens / maxTok) * 115));
                return (
                  <div key={pt.date} style={{ flex: 1, display: 'flex', flexDirection: 'column', alignItems: 'center' }}>
                    <div
                      title={`${pt.date}: ${pt.total_tokens.toLocaleString()} tokens (¥${pt.cost_cny})`}
                      style={{
                        width: '70%',
                        height: h,
                        background: 'var(--semi-color-primary)',
                        borderRadius: '4px 4px 0 0',
                        opacity: pt.total_tokens > 0 ? 0.9 : 0.2,
                      }}
                    />
                    <div style={{ fontSize: 10, color: 'var(--semi-color-text-2)', marginTop: 4 }}>{pt.date.slice(5)}</div>
                  </div>
                );
              })}
            </div>
          </Card>

          <Card
            title="多维 Token 费用下钻"
            headerExtraContent={
              <Select
                size="small"
                value={dim}
                style={{ width: 140 }}
                onChange={(v) => setDim(String(v))}
                optionList={[
                  { value: 'model', label: '按模型' },
                  { value: 'project', label: '按项目' },
                  { value: 'user', label: '按用户' },
                  { value: 'source', label: '按业务场景' },
                  { value: 'agent', label: '按执行节点' },
                  { value: 'requirement', label: '按需求' },
                ]}
              />
            }
          >
            <Table
              rowKey="key"
              size="small"
              pagination={false}
              dataSource={dimRows}
              columns={[
                { title: '维度项', dataIndex: 'label', render: (v) => <strong>{v}</strong> },
                { title: '调用数', dataIndex: 'records', width: 75, render: (v) => Number(v || 0).toLocaleString() },
                { title: '非缓存输入', dataIndex: 'input_tokens', render: (v) => Number(v).toLocaleString() },
                { title: '输出', dataIndex: 'output_tokens', render: (v) => Number(v).toLocaleString() },
                { title: '缓存读', dataIndex: 'cache_read', render: (v) => Number(v).toLocaleString() },
                { title: '缓存写', dataIndex: 'cache_write', render: (v) => Number(v).toLocaleString() },
                { title: '缓存命中率', dataIndex: 'cache_hit_pct', width: 95, render: (v) => `${Number(v || 0).toFixed(1)}%` },
                { title: '合计 Token', dataIndex: 'total_tokens', render: (v) => Number(v).toLocaleString() },
                { title: '折算费用 (CNY)', dataIndex: 'cost_cny', render: (v) => <strong>¥ {Number(v).toFixed(4)}</strong> },
              ]}
            />
          </Card>
        </TabPane>

        <TabPane tab={`订阅套餐 5h/7d 额度 (${quotas.length})`} itemKey="quotas">
          <Table
            rowKey="id"
            dataSource={quotas}
            pagination={false}
            columns={[
              { title: '节点', dataIndex: 'agent_id', render: (v) => <code>{v}</code> },
              { title: '订阅账号', dataIndex: 'account_email' },
              { title: '套餐档位', dataIndex: 'plan_tier', render: (v) => <Tag color="blue">{v}</Tag> },
              {
                title: '5 小时窗口水位',
                render: (_, r) => <Progress percent={Math.round(r.window_5h_pct)} showInfo style={{ width: 160 }} />,
              },
              {
                title: '7 天窗口水位',
                render: (_, r) => <Progress percent={Math.round(r.window_7d_pct)} showInfo style={{ width: 160 }} />,
              },
              {
                title: '登录态',
                render: (_, r) => <Tag color={r.login_expired ? 'red' : 'green'}>{r.login_expired ? '已过期' : '正常'}</Tag>,
              },
            ]}
          />
        </TabPane>

        <TabPane tab="研发效能与模型 ROI (DORA)" itemKey="efficiency">
          {eff && (
            <>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 12, marginBottom: 14 }}>
                <Card>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>交付周期中位数 (Lead Time)</div>
                  <Typography.Title heading={3} style={{ margin: '6px 0 0' }}>
                    {eff.median_lead_time_hours} h
                  </Typography.Title>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                    均值 {eff.avg_lead_time_hours}h · 交付 {eff.total_completed} 条需求
                  </div>
                </Card>
                <Card>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>AI 一次通过率（零返工）</div>
                  <Typography.Title heading={3} style={{ margin: '6px 0 0', color: 'var(--semi-color-success)' }}>
                    {eff.first_pass_rate_pct}%
                  </Typography.Title>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                    打回返工率 {eff.rework_rate_pct}%
                  </div>
                </Card>
                <Card>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>工作流人工介入 / 异常率</div>
                  <Typography.Title heading={3} style={{ margin: '6px 0 0', color: eff.attention_rate_pct > 25 ? 'var(--semi-color-warning)' : undefined }}>
                    {eff.attention_rate_pct}%
                  </Typography.Title>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                    异常/待介入 {eff.attention_runs} / 共 {eff.total_runs} 次运行
                  </div>
                </Card>
                <Card>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>统计窗口</div>
                  <Typography.Title heading={3} style={{ margin: '6px 0 0' }}>
                    近 {eff.days} 天
                  </Typography.Title>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                    对比不同大模型交付质量与单需求成本
                  </div>
                </Card>
              </div>
              <Card title="各模型研发性价比 (ROI) 对比">
                <Table
                  rowKey="model_name"
                  size="small"
                  pagination={false}
                  dataSource={eff.model_roi || []}
                  empty="近统计周期内暂无需求维度的模型计量数据"
                  columns={[
                    { title: '模型名称', dataIndex: 'model_name', render: (v) => <code>{v}</code> },
                    { title: '参与需求数', dataIndex: 'req_count' },
                    { title: '已交付需求', dataIndex: 'completed_count' },
                    {
                      title: '一次通过率',
                      dataIndex: 'first_pass_pct',
                      render: (v) => <Tag color={Number(v) >= 80 ? 'green' : Number(v) >= 50 ? 'orange' : 'red'}>{Number(v).toFixed(1)}%</Tag>,
                    },
                    { title: '单需求均价 (CNY)', dataIndex: 'avg_cost_cny', render: (v) => <strong>¥ {Number(v).toFixed(4)}</strong> },
                    { title: '累计费用 (CNY)', dataIndex: 'total_cost_cny', render: (v) => `¥ ${Number(v).toFixed(4)}` },
                    { title: '合计 Token', dataIndex: 'total_tokens', render: (v) => Number(v).toLocaleString() },
                  ]}
                />
              </Card>
            </>
          )}
        </TabPane>

        <TabPane tab={`预算熔断策略 (${policies.length})`} itemKey="budget">
          <Banner
            type="warning"
            fullMode={false}
            closeIcon={null}
            style={{ marginBottom: 12 }}
            description="防止 AI 陷入死循环烧穿额度：当单需求累计 / 项目单日 / 用户单月 / 全局单日消耗触达硬上限时，网关自动返回 429 熔断并立即暂停失控工作流释放槽位。"
          />
          {canManageBudget && (
            <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: 12 }}>
              <Button theme="solid" icon={<IconPlus />} onClick={() => setPolModal(true)}>
                新增预算熔断策略
              </Button>
            </div>
          )}
          <Table
            rowKey="id"
            pagination={false}
            dataSource={policies}
            columns={[
              { title: '策略名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
              {
                title: '作用范围',
                render: (_, r) => {
                  const labels: Record<string, string> = {
                    requirement: '单需求累计',
                    project_daily: '单项目每日',
                    user_monthly: '单用户每月',
                    global_daily: '全局每日',
                  };
                  return (
                    <Tag color="blue">
                      {labels[r.scope_type] || r.scope_type}
                      {r.scope_id > 0 ? ` #${r.scope_id}` : ' (通配)'}
                    </Tag>
                  );
                },
              },
              { title: 'Token 上限', dataIndex: 'max_tokens', render: (v) => (v > 0 ? Number(v).toLocaleString() : '不限') },
              { title: '费用上限 (CNY)', dataIndex: 'max_cost_cny', render: (v) => (v > 0 ? `¥ ${Number(v).toFixed(2)}` : '不限') },
              { title: '超限动作', dataIndex: 'hard_block', render: (v) => <Tag color={v ? 'red' : 'orange'}>{v ? '硬熔断并停工' : '仅软预警'}</Tag> },
              {
                title: '启用',
                render: (_, r) => (
                  <Switch
                    checked={r.enabled}
                    disabled={!canManageBudget}
                    onChange={async (checked) => {
                      await v1Api.updateBudgetPolicy(r.id, { enabled: checked });
                      load();
                    }}
                  />
                ),
              },
              ...(canManageBudget
                ? [
                    {
                      title: '操作',
                      width: 90,
                      render: (_: unknown, r: BudgetPolicyItem) => (
                        <Popconfirm title="确认删除此预算策略？" onConfirm={() => v1Api.deleteBudgetPolicy(r.id).then(load)}>
                          <Button size="small" type="danger" icon={<IconDelete />} />
                        </Popconfirm>
                      ),
                    },
                  ]
                : []),
            ]}
          />
          <Modal
            title="新增 Token / 费用预算熔断策略"
            visible={polModal}
            onCancel={() => setPolModal(false)}
            onOk={async () => {
              if (!polForm.name.trim()) {
                Toast.warning('请填写策略名称');
                return;
              }
              await v1Api.createBudgetPolicy(polForm);
              Toast.success('预算熔断策略已创建');
              setPolModal(false);
              load();
            }}
            width={520}
          >
            <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
              <div style={{ width: '100%' }}>
                <div style={{ marginBottom: 4 }}>策略名称 *</div>
                <Input value={polForm.name} onChange={(v) => setPolForm({ ...polForm, name: v })} placeholder="例如：单需求死循环熔断上限" />
              </div>
              <Space style={{ width: '100%' }}>
                <div style={{ flex: 1 }}>
                  <div style={{ marginBottom: 4 }}>作用范围</div>
                  <Select
                    style={{ width: '100%' }}
                    value={polForm.scope_type}
                    onChange={(v) => setPolForm({ ...polForm, scope_type: v as BudgetPolicyItem['scope_type'] })}
                    optionList={[
                      { value: 'requirement', label: '单需求累计' },
                      { value: 'project_daily', label: '单项目每日' },
                      { value: 'user_monthly', label: '单用户每月' },
                      { value: 'global_daily', label: '全局每日' },
                    ]}
                  />
                </div>
                <div style={{ width: 150 }}>
                  <div style={{ marginBottom: 4 }}>指定对象 ID (0=全部)</div>
                  <InputNumber min={0} style={{ width: '100%' }} value={polForm.scope_id} onChange={(v) => setPolForm({ ...polForm, scope_id: Number(v || 0) })} />
                </div>
              </Space>
              <Space style={{ width: '100%' }}>
                <div style={{ flex: 1 }}>
                  <div style={{ marginBottom: 4 }}>Token 上限 (0=不限)</div>
                  <InputNumber min={0} step={100000} style={{ width: '100%' }} value={polForm.max_tokens} onChange={(v) => setPolForm({ ...polForm, max_tokens: Number(v || 0) })} />
                </div>
                <div style={{ flex: 1 }}>
                  <div style={{ marginBottom: 4 }}>金额上限 CNY (0=不限)</div>
                  <InputNumber min={0} step={5} style={{ width: '100%' }} value={polForm.max_cost_cny} onChange={(v) => setPolForm({ ...polForm, max_cost_cny: Number(v || 0) })} />
                </div>
              </Space>
              <Space>
                <span>超限硬阻断并暂停失控工作流</span>
                <Switch checked={polForm.hard_block} onChange={(v) => setPolForm({ ...polForm, hard_block: v })} />
              </Space>
            </Space>
          </Modal>
        </TabPane>

        {maint && (
          <TabPane tab="存储清理与定时备份" itemKey="maintenance">
            <Card
              title="SQLite 数据留存与一致性压缩备份"
              headerExtraContent={
                <Button
                  theme="solid"
                  size="small"
                  loading={maintBusy}
                  onClick={async () => {
                    setMaintBusy(true);
                    try {
                      const r = await v1Api.runMaintenanceNow();
                      Toast.success(`维护完成：清理日志 ${r.deleted_logs} 条、指标 ${r.deleted_metrics} 条，备份 ${r.backup_file || '已更新'}`);
                      const st = await v1Api.getMaintenanceStatus();
                      setMaint(st);
                    } finally {
                      setMaintBusy(false);
                    }
                  }}
                >
                  立即执行清理并备份
                </Button>
              }
            >
              <Space wrap spacing="loose" style={{ marginBottom: 16 }}>
                <div>数据库大小：<strong>{(maint.db_size_bytes / 1024 / 1024).toFixed(2)} MB</strong> ({maint.db_driver || 'sqlite'})</div>
                <div>终端日志行：<strong>{maint.term_log_count.toLocaleString()}</strong> (保留 {maint.term_log_retention_days} 天)</div>
                <div>节点监控行：<strong>{maint.metric_count.toLocaleString()}</strong> (保留 {maint.metric_retention_days} 天)</div>
                <div>备份保留：<strong>{maint.backup_keep_days} 天</strong></div>
              </Space>
              {maint.last_run && (
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginBottom: 12 }}>
                  上次自动/手动执行：{maint.last_run.at}（清理日志 {maint.last_run.deleted_logs} 条，清理指标 {maint.last_run.deleted_metrics} 条，最新快照 {maint.last_run.backup_file || '-'}）
                </div>
              )}
              <Table
                rowKey="name"
                size="small"
                pagination={false}
                dataSource={maint.backups || []}
                empty="尚未生成压缩备份（每日自动巡检或点击右上角按钮立即生成）"
                columns={[
                  { title: '备份文件名', dataIndex: 'name', render: (v) => <code>{v}</code> },
                  { title: '压缩体积', dataIndex: 'size_bytes', render: (v) => `${(Number(v) / 1024).toFixed(1)} KB` },
                  { title: '生成时间', dataIndex: 'mod_time' },
                ]}
              />
            </Card>
          </TabPane>
        )}

        <TabPane tab="优先 API 滞回调度策略" itemKey="api-prefer">
          <Card style={{ maxWidth: 560 }}>
            <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
              <Space>
                <strong>当前生效状态：</strong>
                <Tag color={apiPref.active_now ? 'orange' : 'green'}>
                  {apiPref.active_now ? '已切换至 API 优先模式' : '正常订阅额度调度'}
                </Tag>
                <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>（当前最高 5h 水位：{max5h}%）</span>
              </Space>
              <Space>
                <span>开启自动水位滞回切换</span>
                <Switch checked={apiPref.enabled} onChange={(v) => setApiPref({ ...apiPref, enabled: v })} />
              </Space>
              <Space>
                <span>人工强制锁定 API 优先模式</span>
                <Switch checked={apiPref.force_api} onChange={(v) => setApiPref({ ...apiPref, force_api: v })} />
              </Space>
              <Space>
                <div>
                  <div>进入 API 优先阈值 (%)</div>
                  <InputNumber min={50} max={100} value={apiPref.enter_threshold_pct} onChange={(v) => setApiPref({ ...apiPref, enter_threshold_pct: Number(v) })} />
                </div>
                <div>
                  <div>退出回切阈值 (%)</div>
                  <InputNumber min={20} max={95} value={apiPref.exit_threshold_pct} onChange={(v) => setApiPref({ ...apiPref, exit_threshold_pct: Number(v) })} />
                </div>
              </Space>
              <Button
                theme="solid"
                onClick={async () => {
                  await v1Api.saveAPIPrefer(apiPref);
                  Toast.success('API 优先滞回策略已保存');
                  load();
                }}
              >
                保存策略
              </Button>
            </Space>
          </Card>
        </TabPane>
      </Tabs>
    </div>
  );
};
