import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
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
import { IconBolt, IconComment, IconDelete, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { useNavigate } from 'react-router-dom';
import { api, ProjectItem } from '../api/client';
import { IMChannelItem, v1Api } from '../api/v1';

export const IMNotifyPage: React.FC = () => {
  const navigate = useNavigate();
  const [channels, setChannels] = useState<IMChannelItem[]>([]);
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [loading, setLoading] = useState(false);

  const [createOpen, setCreateOpen] = useState(false);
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
  });

  const [simTarget, setSimTarget] = useState<IMChannelItem | null>(null);
  const [simSender, setSimSender] = useState('产品经理张三');
  const [simText, setSimText] = useState('@机器人 请帮我把登录页增加验证码功能拆成一条需求草稿');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [chs, projs] = await Promise.all([v1Api.listIMChannels(), api.myProjects()]);
      setChannels(chs.items || []);
      setProjects(projs || []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const handleCreate = async () => {
    if (!form.name.trim()) {
      Toast.warning('请填写通道名称');
      return;
    }
    await v1Api.createIMChannel(form);
    Toast.success('IM 通道已创建');
    setCreateOpen(false);
    load();
  };

  const handleTest = async (ch: IMChannelItem) => {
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
        <Typography.Title heading={4} style={{ margin: 0 }}>
          飞书 / 钉钉群机器人双向协同中心
        </Typography.Title>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button theme="solid" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>新增 IM 通道</Button>
        </Space>
      </div>

      <Banner
        type="info"
        fullMode={false}
        style={{ marginBottom: 14 }}
        description="支持「加签 Webhook 通知推送」（需求流转/阻塞提醒/24h 战报）与「飞书 WebSocket / 钉钉 Stream 双向长连接」（群内 @机器人 自动路由进 SmartChat 并标记来源）。"
      />

      <Table
        rowKey="id"
        loading={loading}
        dataSource={channels}
        pagination={false}
        columns={[
          { title: '通道名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
          {
            title: '平台',
            dataIndex: 'platform',
            render: (v) => <Tag color={v === 'feishu' ? 'blue' : 'cyan'}>{v === 'feishu' ? '飞书' : '钉钉'}</Tag>,
          },
          {
            title: '模式',
            dataIndex: 'mode',
            render: (v) => <Tag color={v === 'bot_ws' ? 'purple' : 'green'}>{v === 'bot_ws' ? '双向 Bot 长连接' : '加签 Webhook'}</Tag>,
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
            width: 280,
            render: (_, r) => (
              <Space>
                <Button size="small" icon={<IconBolt />} onClick={() => handleTest(r)}>实测推送</Button>
                <Button size="small" icon={<IconComment />} onClick={() => setSimTarget(r)}>模拟 @Bot 入站</Button>
                <Popconfirm title="删除此 IM 通道？" onConfirm={() => v1Api.deleteIMChannel(r.id).then(load)}>
                  <Button size="small" type="danger" icon={<IconDelete />} />
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />

      <Modal title="新增飞书 / 钉钉通道" visible={createOpen} onOk={handleCreate} onCancel={() => setCreateOpen(false)} width={560}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={form.name} onChange={(v) => setForm({ ...form, name: v })} placeholder="通道名称（如：研发交付群机器人） *" />
          <Space>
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
              style={{ width: 200 }}
              value={form.mode}
              onChange={(v) => setForm({ ...form, mode: String(v) })}
              optionList={[
                { value: 'webhook', label: '单向加签 Webhook 通知' },
                { value: 'bot_ws', label: '双向长连接 Bot -> SmartChat' },
              ]}
            />
          </Space>
          <Input value={form.webhook_url} onChange={(v) => setForm({ ...form, webhook_url: v })} placeholder="Webhook URL（Webhook 模式必填）" />
          <Input mode="password" value={form.webhook_secret} onChange={(v) => setForm({ ...form, webhook_secret: v })} placeholder="加签密钥 Secret（HMAC-SHA256）" />
          <Input value={form.keyword} onChange={(v) => setForm({ ...form, keyword: v })} placeholder="自定义安全关键词（可选）" />
          {form.mode === 'bot_ws' && (
            <>
              <Input value={form.app_id} onChange={(v) => setForm({ ...form, app_id: v })} placeholder="飞书 App ID / 钉钉 Client ID" />
              <Input mode="password" value={form.app_secret} onChange={(v) => setForm({ ...form, app_secret: v })} placeholder="App Secret / Client Secret" />
            </>
          )}
          <Select
            style={{ width: '100%' }}
            placeholder="群聊默认关联项目（可选）"
            showClear
            value={form.default_chat_project_id || undefined}
            onChange={(v) => setForm({ ...form, default_chat_project_id: v ? Number(v) : 0 })}
            optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
          />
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
