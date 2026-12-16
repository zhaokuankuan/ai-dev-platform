import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  InputNumber,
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
import { IconRefresh } from '@douyinfe/semi-icons';
import { PlanQuotaItem, v1Api } from '../api/v1';

const SOURCE_LABELS: Record<string, string> = {
  api_engine: '平台内置 AI 引擎',
  llm_proxy: 'LLM 反向代理',
  cli_jsonl: '节点 CLI 采集',
};

export const UsagePage: React.FC = () => {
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

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [ov, sr, dr, ql, ap] = await Promise.all([
        v1Api.usageOverview(days),
        v1Api.usageSeries(Math.min(days, 14)),
        v1Api.usageByDimension(dim, days),
        v1Api.listPlanLimits(),
        v1Api.getAPIPrefer(),
      ]);
      setOverview(ov);
      setSeries(sr.items || []);
      setDimRows(dr.items || []);
      setQuotas(ql.items || []);
      if (ap.policy) setApiPref(ap.policy);
      setMax5h(ap.max_5h_pct || 0);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [days, dim]);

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
