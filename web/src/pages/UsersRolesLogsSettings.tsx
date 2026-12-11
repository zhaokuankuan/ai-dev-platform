import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Input,
  Modal,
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
import { IconDelete, IconEdit, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { api, OpLogItem, PermissionNode, RoleItem, UserItem } from '../api/client';
import { formatDateTime } from '../constants/requirement';
import { AvatarPickerModal, UserAvatar } from '../components/AvatarPickerModal';
import { useAuthStore } from '../stores/authStore';

// ==================== UsersPage ====================

export const UsersPage: React.FC = () => {
  const [items, setItems] = useState<UserItem[]>([]);
  const [roles, setRoles] = useState<{ id: number; name: string }[]>([]);
  const [keyword, setKeyword] = useState('');
  const [loading, setLoading] = useState(false);

  const [createOpen, setCreateOpen] = useState(false);
  const [username, setUsername] = useState('');
  const [nickname, setNickname] = useState('');
  const [password, setPassword] = useState('');
  const [roleId, setRoleId] = useState<number | undefined>(undefined);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [uRes, rOpts] = await Promise.all([
        api.listUsers({ keyword: keyword.trim() || undefined }),
        api.roleOptions(1),
      ]);
      setItems(uRes.items);
      setRoles(rOpts);
      if (!roleId && rOpts.length > 0) setRoleId(rOpts.find((r) => r.name.includes('研发'))?.id || rOpts[0].id);
    } finally {
      setLoading(false);
    }
  }, [keyword, roleId]);

  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-toolbar">
        <Space>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            用户管理
          </Typography.Title>
          <Input placeholder="搜用户名/昵称" showClear value={keyword} onChange={setKeyword} onEnterPress={load} style={{ width: 200 }} />
        </Space>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button theme="solid" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>新建用户</Button>
        </Space>
      </div>

      <Table
        loading={loading}
        rowKey="id"
        dataSource={items}
        pagination={false}
        columns={[
          { title: 'ID', dataIndex: 'id', width: 65 },
          { title: '登录名', dataIndex: 'username' },
          {
            title: '昵称',
            dataIndex: 'nickname',
            render: (v, r) => (
              <Space>
                <UserAvatar avatar={r.avatar} nickname={v} size="extra-small" />
                <b>{v}</b>
                {r.is_seed_admin && <Tag size="small" color="blue">种子管理员</Tag>}
              </Space>
            ),
          },
          {
            title: '全局角色',
            width: 180,
            render: (_, u) => (
              <Select
                size="small"
                style={{ width: 150 }}
                disabled={u.is_seed_admin}
                value={u.role_id}
                onChange={async (v) => {
                  await api.updateUserRole(u.id, Number(v));
                  Toast.success('角色已修改，下次请求立即生效');
                  load();
                }}
                optionList={roles.map((r) => ({ value: r.id, label: r.name }))}
              />
            ),
          },
          {
            title: '状态',
            width: 100,
            render: (_, u) => (
              <Tag color={u.status === 1 ? 'green' : 'red'}>{u.status === 1 ? '启用' : '禁用'}</Tag>
            ),
          },
          { title: '最近登录', dataIndex: 'last_login_at', width: 150, render: (v) => formatDateTime(v) },
          {
            title: '操作',
            width: 160,
            render: (_, u) => (
              <Space>
                <Button
                  size="small"
                  disabled={u.is_seed_admin}
                  type={u.status === 1 ? 'danger' : 'primary'}
                  theme="borderless"
                  onClick={async () => {
                    await api.updateUserStatus(u.id, u.status === 1 ? 2 : 1);
                    Toast.success('状态已更新');
                    load();
                  }}
                >
                  {u.status === 1 ? '禁用' : '启用'}
                </Button>
              </Space>
            ),
          },
        ]}
      />

      <Modal
        title="新建用户"
        visible={createOpen}
        onCancel={() => setCreateOpen(false)}
        onOk={async () => {
          if (!username.trim() || password.length < 6 || !roleId) {
            Toast.warning('请填写完整用户名、密码（≥6位）与角色');
            return;
          }
          await api.createUser({ username: username.trim(), nickname: nickname.trim() || username.trim(), password, role_id: roleId });
          Toast.success('用户已创建');
          setCreateOpen(false);
          setUsername('');
          setNickname('');
          setPassword('');
          load();
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <Input placeholder="登录名（≥3位）" value={username} onChange={setUsername} />
          <Input placeholder="真实姓名/昵称" value={nickname} onChange={setNickname} />
          <Input mode="password" placeholder="初始密码（≥6位）" value={password} onChange={setPassword} />
          <Select
            style={{ width: '100%' }}
            placeholder="分配全局角色"
            value={roleId}
            onChange={(v) => setRoleId(Number(v))}
            optionList={roles.map((r) => ({ value: r.id, label: r.name }))}
          />
        </div>
      </Modal>
    </div>
  );
};

// ==================== RolesPage ====================

const RISK_META: Record<string, { label: string; color: 'red' | 'orange' | 'purple' }> = {
  system: { label: '系统级', color: 'purple' },
  cross_user: { label: '跨用户', color: 'orange' },
  destructive: { label: '破坏性', color: 'red' },
};

export const RolesPage: React.FC = () => {
  const { user } = useAuthStore();
  const [roles, setRoles] = useState<RoleItem[]>([]);
  const [tree, setTree] = useState<PermissionNode[]>([]);
  const [loading, setLoading] = useState(false);

  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<RoleItem | null>(null);
  const [name, setName] = useState('');
  const [scope, setScope] = useState(1);
  const [desc, setDesc] = useState('');
  const [selectedPerms, setSelectedPerms] = useState<string[]>([]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [rRes, tRes] = await Promise.all([api.listRoles(), api.permissionTree()]);
      setRoles(rRes.items);
      setTree(tRes);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setScope(2);
    setDesc('');
    setSelectedPerms(['dashboard:view', 'requirement:view']);
    setModalOpen(true);
  };

  const openEdit = (r: RoleItem) => {
    setEditing(r);
    setName(r.name);
    setScope(r.scope);
    setDesc(r.description);
    setSelectedPerms(r.permissions || []);
    setModalOpen(true);
  };

  const isOwnRole = editing && user && editing.id === user.role_id;

  return (
    <div>
      <div className="page-toolbar">
        <Typography.Title heading={4} style={{ margin: 0 }}>
          角色权限（双层 RBAC）
        </Typography.Title>
        <Space>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button theme="solid" icon={<IconPlus />} onClick={openCreate}>新建角色</Button>
        </Space>
      </div>

      <Table
        loading={loading}
        rowKey="id"
        dataSource={roles}
        pagination={false}
        columns={[
          {
            title: '角色名称',
            dataIndex: 'name',
            render: (v, r) => (
              <Space>
                <b>{v}</b>
                {r.is_builtin && <Tag size="small" color="grey">内置</Tag>}
              </Space>
            ),
          },
          {
            title: '适用范围',
            dataIndex: 'scope',
            width: 110,
            render: (s) => <Tag color={s === 1 ? 'blue' : 'cyan'}>{s === 1 ? '全局角色' : '项目角色'}</Tag>,
          },
          { title: '权限数', render: (_, r) => `${r.permissions?.length || 0} 项`, width: 90 },
          { title: '成员数', dataIndex: 'user_count', width: 90 },
          { title: '说明', dataIndex: 'description' },
          {
            title: '操作',
            width: 140,
            render: (_, r) => (
              <Space>
                <Button size="small" icon={<IconEdit />} theme="borderless" onClick={() => openEdit(r)}>
                  配置
                </Button>
                {!r.is_builtin && (
                  <Button
                    size="small"
                    type="danger"
                    theme="borderless"
                    icon={<IconDelete />}
                    onClick={async () => {
                      await api.deleteRole(r.id);
                      Toast.success('角色已删除');
                      load();
                    }}
                  />
                )}
              </Space>
            ),
          },
        ]}
      />

      <Modal
        title={editing ? `编辑角色：${editing.name}` : '新建自定义角色'}
        visible={modalOpen}
        onCancel={() => setModalOpen(false)}
        width={720}
        onOk={async () => {
          if (!name.trim()) {
            Toast.warning('请填写角色名称');
            return;
          }
          if (editing) {
            await api.updateRole(editing.id, {
              name: editing.is_builtin ? undefined : name.trim(),
              description: desc.trim(),
              permissions: isOwnRole ? undefined : selectedPerms,
            });
            Toast.success('角色已保存');
          } else {
            await api.createRole({ name: name.trim(), scope, description: desc.trim(), permissions: selectedPerms });
            Toast.success('角色已创建');
          }
          setModalOpen(false);
          load();
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
            <Input placeholder="角色名称" value={name} disabled={!!editing?.is_builtin} onChange={setName} />
            <Select
              disabled={!!editing}
              value={scope}
              onChange={(v) => setScope(Number(v))}
              optionList={[
                { value: 1, label: '全局角色（决定全站基础权限）' },
                { value: 2, label: '项目角色（在项目内覆盖全局角色）' },
              ]}
            />
          </div>
          <TextArea rows={2} placeholder="角色说明（选填）" value={desc} onChange={setDesc} />

          {isOwnRole && (
            <Banner type="warning" description="这是您当前使用的角色，防提权策略已锁定权限编辑，仅可修改描述。" />
          )}

          <div style={{ maxHeight: 360, overflowY: 'auto', border: '1px solid var(--app-border)', borderRadius: 8, padding: 12 }}>
            {tree.map((grp) => (
              <div key={grp.key} style={{ marginBottom: 14 }}>
                <Typography.Text strong style={{ display: 'block', marginBottom: 6 }}>
                  {grp.title}
                </Typography.Text>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6 }}>
                  {(grp.children || []).map((leaf) => {
                    const disabled = !!isOwnRole || (scope === 2 && leaf.scope !== 2);
                    const risk = leaf.risk ? RISK_META[leaf.risk] : null;
                    return (
                      <Checkbox
                        key={leaf.key}
                        disabled={disabled}
                        checked={selectedPerms.includes(leaf.key)}
                        onChange={(e) => {
                          if (e.target.checked) setSelectedPerms([...selectedPerms, leaf.key]);
                          else setSelectedPerms(selectedPerms.filter((k) => k !== leaf.key));
                        }}
                      >
                        <Space spacing={4}>
                          <span>{leaf.title}</span>
                          {risk && <Tag size="small" color={risk.color}>{risk.label}</Tag>}
                        </Space>
                      </Checkbox>
                    );
                  })}
                </div>
              </div>
            ))}
          </div>
        </div>
      </Modal>
    </div>
  );
};

// ==================== OpLogsPage ====================

export const OpLogsPage: React.FC = () => {
  const [items, setItems] = useState<OpLogItem[]>([]);
  const [total, setTotal] = useState(0);
  const [keyword, setKeyword] = useState('');
  const [sensitiveOnly, setSensitiveOnly] = useState(false);
  const [sortAsc, setSortAsc] = useState(false);
  const [loading, setLoading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.listOpLogs({
        keyword: keyword.trim() || undefined,
        sensitive_only: sensitiveOnly ? 1 : undefined,
        sort_dir: sortAsc ? 'asc' : 'desc',
        page_size: 50,
      });
      setItems(res.items);
      setTotal(res.total);
    } finally {
      setLoading(false);
    }
  }, [keyword, sensitiveOnly, sortAsc]);

  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div className="page-toolbar">
        <Space wrap>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            系统操作日志
          </Typography.Title>
          <Input placeholder="搜索动作/内容/操作人" showClear value={keyword} onChange={setKeyword} onEnterPress={load} style={{ width: 220 }} />
          <Checkbox checked={sensitiveOnly} onChange={(e) => setSensitiveOnly(!!e.target.checked)}>只看敏感操作</Checkbox>
          <Checkbox checked={sortAsc} onChange={(e) => setSortAsc(!!e.target.checked)}>时间正序回放</Checkbox>
        </Space>
        <Button icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
      </div>

      <Table
        loading={loading}
        rowKey="id"
        dataSource={items}
        pagination={{ total, pageSize: 50 }}
        columns={[
          { title: '时间', dataIndex: 'created_at', width: 155, render: (v) => formatDateTime(v) },
          { title: '操作人', dataIndex: 'operator_name', width: 110 },
          { title: '模块', dataIndex: 'module', width: 110 },
          {
            title: '动作',
            dataIndex: 'action',
            width: 140,
            render: (v, r) => (
              <Space spacing={4}>
                <span>{v}</span>
                {r.sensitive_category && <Tag size="small" color="red">敏感</Tag>}
              </Space>
            ),
          },
          { title: '操作内容', dataIndex: 'content' },
          { title: '来源 IP', dataIndex: 'client_ip', width: 130 },
        ]}
      />
    </div>
  );
};

// ==================== SettingsPage ====================

export const SettingsPage: React.FC = () => {
  const { user, setPlatformName, fetchUser, hasPerm } = useAuthStore();
  const [brandName, setBrandName] = useState('AI自动化开发平台');
  const [brandSub, setBrandSub] = useState('');
  const [feishuEnabled, setFeishuEnabled] = useState(false);
  const [feishuAppId, setFeishuAppId] = useState('');
  const [feishuSecret, setFeishuSecret] = useState('');
  const [feishuRedirect, setFeishuRedirect] = useState('');
  const [dtEnabled, setDtEnabled] = useState(false);
  const [dtAppId, setDtAppId] = useState('');
  const [dtSecret, setDtSecret] = useState('');
  const [dtRedirect, setDtRedirect] = useState('');

  const [myNick, setMyNick] = useState(user?.nickname || '');
  const [avatarPickerOpen, setAvatarPickerOpen] = useState(false);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');

  useEffect(() => {
    api.getBrandSettings().then((b) => {
      setBrandName(b.platform_name);
      setBrandSub(b.subtitle);
    }).catch(() => {});
    if (hasPerm('system:settings')) {
      api.getOAuthSettings().then((o) => {
        setFeishuEnabled(o.feishu.enabled);
        setFeishuAppId(o.feishu.app_id);
        setFeishuRedirect(o.feishu.redirect_uri);
        setDtEnabled(o.dingtalk.enabled);
        setDtAppId(o.dingtalk.app_id);
        setDtRedirect(o.dingtalk.redirect_uri);
      }).catch(() => {});
    }
  }, [hasPerm]);

  return (
    <div style={{ maxWidth: 820 }}>
      <Typography.Title heading={4} style={{ marginTop: 0 }}>
        账号与系统设置
      </Typography.Title>
      <Tabs type="line">
        <TabPane tab="个人账号" itemKey="me">
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16, paddingTop: 14 }}>
            <Card title="基本资料与头像">
              <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                  <UserAvatar avatar={user?.avatar} nickname={user?.nickname} size="large" />
                  <Button theme="light" onClick={() => setAvatarPickerOpen(true)}>
                    更换头像（内置多款可选）
                  </Button>
                </div>
                <Space>
                  <Input value={myNick} onChange={setMyNick} style={{ width: 220 }} placeholder="昵称" />
                  <Button
                    theme="solid"
                    onClick={async () => {
                      await api.updateMyNickname(myNick);
                      Toast.success('昵称已更新');
                      fetchUser();
                    }}
                  >
                    保存昵称
                  </Button>
                </Space>
              </div>
              <AvatarPickerModal
                visible={avatarPickerOpen}
                currentAvatar={user?.avatar}
                currentNickname={user?.nickname}
                onCancel={() => setAvatarPickerOpen(false)}
                onSaved={() => {
                  fetchUser();
                }}
              />
            </Card>
            <Card title="修改登录密码">
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10, maxWidth: 360 }}>
                <Input mode="password" placeholder="原密码" value={oldPwd} onChange={setOldPwd} />
                <Input mode="password" placeholder="新密码（至少 6 位）" value={newPwd} onChange={setNewPwd} />
                <Button
                  theme="solid"
                  onClick={async () => {
                    await api.updateMyPassword(oldPwd, newPwd);
                    Toast.success('密码修改成功');
                    setOldPwd('');
                    setNewPwd('');
                  }}
                >
                  更新密码
                </Button>
              </div>
            </Card>
          </div>
        </TabPane>

        {hasPerm('system:settings') && (
          <TabPane tab="品牌与平台名称" itemKey="brand">
            <Card style={{ marginTop: 14 }} title="平台展示名称设置">
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12, maxWidth: 460 }}>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>平台名称</div>
                  <Input value={brandName} onChange={setBrandName} />
                </div>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>登录页副标题</div>
                  <Input value={brandSub} onChange={setBrandSub} />
                </div>
                <Button
                  theme="solid"
                  style={{ width: 120 }}
                  onClick={async () => {
                    await api.saveBrandSettings({ platform_name: brandName, subtitle: brandSub });
                    setPlatformName(brandName);
                    Toast.success('平台名称已生效');
                  }}
                >
                  保存配置
                </Button>
              </div>
            </Card>
          </TabPane>
        )}

        {hasPerm('system:settings') && (
          <TabPane tab="飞书 / 钉钉 OAuth 登录" itemKey="oauth">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 14, paddingTop: 14 }}>
              <Card title="飞书企业 OAuth">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <Space><Switch checked={feishuEnabled} onChange={setFeishuEnabled} /><span>启用飞书登录</span></Space>
                  <Input placeholder="App ID" value={feishuAppId} onChange={setFeishuAppId} />
                  <Input mode="password" placeholder="App Secret（留空保持不变）" value={feishuSecret} onChange={setFeishuSecret} />
                  <Input placeholder="回调地址 Redirect URI" value={feishuRedirect} onChange={setFeishuRedirect} />
                </div>
              </Card>
              <Card title="钉钉企业 OAuth">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <Space><Switch checked={dtEnabled} onChange={setDtEnabled} /><span>启用钉钉登录</span></Space>
                  <Input placeholder="Client ID / AppKey" value={dtAppId} onChange={setDtAppId} />
                  <Input mode="password" placeholder="Client Secret（留空保持不变）" value={dtSecret} onChange={setDtSecret} />
                  <Input placeholder="回调地址 Redirect URI" value={dtRedirect} onChange={setDtRedirect} />
                </div>
              </Card>
              <Button
                theme="solid"
                style={{ width: 140 }}
                onClick={async () => {
                  await api.saveOAuthSettings({
                    feishu: { enabled: feishuEnabled, app_id: feishuAppId, app_secret: feishuSecret, redirect_uri: feishuRedirect },
                    dingtalk: { enabled: dtEnabled, app_id: dtAppId, app_secret: dtSecret, redirect_uri: dtRedirect },
                  });
                  Toast.success('OAuth 配置已保存');
                }}
              >
                保存 OAuth 配置
              </Button>
            </div>
          </TabPane>
        )}
      </Tabs>
    </div>
  );
};

// ==================== Milestone Placeholder ====================

export const MilestonePlaceholderPage: React.FC<{ title: string; milestone: string; bullets: string[] }> = ({
  title,
  milestone,
  bullets,
}) => (
  <Card
    title={
      <Space>
        <span>{title}</span>
        <Tag color="blue">{milestone} 规划交付</Tag>
      </Space>
    }
    style={{ maxWidth: 760 }}
  >
    <Typography.Paragraph type="secondary">
      当前已完成 <b>M1 交付底座</b>（认证/双层 RBAC、项目管理、需求全生命周期与流转看板、审计日志与系统设置）。本模块已按架构蓝图预留路由、权限键与数据接口，将在 <b>{milestone}</b> 交付以下能力：
    </Typography.Paragraph>
    <ul style={{ lineHeight: 1.9, paddingLeft: 20 }}>
      {bullets.map((b) => (
        <li key={b}>{b}</li>
      ))}
    </ul>
  </Card>
);
