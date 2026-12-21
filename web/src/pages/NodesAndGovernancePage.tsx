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
import { AgentDownloadItem, AgentNode, EnrollmentCode, v1Api } from '../api/v1';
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
  const [skills, setSkills] = useState<{ id: number; name: string; description: string; enabled: boolean; scope_all: boolean; targets: string[]; latest_md: string }[]>([]);
  const [skillModal, setSkillModal] = useState(false);
  const [skillForm, setSkillForm] = useState({ name: '', description: '', skill_md: '# Skill 指引\n\n- 规则 1\n', scope_all: true, targets: ['claude', 'codex'] });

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
          ]).then(([ro, rm, sk, ev, eo]) => {
            setRuleCur(ro.current || null);
            setRuleText(ro.current?.content || '');
            setRuleNodes(ro.nodes || []);
            setRuleMatrix(rm.rows || []);
            setSkills(sk.items || []);
            setEnvVars(ev.items || []);
            setEnvNodes(eo.nodes || []);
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
        <TabPane tab={`Skill 中心 (${skills.length})`} itemKey="skills">
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'flex-end' }}>
            <Button theme="solid" icon={<IconPlus />} onClick={() => setSkillModal(true)}>
              新建 Skill 技能包
            </Button>
          </div>
          <Table
            rowKey="id"
            dataSource={skills}
            pagination={false}
            columns={[
              { title: '名称', dataIndex: 'name', render: (v) => <strong>{v}</strong> },
              { title: '说明', dataIndex: 'description' },
              {
                title: '目标 CLI',
                render: (_, r) => (
                  <Space>{(r.targets || []).map((t) => <Tag key={t} size="small">{t}</Tag>)}</Space>
                ),
              },
              {
                title: '启用',
                render: (_, r) => <Switch checked={r.enabled} onChange={() => v1Api.toggleSkill(r.id).then(loadAll)} />,
              },
              {
                title: '操作',
                width: 180,
                render: (_, r) => (
                  <Space>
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
        title="新建 Skill 技能包"
        visible={skillModal}
        onCancel={() => setSkillModal(false)}
        onOk={async () => {
          if (!skillForm.name.trim()) return;
          await v1Api.createSkill(skillForm);
          setSkillModal(false);
          loadAll();
        }}
        width={600}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <Input value={skillForm.name} onChange={(v) => setSkillForm({ ...skillForm, name: v })} placeholder="Skill 标识名（如：go-code-review）" />
          <Input value={skillForm.description} onChange={(v) => setSkillForm({ ...skillForm, description: v })} placeholder="简短描述" />
          <Select
            multiple
            style={{ width: '100%' }}
            value={skillForm.targets}
            onChange={(v) => setSkillForm({ ...skillForm, targets: (v as string[]) || ['claude'] })}
            optionList={[
              { value: 'claude', label: 'Claude Code (~/.claude/skills)' },
              { value: 'codex', label: 'Codex CLI (~/.codex/skills)' },
            ]}
          />
          <TextArea rows={8} value={skillForm.skill_md} onChange={(v) => setSkillForm({ ...skillForm, skill_md: v })} style={{ fontFamily: 'monospace' }} />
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
