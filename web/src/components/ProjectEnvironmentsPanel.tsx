import React, { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Card,
  Empty,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Table,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconDelete,
  IconEdit,
  IconExternalOpen,
  IconPlay,
  IconPlus,
  IconRefresh,
  IconUndo,
} from '@douyinfe/semi-icons';
import { api, DeploymentRecord, ProjectEnvironment } from '../api/client';
import { formatDateTime } from '../constants/requirement';

const ENV_TYPE_META: Record<string, { label: string; color: 'teal' | 'orange' | 'red' }> = {
  test: { label: '测试环境', color: 'teal' },
  staging: { label: '预发环境', color: 'orange' },
  prod: { label: '生产环境', color: 'red' },
};

const ENV_STATUS_META: Record<string, { label: string; color: 'green' | 'blue' | 'red' | 'grey' }> = {
  healthy: { label: '正常', color: 'green' },
  deploying: { label: '部署中', color: 'blue' },
  failed: { label: '失败', color: 'red' },
  stopped: { label: '已停止', color: 'grey' },
  unknown: { label: '未部署', color: 'grey' },
};

export const ProjectEnvironmentsPanel: React.FC<{ projectId: number }> = ({ projectId }) => {
  const [envs, setEnvs] = useState<ProjectEnvironment[]>([]);
  const [records, setRecords] = useState<DeploymentRecord[]>([]);
  const [loading, setLoading] = useState(false);
  const [busyKey, setBusyKey] = useState('');

  // Modal state
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<ProjectEnvironment | null>(null);
  const [name, setName] = useState('');
  const [envType, setEnvType] = useState('prod');
  const [deployMode, setDeployMode] = useState('ssh_cmd');
  const [sessionName, setSessionName] = useState('');
  const [deployCmd, setDeployCmd] = useState('');
  const [stopCmd, setStopCmd] = useState('');
  const [rollbackCmd, setRollbackCmd] = useState('');
  const [accessUrl, setAccessUrl] = useState('');
  const [healthUrl, setHealthUrl] = useState('');
  const [sshHost, setSshHost] = useState('');
  const [sshPort, setSshPort] = useState(22);
  const [sshUser, setSshUser] = useState('root');
  const [sshPassword, setSshPassword] = useState('');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [autoOnStatus, setAutoOnStatus] = useState(0);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [eRes, dRes] = await Promise.all([
        api.listProjectEnvs(projectId),
        api.listProjectDeployments(projectId),
      ]);
      setEnvs(eRes.items || []);
      setRecords(dRes.items || []);
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setName('生产环境');
    setEnvType('prod');
    setDeployMode('ssh_cmd');
    setSessionName('');
    setDeployCmd('');
    setStopCmd('');
    setRollbackCmd('');
    setAccessUrl('');
    setHealthUrl('');
    setSshHost('');
    setSshPort(22);
    setSshUser('root');
    setSshPassword('');
    setWebhookUrl('');
    setAutoOnStatus(0);
    setOpen(true);
  };

  const openEdit = (e: ProjectEnvironment) => {
    setEditing(e);
    setName(e.name);
    setEnvType(e.env_type || 'prod');
    setDeployMode(e.deploy_mode || 'agent_cmd');
    setSessionName(e.session_name || '');
    setDeployCmd(e.deploy_cmd || '');
    setStopCmd(e.stop_cmd || '');
    setRollbackCmd(e.rollback_cmd || '');
    setAccessUrl(e.access_url || '');
    setHealthUrl(e.health_url || '');
    setSshHost(e.ssh_host || '');
    setSshPort(e.ssh_port || 22);
    setSshUser(e.ssh_user || 'root');
    setSshPassword('');
    setWebhookUrl(e.webhook_url || '');
    setAutoOnStatus(e.auto_deploy_on_status || 0);
    setOpen(true);
  };

  const handleSave = async () => {
    if (!name.trim()) {
      Toast.warning('请填写环境名称');
      return;
    }
    const payload = {
      name: name.trim(),
      env_type: envType,
      deploy_mode: deployMode,
      session_name: sessionName.trim(),
      deploy_cmd: deployCmd.trim(),
      stop_cmd: stopCmd.trim(),
      rollback_cmd: rollbackCmd.trim(),
      access_url: accessUrl.trim(),
      health_url: healthUrl.trim(),
      ssh_host: sshHost.trim(),
      ssh_port: sshPort,
      ssh_user: sshUser.trim(),
      ssh_password: sshPassword || undefined,
      webhook_url: webhookUrl.trim(),
      auto_deploy_on_status: autoOnStatus,
    };
    if (editing) {
      await api.updateProjectEnv(projectId, editing.id, payload);
      Toast.success('环境配置已更新');
    } else {
      await api.createProjectEnv(projectId, payload);
      Toast.success('发布环境已创建');
    }
    setOpen(false);
    load();
  };

  const runAction = async (env: ProjectEnvironment, action: 'deploy' | 'rollback' | 'stop') => {
    const key = `${env.id}-${action}`;
    setBusyKey(key);
    try {
      const fn =
        action === 'deploy'
          ? api.deployProjectEnv
          : action === 'rollback'
            ? api.rollbackProjectEnv
            : api.stopProjectEnv;
      const res = await fn(projectId, env.id);
      if (res.error) {
        Toast.error(`${env.name} ${action} 失败：${res.error}`);
      } else {
        Toast.success(`${env.name} ${action === 'deploy' ? '发布成功' : action === 'rollback' ? '已回滚' : '已停止'}`);
      }
      load();
    } finally {
      setBusyKey('');
    }
  };

  return (
    <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 16 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <Typography.Text type="secondary" size="small">
          配置测试 / 预发 / 生产多环境（支持本地 Agent 命令、远端 SSH 服务器发布或 Webhook 触发），支持一键发布与回滚。
        </Typography.Text>
        <Space>
          <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          <Button size="small" theme="solid" icon={<IconPlus />} onClick={openCreate}>
            新增环境
          </Button>
        </Space>
      </div>

      {envs.length === 0 ? (
        <Empty description="暂未配置多环境发布流水线，点击右上角「新增环境」添加测试/预发/生产环境" />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {envs.map((env) => {
            const tm = ENV_TYPE_META[env.env_type] || { label: env.env_type, color: 'teal' as const };
            const sm = ENV_STATUS_META[env.last_status] || ENV_STATUS_META.unknown;
            return (
              <Card key={env.id} bodyStyle={{ padding: 12 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 8, flexWrap: 'wrap' }}>
                  <div>
                    <Space spacing={6} wrap>
                      <strong>{env.name}</strong>
                      <Tag size="small" color={tm.color}>{tm.label}</Tag>
                      <Tag size="small" color={sm.color} type="light">{sm.label}</Tag>
                      <Tag size="small" type="ghost">
                        {env.deploy_mode === 'ssh_cmd' ? `SSH (${env.ssh_host}:${env.ssh_port})` : env.deploy_mode === 'webhook' ? 'Webhook' : `Agent (${env.session_name || '自动'})`}
                      </Tag>
                      {env.auto_deploy_on_status === 4 && <Tag size="small" color="cyan">进待测试自动发布</Tag>}
                      {env.auto_deploy_on_status === 5 && <Tag size="small" color="purple">验收通过自动发布</Tag>}
                    </Space>
                    {env.access_url && (
                      <div style={{ fontSize: 12, marginTop: 4, color: 'var(--semi-color-text-2)' }}>
                        访问地址：{env.access_url}
                      </div>
                    )}
                    {env.last_message && (
                      <div style={{ fontSize: 11, marginTop: 4, color: 'var(--semi-color-text-2)' }}>
                        最近记录：{env.last_message} {env.last_deployed_at ? `(${formatDateTime(env.last_deployed_at)})` : ''}
                      </div>
                    )}
                  </div>
                  <Space spacing={4} wrap>
                    {env.access_url && (
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconExternalOpen />}
                        onClick={() => window.open(env.access_url, '_blank', 'noopener,noreferrer')}
                      >
                        打开
                      </Button>
                    )}
                    <Button
                      size="small"
                      theme="solid"
                      icon={<IconPlay />}
                      loading={busyKey === `${env.id}-deploy`}
                      onClick={() => runAction(env, 'deploy')}
                    >
                      发布
                    </Button>
                    {env.rollback_cmd && (
                      <Button
                        size="small"
                        type="warning"
                        theme="light"
                        icon={<IconUndo />}
                        loading={busyKey === `${env.id}-rollback`}
                        onClick={() =>
                          Modal.confirm({
                            title: `确认回滚「${env.name}」？`,
                            content: '将立即执行该环境配置的回滚命令。',
                            onOk: () => runAction(env, 'rollback'),
                          })
                        }
                      >
                        回滚
                      </Button>
                    )}
                    {env.stop_cmd && (
                      <Button
                        size="small"
                        type="danger"
                        theme="borderless"
                        loading={busyKey === `${env.id}-stop`}
                        onClick={() => runAction(env, 'stop')}
                      >
                        停止
                      </Button>
                    )}
                    <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEdit(env)} />
                    <Button
                      size="small"
                      type="danger"
                      theme="borderless"
                      icon={<IconDelete />}
                      onClick={async () => {
                        await api.deleteProjectEnv(projectId, env.id);
                        Toast.success('已删除环境');
                        load();
                      }}
                    />
                  </Space>
                </div>
              </Card>
            );
          })}
        </div>
      )}

      <div>
        <Typography.Title heading={6} style={{ marginBottom: 8 }}>
          最近发布历史 ({records.length})
        </Typography.Title>
        <Table
          size="small"
          rowKey="id"
          pagination={false}
          dataSource={records.slice(0, 15)}
          empty="暂无发布记录"
          columns={[
            { title: '环境', width: 110, render: (_, r) => <b>{r.env_name}</b> },
            {
              title: '动作',
              width: 75,
              render: (_, r) => (
                <Tag size="small" color={r.action === 'rollback' ? 'orange' : r.action === 'stop' ? 'grey' : 'blue'}>
                  {r.action === 'deploy' ? '发布' : r.action === 'rollback' ? '回滚' : '停止'}
                </Tag>
              ),
            },
            {
              title: '状态',
              width: 75,
              render: (_, r) => (
                <Tag size="small" color={r.status === 'success' ? 'green' : r.status === 'failed' ? 'red' : 'blue'}>
                  {r.status === 'success' ? '成功' : r.status === 'failed' ? '失败' : '执行中'}
                </Tag>
              ),
            },
            {
              title: '输出日志',
              render: (_, r) => (
                <Typography.Text
                  size="small"
                  ellipsis={{ showTooltip: true }}
                  style={{ maxWidth: 260, fontFamily: 'monospace' }}
                >
                  {r.output_log || '-'}
                </Typography.Text>
              ),
            },
            { title: '触发人', dataIndex: 'triggered_by_name', width: 85 },
            { title: '时间', dataIndex: 'started_at', width: 130, render: (v) => formatDateTime(v) },
          ]}
        />
      </div>

      <Modal
        title={editing ? `编辑环境「${editing.name}」` : '新增发布环境'}
        visible={open}
        onCancel={() => setOpen(false)}
        onOk={handleSave}
        width={620}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>环境名称 *</div>
              <Input value={name} onChange={setName} placeholder="如：生产环境 / 预发环境" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>环境类型</div>
              <Select
                style={{ width: '100%' }}
                value={envType}
                onChange={(v) => setEnvType(String(v))}
                optionList={[
                  { value: 'test', label: '测试环境' },
                  { value: 'staging', label: '预发环境' },
                  { value: 'prod', label: '生产环境' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>发布方式</div>
              <Select
                style={{ width: '100%' }}
                value={deployMode}
                onChange={(v) => setDeployMode(String(v))}
                optionList={[
                  { value: 'agent_cmd', label: '本地 Agent 命令' },
                  { value: 'ssh_cmd', label: '远端 SSH 服务器' },
                  { value: 'webhook', label: 'Webhook 回调' },
                ]}
              />
            </div>
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>访问地址（可选）</div>
              <Input value={accessUrl} onChange={setAccessUrl} placeholder="https://app.example.com" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>自动触发时机</div>
              <Select
                style={{ width: '100%' }}
                value={autoOnStatus}
                onChange={(v) => setAutoOnStatus(Number(v))}
                optionList={[
                  { value: 0, label: '仅手动点击发布' },
                  { value: 4, label: '需求进入「待测试」时自动发布' },
                  { value: 5, label: '需求「验收通过」时自动发布' },
                ]}
              />
            </div>
          </div>

          {deployMode === 'ssh_cmd' && (
            <div style={{ display: 'grid', gridTemplateColumns: '2fr 80px 1fr 1fr', gap: 8 }}>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>SSH 主机 IP/域名</div>
                <Input value={sshHost} onChange={setSshHost} placeholder="1.2.3.4" />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>端口</div>
                <InputNumber value={sshPort} onChange={(v) => setSshPort(Number(v) || 22)} style={{ width: '100%' }} />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>用户名</div>
                <Input value={sshUser} onChange={setSshUser} placeholder="root" />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>密码{editing?.ssh_password_set ? '（留空不改）' : ''}</div>
                <Input mode="password" value={sshPassword} onChange={setSshPassword} />
              </div>
            </div>
          )}

          {deployMode === 'agent_cmd' && (
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>执行节点终端会话名（可选）</div>
              <Input value={sessionName} onChange={setSessionName} placeholder="如：ai-im-test（留空自动生成）" />
            </div>
          )}

          {deployMode === 'webhook' ? (
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>Webhook URL（支持 GitHub Actions / Jenkins / 飞书自动化）</div>
              <Input value={webhookUrl} onChange={setWebhookUrl} placeholder="https://ci.example.com/hooks/deploy" />
            </div>
          ) : (
            <>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>发布命令</div>
                <TextArea rows={3} value={deployCmd} onChange={setDeployCmd} placeholder="如：cd /opt/app && git pull && docker compose up -d --build" />
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>回滚命令（可选）</div>
                  <TextArea rows={2} value={rollbackCmd} onChange={setRollbackCmd} placeholder="如：cd /opt/app && git checkout HEAD~1 && systemctl restart app" />
                </div>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>停止命令（可选）</div>
                  <TextArea rows={2} value={stopCmd} onChange={setStopCmd} placeholder="如：systemctl stop app" />
                </div>
              </div>
            </>
          )}
        </div>
      </Modal>
    </div>
  );
};
