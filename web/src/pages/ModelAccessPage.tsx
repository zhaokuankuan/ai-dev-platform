import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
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
import { IconBolt, IconDelete, IconEdit, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { ModelChannel, ModelPrice, v1Api } from '../api/v1';

export const ModelAccessPage: React.FC = () => {
  const [channels, setChannels] = useState<ModelChannel[]>([]);
  const [prices, setPrices] = useState<ModelPrice[]>([]);
  const [loading, setLoading] = useState(false);

  const [chModal, setChModal] = useState(false);
  const [editCh, setEditCh] = useState<ModelChannel | null>(null);
  const [chForm, setChForm] = useState({
    name: '',
    provider: 'openai',
    base_url: 'https://api.openai.com/v1',
    api_key: '',
    models_text: 'gpt-4o, gpt-4o-mini',
    enabled: true,
    is_default: false,
    balance_cny: 0,
    balance_alert_cny: 0,
    fallback_channel_ids: [] as number[],
    fallback_model_map_text: '',
    remark: '',
  });
  const [testingId, setTestingId] = useState<number | null>(null);

  const [priceModal, setPriceModal] = useState(false);
  const [editingPriceModel, setEditingPriceModel] = useState<string | null>(null);
  const [recalcBusy, setRecalcBusy] = useState(false);
  const [priceForm, setPriceForm] = useState({
    model_name: '',
    input_per_m: 3,
    output_per_m: 15,
    cache_read_per_m: 0.3,
    cache_write_5m_per_m: 3.75,
    cache_write_1h_per_m: 6,
    currency: 'USD',
    usd_to_cny: 7.25,
  });

  const openCreatePrice = () => {
    setEditingPriceModel(null);
    setPriceForm({
      model_name: '',
      input_per_m: 3,
      output_per_m: 15,
      cache_read_per_m: 0.3,
      cache_write_5m_per_m: 3.75,
      cache_write_1h_per_m: 6,
      currency: 'USD',
      usd_to_cny: 7.25,
    });
    setPriceModal(true);
  };

  const openEditPrice = (r: ModelPrice) => {
    setEditingPriceModel(r.model_name);
    setPriceForm({
      model_name: r.model_name,
      input_per_m: r.input_per_m,
      output_per_m: r.output_per_m,
      cache_read_per_m: r.cache_read_per_m,
      cache_write_5m_per_m: r.cache_write_5m_per_m,
      cache_write_1h_per_m: r.cache_write_1h_per_m,
      currency: r.currency || 'USD',
      usd_to_cny: r.usd_to_cny || 7.25,
    });
    setPriceModal(true);
  };

  const handleRecalculateCosts = async () => {
    setRecalcBusy(true);
    try {
      const res = await v1Api.recalculateModelPrices();
      Toast.success(`已按当前价目表重算历史费用，更新 ${res.updated_count} 条计量记录`);
    } finally {
      setRecalcBusy(false);
    }
  };

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [chs, prs] = await Promise.all([v1Api.listModelChannels(), v1Api.listModelPrices()]);
      setChannels(chs);
      setPrices(prs);
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const openCreateChannel = () => {
    setEditCh(null);
    setChForm({
      name: '',
      provider: 'openai',
      base_url: 'https://api.openai.com/v1',
      api_key: '',
      models_text: 'gpt-4o, gpt-4o-mini',
      enabled: true,
      is_default: false,
      balance_cny: 0,
      balance_alert_cny: 0,
      fallback_channel_ids: [],
      fallback_model_map_text: '',
      remark: '',
    });
    setChModal(true);
  };

  const openEditChannel = (ch: ModelChannel) => {
    setEditCh(ch);
    const mapLines = Object.entries(ch.fallback_model_map || {}).map(([k, v]) => `${k}=${v}`).join('\n');
    setChForm({
      name: ch.name,
      provider: ch.provider,
      base_url: ch.base_url,
      api_key: '',
      models_text: (ch.models || []).join(', '),
      enabled: ch.enabled,
      is_default: ch.is_default,
      balance_cny: ch.balance_cny,
      balance_alert_cny: ch.balance_alert_cny || 0,
      fallback_channel_ids: ch.fallback_channel_ids || [],
      fallback_model_map_text: mapLines,
      remark: ch.remark,
    });
    setChModal(true);
  };

  const saveChannel = async () => {
    if (!chForm.name.trim()) {
      Toast.warning('请填写渠道名称');
      return;
    }
    const models = chForm.models_text
      .split(/[,，\n]/)
      .map((s) => s.trim())
      .filter(Boolean);
    const fbMap: Record<string, string> = {};
    chForm.fallback_model_map_text
      .split('\n')
      .map((l) => l.trim())
      .filter(Boolean)
      .forEach((line) => {
        const idx = line.indexOf('=');
        if (idx > 0) {
          const k = line.slice(0, idx).trim();
          const v = line.slice(idx + 1).trim();
          if (k && v) fbMap[k] = v;
        }
      });
    const payload: Record<string, unknown> = {
      name: chForm.name.trim(),
      provider: chForm.provider,
      base_url: chForm.base_url.trim(),
      models,
      enabled: chForm.enabled,
      is_default: chForm.is_default,
      balance_cny: chForm.balance_cny,
      balance_alert_cny: chForm.balance_alert_cny,
      fallback_channel_ids: chForm.fallback_channel_ids,
      fallback_model_map: fbMap,
      remark: chForm.remark,
    };
    if (chForm.api_key.trim()) payload.api_key = chForm.api_key.trim();
    if (editCh) {
      await v1Api.updateModelChannel(editCh.id, payload);
      Toast.success('渠道已更新');
    } else {
      await v1Api.createModelChannel(payload);
      Toast.success('渠道已创建');
    }
    setChModal(false);
    load();
  };

  const testChannel = async (ch: ModelChannel) => {
    setTestingId(ch.id);
    try {
      const res = await v1Api.testModelChannel({ channel_id: ch.id, model_name: ch.models?.[0] });
      if (res.ok) {
        Toast.success(`连通成功 (${res.latency_ms}ms)`);
      } else {
        Toast.error(`连通失败: ${res.error || '未知错误'}`);
      }
    } catch {
      // handled by http interceptor
    } finally {
      setTestingId(null);
    }
  };

  const savePrice = async () => {
    if (!priceForm.model_name.trim()) {
      Toast.warning('请填写模型名');
      return;
    }
    await v1Api.upsertModelPrice(priceForm);
    Toast.success('模型价目已保存');
    setPriceModal(false);
    load();
  };

  const origin = window.location.origin;

  return (
    <div>
      <div className="page-toolbar">
        <Typography.Title heading={4} style={{ margin: 0 }}>
          模型接入与价目管理
        </Typography.Title>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          <Button theme="solid" icon={<IconPlus />} onClick={openCreateChannel}>
            新增模型渠道
          </Button>
        </Space>
      </div>

      <Tabs type="line">
        <TabPane tab={`模型渠道 (${channels.length})`} itemKey="channels">
          <Table
            rowKey="id"
            loading={loading}
            dataSource={channels}
            pagination={false}
            columns={[
              {
                title: '渠道名称',
                render: (_, r) => (
                  <Space>
                    <strong>{r.name}</strong>
                    {r.is_default && <Tag color="blue" size="small">默认</Tag>}
                  </Space>
                ),
              },
              {
                title: '协议',
                dataIndex: 'provider',
                render: (v) => (
                  <Tag color={v === 'anthropic' ? 'orange' : v === 'openai' ? 'green' : 'purple'}>
                    {v === 'builtin_mock' ? '内置演示引擎' : v}
                  </Tag>
                ),
              },
              { title: 'Base URL', dataIndex: 'base_url', render: (v) => <code>{v || '内置本地'}</code> },
              {
                title: '支持模型',
                render: (_, r) => (
                  <Space wrap>
                    {(r.models || []).map((m) => (
                      <Tag key={m} size="small" type="light">{m}</Tag>
                    ))}
                  </Space>
                ),
              },
              {
                title: '容灾降级链',
                render: (_, r) => {
                  const fbs = r.fallback_channel_ids || [];
                  if (!fbs.length) return <span style={{ color: 'var(--semi-color-text-2)', fontSize: 12 }}>未配置</span>;
                  return (
                    <Space wrap spacing={4}>
                      {fbs.map((fid) => {
                        const target = channels.find((c) => c.id === fid);
                        return (
                          <Tag key={fid} size="small" color="cyan">
                            → {target ? target.name : `#${fid}`}
                          </Tag>
                        );
                      })}
                    </Space>
                  );
                },
              },
              {
                title: '健康与状态',
                render: (_, r) => (
                  <Space vertical align="start" spacing={2}>
                    <Space spacing={4}>
                      <Tag color={r.enabled ? 'green' : 'grey'}>{r.enabled ? '已启用' : '已停用'}</Tag>
                      {r.in_cooldown && <Tag color="red">冷却中 (5m)</Tag>}
                    </Space>
                    {r.stats && r.stats.total_10m > 0 && (
                      <span style={{ fontSize: 11, color: r.stats.err_10m > 0 ? 'var(--semi-color-danger)' : 'var(--semi-color-text-2)' }}>
                        10m: {r.stats.total_10m}次 / 异常{r.stats.err_10m} (429:{r.stats.rate_429_10m})
                      </span>
                    )}
                    {r.last_error_msg && (
                      <span style={{ fontSize: 11, color: 'var(--semi-color-danger)', maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={r.last_error_msg}>
                        {r.last_error_msg}
                      </span>
                    )}
                  </Space>
                ),
              },
              {
                title: '操作',
                width: 260,
                render: (_, r) => (
                  <Space>
                    <Button size="small" icon={<IconBolt />} loading={testingId === r.id} onClick={() => testChannel(r)}>
                      实测
                    </Button>
                    {r.in_cooldown && (
                      <Button
                        size="small"
                        type="warning"
                        onClick={async () => {
                          await v1Api.clearChannelCooldown(r.id);
                          Toast.success('已手动解除该渠道冷却状态');
                          load();
                        }}
                      >
                        解冷
                      </Button>
                    )}
                    <Button size="small" icon={<IconEdit />} onClick={() => openEditChannel(r)} />
                    <Popconfirm title="确认删除此渠道？" onConfirm={() => v1Api.deleteModelChannel(r.id).then(load)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>

        <TabPane tab={`四类 Token 价目表 (${prices.length})`} itemKey="prices">
          <Banner
            type="info"
            fullMode={false}
            closeIcon={null}
            style={{ marginBottom: 12 }}
            description="计费公式：(非缓存输入 × 输入价 + 输出 × 输出价 + 缓存读 × 缓存读价 + 5m缓存写 × 5m写价 + 1h缓存写 × 1h写价) ÷ 1,000,000，外币按汇率统一折算 CNY。OpenAI/Codex/Gemini 渠道会自动从 prompt_tokens 中剥离 cached_tokens 避免缓存重复计费。"
          />
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <Popconfirm
              title="按当前价目表重算所有历史 Token 费用？"
              content="会使用当前配置的单价与汇率重新核算已记录的费用。"
              onConfirm={handleRecalculateCosts}
            >
              <Button size="small" theme="light" icon={<IconRefresh />} loading={recalcBusy}>
                重算历史费用
              </Button>
            </Popconfirm>
            <Button theme="solid" size="small" icon={<IconPlus />} onClick={openCreatePrice}>
              新增价目
            </Button>
          </div>
          <Table
            rowKey="id"
            dataSource={prices}
            pagination={false}
            columns={[
              { title: '模型名', dataIndex: 'model_name', render: (v) => <code>{v}</code> },
              { title: '输入 (/1M)', dataIndex: 'input_per_m' },
              { title: '输出 (/1M)', dataIndex: 'output_per_m' },
              { title: '缓存读 (/1M)', dataIndex: 'cache_read_per_m' },
              { title: '5m 缓存写 (/1M)', dataIndex: 'cache_write_5m_per_m' },
              { title: '1h 缓存写 (/1M)', dataIndex: 'cache_write_1h_per_m' },
              { title: '币种 / 汇率', render: (_, r) => (r.currency === 'CNY' ? 'CNY (直算)' : `${r.currency} (×${r.usd_to_cny})`) },
              {
                title: '操作',
                width: 110,
                render: (_, r) => (
                  <Space spacing={4}>
                    <Button size="small" icon={<IconEdit />} onClick={() => openEditPrice(r)} />
                    <Popconfirm title="删除该模型价目？" onConfirm={() => v1Api.deleteModelPrice(r.id).then(load)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>

        <TabPane tab="内置 LLM 反向代理网关 (/proxy/v1)" itemKey="proxy">
          <Card>
            <Banner
              type="info"
              fullMode={false}
              description="内置可选 LLM 反向代理网关：CLI 节点或第三方工具只需将 Base URL 指向本平台 /proxy/v1，即可自动完成鉴权、上游转发与四类 Token 精确入账。"
              style={{ marginBottom: 16 }}
            />
            <Typography.Title heading={6}>OpenAI 兼容接入</Typography.Title>
            <pre style={{ background: 'var(--app-subtle-bg)', padding: 12, borderRadius: 6, overflowX: 'auto' }}>
{`OPENAI_BASE_URL=${origin}/proxy/v1
OPENAI_API_KEY=<你的平台登录 JWT 或通道 Key>
# POST ${origin}/proxy/v1/chat/completions`}
            </pre>
            <Typography.Title heading={6} style={{ marginTop: 16 }}>Anthropic / Claude Code 兼容接入</Typography.Title>
            <pre style={{ background: 'var(--app-subtle-bg)', padding: 12, borderRadius: 6, overflowX: 'auto' }}>
{`ANTHROPIC_BASE_URL=${origin}/proxy
ANTHROPIC_API_KEY=<你的平台登录 JWT 或通道 Key>
# POST ${origin}/proxy/v1/messages`}
            </pre>
          </Card>
        </TabPane>
      </Tabs>

      <Modal title={editCh ? '编辑模型渠道' : '新增模型渠道'} visible={chModal} onOk={saveChannel} onCancel={() => setChModal(false)} width={560}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>渠道名称 *</div>
            <Input value={chForm.name} onChange={(v) => setChForm({ ...chForm, name: v })} placeholder="例如：公司 Anthropic / OpenRouter" />
          </div>
          <Space style={{ width: '100%' }}>
            <div>
              <div style={{ marginBottom: 4 }}>协议类型</div>
              <Select
                style={{ width: 180 }}
                value={chForm.provider}
                onChange={(v) => setChForm({ ...chForm, provider: String(v) })}
                optionList={[
                  { value: 'openai', label: 'OpenAI 兼容 (DeepSeek/OpenRouter)' },
                  { value: 'anthropic', label: 'Anthropic Messages' },
                  { value: 'builtin_mock', label: '内置本地演示引擎' },
                ]}
              />
            </div>
            <div style={{ flex: 1 }}>
              <div style={{ marginBottom: 4 }}>设为默认渠道</div>
              <Switch checked={chForm.is_default} onChange={(v) => setChForm({ ...chForm, is_default: v })} />
            </div>
            <div>
              <div style={{ marginBottom: 4 }}>启用</div>
              <Switch checked={chForm.enabled} onChange={(v) => setChForm({ ...chForm, enabled: v })} />
            </div>
          </Space>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>Base URL</div>
            <Input value={chForm.base_url} onChange={(v) => setChForm({ ...chForm, base_url: v })} placeholder="https://api.openai.com/v1" />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>API Key {editCh ? '（留空保持不变）' : ''}</div>
            <Input mode="password" value={chForm.api_key} onChange={(v) => setChForm({ ...chForm, api_key: v })} placeholder="sk-..." />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>模型列表（逗号分隔）</div>
            <Input value={chForm.models_text} onChange={(v) => setChForm({ ...chForm, models_text: v })} placeholder="claude-sonnet-4-6, gpt-4o, deepseek-chat" />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>429/5xx 自动降级备选渠道（按顺序故障转移）</div>
            <Select
              multiple
              style={{ width: '100%' }}
              value={chForm.fallback_channel_ids}
              onChange={(v) => setChForm({ ...chForm, fallback_channel_ids: (Array.isArray(v) ? v : []).map(Number) })}
              placeholder="选择主渠道限流/故障时自动切换的备选渠道"
              optionList={channels
                .filter((c) => !editCh || c.id !== editCh.id)
                .map((c) => ({ value: c.id, label: `${c.name} (${c.provider})` }))}
            />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>降级模型名映射（每行 原模型=备选模型，支持 *=默认备选模型）</div>
            <Input
              value={chForm.fallback_model_map_text}
              onChange={(v) => setChForm({ ...chForm, fallback_model_map_text: v })}
              placeholder="gemini-4-neon=claude-sonnet-4-6"
            />
          </div>
          <Space style={{ width: '100%' }}>
            <div style={{ flex: 1 }}>
              <div style={{ marginBottom: 4 }}>账户余额 (CNY)</div>
              <InputNumber style={{ width: '100%' }} value={chForm.balance_cny} onChange={(v) => setChForm({ ...chForm, balance_cny: Number(v || 0) })} />
            </div>
            <div style={{ flex: 1 }}>
              <div style={{ marginBottom: 4 }}>低余额告警阈值 (CNY，0=不告警)</div>
              <InputNumber style={{ width: '100%' }} value={chForm.balance_alert_cny} onChange={(v) => setChForm({ ...chForm, balance_alert_cny: Number(v || 0) })} />
            </div>
          </Space>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>备注</div>
            <Input value={chForm.remark} onChange={(v) => setChForm({ ...chForm, remark: v })} />
          </div>
        </Space>
      </Modal>

      <Modal
        title={editingPriceModel ? `编辑模型价目：${editingPriceModel}` : '新增模型单价（每 100 万 Token）'}
        visible={priceModal}
        onOk={savePrice}
        onCancel={() => setPriceModal(false)}
        width={520}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>模型名称 *</div>
            <Input value={priceForm.model_name} onChange={(v) => setPriceForm({ ...priceForm, model_name: v })} placeholder="例如：claude-sonnet-4-6" />
          </div>
          <Space wrap>
            <div>
              <div>输入单价</div>
              <InputNumber value={priceForm.input_per_m} onChange={(v) => setPriceForm({ ...priceForm, input_per_m: Number(v) })} />
            </div>
            <div>
              <div>输出单价</div>
              <InputNumber value={priceForm.output_per_m} onChange={(v) => setPriceForm({ ...priceForm, output_per_m: Number(v) })} />
            </div>
            <div>
              <div>缓存读</div>
              <InputNumber value={priceForm.cache_read_per_m} onChange={(v) => setPriceForm({ ...priceForm, cache_read_per_m: Number(v) })} />
            </div>
            <div>
              <div>5m 缓存写</div>
              <InputNumber value={priceForm.cache_write_5m_per_m} onChange={(v) => setPriceForm({ ...priceForm, cache_write_5m_per_m: Number(v) })} />
            </div>
            <div>
              <div>1h 缓存写</div>
              <InputNumber value={priceForm.cache_write_1h_per_m} onChange={(v) => setPriceForm({ ...priceForm, cache_write_1h_per_m: Number(v) })} />
            </div>
            <div>
              <div>币种</div>
              <Select
                style={{ width: 90 }}
                value={priceForm.currency}
                onChange={(v) => setPriceForm({ ...priceForm, currency: String(v) })}
                optionList={[{ value: 'USD', label: 'USD' }, { value: 'CNY', label: 'CNY' }]}
              />
            </div>
            <div>
              <div>汇率</div>
              <InputNumber value={priceForm.usd_to_cny} onChange={(v) => setPriceForm({ ...priceForm, usd_to_cny: Number(v) })} />
            </div>
          </Space>
        </Space>
      </Modal>
    </div>
  );
};
