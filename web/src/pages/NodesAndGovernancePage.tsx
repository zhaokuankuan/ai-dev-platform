import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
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
  TextArea,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import { IconCopy, IconDelete, IconDownload, IconEyeOpened, IconPlus, IconRefresh, IconSend, IconSync } from '@douyinfe/semi-icons';
import { api, UserItem } from '../api/client';
import { AgentDownloadItem, AgentNode, EnrollmentCode, GitCredentialItem, SkillItem, v1Api } from '../api/v1';
import { useAuthStore } from '../stores/authStore';
import { copyToClipboard } from '../utils/clipboard';

type AgentTargetKey = 'windows-amd64' | 'darwin-arm64' | 'darwin-amd64' | 'linux-amd64';

interface AgentTargetMeta {
  key: AgentTargetKey;
  label: string;
  shortLabel: string;
  fileName: string;
}

const AGENT_TARGETS: AgentTargetMeta[] = [
  { key: 'windows-amd64', label: 'Windows (64位)', shortLabel: 'Windows', fileName: 'aidev-agent.exe' },
  { key: 'darwin-arm64', label: 'macOS (M系列)', shortLabel: 'macOS (M系列)', fileName: 'aidev-agent-darwin-arm64' },
  { key: 'darwin-amd64', label: 'macOS (Intel)', shortLabel: 'macOS (Intel)', fileName: 'aidev-agent-darwin-amd64' },
  { key: 'linux-amd64', label: 'Linux (64位)', shortLabel: 'Linux', fileName: 'aidev-agent-linux-amd64' },
];

function detectInitialAgentTarget(): AgentTargetKey {
  if (typeof navigator === 'undefined') return 'windows-amd64';
  const nav = navigator as Navigator & {
    userAgentData?: {
      platform?: string;
    };
  };
  const platform = (nav.userAgentData?.platform || navigator.platform || '').toLowerCase();
  const ua = (navigator.userAgent || '').toLowerCase();

  if (platform.includes('mac') || ua.includes('macintosh') || ua.includes('mac os x')) {
    try {
      const canvas = document.createElement('canvas');
      const gl = canvas.getContext('webgl') || canvas.getContext('experimental-webgl');
      if (gl && 'getExtension' in gl && 'getParameter' in gl) {
        const wgl = gl as WebGLRenderingContext;
        const ext = wgl.getExtension('WEBGL_debug_renderer_info');
        const renderer = String(
          ext ? wgl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : wgl.getParameter(wgl.RENDERER) || ''
        ).toLowerCase();
        if (renderer.includes('intel')) return 'darwin-amd64';
        if (renderer.includes('apple')) return 'darwin-arm64';
      }
    } catch {
      // ignore WebGL probe errors
    }
    return 'darwin-arm64';
  }
  if (platform.includes('linux') || (ua.includes('linux') && !ua.includes('android'))) {
    return 'linux-amd64';
  }
  return 'windows-amd64';
}

function buildAgentEnrollCmd(target: AgentTargetKey, serverURL: string, code: string): string {
  switch (target) {
    case 'darwin-arm64':
      return `chmod +x ./aidev-agent-darwin-arm64 && (xattr -d com.apple.quarantine ./aidev-agent-darwin-arm64 2>/dev/null || true) && ./aidev-agent-darwin-arm64 -server ${serverURL} -enroll ${code}`;
    case 'darwin-amd64':
      return `chmod +x ./aidev-agent-darwin-amd64 && (xattr -d com.apple.quarantine ./aidev-agent-darwin-amd64 2>/dev/null || true) && ./aidev-agent-darwin-amd64 -server ${serverURL} -enroll ${code}`;
    case 'linux-amd64':
      return `chmod +x ./aidev-agent-linux-amd64 && ./aidev-agent-linux-amd64 -server ${serverURL} -enroll ${code}`;
    case 'windows-amd64':
    default:
      return `.\\aidev-agent.exe -server ${serverURL} -enroll ${code}`;
  }
}

function formatSizeMB(bytes: number): string {
  if (!bytes || bytes <= 0) return '';
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export const NodesAndGovernancePage: React.FC = () => {
  const { user, hasPerm } = useAuthStore();
  const isAdmin = Boolean(user?.is_system_admin);
  const canManageNodes = isAdmin;
  const canGov = hasPerm('node:governance');
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [codes, setCodes] = useState<EnrollmentCode[]>([]);
  const [allUsers, setAllUsers] = useState<UserItem[]>([]);
  const [ownerFilter, setOwnerFilter] = useState<number | undefined>(undefined);
  const [serverURL, setServerURL] = useState(window.location.origin);
  const [agentTarget, setAgentTarget] = useState<AgentTargetKey>(() => detectInitialAgentTarget());
  const [agentDownloads, setAgentDownloads] = useState<AgentDownloadItem[]>([]);
  const manualTargetRef = useRef(false);

  // Global Rules
  const [ruleCur, setRuleCur] = useState<{ version_no: number; fingerprint: string; content: string; note: string } | null>(null);
  const [ruleNodes, setRuleNodes] = useState<{ agent_id: string; name: string; online: boolean; joined: boolean; sync_status: string; common_fp: string }[]>([]);
  const [ruleText, setRuleText] = useState('');
  const [ruleNote, setRuleNote] = useState('');
  const [ruleMatrix, setRuleMatrix] = useState<{ line: string; in_center: boolean; present_on: string[] }[]>([]);
  const [ruleVersOpen, setRuleVersOpen] = useState(false);
  const [ruleVers, setRuleVers] = useState<{ id: number; version_no: number; fingerprint: string; note: string; created_by_name: string; is_current: boolean; created_at: string; content: string }[]>([]);

  // Skills
  const [skills, setSkills] = useState<SkillItem[]>([]);
  const [skillModal, setSkillModal] = useState(false);
  const [editSkillId, setEditSkillId] = useState<number | null>(null);
  const [skillImportModal, setSkillImportModal] = useState(false);
  const [skillImportRaw, setSkillImportRaw] = useState('---\nname: go-api-standard\ndescription: Go HTTP API 开发与错误处理规范\ncategory: backend\ntech_stacks: [go]\ntrigger_hint: 新增或修改 Go HTTP/Gin 接口、鉴权或错误处理时加载\nload_mode: on_demand\n---\n\n# Go API 规范\n\n1. 所有错误必须使用 %w 包装。\n2. 接口必须校验租户与项目权限。\n');
  const [skillForm, setSkillForm] = useState({
    name: '',
    description: '',
    category: 'general',
    tech_stacks_text: '',
    trigger_hint: '',
    load_mode: 'on_demand',
    skill_md: '# Skill 指引\n\n- 规则 1\n',
    scope_all: true,
    targets: ['claude', 'codex'],
  });

  // Private Git Credentials
  const [gitCreds, setGitCreds] = useState<GitCredentialItem[]>([]);
  const [gitCredModal, setGitCredModal] = useState(false);
  const [gitCredForm, setGitCredForm] = useState({
    name: '',
    auth_type: 'pat_https',
    host_pattern: '',
    username: 'oauth2',
    secret: '',
    remark: '',
  });

  // Node Env
  const [envVars, setEnvVars] = useState<{ id: number; project_id: number; name: string; masked_value: string; description: string }[]>([]);
  const [envNodes, setEnvNodes] = useState<{ agent_id: string; sync_status: string; drifted_vars_json: string }[]>([]);
  const [envModal, setEnvModal] = useState(false);
  const [envForm, setEnvForm] = useState({ project_id: 0, name: '', value: '', description: '' });

  // Access code modal
  const [codeModal, setCodeModal] = useState(false);
  const [codeRemark, setCodeRemark] = useState('');
  const [codeMaxBind, setCodeMaxBind] = useState(0);

  const [loading, setLoading] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const nodePromise = Promise.all([
        v1Api.listAgents(isAdmin ? ownerFilter : undefined),
        v1Api.listAccessCodes(),
        v1Api.listAgentDownloads().catch(() => ({ items: [] })),
        isAdmin ? api.listUsers().catch(() => ({ items: [] as UserItem[], total: 0 })) : Promise.resolve({ items: [] as UserItem[], total: 0 }),
      ]).then(([ag, ac, dl, us]) => {
        setAgents(ag.items || []);
        setCodes(ac.items || []);
        setAgentDownloads(dl.items || []);
        if (isAdmin) setAllUsers(us.items || []);
        if (ac.server_url) setServerURL(ac.server_url);
      });

      const govPromise = canGov
        ? Promise.all([
            v1Api.rulesOverview(),
            v1Api.rulesMatrix(),
            v1Api.listSkills(),
            v1Api.listEnvVars(),
            v1Api.envOverview(),
            v1Api.listGitCredentials().catch(() => ({ items: [] as GitCredentialItem[] })),
          ]).then(([ro, rm, sk, ev, eo, gc]) => {
            setRuleCur(ro.current || null);
            setRuleText(ro.current?.content || '');
            setRuleNodes(ro.nodes || []);
            setRuleMatrix(rm.rows || []);
            setSkills(sk.items || []);
            setEnvVars(ev.items || []);
            setEnvNodes(eo.nodes || []);
            setGitCreds(gc.items || []);
          })
        : Promise.resolve();

      await Promise.all([nodePromise, govPromise]);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [canGov, isAdmin, ownerFilter]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  useEffect(() => {
    const nav = navigator as Navigator & {
      userAgentData?: {
        getHighEntropyValues?: (hints: string[]) => Promise<{ architecture?: string; platform?: string }>;
      };
    };
    if (!nav.userAgentData?.getHighEntropyValues) return;
    nav.userAgentData
      .getHighEntropyValues(['architecture', 'platform'])
      .then((vals) => {
        if (manualTargetRef.current) return;
        const plat = (vals.platform || '').toLowerCase();
        const arch = (vals.architecture || '').toLowerCase();
        if (plat.includes('mac')) {
          if (arch === 'x86' || arch === 'x86_64' || arch === 'amd64') {
            setAgentTarget('darwin-amd64');
          } else if (arch === 'arm' || arch === 'arm64') {
            setAgentTarget('darwin-arm64');
          }
        }
      })
      .catch(() => {
        // ignore
      });
  }, []);

  const downloadMap = useMemo(() => {
    const map: Record<string, AgentDownloadItem> = {};
    for (const it of agentDownloads) {
      map[it.target] = it;
    }
    return map;
  }, [agentDownloads]);

  const currentTargetMeta = useMemo(
    () => AGENT_TARGETS.find((t) => t.key === agentTarget) || AGENT_TARGETS[0],
    [agentTarget]
  );

  const currentDownload = downloadMap[agentTarget];

  const handleDownloadAgent = () => {
    if (agentDownloads.length > 0 && currentDownload && !currentDownload.available) {
      Toast.warning(`服务端暂未部署 ${currentTargetMeta.label} 安装包（${currentTargetMeta.fileName}）`);
      return;
    }
    const url = currentDownload?.download_url || v1Api.agentDownloadUrl(agentTarget);
    const fileName = currentDownload?.file_name || currentTargetMeta.fileName;
    const a = document.createElement('a');
    a.href = url;
    a.download = fileName;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    Toast.info(`正在下载 ${fileName}`);
  };

  const copyText = (txt: string) => {
    void copyToClipboard(txt, '已复制到剪贴板');
  };

  const canEditNode = (node: AgentNode) =>
    canManageNodes || Boolean(user?.id && node.owner_id === user.id);

  return (
    <div>
      <div className="page-toolbar">
        <Typography.Title heading={4} style={{ margin: 0 }}>
          {canGov
            ? '节点管理、全局规则、Skill 与托管环境变量中心'
            : isAdmin
              ? '执行节点管理与客户端接入'
              : '我的执行节点与客户端接入'}
        </Typography.Title>
        <Button icon={<IconRefresh />} onClick={loadAll} loading={loading}>
          刷新全部
        </Button>
      </div>

      <Tabs type="line" defaultActiveKey="nodes">
        {/* Tab 1: Nodes */}
        <TabPane tab={`${isAdmin ? '执行节点' : '我的执行节点'} (${agents.length})`} itemKey="nodes">
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
            <Banner
              type="info"
              fullMode={false}
              style={{ flex: 1, minWidth: 280 }}
              description={
                isAdmin
                  ? '管理员视图：可查看全部用户的执行节点并调整节点归属用户；普通成员仅能看到并在本人名下的终端节点上执行工作流（每人支持接入多台终端）。'
                  : '当前仅展示您本人名下的执行节点（单账号支持接入多台电脑/终端）。执行工作流、终端操作与工作区同步均严格限定在您自己的节点上，不可加载他人节点。'
              }
            />
            {isAdmin && allUsers.length > 0 && (
              <Select
                style={{ width: 220 }}
                filter
                showClear
                placeholder="按所属用户筛选节点..."
                value={ownerFilter}
                onChange={(v) => setOwnerFilter(v ? Number(v) : undefined)}
                optionList={allUsers.map((u) => ({
                  value: u.id,
                  label: `${u.nickname || u.username} (${u.username})`,
                }))}
              />
            )}
          </div>
          <Table
            rowKey="agent_id"
            dataSource={agents}
            pagination={false}
            columns={[
              {
                title: '节点名称 / ID',
                render: (_, r) => (
                  <div>
                    <strong>{r.name}</strong>{' '}
                    <Tag size="small" color={r.online ? 'green' : 'grey'}>{r.online ? '在线' : '离线'}</Tag>
                    {r.is_shared && (
                      <>
                        {' '}
                        <Tag size="small" color="teal" type="solid">共享测试机</Tag>
                      </>
                    )}
                    {user?.id && r.owner_id === user.id && (
                      <>
                        {' '}
                        <Tag size="small" color="blue">我的节点</Tag>
                      </>
                    )}
                    <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                      <code>{r.agent_id}</code> · {r.os}/{r.arch} · {r.remote_ip || '-'}
                      {r.public_host ? ` · 对外 ${r.public_host}` : ''}
                    </div>
                  </div>
                ),
              },
              {
                title: '所属用户',
                width: isAdmin ? 200 : 150,
                render: (_, r) => {
                  const display = r.owner_nickname || r.owner_username || (r.owner_id ? `用户 #${r.owner_id}` : '未分配');
                  if (isAdmin && allUsers.length > 0) {
                    return (
                      <Select
                        size="small"
                        filter
                        style={{ width: 175 }}
                        value={r.owner_id || undefined}
                        placeholder="选择归属用户"
                        onChange={(v) => {
                          if (!v) return;
                          v1Api
                            .updateAgent(r.agent_id, { owner_id: Number(v) })
                            .then(() => {
                              Toast.success('已更新节点所属用户');
                              loadAll();
                            });
                        }}
                        optionList={allUsers.map((u) => ({
                          value: u.id,
                          label: `${u.nickname || u.username} (${u.username})`,
                        }))}
                      />
                    );
                  }
                  return (
                    <Space spacing={4}>
                      <Tag size="small" color={r.owner_id === user?.id ? 'blue' : 'grey'} type="light">
                        {display}
                      </Tag>
                      {r.owner_username && r.owner_username !== r.owner_nickname && (
                        <Typography.Text type="tertiary" size="small">
                          ({r.owner_username})
                        </Typography.Text>
                      )}
                    </Space>
                  );
                },
              },
              {
                title: '资源监控',
                render: (_, r) => (
                  <Space wrap>
                    <Tag size="small">CPU {r.cpu_percent.toFixed(1)}%</Tag>
                    <Tag size="small">MEM {r.mem_percent.toFixed(1)}%</Tag>
                    <Tag size="small">PTY {r.pty_count}/{r.max_concurrency}</Tag>
                  </Space>
                ),
              },
              {
                title: '参与调度',
                render: (_, r) => (
                  <Switch
                    checked={r.enabled}
                    disabled={!canEditNode(r)}
                    onChange={(v) => v1Api.updateAgent(r.agent_id, { enabled: v }).then(loadAll)}
                  />
                ),
              },
              {
                title: '仅远程终端',
                render: (_, r) => (
                  <Switch
                    checked={r.remote_only}
                    disabled={!canEditNode(r)}
                    onChange={(v) => v1Api.updateAgent(r.agent_id, { remote_only: v }).then(loadAll)}
                  />
                ),
              },
              ...(isAdmin
                ? [
                    {
                      title: '共享测试机',
                      render: (_: unknown, r: AgentNode) => (
                        <Space vertical align="start" spacing={4}>
                          <Switch
                            checked={Boolean(r.is_shared)}
                            onChange={(v) =>
                              v1Api
                                .updateAgent(r.agent_id, { is_shared: v })
                                .then(() => {
                                  Toast.success(v ? '已设为团队共享测试机（全员项目可选用）' : '已取消共享测试机标识');
                                  loadAll();
                                })
                            }
                          />
                          {r.is_shared && (
                            <Input
                              size="small"
                              style={{ width: 148 }}
                              defaultValue={r.public_host || ''}
                              placeholder="对外 IP/域名 (如 64.83.14.102)"
                              onBlur={(e) => {
                                const val = e.target.value.trim();
                                if (val !== (r.public_host || '')) {
                                  v1Api
                                    .updateAgent(r.agent_id, { public_host: val })
                                    .then(() => {
                                      Toast.success('已更新对外访问地址');
                                      loadAll();
                                    });
                                }
                              }}
                            />
                          )}
                        </Space>
                      ),
                    },
                  ]
                : []),
              {
                title: 'API 兜底',
                render: (_, r) => (
                  <Switch
                    checked={r.api_access_enabled}
                    disabled={!canEditNode(r)}
                    onChange={(v) => v1Api.updateAgent(r.agent_id, { api_access_enabled: v }).then(loadAll)}
                  />
                ),
              },
              {
                title: '操作',
                width: 90,
                render: (_, r) =>
                  canEditNode(r) ? (
                    <Popconfirm title="确认移除该节点？" onConfirm={() => v1Api.deleteAgent(r.agent_id).then(loadAll)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  ) : (
                    <Typography.Text type="tertiary" size="small">只读</Typography.Text>
                  ),
              },
            ]}
          />
        </TabPane>

        {/* Tab 2: Enrollment Codes */}
        <TabPane tab={`对接码与安装指引 (${codes.length})`} itemKey="codes">
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
            <Typography.Text type="secondary">
              生成对接码后，先下载对应系统的 Agent 客户端，再在目标 Windows / macOS / Linux 机器执行下方命令即可自动换取长期设备凭据并建立 WSS 隧道。
            </Typography.Text>
            <Space wrap style={{ flexShrink: 0 }}>
              <Select
                value={agentTarget}
                style={{ width: 205 }}
                onChange={(val) => {
                  manualTargetRef.current = true;
                  setAgentTarget(val as AgentTargetKey);
                }}
                optionList={AGENT_TARGETS.map((t) => {
                  const info = downloadMap[t.key];
                  const suffix =
                    info?.available && info.size_bytes > 0
                      ? ` · ${formatSizeMB(info.size_bytes)}`
                      : info && !info.available
                        ? ' (未部署)'
                        : '';
                  return { value: t.key, label: `${t.label}${suffix}` };
                })}
              />
              <Tooltip
                content={
                  currentDownload && !currentDownload.available
                    ? `服务端暂未部署 ${currentTargetMeta.fileName}`
                    : `下载 ${currentTargetMeta.fileName}${currentDownload?.size_bytes ? ` (${formatSizeMB(currentDownload.size_bytes)})` : ''}`
                }
              >
                <span>
                  <Button
                    icon={<IconDownload />}
                    type="primary"
                    theme="light"
                    disabled={Boolean(currentDownload && !currentDownload.available)}
                    onClick={handleDownloadAgent}
                  >
                    下载 {currentTargetMeta.shortLabel} Agent
                  </Button>
                </span>
              </Tooltip>
              <Button theme="solid" icon={<IconPlus />} onClick={() => setCodeModal(true)}>
                生成对接码
              </Button>
            </Space>
          </div>

          <Table
            rowKey="id"
            dataSource={codes}
            pagination={false}
            columns={[
              { title: '对接码', dataIndex: 'code', render: (v) => <code>{v}</code> },
              {
                title: '所属用户',
                width: 150,
                render: (_, r) => {
                  const label = r.creator_nickname || r.creator_username || (r.created_by ? `用户 #${r.created_by}` : '-');
                  return (
                    <Space spacing={4}>
                      <Tag size="small" color={r.created_by === user?.id ? 'blue' : 'grey'} type="light">
                        {label}
                      </Tag>
                      {r.created_by === user?.id && (
                        <Typography.Text type="tertiary" size="small">
                          我
                        </Typography.Text>
                      )}
                    </Space>
                  );
                },
              },
              { title: '备注', dataIndex: 'remark' },
              { title: '已绑定 / 上限', render: (_, r) => `${r.bound_count} / ${r.max_bind || '不限'}` },
              {
                title: `一键上线命令 (${currentTargetMeta.shortLabel})`,
                render: (_, r) => {
                  const cmd = buildAgentEnrollCmd(agentTarget, serverURL, r.code);
                  return (
                    <Space align="center">
                      <code style={{ fontSize: 12, wordBreak: 'break-all' }}>{cmd}</code>
                      <Button size="small" icon={<IconCopy />} onClick={() => copyText(cmd)} />
                    </Space>
                  );
                },
              },
              {
                title: '操作',
                width: 80,
                render: (_, r) => (
                  <Popconfirm title="删除该对接码？" onConfirm={() => v1Api.deleteAccessCode(r.id).then(loadAll)}>
                    <Button size="small" type="danger" icon={<IconDelete />} />
                  </Popconfirm>
                ),
              },
            ]}
          />
        </TabPane>

        {/* Tab 3: Global Rules CLAUDE.md */}
        {canGov && (
        <TabPane tab="全局规则 (CLAUDE.md)" itemKey="rules">
          <div style={{ display: 'grid', gridTemplateColumns: '1.2fr 1fr', gap: 14 }}>
            <Card
              title={`规则中心（当前 v${ruleCur?.version_no || 0} · fp:${ruleCur?.fingerprint || '-'}）`}
              headerExtraContent={
                <Space>
                  <Button
                    size="small"
                    onClick={async () => {
                      const res = await v1Api.listRuleVersions();
                      setRuleVers(res.items || []);
                      setRuleVersOpen(true);
                    }}
                  >
                    历史版本 / 回滚
                  </Button>
                  <Button size="small" icon={<IconSync />} onClick={() => v1Api.scanRules().then((r) => { Toast.success(`已向 ${r.pushed_nodes} 台在线节点推送同步`); loadAll(); })}>
                    全网同步
                  </Button>
                </Space>
              }
            >
              <TextArea rows={14} value={ruleText} onChange={setRuleText} style={{ fontFamily: 'monospace' }} />
              <Space style={{ marginTop: 10, width: '100%' }}>
                <Input value={ruleNote} onChange={setRuleNote} placeholder="版本发布说明..." style={{ flex: 1 }} />
                <Button
                  theme="solid"
                  onClick={async () => {
                    await v1Api.publishRuleCenter(ruleText, ruleNote || '更新全局规则');
                    Toast.success('已发布新版本全局规则并下发在线节点');
                    setRuleNote('');
                    loadAll();
                  }}
                >
                  发布新版本
                </Button>
              </Space>
            </Card>

            <Card title="节点纳管状态与跨节点规则矩阵">
              <Table
                rowKey="agent_id"
                size="small"
                pagination={false}
                dataSource={ruleNodes}
                columns={[
                  { title: '节点', dataIndex: 'name' },
                  {
                    title: '状态',
                    dataIndex: 'sync_status',
                    render: (v) => <Tag size="small" color={v === 'synced' ? 'green' : v === 'pending' ? 'orange' : 'grey'}>{v}</Tag>,
                  },
                  {
                    title: '纳入统管',
                    render: (_, r) => (
                      <Switch
                        size="small"
                        checked={r.joined}
                        onChange={(v) => v1Api.setNodeRuleJoin(r.agent_id, v).then(loadAll)}
                      />
                    ),
                  },
                ]}
              />
              <Typography.Title heading={6} style={{ marginTop: 14 }}>
                规则行对比矩阵 ({ruleMatrix.length})
              </Typography.Title>
              <div style={{ maxHeight: 220, overflowY: 'auto' }}>
                {ruleMatrix.map((row, idx) => (
                  <div
                    key={idx}
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      padding: '4px 6px',
                      borderBottom: '1px solid var(--semi-color-border)',
                      fontSize: 12,
                    }}
                  >
                    <span>{row.line}</span>
                    <Space>
                      {row.in_center ? (
                        <Tag size="small" color="blue">全局通用</Tag>
                      ) : (
                        <Button
                          size="small"
                          theme="borderless"
                          onClick={() => v1Api.promoteRuleLines([row.line]).then(() => { Toast.success('已提升为全局通用规则'); loadAll(); })}
                        >
                          提升为通用
                        </Button>
                      )}
                    </Space>
                  </div>
                ))}
              </div>
            </Card>
          </div>
        </TabPane>
        )}

        {/* Tab 4: Skill Center */}
        {canGov && (
        <TabPane tab={`全局 Skill 中心 (${skills.length})`} itemKey="skills">
          <Banner
            type="info"
            fullMode={false}
            closeIcon={null}
            style={{ marginBottom: 12 }}
            description="在此集中维护组织级 AI Skills 技能包；各项目在「项目管理 → 治理 → AI Skills」中按需勾选装配。默认「按需加载」仅向 AI 暴露触发索引，命中时由 AI 自动调用 MCP get_skill 拉取正文，不浪费上下文 Token。"
          />
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <Button onClick={() => setSkillImportModal(true)}>
              导入 SKILL.md
            </Button>
            <Button
              theme="solid"
              icon={<IconPlus />}
              onClick={() => {
                setEditSkillId(null);
                setSkillForm({
                  name: '',
                  description: '',
                  category: 'general',
                  tech_stacks_text: '',
                  trigger_hint: '',
                  load_mode: 'on_demand',
                  skill_md: '# Skill 指引\n\n- 规则 1\n',
                  scope_all: true,
                  targets: ['claude', 'codex'],
                });
                setSkillModal(true);
              }}
            >
              新建 Skill 技能包
            </Button>
          </div>
          <Table
            rowKey="id"
            dataSource={skills}
            pagination={false}
            columns={[
              {
                title: '名称 / 分类',
                render: (_, r) => (
                  <Space wrap spacing={4}>
                    <strong>{r.name}</strong>
                    <Tag size="small" color="blue">{r.category || 'general'}</Tag>
                    <Tag size="small" color={r.load_mode === 'always' ? 'orange' : 'cyan'}>
                      {r.load_mode === 'always' ? '每次必载' : '按需加载'}
                    </Tag>
                    {r.current_version ? <Tag size="small" type="light">v{r.current_version}</Tag> : null}
                  </Space>
                ),
              },
              {
                title: '说明与触发提示',
                render: (_, r) => (
                  <div style={{ fontSize: 12 }}>
                    <div>{r.description || '-'}</div>
                    {r.trigger_hint && (
                      <div style={{ color: 'var(--semi-color-text-2)', marginTop: 2 }}>触发：{r.trigger_hint}</div>
                    )}
                  </div>
                ),
              },
              {
                title: '技术栈 / 使用统计',
                render: (_, r) => (
                  <Space vertical align="start" spacing={2}>
                    <Space wrap spacing={4}>
                      {(r.tech_stacks || []).length > 0
                        ? (r.tech_stacks || []).map((st) => <Tag key={st} size="small" color="green">{st}</Tag>)
                        : <span style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>全栈通用</span>}
                    </Space>
                    <span style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                      绑定 {r.project_count || 0} 项目 · AI 调用 {r.usage_count || 0} 次
                    </span>
                  </Space>
                ),
              },
              {
                title: '启用',
                render: (_, r) => <Switch checked={r.enabled} onChange={() => v1Api.toggleSkill(r.id).then(loadAll)} />,
              },
              {
                title: '操作',
                width: 230,
                render: (_, r) => (
                  <Space>
                    <Button
                      size="small"
                      onClick={() => {
                        setEditSkillId(r.id);
                        setSkillForm({
                          name: r.name,
                          description: r.description || '',
                          category: r.category || 'general',
                          tech_stacks_text: (r.tech_stacks || []).join(', '),
                          trigger_hint: r.trigger_hint || '',
                          load_mode: r.load_mode || 'on_demand',
                          skill_md: r.latest_md || '',
                          scope_all: r.scope_all,
                          targets: r.targets || ['claude', 'codex'],
                        });
                        setSkillModal(true);
                      }}
                    >
                      编辑
                    </Button>
                    <Button
                      size="small"
                      theme="solid"
                      icon={<IconSend />}
                      onClick={() => v1Api.deploySkill(r.id).then((res) => Toast.success(`已向 ${res.pushed_nodes} 台在线节点下发 Skill`))}
                    >
                      下发
                    </Button>
                    <Popconfirm title="确认删除此 Skill？" onConfirm={() => v1Api.deleteSkill(r.id).then(loadAll)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>
        )}

        {/* Tab 4.5: Private Git Credentials */}
        {canGov && (
        <TabPane tab={`私有 Git 凭据 (${gitCreds.length})`} itemKey="git-creds">
          <Banner
            type="info"
            fullMode={false}
            closeIcon={null}
            style={{ marginBottom: 12 }}
            description="使用 AES-256-GCM 密文托管私有 Git 仓库 PAT / SSH 部署私钥；在项目配置中选择绑定后，执行节点拉取/推送时通过临时 Header 或 0600 临时私钥注入，绝不落盘明文至 .git/config。"
          />
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'flex-end' }}>
            <Button theme="solid" icon={<IconPlus />} onClick={() => setGitCredModal(true)}>
              新增 Git 凭据
            </Button>
          </div>
          <Table
            rowKey="id"
            dataSource={gitCreds}
            pagination={false}
            columns={[
              { title: '凭据名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
              {
                title: '鉴权方式',
                dataIndex: 'auth_type',
                render: (v) => <Tag color={v === 'ssh_key' ? 'purple' : 'blue'}>{v === 'ssh_key' ? 'SSH 部署私钥' : 'HTTPS PAT 令牌'}</Tag>,
              },
              { title: '匹配域名', dataIndex: 'host_pattern', render: (v) => <code>{v || '全部域名'}</code> },
              { title: '用户名', dataIndex: 'username', render: (v) => <code>{v || '-'}</code> },
              { title: '密文掩码', dataIndex: 'secret_mask', render: (v) => <code>{v || '已加密'}</code> },
              { title: '备注', dataIndex: 'remark' },
              {
                title: '操作',
                width: 90,
                render: (_, r) => (
                  <Popconfirm title="确认删除此 Git 凭据？" onConfirm={() => v1Api.deleteGitCredential(r.id).then(loadAll)}>
                    <Button size="small" type="danger" icon={<IconDelete />} />
                  </Popconfirm>
                ),
              },
            ]}
          />
        </TabPane>
        )}

        {/* Tab 5: Managed Node Env */}
        {canGov && (
        <TabPane tab={`托管环境变量 (${envVars.length})`} itemKey="env">
          <Banner
            type="info"
            fullMode={false}
            style={{ marginBottom: 12 }}
            description="支持全局 (global.env) 与项目级 (p<id>.env) 隔离下发至执行节点；查看变量明文将强制记录操作审计日志。"
          />
          <Space style={{ marginBottom: 12, justifyContent: 'space-between', width: '100%' }}>
            <Space>
              {envNodes.map((n) => (
                <Tag key={n.agent_id} color={n.sync_status === 'synced' ? 'green' : 'orange'}>
                  {n.agent_id}: {n.sync_status}
                </Tag>
              ))}
            </Space>
            <Space>
              <Button icon={<IconSync />} onClick={() => v1Api.syncEnv().then((r) => { Toast.success(`已同步环境变量至 ${r.pushed_nodes} 台在线节点`); loadAll(); })}>
                全网推送同步
              </Button>
              <Button theme="solid" icon={<IconPlus />} onClick={() => setEnvModal(true)}>
                新增变量
              </Button>
            </Space>
          </Space>
          <Table
            rowKey="id"
            dataSource={envVars}
            pagination={false}
            columns={[
              { title: '作用域', dataIndex: 'project_id', render: (v) => <Tag>{v === 0 ? 'global.env' : `p${v}.env`}</Tag> },
              { title: '变量名', dataIndex: 'name', render: (v) => <code>{v}</code> },
              { title: '掩码值', dataIndex: 'masked_value', render: (v) => <code>{v}</code> },
              { title: '说明', dataIndex: 'description' },
              {
                title: '操作',
                width: 160,
                render: (_, r) => (
                  <Space>
                    <Button
                      size="small"
                      icon={<IconEyeOpened />}
                      onClick={async () => {
                        const res = await v1Api.revealEnvVar(r.id);
                        Modal.info({
                          title: `环境变量明文：${res.name}（已记录审计日志）`,
                          content: <code style={{ wordBreak: 'break-all' }}>{res.value}</code>,
                        });
                      }}
                    >
                      明文
                    </Button>
                    <Popconfirm title="删除此变量？" onConfirm={() => v1Api.deleteEnvVar(r.id).then(loadAll)}>
                      <Button size="small" type="danger" icon={<IconDelete />} />
                    </Popconfirm>
                  </Space>
                ),
              },
            ]}
          />
        </TabPane>
        )}
      </Tabs>

      {/* Modals */}
      <Modal
        title="生成节点对接码"
        visible={codeModal}
        onCancel={() => setCodeModal(false)}
        onOk={async () => {
          await v1Api.createAccessCode({ remark: codeRemark, max_bind: codeMaxBind });
          setCodeModal(false);
          setCodeRemark('');
          loadAll();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={codeRemark} onChange={setCodeRemark} placeholder="备注（如：研发 01 号开发机）" />
          <div>最大绑定台数（0 为不限，支持同一人在多台终端复用）</div>
          <InputNumber value={codeMaxBind} min={0} onChange={(v) => setCodeMaxBind(Number(v))} />
        </Space>
      </Modal>

      <Modal
        title={editSkillId ? `编辑 Skill：${skillForm.name}` : '新建全局 Skill 技能包'}
        visible={skillModal}
        onCancel={() => setSkillModal(false)}
        onOk={async () => {
          if (!skillForm.name.trim()) return;
          const stacks = skillForm.tech_stacks_text
            .split(/[,，\s]+/)
            .map((s) => s.trim())
            .filter(Boolean);
          const payload = {
            name: skillForm.name.trim(),
            description: skillForm.description,
            category: skillForm.category,
            tech_stacks: stacks,
            trigger_hint: skillForm.trigger_hint,
            load_mode: skillForm.load_mode,
            skill_md: skillForm.skill_md,
            scope_all: skillForm.scope_all,
            targets: skillForm.targets,
          };
          if (editSkillId) {
            await v1Api.updateSkill(editSkillId, payload);
            Toast.success('Skill 已更新并发布新版本');
          } else {
            await v1Api.createSkill(payload);
            Toast.success('Skill 技能包已创建');
          }
          setSkillModal(false);
          loadAll();
        }}
        width={660}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 140px 150px', gap: 8, width: '100%' }}>
            <Input disabled={!!editSkillId} value={skillForm.name} onChange={(v) => setSkillForm({ ...skillForm, name: v })} placeholder="Skill 标识名（如：go-api-standard）" />
            <Select
              style={{ width: '100%' }}
              value={skillForm.category}
              onChange={(v) => setSkillForm({ ...skillForm, category: String(v) })}
              optionList={[
                { value: 'backend', label: '后端 (backend)' },
                { value: 'frontend', label: '前端 (frontend)' },
                { value: 'testing', label: '测试 (testing)' },
                { value: 'devops', label: '运维 (devops)' },
                { value: 'security', label: '安全 (security)' },
                { value: 'general', label: '通用 (general)' },
              ]}
            />
            <Select
              style={{ width: '100%' }}
              value={skillForm.load_mode}
              onChange={(v) => setSkillForm({ ...skillForm, load_mode: String(v) })}
              optionList={[
                { value: 'on_demand', label: '按需加载 (推荐)' },
                { value: 'always', label: '每次开工必载' },
              ]}
            />
          </div>
          <Input value={skillForm.description} onChange={(v) => setSkillForm({ ...skillForm, description: v })} placeholder="简短描述（展示在目录与列表）" />
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, width: '100%' }}>
            <Input value={skillForm.trigger_hint} onChange={(v) => setSkillForm({ ...skillForm, trigger_hint: v })} placeholder="AI 触发提示（例如：涉及数据库 DDL/索引变更时加载）" />
            <Input value={skillForm.tech_stacks_text} onChange={(v) => setSkillForm({ ...skillForm, tech_stacks_text: v })} placeholder="匹配技术栈（逗号分隔，如：go, java, react）" />
          </div>
          <TextArea rows={10} value={skillForm.skill_md} onChange={(v) => setSkillForm({ ...skillForm, skill_md: v })} style={{ fontFamily: 'monospace' }} placeholder="SKILL.md 完整规范正文..." />
        </Space>
      </Modal>

      <Modal
        title="从 SKILL.md 快速导入技能包"
        visible={skillImportModal}
        onCancel={() => setSkillImportModal(false)}
        onOk={async () => {
          if (!skillImportRaw.trim()) return;
          const res = await v1Api.importSkillMarkdown({ raw_markdown: skillImportRaw });
          Toast.success(res.updated ? `已更新 Skill「${res.skill.name}」新版本` : `已导入新 Skill「${res.skill.name}」`);
          setSkillImportModal(false);
          loadAll();
        }}
        width={660}
      >
        <Typography.Paragraph type="secondary" size="small">
          粘贴标准带 YAML Frontmatter（name / description / category / tech_stacks / trigger_hint / load_mode）的 SKILL.md 文本即可一键建库或增量发版。
        </Typography.Paragraph>
        <TextArea rows={13} value={skillImportRaw} onChange={setSkillImportRaw} style={{ fontFamily: 'monospace' }} />
      </Modal>

      <Modal
        title="新增私有 Git 凭据（AES-256-GCM 加密托管）"
        visible={gitCredModal}
        onCancel={() => setGitCredModal(false)}
        onOk={async () => {
          if (!gitCredForm.name.trim() || !gitCredForm.secret.trim()) {
            Toast.warning('请填写凭据名称与令牌/私钥内容');
            return;
          }
          await v1Api.createGitCredential(gitCredForm);
          Toast.success('私有 Git 凭据已加密保存');
          setGitCredModal(false);
          setGitCredForm({ name: '', auth_type: 'pat_https', host_pattern: '', username: 'oauth2', secret: '', remark: '' });
          loadAll();
        }}
        width={560}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={gitCredForm.name} onChange={(v) => setGitCredForm({ ...gitCredForm, name: v })} placeholder="凭据名称（如：公司内网 GitLab CI Token）" />
          <Space style={{ width: '100%' }}>
            <Select
              style={{ width: 180 }}
              value={gitCredForm.auth_type}
              onChange={(v) => setGitCredForm({ ...gitCredForm, auth_type: String(v) })}
              optionList={[
                { value: 'pat_https', label: 'HTTPS PAT / Token' },
                { value: 'ssh_key', label: 'SSH 部署私钥' },
              ]}
            />
            <Input style={{ flex: 1 }} value={gitCredForm.host_pattern} onChange={(v) => setGitCredForm({ ...gitCredForm, host_pattern: v })} placeholder="匹配域名（如：gitlab.company.com，留空通配）" />
          </Space>
          {gitCredForm.auth_type === 'pat_https' ? (
            <>
              <Input value={gitCredForm.username} onChange={(v) => setGitCredForm({ ...gitCredForm, username: v })} placeholder="HTTPS 用户名（GitLab 填 oauth2，GitHub 填 x-access-token）" />
              <Input mode="password" value={gitCredForm.secret} onChange={(v) => setGitCredForm({ ...gitCredForm, secret: v })} placeholder="Personal Access Token / Password" />
            </>
          ) : (
            <TextArea rows={6} value={gitCredForm.secret} onChange={(v) => setGitCredForm({ ...gitCredForm, secret: v })} style={{ fontFamily: 'monospace' }} placeholder="-----BEGIN OPENSSH PRIVATE KEY----- ..." />
          )}
          <Input value={gitCredForm.remark} onChange={(v) => setGitCredForm({ ...gitCredForm, remark: v })} placeholder="备注（可选）" />
        </Space>
      </Modal>

      <Modal title="全局规则 (CLAUDE.md) 历史版本与回滚" visible={ruleVersOpen} onCancel={() => setRuleVersOpen(false)} footer={null} width={640}>
        {ruleVers.map((rv) => (
          <Card key={rv.id} style={{ marginBottom: 10 }} bodyStyle={{ padding: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
              <Space>
                <Tag color={rv.is_current ? 'green' : 'blue'}>v{rv.version_no}{rv.is_current ? ' (当前)' : ''}</Tag>
                <span>{rv.created_by_name || '-'}</span>
                <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>{rv.note}</span>
              </Space>
              {!rv.is_current && (
                <Button
                  size="small"
                  onClick={async () => {
                    await v1Api.adoptRuleVersion(rv.id);
                    Toast.success(`已回滚至全局规则 v${rv.version_no}`);
                    setRuleVersOpen(false);
                    loadAll();
                  }}
                >
                  回滚采用
                </Button>
              )}
            </div>
            <pre style={{ margin: 0, fontSize: 12, maxHeight: 120, overflow: 'auto', background: 'var(--app-subtle-bg)', padding: 8, borderRadius: 6 }}>
              {rv.content}
            </pre>
          </Card>
        ))}
      </Modal>

      <Modal
        title="新增 / 更新托管环境变量"
        visible={envModal}
        onCancel={() => setEnvModal(false)}
        onOk={async () => {
          if (!envForm.name.trim() || !envForm.value.trim()) return;
          await v1Api.upsertEnvVar(envForm);
          setEnvModal(false);
          setEnvForm({ project_id: 0, name: '', value: '', description: '' });
          loadAll();
        }}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div>项目 ID（0 表示全局 global.env）</div>
          <InputNumber value={envForm.project_id} min={0} onChange={(v) => setEnvForm({ ...envForm, project_id: Number(v) })} />
          <Input value={envForm.name} onChange={(v) => setEnvForm({ ...envForm, name: v })} placeholder="变量名（如：NPM_TOKEN）" />
          <Input mode="password" value={envForm.value} onChange={(v) => setEnvForm({ ...envForm, value: v })} placeholder="变量明文值" />
          <Input value={envForm.description} onChange={(v) => setEnvForm({ ...envForm, description: v })} placeholder="用途说明" />
        </Space>
      </Modal>
    </div>
  );
};
