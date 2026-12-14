import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Banner,
  Button,
  Checkbox,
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
  Typography,
} from '@douyinfe/semi-ui';
import { IconBolt, IconComment, IconDelete, IconEdit, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { useNavigate } from 'react-router-dom';
import { api, ProjectItem } from '../api/client';
import { IMChannelItem, v1Api } from '../api/v1';

interface MentionRule {
  from_user_name: string;
  to_mention: string;
  note?: string;
}

type EnrichedIMChannel = IMChannelItem & { mention_rules?: MentionRule[] };

export const IMNotifyPage: React.FC = () => {
  const navigate = useNavigate();
  const [channels, setChannels] = useState<EnrichedIMChannel[]>([]);
  const [eventCatalog, setEventCatalog] = useState<{ key: string; label: string; group: string }[]>([]);
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [loading, setLoading] = useState(false);

  const [modalOpen, setModalOpen] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [form, setForm] = useState({
    name: '',
    platform: 'feishu',
    mode: 'webhook',
    webhook_url: '',
    webhook_secret: '',
    keyword: '',
    app_id: '',
    app_secret: '',
    default_chat_project_id: 0,
    enabled: true,
    events: [] as string[],
    mention_rules: [] as MentionRule[],
  });

  const [simTarget, setSimTarget] = useState<EnrichedIMChannel | null>(null);
  const [simSender, setSimSender] = useState('产品经理张三');
  const [simText, setSimText] = useState('@机器人 请帮我把登录页增加验证码功能拆成一条需求草稿');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [chs, projs, evs] = await Promise.all([
        v1Api.listIMChannels(),
        api.myProjects(),
        v1Api.listIMEventCatalog().catch(() => ({ events: [] })),
      ]);
      setChannels(chs.items || []);
      setProjects(projs || []);
      setEventCatalog(evs.events?.length ? evs.events : chs.event_catalog || []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const groupedEvents = useMemo(() => {
    const map = new Map<string, { key: string; label: string; group: string }[]>();
    for (const ev of eventCatalog) {
      const grp = ev.group || '其它';
      map.set(grp, [...(map.get(grp) || []), ev]);
    }
    return Array.from(map.entries());
  }, [eventCatalog]);

  const openCreate = () => {
    setEditingId(null);
    setForm({
      name: '',
      platform: 'feishu',
      mode: 'webhook',
      webhook_url: '',
      webhook_secret: '',
      keyword: '',
      app_id: '',
      app_secret: '',
      default_chat_project_id: 0,
      enabled: true,
      events: eventCatalog.map((e) => e.key),
      mention_rules: [],
    });
    setModalOpen(true);
  };

  const openEdit = (ch: EnrichedIMChannel) => {
    setEditingId(ch.id);
    setForm({
      name: ch.name || '',
      platform: ch.platform || 'feishu',
      mode: ch.mode || 'webhook',
      webhook_url: ch.webhook_url || '',
      webhook_secret: '',
      keyword: ch.keyword || '',
      app_id: ch.app_id || '',
      app_secret: '',
      default_chat_project_id: ch.default_chat_project_id || 0,
      enabled: ch.enabled,
      events: Array.isArray(ch.events) ? [...ch.events] : [],
      mention_rules: Array.isArray(ch.mention_rules) ? ch.mention_rules.map((r) => ({ ...r })) : [],
    });
    setModalOpen(true);
  };

  const handleSave = async () => {
    if (!form.name.trim()) {
      Toast.warning('请填写通道名称');
      return;
    }
    const payload: Record<string, unknown> = {
      name: form.name.trim(),
      platform: form.platform,
      mode: form.mode,
      webhook_url: form.webhook_url.trim(),
      keyword: form.keyword.trim(),
      app_id: form.app_id.trim(),
      default_chat_project_id: form.default_chat_project_id || 0,
      enabled: form.enabled,
      events: form.events,
      mention_rules: form.mention_rules.filter((r) => r.from_user_name.trim() && r.to_mention.trim()),
    };
    if (form.webhook_secret.trim()) payload.webhook_secret = form.webhook_secret.trim();
    if (form.app_secret.trim()) payload.app_secret = form.app_secret.trim();

    if (editingId) {
      await v1Api.updateIMChannel(editingId, payload);
      Toast.success('IM 通道配置已更新');
    } else {
      await v1Api.createIMChannel(payload);
      Toast.success('IM 通道已创建');
    }
    setModalOpen(false);
    load();
  };

  const handleTest = async (ch: EnrichedIMChannel) => {
    const res = await v1Api.testIMChannel(ch.id);
    if (res.ok) Toast.success(res.message || '测试成功');
    else Toast.error(res.error || '发送失败');
    load();
  };

  const handleSimulateInbound = async () => {
    if (!simTarget || !simText.trim()) return;
    const res = await v1Api.simulateIMInbound(simTarget.id, simSender, simText);
    Toast.success(`已通过 ${simTarget.platform} 路由至智能会话「${res.chat.title}」`);
    setSimTarget(null);
    navigate('/smart-chat');
  };

  return (
    <div>
      <div className="page-toolbar">
        <Space>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            飞书 / 钉钉群机器人双向协同中心
          </Typography.Title>
          <Tag color="blue" type="light">支持 {eventCatalog.length || 16} 类细粒度事件 + @ 替换规则</Tag>
        </Space>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button theme="solid" icon={<IconPlus />} onClick={openCreate}>新增 IM 通道</Button>
        </Space>
      </div>

      <Banner
        type="info"
        fullMode={false}
        style={{ marginBottom: 14 }}
        description="支持「16 类细粒度事件订阅 + 自定义 @ 人员替换规则 + 加签 Webhook 推送」与「飞书/钉钉双向长连接」。每位成员还可在「账号与系统设置 → 个人账号」配置最多 5 条个人私有推送通道。"
      />

      <Table
        rowKey="id"
        loading={loading}
        dataSource={channels}
        pagination={false}
        columns={[
          { title: '通道名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
          {
            title: '平台 / 模式',
            render: (_, r) => (
              <Space spacing={4}>
                <Tag color={r.platform === 'feishu' ? 'blue' : 'cyan'}>{r.platform === 'feishu' ? '飞书' : '钉钉'}</Tag>
                <Tag color={r.mode === 'bot_ws' ? 'purple' : 'green'} type="light">
                  {r.mode === 'bot_ws' ? '双向 Bot' : 'Webhook'}
                </Tag>
              </Space>
            ),
          },
          {
            title: '订阅事件 / @ 规则',
            render: (_, r) => (
              <Space spacing={4}>
                <Tag size="small" color="indigo" type="light">
                  {r.events && r.events.length > 0 ? `${r.events.length} 类事件` : '全部事件'}
                </Tag>
                {(r.mention_rules?.length || 0) > 0 && (
                  <Tag size="small" color="orange" type="light">
                    {r.mention_rules?.length} 条 @ 替换
                  </Tag>
                )}
              </Space>
            ),
          },
          { title: '状态', dataIndex: 'last_status', render: (v) => <Tag>{v || 'ready'}</Tag> },
          {
            title: '启用',
            render: (_, r) => (
              <Switch checked={r.enabled} onChange={(v) => v1Api.updateIMChannel(r.id, { enabled: v }).then(load)} />
            ),
          },
          {
            title: '操作',
            width: 310,
            render: (_, r) => (
              <Space spacing={4}>
                <Button size="small" icon={<IconEdit />} onClick={() => openEdit(r)}>配置</Button>
                <Button size="small" icon={<IconBolt />} onClick={() => handleTest(r)}>实测</Button>
                <Button size="small" icon={<IconComment />} onClick={() => setSimTarget(r)}>模拟入站</Button>
                <Popconfirm title="删除此 IM 通道？" onConfirm={() => v1Api.deleteIMChannel(r.id).then(load)}>
                  <Button size="small" type="danger" icon={<IconDelete />} />
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />

      <Modal
        title={editingId ? '编辑飞书 / 钉钉通道配置' : '新增飞书 / 钉钉通道'}
        visible={modalOpen}
        onOk={handleSave}
        onCancel={() => setModalOpen(false)}
        width={680}
        bodyStyle={{ maxHeight: '72vh', overflowY: 'auto' }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={form.name} onChange={(v) => setForm({ ...form, name: v })} placeholder="通道名称（如：研发交付群机器人） *" />
          <Space wrap>
            <Select
              style={{ width: 150 }}
              value={form.platform}
              onChange={(v) => setForm({ ...form, platform: String(v) })}
              optionList={[
                { value: 'feishu', label: '飞书 (Feishu)' },
                { value: 'dingtalk', label: '钉钉 (DingTalk)' },
              ]}
            />
            <Select
              style={{ width: 210 }}
              value={form.mode}
              onChange={(v) => setForm({ ...form, mode: String(v) })}
              optionList={[
                { value: 'webhook', label: '单向加签 Webhook 通知' },
                { value: 'bot_ws', label: '双向长连接 Bot -> SmartChat' },
              ]}
            />
            <Select
              style={{ width: 220 }}
              placeholder="群聊默认关联项目（可选）"
              showClear
              value={form.default_chat_project_id || undefined}
              onChange={(v) => setForm({ ...form, default_chat_project_id: v ? Number(v) : 0 })}
              optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
            />
          </Space>
          <Input value={form.webhook_url} onChange={(v) => setForm({ ...form, webhook_url: v })} placeholder="Webhook URL（Webhook 模式必填）" />
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
            <Input
              mode="password"
              value={form.webhook_secret}
              onChange={(v) => setForm({ ...form, webhook_secret: v })}
              placeholder={editingId ? '加签密钥 Secret（留空保持不变）' : '加签密钥 Secret（HMAC-SHA256）'}
            />
            <Input value={form.keyword} onChange={(v) => setForm({ ...form, keyword: v })} placeholder="自定义安全关键词（可选）" />
          </div>
          {form.mode === 'bot_ws' && (
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
              <Input value={form.app_id} onChange={(v) => setForm({ ...form, app_id: v })} placeholder="飞书 App ID / 钉钉 Client ID" />
              <Input mode="password" value={form.app_secret} onChange={(v) => setForm({ ...form, app_secret: v })} placeholder="App Secret / Client Secret" />
            </div>
          )}

          {/* P2.1: 16-Event Fine-Grained Subscription Matrix */}
          <div style={{ width: '100%', padding: 12, borderRadius: 8, background: 'var(--app-subtle-bg)', border: '1px solid var(--app-border)' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
              <strong style={{ fontSize: 12.5 }}>
                细粒度推送事件订阅（已选 {form.events.length} / {eventCatalog.length} 类）
              </strong>
              <Space spacing={6}>
                <Button size="small" theme="borderless" onClick={() => setForm({ ...form, events: eventCatalog.map((e) => e.key) })}>
                  全选
                </Button>
                <Button size="small" theme="borderless" onClick={() => setForm({ ...form, events: [] })}>
                  清空
                </Button>
              </Space>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {groupedEvents.map(([grp, evs]) => (
                <div key={grp}>
                  <div style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--semi-color-text-2)', marginBottom: 4 }}>{grp}</div>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6 }}>
                    {evs.map((ev) => (
                      <Checkbox
                        key={ev.key}
                        checked={form.events.includes(ev.key)}
                        onChange={(e) => {
                          const next = e.target.checked
                            ? Array.from(new Set([...form.events, ev.key]))
                            : form.events.filter((k) => k !== ev.key);
                          setForm({ ...form, events: next });
                        }}
                      >
                        <span style={{ fontSize: 12 }}>{ev.label}</span>
                      </Checkbox>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* P2.1: @ Mention Replacement Rules */}
          <div style={{ width: '100%', padding: 12, borderRadius: 8, background: 'var(--app-subtle-bg)', border: '1px solid var(--app-border)' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
              <div>
                <strong style={{ fontSize: 12.5 }}>@ 提及替换规则</strong>
                <div style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)' }}>
                  推送消息正文出现平台昵称或「@昵称」时，自动替换为飞书 open_id 标签或钉钉手机号 @
                </div>
              </div>
              <Button
                size="small"
                icon={<IconPlus />}
                onClick={() =>
                  setForm({
                    ...form,
                    mention_rules: [...form.mention_rules, { from_user_name: '', to_mention: '', note: '' }],
                  })
                }
              >
                添加规则
              </Button>
            </div>
            {form.mention_rules.length === 0 ? (
              <Typography.Text type="tertiary" size="small">暂无 @ 替换规则</Typography.Text>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {form.mention_rules.map((rule, idx) => (
                  <div key={idx} style={{ display: 'grid', gridTemplateColumns: '1fr 1.6fr auto', gap: 6, alignItems: 'center' }}>
                    <Input
                      size="small"
                      placeholder="平台用户名/昵称（如 张三）"
                      value={rule.from_user_name}
                      onChange={(v) => {
                        const arr = [...form.mention_rules];
                        arr[idx] = { ...arr[idx], from_user_name: v };
                        setForm({ ...form, mention_rules: arr });
                      }}
                    />
                    <Input
                      size="small"
                      placeholder='替换为（如 <at user_id="ou_xxx">张三</at> 或 @138xxxx）'
                      value={rule.to_mention}
                      onChange={(v) => {
                        const arr = [...form.mention_rules];
                        arr[idx] = { ...arr[idx], to_mention: v };
                        setForm({ ...form, mention_rules: arr });
                      }}
                    />
                    <Button
                      size="small"
                      type="danger"
                      theme="borderless"
                      icon={<IconDelete />}
                      onClick={() => setForm({ ...form, mention_rules: form.mention_rules.filter((_, i) => i !== idx) })}
                    />
                  </div>
                ))}
              </div>
            )}
          </div>
        </Space>
      </Modal>

      <Modal
        title={`模拟 ${simTarget?.platform === 'feishu' ? '飞书' : '钉钉'} 群内 @Bot 入站消息`}
        visible={!!simTarget}
        onOk={handleSimulateInbound}
        onCancel={() => setSimTarget(null)}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={simSender} onChange={setSimSender} placeholder="群成员昵称" />
          <TextArea rows={4} value={simText} onChange={setSimText} />
        </Space>
      </Modal>
    </div>
  );
};
