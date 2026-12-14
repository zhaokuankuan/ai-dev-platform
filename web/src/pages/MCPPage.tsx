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
import { IconCopy, IconDelete, IconEyeOpened, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { MCPKeyItem, MCPToolMeta, v1Api } from '../api/v1';
import { copyToClipboard } from '../utils/clipboard';

const KEY_TYPE_META: Record<string, { label: string; color: 'blue' | 'purple' | 'teal'; desc: string }> = {
  normal: { label: '普通研发密钥', color: 'blue', desc: '绑定当前个人身份与项目权限，用于本地 Claude Code / Cursor / Cline 日常开发调用。' },
  admin: { label: '装机管理密钥', color: 'purple', desc: '具备跨项目统筹、节点安装与规则治理能力，仅建议管理员用于自动化运维脚本。' },
  node: { label: '节点专用密钥', color: 'teal', desc: '专为执行节点 Agent / 旁路会话签发，支持工作流进度回写、测试报告与交接上传。' },
};

export const MCPPage: React.FC = () => {
  const [keys, setKeys] = useState<MCPKeyItem[]>([]);
  const [tools, setTools] = useState<MCPToolMeta[]>([]);
  const [protoVer, setProtoVer] = useState('2025-06-18');
  const [manualMD, setManualMD] = useState('');
  const [loading, setLoading] = useState(false);
  const [clientTpl, setClientTpl] = useState<'claude_code' | 'claude_desktop' | 'cursor' | 'cline' | 'continue'>('claude_code');

  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState({ name: '', key_type: 'normal', writable: true, rate_limit_rpm: 6000 });
  const [newPlainKey, setNewPlainKey] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [ks, ts, md] = await Promise.all([
        v1Api.listMCPKeys(),
        v1Api.listMCPTools(),
        v1Api.fetchMCPManualMarkdown(),
      ]);
      setKeys(ks.items || []);
      setTools(ts.tools || []);
      setProtoVer(ts.protocol_version || '2025-06-18');
      setManualMD(md);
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
      Toast.warning('请填写密钥名称');
      return;
    }
    const res = await v1Api.createMCPKey(form);
    setCreateOpen(false);
    setForm({ name: '', key_type: 'normal', writable: true, rate_limit_rpm: 6000 });
    setNewPlainKey(res.plaintext);
    load();
  };

  const handleReveal = async (id: number) => {
    const res = await v1Api.revealMCPKey(id);
    Modal.info({
      title: 'MCP Key 明文（本次查看已写入操作审计日志）',
      content: (
        <div>
          <code style={{ wordBreak: 'break-all', fontSize: 13 }}>{res.plaintext}</code>
          <div style={{ marginTop: 10 }}>
            <Button
              size="small"
              icon={<IconCopy />}
              onClick={() => {
                void copyToClipboard(res.plaintext, '已复制密钥');
              }}
            >
              复制密钥
            </Button>
          </div>
        </div>
      ),
    });
  };

  const origin = window.location.origin;
  const effectiveKey = newPlainKey || '<YOUR_MCP_KEY>';
  const sampleConfig = (() => {
    switch (clientTpl) {
      case 'claude_code':
        return `# Claude Code CLI 一键注册命令\nclaude mcp add --transport http ai-dev-platform "${origin}/mcp/v1" \\\n  --header "Authorization: Bearer ${effectiveKey}"`;
      case 'cursor':
        return JSON.stringify(
          {
            mcpServers: {
              'ai-dev-platform': {
                url: `${origin}/mcp/v1`,
                headers: { Authorization: `Bearer ${effectiveKey}` },
              },
            },
          },
          null,
          2
        );
      case 'cline':
        return JSON.stringify(
          {
            mcpServers: {
              'ai-dev-platform': {
                transportType: 'streamableHttp',
                url: `${origin}/mcp/v1`,
                headers: { Authorization: `Bearer ${effectiveKey}` },
                disabled: false,
              },
            },
          },
          null,
          2
        );
      case 'continue':
        return JSON.stringify(
          {
            experimental: {
              modelContextProtocolServers: [
                {
                  name: 'ai-dev-platform',
                  transport: {
                    type: 'streamable-http',
                    url: `${origin}/mcp/v1`,
                    headers: { Authorization: `Bearer ${effectiveKey}` },
                  },
                },
              ],
            },
          },
          null,
          2
        );
      default:
        return JSON.stringify(
          {
            mcpServers: {
              'ai-dev-platform': {
                url: `${origin}/mcp/v1`,
                headers: { Authorization: `Bearer ${effectiveKey}` },
              },
            },
          },
          null,
          2
        );
    }
  })();

  return (
    <div>
      <div className="page-toolbar">
        <Space>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            MCP 服务开放平台
          </Typography.Title>
          <Tag color="blue">Spec {protoVer}</Tag>
          <Tag color="green">{tools.length} 个实时工具</Tag>
        </Space>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button theme="solid" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>签发 MCP Key</Button>
        </Space>
      </div>

      {newPlainKey && (
        <Banner
          type="success"
          fullMode={false}
          style={{ marginBottom: 14 }}
          description={
            <Space>
              <span>新签发 MCP Key：<code>{newPlainKey}</code></span>
              <Button
                size="small"
                icon={<IconCopy />}
                onClick={() => {
                  void copyToClipboard(newPlainKey, '已复制到剪贴板');
                }}
              >
                复制
              </Button>
            </Space>
          }
        />
      )}

      {/* P2.2: 3-Tier MCP Key Security Hierarchy Guide */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        {(['normal', 'admin', 'node'] as const).map((k) => {
          const m = KEY_TYPE_META[k];
          const count = keys.filter((x) => (x.key_type || 'normal') === k).length;
          return (
            <Card key={k} bodyStyle={{ padding: 12 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                <Tag color={m.color} type="solid" size="small">{m.label}</Tag>
                <Typography.Text type="tertiary" size="small">已签发 {count} 把</Typography.Text>
              </div>
              <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', lineHeight: 1.5 }}>{m.desc}</div>
            </Card>
          );
        })}
      </div>

      <Tabs type="line">
        <TabPane tab={`我的 MCP Key (${keys.length})`} itemKey="keys">
          <Table
            rowKey="id"
            dataSource={keys}
            pagination={false}
            columns={[
              { title: '名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
              { title: '前缀', dataIndex: 'key_prefix', render: (v) => <code>{v}</code> },
              {
                title: '3级密钥类型',
                dataIndex: 'key_type',
                render: (v) => {
                  const m = KEY_TYPE_META[v] || KEY_TYPE_META.normal;
                  return <Tag color={m.color} type="light">{m.label}</Tag>;
                },
              },
              { title: '权限', dataIndex: 'writable', render: (v) => <Tag color={v ? 'orange' : 'blue'}>{v ? '读写' : '只读'}</Tag> },
              { title: '限流 (RPM)', dataIndex: 'rate_limit_rpm' },
              { title: '状态', dataIndex: 'enabled', render: (v) => <Tag color={v ? 'green' : 'grey'}>{v ? '启用' : '停用'}</Tag> },
              {
                title: '操作',
                width: 210,
                render: (_, r) => (
                  <Space>
                    <Button size="small" icon={<IconEyeOpened />} onClick={() => handleReveal(r.id)}>明文</Button>
                    <Button size="small" onClick={() => v1Api.updateMCPKey(r.id, { enabled: !r.enabled }).then(load)}>
                      {r.enabled ? '禁用' : '启用'}
                    </Button>
                    <Popconfirm title="确认删除此 MCP Key？" onConfirm={() => v1Api.deleteMCPKey(r.id).then(load)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>

        <TabPane tab={`已注册工具目录 (${tools.length})`} itemKey="tools">
          <Table
            rowKey="name"
            size="small"
            dataSource={tools}
            pagination={{ pageSize: 20 }}
            columns={[
              { title: '分类', dataIndex: 'category', width: 120, render: (v) => <Tag size="small">{v}</Tag> },
              { title: '工具名', dataIndex: 'name', width: 240, render: (v) => <code>{v}</code> },
              { title: '权限', dataIndex: 'write_op', width: 80, render: (v) => <Tag size="small" color={v ? 'orange' : 'green'}>{v ? '写入' : '只读'}</Tag> },
              { title: '说明', dataIndex: 'description' },
            ]}
          />
        </TabPane>

        <TabPane tab="客户端接入配置" itemKey="client">
          <Card>
            <Space style={{ marginBottom: 12, justifyContent: 'space-between', width: '100%' }} wrap>
              <Space wrap spacing={6}>
                {(
                  [
                    { key: 'claude_code', label: 'Claude Code CLI' },
                    { key: 'claude_desktop', label: 'Claude Desktop' },
                    { key: 'cursor', label: 'Cursor' },
                    { key: 'cline', label: 'Cline / Roo' },
                    { key: 'continue', label: 'Continue' },
                  ] as const
                ).map((item) => (
                  <Button
                    key={item.key}
                    size="small"
                    theme={clientTpl === item.key ? 'solid' : 'light'}
                    onClick={() => setClientTpl(item.key)}
                  >
                    {item.label}
                  </Button>
                ))}
              </Space>
              <Button
                size="small"
                icon={<IconCopy />}
                onClick={() => {
                  void copyToClipboard(sampleConfig, '接入配置已复制');
                }}
              >
                一键复制配置
              </Button>
            </Space>
            <pre style={{ background: 'var(--app-subtle-bg)', padding: 14, borderRadius: 6, overflowX: 'auto' }}>
              {sampleConfig}
            </pre>
            <div style={{ marginTop: 12, fontSize: 13 }}>
              SSE 兼容端点：<code>{origin}/mcp/v1/sse</code> · 动态 JSON Schema：<code>{origin}/api/v1/mcp/manual.json</code>
            </div>
          </Card>
        </TabPane>

        <TabPane tab="实时动态手册 (Markdown)" itemKey="manual">
          <Card>
            <pre style={{ whiteSpace: 'pre-wrap', lineHeight: 1.6, margin: 0, fontSize: 13 }}>{manualMD}</pre>
          </Card>
        </TabPane>
      </Tabs>

      <Modal title="签发 MCP 访问密钥" visible={createOpen} onOk={handleCreate} onCancel={() => setCreateOpen(false)} width={480}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div>名称 *</div>
            <Input value={form.name} onChange={(v) => setForm({ ...form, name: v })} placeholder="例如：本地 Claude Code 开发密钥" />
          </div>
          <Space>
            <div>
              <div>密钥类型</div>
              <Select
                style={{ width: 150 }}
                value={form.key_type}
                onChange={(v) => setForm({ ...form, key_type: String(v) })}
                optionList={[
                  { value: 'normal', label: '普通研发密钥' },
                  { value: 'admin', label: '管理密钥' },
                  { value: 'node', label: '节点专用密钥' },
                ]}
              />
            </div>
            <div>
              <div>每分钟限流</div>
              <InputNumber value={form.rate_limit_rpm} onChange={(v) => setForm({ ...form, rate_limit_rpm: Number(v) })} />
            </div>
          </Space>
          <Space>
            <span>允许调用写入工具（创建需求/改进度/写终端）</span>
            <Switch checked={form.writable} onChange={(v) => setForm({ ...form, writable: v })} />
          </Space>
        </Space>
      </Modal>
    </div>
  );
};
