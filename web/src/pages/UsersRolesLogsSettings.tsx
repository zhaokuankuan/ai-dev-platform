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
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import { IconBolt, IconDelete, IconEdit, IconFolder, IconPlus, IconRefresh, IconUpload } from '@douyinfe/semi-icons';
import { api, OpLogItem, PermissionNode, ProjectItem, RoleItem, UserItem } from '../api/client';
import { IMChannelItem, v1Api } from '../api/v1';
import { formatDateTime } from '../constants/requirement';
import { AvatarPickerModal, UserAvatar } from '../components/AvatarPickerModal';
import { PLATFORM_LOGO_PRESETS, PlatformLogo } from '../components/PlatformLogo';
import { useAuthStore } from '../stores/authStore';

// ==================== UsersPage ====================

export const UsersPage: React.FC = () => {
  const [items, setItems] = useState<UserItem[]>([]);
  const [roles, setRoles] = useState<{ id: number; name: string }[]>([]);
  const [projectRoles, setProjectRoles] = useState<{ id: number; name: string }[]>([]);
  const [allProjects, setAllProjects] = useState<ProjectItem[]>([]);
  const [keyword, setKeyword] = useState('');
  const [loading, setLoading] = useState(false);

  // Create user modal state
  const [createOpen, setCreateOpen] = useState(false);
  const [username, setUsername] = useState('');
  const [nickname, setNickname] = useState('');
  const [password, setPassword] = useState('');
  const [roleId, setRoleId] = useState<number | undefined>(undefined);
  const [createProjectIds, setCreateProjectIds] = useState<number[]>([]);
  const [createProjRoleId, setCreateProjRoleId] = useState<number>(0);

  // Assign projects modal state
  const [assignUser, setAssignUser] = useState<UserItem | null>(null);
  const [assignRoleMap, setAssignRoleMap] = useState<Record<number, number>>({});
  const [assignKeyword, setAssignKeyword] = useState('');
  const [assignSaving, setAssignSaving] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [uRes, rOpts, prOpts, pRes] = await Promise.all([
        api.listUsers({ keyword: keyword.trim() || undefined }),
        api.roleOptions(1),
        api.roleOptions(2).catch(() => []),
        api.listProjects().catch(() => ({ items: [] as ProjectItem[], total: 0 })),
      ]);
      setItems(uRes.items);
      setRoles(rOpts);
      setProjectRoles(prOpts);
      setAllProjects(pRes.items || []);
      if (!roleId && rOpts.length > 0) setRoleId(rOpts.find((r) => r.name.includes('研发'))?.id || rOpts[0].id);
    } finally {
      setLoading(false);
    }
  }, [keyword, roleId]);

  useEffect(() => {
    load();
  }, [load]);

  const assignableProjects = allProjects.filter((p) => p.can_assign_member !== false);

  const openAssignProjects = (u: UserItem) => {
    const nextMap: Record<number, number> = {};
    (u.projects || []).forEach((b) => {
      nextMap[b.project_id] = b.project_role_id || 0;
    });
    setAssignRoleMap(nextMap);
    setAssignKeyword('');
    setAssignUser(u);
  };

  const toggleProjectAssign = (pid: number, checked: boolean) => {
    setAssignRoleMap((prev) => {
      const next = { ...prev };
      if (checked) {
        if (!(pid in next)) next[pid] = 0;
      } else {
        delete next[pid];
      }
      return next;
    });
  };

  const handleSaveUserProjects = async () => {
    if (!assignUser) return;
    setAssignSaving(true);
    try {
      const bindings = Object.entries(assignRoleMap).map(([pid, prid]) => ({
        project_id: Number(pid),
        project_role_id: Number(prid) || 0,
      }));
      await api.setUserProjects(assignUser.id, bindings);
      Toast.success(`已更新「${assignUser.nickname}」的项目归属（共 ${bindings.length} 个项目）`);
      setAssignUser(null);
      load();
    } finally {
      setAssignSaving(false);
    }
  };

  const filteredAssignProjects = assignableProjects.filter((p) => {
    const kw = assignKeyword.trim().toLowerCase();
    if (!kw) return true;
    return p.name.toLowerCase().includes(kw) || (p.code || '').toLowerCase().includes(kw);
  });

  const activeAssignableProjects = assignableProjects.filter((p) => p.status === 1);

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
          <Button
            theme="solid"
            icon={<IconPlus />}
            onClick={() => {
              setCreateProjectIds([]);
              setCreateProjRoleId(0);
              setCreateOpen(true);
            }}
          >
            新建用户
          </Button>
        </Space>
      </div>

      <Table
        loading={loading}
        rowKey="id"
        dataSource={items}
        pagination={false}
        scroll={{ x: 1080 }}
        columns={[
          { title: 'ID', dataIndex: 'id', width: 54 },
          { title: '登录名', dataIndex: 'username', width: 115 },
          {
            title: '昵称',
            dataIndex: 'nickname',
            width: 215,
            render: (v, r) => (
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, whiteSpace: 'nowrap' }}>
                <UserAvatar avatar={r.avatar} nickname={v} size="extra-small" />
                <b>{v}</b>
                {r.is_seed_admin && <Tag size="small" color="blue">种子管理员</Tag>}
              </div>
            ),
          },
          {
            title: '全局角色',
            width: 155,
            render: (_, u) => (
              <Select
                size="small"
                style={{ width: 138 }}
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
            title: '所属项目',
            render: (_, u) => {
              const projs = u.projects || [];
              const isAdminRole = u.is_seed_admin || u.role_name === '系统管理员';
              if (projs.length === 0) {
                return (
                  <Space spacing={6} wrap>
                    {isAdminRole ? (
                      <Tag size="small" color="purple" type="light">全站项目可见</Tag>
                    ) : (
                      <Typography.Text
                        type="tertiary"
                        size="small"
                        style={{ cursor: 'pointer' }}
                        onClick={() => openAssignProjects(u)}
                      >
                        未绑定项目（点击分配）
                      </Typography.Text>
                    )}
                  </Space>
                );
              }
              const visible = projs.slice(0, 3);
              const extra = projs.length - visible.length;
              return (
                <div
                  style={{ display: 'flex', flexWrap: 'wrap', gap: 4, cursor: 'pointer', alignItems: 'center' }}
                  onClick={() => openAssignProjects(u)}
                  title="点击调整所属项目与项目角色"
                >
                  {visible.map((p) => (
                    <Tag key={p.project_id} size="small" color={p.project_status === 1 ? 'blue' : 'grey'} type="light">
                      {p.project_name}
                      {p.project_role_name ? ` · ${p.project_role_name}` : ''}
                    </Tag>
                  ))}
                  {extra > 0 && (
                    <Tooltip
                      content={projs
                        .slice(3)
                        .map((p) => `${p.project_name}${p.project_role_name ? ` (${p.project_role_name})` : ''}`)
                        .join('、')}
                    >
                      <Tag size="small" color="cyan" type="light">
                        +{extra}
                      </Tag>
                    </Tooltip>
                  )}
                </div>
              );
            },
          },
          {
            title: '状态',
            width: 72,
            render: (_, u) => (
              <Tag color={u.status === 1 ? 'green' : 'red'}>{u.status === 1 ? '启用' : '禁用'}</Tag>
            ),
          },
          {
            title: '最近登录',
            dataIndex: 'last_login_at',
            width: 140,
            render: (v) => <span style={{ whiteSpace: 'nowrap', fontSize: 12.5 }}>{formatDateTime(v)}</span>,
          },
          {
            title: '操作',
            width: 165,
            render: (_, u) => (
              <div style={{ display: 'flex', alignItems: 'center', gap: 4, whiteSpace: 'nowrap' }}>
                <Button
                  size="small"
                  icon={<IconFolder />}
                  theme="light"
                  onClick={() => openAssignProjects(u)}
                >
                  分配项目
                </Button>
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
              </div>
            ),
          },
        ]}
      />

      <Modal
        title="新建用户"
        visible={createOpen}
        width={520}
        onCancel={() => setCreateOpen(false)}
        onOk={async () => {
          if (!username.trim() || password.length < 6 || !roleId) {
            Toast.warning('请填写完整用户名、密码（≥6位）与角色');
            return;
          }
          await api.createUser({
            username: username.trim(),
            nickname: nickname.trim() || username.trim(),
            password,
            role_id: roleId,
            project_ids: createProjectIds,
            project_role_id: createProjRoleId,
          });
          Toast.success(
            createProjectIds.length > 0
              ? `用户已创建并加入 ${createProjectIds.length} 个项目`
              : '用户已创建',
          );
          setCreateOpen(false);
          setUsername('');
          setNickname('');
          setPassword('');
          setCreateProjectIds([]);
          setCreateProjRoleId(0);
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
          <div
            style={{
              marginTop: 4,
              padding: 12,
              borderRadius: 8,
              border: '1px solid var(--semi-color-border)',
              background: 'var(--app-subtle-bg)',
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div style={{ fontSize: 12.5, fontWeight: 600 }}>
              同步加入项目（可选 · 非管理员需加入项目后才可见）
            </div>
            <Select
              multiple
              filter
              style={{ width: '100%' }}
              placeholder={activeAssignableProjects.length > 0 ? '选择该用户直接加入的项目（可多选）' : '暂无可分配的进行中项目'}
              value={createProjectIds}
              onChange={(v) => setCreateProjectIds(v as number[])}
              optionList={activeAssignableProjects.map((p) => ({
                value: p.id,
                label: p.code ? `${p.name} (${p.code})` : p.name,
              }))}
            />
            {createProjectIds.length > 0 && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <Typography.Text type="tertiary" size="small" style={{ whiteSpace: 'nowrap' }}>
                  项目内角色：
                </Typography.Text>
                <Select
                  size="small"
                  style={{ flex: 1 }}
                  value={createProjRoleId}
                  onChange={(v) => setCreateProjRoleId(Number(v))}
                  optionList={[
                    { value: 0, label: '沿用全局角色（推荐）' },
                    ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                  ]}
                />
              </div>
            )}
          </div>
        </div>
      </Modal>

      <Modal
        title={assignUser ? `分配项目：${assignUser.nickname} (${assignUser.username})` : '分配项目'}
        visible={!!assignUser}
        width={620}
        confirmLoading={assignSaving}
        onCancel={() => setAssignUser(null)}
        onOk={handleSaveUserProjects}
      >
        {assignUser && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <Input
                size="small"
                showClear
                placeholder="筛选项目名称或代号..."
                value={assignKeyword}
                onChange={setAssignKeyword}
                style={{ width: 220 }}
              />
              <Space spacing={6}>
                <Tag color="blue" type="light">
                  已选 {Object.keys(assignRoleMap).length} 个项目
                </Tag>
                <Button
                  size="small"
                  theme="light"
                  onClick={() => {
                    const next: Record<number, number> = { ...assignRoleMap };
                    activeAssignableProjects.forEach((p) => {
                      if (!(p.id in next)) next[p.id] = 0;
                    });
                    setAssignRoleMap(next);
                  }}
                >
                  全选进行中
                </Button>
                <Button size="small" theme="borderless" type="tertiary" onClick={() => setAssignRoleMap({})}>
                  清空
                </Button>
              </Space>
            </div>
            <Typography.Text type="tertiary" size="small">
              勾选即加入对应项目；可按项目单独指定项目角色（如「项目负责人」拥有该项目拉人与管理权限），留空则沿用全局角色。
            </Typography.Text>
            <div
              style={{
                maxHeight: 360,
                overflowY: 'auto',
                border: '1px solid var(--semi-color-border)',
                borderRadius: 8,
              }}
            >
              {filteredAssignProjects.length === 0 ? (
                <div style={{ padding: 24, textAlign: 'center', color: 'var(--semi-color-text-2)', fontSize: 13 }}>
                  暂无可分配项目
                </div>
              ) : (
                filteredAssignProjects.map((proj, idx) => {
                  const checked = proj.id in assignRoleMap;
                  return (
                    <div
                      key={proj.id}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 12,
                        padding: '10px 12px',
                        borderBottom: idx === filteredAssignProjects.length - 1 ? 'none' : '1px solid var(--semi-color-border)',
                        background: checked ? 'var(--semi-color-primary-light-default)' : 'transparent',
                      }}
                    >
                      <Checkbox
                        checked={checked}
                        onChange={(e) => toggleProjectAssign(proj.id, !!e.target.checked)}
                      >
                        <Space spacing={6}>
                          <span style={{ fontWeight: 600 }}>{proj.name}</span>
                          {proj.code && (
                            <Tag size="small" color="grey" type="light">
                              {proj.code}
                            </Tag>
                          )}
                          {proj.status !== 1 && (
                            <Tag size="small" color="amber" type="light">
                              已归档
                            </Tag>
                          )}
                        </Space>
                      </Checkbox>
                      <Select
                        size="small"
                        disabled={!checked}
                        style={{ width: 155 }}
                        value={checked ? assignRoleMap[proj.id] : 0}
                        onChange={(v) =>
                          setAssignRoleMap((prev) => ({
                            ...prev,
                            [proj.id]: Number(v),
                          }))
                        }
                        optionList={[
                          { value: 0, label: '沿用全局角色' },
                          ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                        ]}
                      />
                    </div>
                  );
                })
              )}
            </div>
          </div>
        )}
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
  const { user, setBrand, fetchUser, hasPerm } = useAuthStore();
  const canSysSettings = hasPerm('system:settings');
  const [brandName, setBrandName] = useState('AI自动化开发平台');
  const [brandSub, setBrandSub] = useState('智能项目研发与自动化交付平台');
  const [brandTagline, setBrandTagline] = useState('研发自动化中枢');
  const [brandLogo, setBrandLogo] = useState('preset:orbit');
  const [brandVer, setBrandVer] = useState('v1.0');
  const [brandFooter, setBrandFooter] = useState('');
  const [registerEnabled, setRegisterEnabled] = useState(true);
  const [watermarkEnabled, setWatermarkEnabled] = useState(false);
  const [savingBrand, setSavingBrand] = useState(false);

  // P2.1 Personal Private Push Channels (max 5 per user)
  const [myChannels, setMyChannels] = useState<(IMChannelItem & { mention_rules?: { from_user_name: string; to_mention: string }[] })[]>([]);
  const [myEventCatalog, setMyEventCatalog] = useState<{ key: string; label: string; group: string }[]>([]);
  const [myChModalOpen, setMyChModalOpen] = useState(false);
  const [myChForm, setMyChForm] = useState({
    name: '',
    platform: 'feishu',
    webhook_url: '',
    webhook_secret: '',
    keyword: '',
    events: [] as string[],
  });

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
      setBrandName(b.platform_name || 'AI自动化开发平台');
      setBrandSub(b.subtitle || '智能项目研发与自动化交付平台');
      setBrandTagline(b.sider_tagline || '研发自动化中枢');
      setBrandLogo(b.logo || 'preset:orbit');
      setBrandVer(b.version_label || 'v1.0');
      setBrandFooter(b.footer_text || '');
      if (typeof b.register_enabled === 'boolean') {
        setRegisterEnabled(b.register_enabled);
      }
      if (typeof b.watermark_enabled === 'boolean') {
        setWatermarkEnabled(b.watermark_enabled);
      }
    }).catch(() => {});
    v1Api
      .listMyIMChannels()
      .then((res) => {
        setMyChannels(res.items || []);
        setMyEventCatalog(res.event_catalog || []);
      })
      .catch(() => {});
    if (canSysSettings) {
      api.getOAuthSettings().then((o) => {
        setFeishuEnabled(o.feishu.enabled);
        setFeishuAppId(o.feishu.app_id);
        setFeishuRedirect(o.feishu.redirect_uri);
        setDtEnabled(o.dingtalk.enabled);
        setDtAppId(o.dingtalk.app_id);
        setDtRedirect(o.dingtalk.redirect_uri);
      }).catch(() => {});
    }
  }, [canSysSettings]);

  const handleUploadCustomLogo = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      Toast.warning('请选择 PNG / SVG / WEBP / JPG 图片文件');
      return;
    }
    if (file.size > 256 * 1024) {
      Toast.warning('图标文件请控制在 256KB 以内');
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setBrandLogo(reader.result);
        Toast.success('已加载自定义图标，点击「保存平台信息」即可全站生效');
      }
    };
    reader.readAsDataURL(file);
  };

  return (
    <div style={{ maxWidth: 920 }}>
      <Typography.Title heading={4} style={{ marginTop: 0 }}>
        账号与系统设置
      </Typography.Title>
      <Tabs type="line" defaultActiveKey={canSysSettings ? 'brand' : 'me'}>
        {canSysSettings && (
          <TabPane tab="平台信息与品牌图标" itemKey="brand">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 16, paddingTop: 14 }}>
              {/* Live Preview Card */}
              <Card
                title="实时品牌预览（侧边栏 · 登录页 · 浏览器标签图标）"
                bodyStyle={{ padding: 16 }}
              >
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: 14 }}>
                  <div
                    style={{
                      padding: '14px 16px',
                      borderRadius: 12,
                      background: 'linear-gradient(135deg, #0f172a 0%, #1e293b 100%)',
                      color: '#f8fafc',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: 12,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0 }}>
                      <PlatformLogo logo={brandLogo} size={38} radius={10} />
                      <div style={{ minWidth: 0 }}>
                        <div style={{ fontWeight: 700, fontSize: 15, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          {brandName || 'AI自动化开发平台'}
                        </div>
                        <div style={{ fontSize: 11.5, color: '#94a3b8', marginTop: 2 }}>
                          {brandTagline || '研发自动化中枢'}
                        </div>
                      </div>
                    </div>
                    <Tag size="small" color="indigo" type="solid">
                      {brandVer || 'v1.0'}
                    </Tag>
                  </div>

                  <div
                    style={{
                      padding: '14px 16px',
                      borderRadius: 12,
                      background: 'var(--app-surface-bg)',
                      border: '1px solid var(--semi-color-border)',
                      display: 'flex',
                      alignItems: 'center',
                      gap: 14,
                    }}
                  >
                    <PlatformLogo logo={brandLogo} size={46} radius={12} />
                    <div style={{ minWidth: 0 }}>
                      <div style={{ fontWeight: 700, fontSize: 16, color: 'var(--semi-color-text-0)' }}>
                        {brandName || 'AI自动化开发平台'}
                      </div>
                      <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 2 }}>
                        {brandSub || '智能项目研发与自动化交付平台'}
                      </div>
                      {brandFooter && (
                        <div style={{ fontSize: 11, color: 'var(--semi-color-text-3)', marginTop: 4 }}>
                          {brandFooter}
                        </div>
                      )}
                    </div>
                  </div>
                </div>
              </Card>

              {/* Icon Picker Card */}
              <Card
                title="平台品牌图标（同步更新侧边栏、登录页与浏览器 Favicon）"
                headerExtraContent={
                  <Space spacing={8}>
                    <label style={{ cursor: 'pointer', display: 'inline-block' }}>
                      <input
                        type="file"
                        accept="image/png,image/svg+xml,image/webp,image/jpeg"
                        style={{ display: 'none' }}
                        onChange={handleUploadCustomLogo}
                      />
                      <span
                        className="semi-button semi-button-primary semi-button-light semi-button-size-small"
                        style={{ display: 'inline-flex', alignItems: 'center', gap: 5, padding: '0 10px', height: 28, borderRadius: 6 }}
                      >
                        <IconUpload size="small" /> 上传自定义 Logo
                      </span>
                    </label>
                    <Button size="small" theme="borderless" onClick={() => setBrandLogo('preset:orbit')}>
                      恢复默认图标
                    </Button>
                  </Space>
                }
                bodyStyle={{ padding: 16 }}
              >
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: 'repeat(auto-fill, minmax(180px, 1fr))',
                    gap: 10,
                  }}
                >
                  {PLATFORM_LOGO_PRESETS.map((preset) => {
                    const active = brandLogo === preset.key;
                    return (
                      <div
                        key={preset.key}
                        onClick={() => setBrandLogo(preset.key)}
                        style={{
                          cursor: 'pointer',
                          padding: '10px 12px',
                          borderRadius: 10,
                          border: active ? '2px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                          background: active ? 'var(--semi-color-primary-light-default)' : 'var(--app-surface-bg)',
                          display: 'flex',
                          alignItems: 'center',
                          gap: 10,
                          transition: 'all 0.15s ease',
                        }}
                      >
                        <PlatformLogo logo={preset.key} size={38} radius={10} />
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontWeight: 600, fontSize: 13 }}>{preset.name}</div>
                          <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>{preset.tagline}</div>
                        </div>
                      </div>
                    );
                  })}
                </div>
                {brandLogo.startsWith('data:image/') && (
                  <div style={{ marginTop: 10 }}>
                    <Tag color="green" type="light">
                      当前已选中自定义上传图片 Logo
                    </Tag>
                  </div>
                )}
              </Card>

              {/* Platform Info Form Card */}
              <Card title="平台基本信息与注册策略" bodyStyle={{ padding: 16 }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
                    <div>
                      <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>平台名称 *</div>
                      <Input value={brandName} onChange={setBrandName} placeholder="如：AI自动化开发平台" />
                    </div>
                    <div>
                      <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>侧边栏副标语</div>
                      <Input value={brandTagline} onChange={setBrandTagline} placeholder="如：研发自动化中枢" />
                    </div>
                  </div>
                  <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 12 }}>
                    <div>
                      <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>登录页副标题</div>
                      <Input value={brandSub} onChange={setBrandSub} placeholder="如：智能项目研发与自动化交付平台" />
                    </div>
                    <div>
                      <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>版本号展示</div>
                      <Input value={brandVer} onChange={setBrandVer} placeholder="如：v1.0" />
                    </div>
                  </div>
                  <div>
                    <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>底部版权 / 团队组织说明（选填）</div>
                    <Input value={brandFooter} onChange={setBrandFooter} placeholder="如：© 2026 智能工程效能平台团队" />
                  </div>
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      padding: '10px 12px',
                      borderRadius: 8,
                      background: 'var(--semi-color-fill-0)',
                    }}
                  >
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 600 }}>允许登录页自助注册新账号</div>
                      <Typography.Text type="tertiary" size="small">
                        关闭后仅管理员可在「用户管理」中手动开通账号，适合内网私密团队使用
                      </Typography.Text>
                    </div>
                    <Switch checked={registerEnabled} onChange={setRegisterEnabled} />
                  </div>
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      padding: '10px 12px',
                      borderRadius: 8,
                      background: 'var(--semi-color-fill-0)',
                    }}
                  >
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 600 }}>开启防泄密企业动态水印</div>
                      <Typography.Text type="tertiary" size="small">
                        开启后全站叠加低透明度斜向水印（展示当前登录人昵称、账号及日期），不阻塞任何页面交互
                      </Typography.Text>
                    </div>
                    <Switch checked={watermarkEnabled} onChange={setWatermarkEnabled} />
                  </div>
                  <div>
                    <Button
                      theme="solid"
                      loading={savingBrand}
                      onClick={async () => {
                        if (!brandName.trim()) {
                          Toast.warning('平台名称不能为空');
                          return;
                        }
                        setSavingBrand(true);
                        try {
                          const saved = await api.saveBrandSettings({
                            platform_name: brandName.trim(),
                            subtitle: brandSub.trim(),
                            sider_tagline: brandTagline.trim(),
                            logo: brandLogo,
                            version_label: brandVer.trim(),
                            footer_text: brandFooter.trim(),
                            register_enabled: registerEnabled,
                            watermark_enabled: watermarkEnabled,
                          });
                          setBrand(saved);
                          Toast.success('平台信息与品牌图标已保存并全站即时生效');
                        } finally {
                          setSavingBrand(false);
                        }
                      }}
                    >
                      保存平台信息与图标
                    </Button>
                  </div>
                </div>
              </Card>
            </div>
          </TabPane>
        )}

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

            {/* P2.1: Personal Private IM Push Channels */}
            <Card
              title={`我的私有推送通道 (${myChannels.length}/5)`}
              headerExtraContent={
                <Button
                  size="small"
                  theme="solid"
                  icon={<IconPlus />}
                  disabled={myChannels.length >= 5}
                  onClick={() => {
                    setMyChForm({
                      name: '',
                      platform: 'feishu',
                      webhook_url: '',
                      webhook_secret: '',
                      keyword: '',
                      events: ['req_testing_ready', 'qa_gate_failed', 'wf_attention', 'bypass_auth_pending'],
                    });
                    setMyChModalOpen(true);
                  }}
                >
                  新建个人推送
                </Button>
              }
            >
              <Typography.Text type="secondary" size="small" style={{ display: 'block', marginBottom: 10 }}>
                独立于团队群机器人，可绑定您的个人飞书/钉钉机器人 Webhook，仅订阅您关心的交付提醒事件（每人最多 5 条）。
              </Typography.Text>
              <Table
                size="small"
                rowKey="id"
                pagination={false}
                dataSource={myChannels}
                columns={[
                  { title: '名称', dataIndex: 'name', render: (v) => <b>{v}</b> },
                  {
                    title: '平台',
                    dataIndex: 'platform',
                    width: 80,
                    render: (v) => <Tag size="small" color={v === 'feishu' ? 'blue' : 'cyan'}>{v === 'feishu' ? '飞书' : '钉钉'}</Tag>,
                  },
                  {
                    title: '订阅事件',
                    render: (_, r) => <Tag size="small" color="indigo" type="light">{r.events?.length || 0} 类</Tag>,
                  },
                  {
                    title: '启用',
                    width: 70,
                    render: (_, r) => (
                      <Switch
                        size="small"
                        checked={r.enabled}
                        onChange={async (v) => {
                          await v1Api.updateMyIMChannel(r.id, { enabled: v });
                          const res = await v1Api.listMyIMChannels();
                          setMyChannels(res.items || []);
                        }}
                      />
                    ),
                  },
                  {
                    title: '操作',
                    width: 140,
                    render: (_, r) => (
                      <Space spacing={4}>
                        <Button
                          size="small"
                          icon={<IconBolt />}
                          onClick={async () => {
                            const res = await v1Api.testMyIMChannel(r.id);
                            if (res.ok) Toast.success(res.message || '测试推送已发送');
                            else Toast.error(res.error || '发送失败');
                          }}
                        >
                          测试
                        </Button>
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={async () => {
                            await v1Api.deleteMyIMChannel(r.id);
                            Toast.success('已删除私有推送通道');
                            const res = await v1Api.listMyIMChannels();
                            setMyChannels(res.items || []);
                          }}
                        />
                      </Space>
                    ),
                  },
                ]}
              />
            </Card>

            <Modal
              title="新建个人私有 IM 推送通道"
              visible={myChModalOpen}
              onCancel={() => setMyChModalOpen(false)}
              width={560}
              onOk={async () => {
                if (!myChForm.name.trim() || !myChForm.webhook_url.trim()) {
                  Toast.warning('请填写通道名称与 Webhook URL');
                  return;
                }
                await v1Api.createMyIMChannel({
                  name: myChForm.name.trim(),
                  platform: myChForm.platform,
                  webhook_url: myChForm.webhook_url.trim(),
                  webhook_secret: myChForm.webhook_secret.trim(),
                  keyword: myChForm.keyword.trim(),
                  events: myChForm.events,
                });
                Toast.success('个人私有推送通道已创建');
                setMyChModalOpen(false);
                const res = await v1Api.listMyIMChannels();
                setMyChannels(res.items || []);
              }}
            >
              <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
                <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10, width: '100%' }}>
                  <Input placeholder="名称（如：我的飞书待测提醒）*" value={myChForm.name} onChange={(v) => setMyChForm({ ...myChForm, name: v })} />
                  <Select
                    style={{ width: '100%' }}
                    value={myChForm.platform}
                    onChange={(v) => setMyChForm({ ...myChForm, platform: String(v) })}
                    optionList={[
                      { value: 'feishu', label: '飞书' },
                      { value: 'dingtalk', label: '钉钉' },
                    ]}
                  />
                </div>
                <Input placeholder="Webhook URL *" value={myChForm.webhook_url} onChange={(v) => setMyChForm({ ...myChForm, webhook_url: v })} />
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
                  <Input mode="password" placeholder="加签密钥 Secret（可选）" value={myChForm.webhook_secret} onChange={(v) => setMyChForm({ ...myChForm, webhook_secret: v })} />
                  <Input placeholder="安全关键词（可选）" value={myChForm.keyword} onChange={(v) => setMyChForm({ ...myChForm, keyword: v })} />
                </div>
                <div style={{ width: '100%' }}>
                  <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 6 }}>订阅事件 ({myChForm.events.length})</div>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6, maxHeight: 200, overflowY: 'auto' }}>
                    {myEventCatalog.map((ev) => (
                      <Checkbox
                        key={ev.key}
                        checked={myChForm.events.includes(ev.key)}
                        onChange={(e) => {
                          const next = e.target.checked
                            ? Array.from(new Set([...myChForm.events, ev.key]))
                            : myChForm.events.filter((k) => k !== ev.key);
                          setMyChForm({ ...myChForm, events: next });
                        }}
                      >
                        <span style={{ fontSize: 12 }}>{ev.label}</span>
                      </Checkbox>
                    ))}
                  </div>
                </div>
              </Space>
            </Modal>
          </div>
        </TabPane>

        {canSysSettings && (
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
