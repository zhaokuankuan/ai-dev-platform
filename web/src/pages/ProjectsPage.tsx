import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Banner,
  Button,
  ButtonGroup,
  Checkbox,
  Collapsible,
  Dropdown,
  Empty,
  Input,
  InputNumber,
  Modal,
  Progress,
  Select,
  SideSheet,
  Space,
  Spin,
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
import {
  IconApps,
  IconBolt,
  IconBranch,
  IconChevronDown,
  IconChevronUp,
  IconCloud,
  IconDelete,
  IconDesktop,
  IconEdit,
  IconExternalOpen,
  IconFolder,
  IconList,
  IconMore,
  IconPlay,
  IconPlus,
  IconRefresh,
  IconSafe,
  IconSetting,
  IconStop,
  IconUserGroup,
} from '@douyinfe/semi-icons';
import {
  api,
  FeatureCategory,
  FuncArea,
  PermissionNode,
  ProjectItem,
  ProjectMemberView,
  ProjectRepo,
  ProjectStackTemplate,
  ProjectsSummary,
} from '../api/client';
import { GitCredentialItem, v1Api, WorkflowItem } from '../api/v1';
import { formatDateTime, REQ_STATUS } from '../constants/requirement';
import { ProjectEnvironmentsPanel } from '../components/ProjectEnvironmentsPanel';
import { ProjectBaselineTab } from '../components/ProjectBaselineTab';
import { ProjectSkillsPanel } from '../components/ProjectSkillsPanel';
import { ProjectReposTab } from '../components/ProjectReposTab';
import { ProjectWorkspaceModal, ProjectWorkspacePanel } from '../components/ProjectWorkspaceModal';
import { TestEnvControlBar } from '../components/TestEnvControlBar';
import { useAuthStore } from '../stores/authStore';
import { useUIStore } from '../stores/uiStore';

const WORKFLOW_SCENARIOS: { key: string; label: string }[] = [
  { key: 'general', label: '通用功能开发' },
  { key: 'bugfix', label: 'Bug 修复' },
  { key: 'auto_test', label: '自动化测试' },
  { key: 'complex', label: '复杂并行多泳道' },
  { key: 'query', label: '问题排查 / 查询' },
  { key: 'security_scan', label: '安全审查扫描' },
];

const TEST_STATUS_META: Record<string, { label: string; color: 'green' | 'blue' | 'red' | 'grey' | 'amber' }> = {
  healthy: { label: '测试运行中', color: 'green' },
  starting: { label: '测试启动中', color: 'blue' },
  unhealthy: { label: '测试异常', color: 'red' },
  offline: { label: '测试节点离线', color: 'amber' },
  stopped: { label: '测试已停止', color: 'grey' },
};

function extractUrlPort(raw?: string): number {
  const s = (raw || '').trim();
  if (!s) return 0;
  try {
    const u = new URL(s.includes('://') ? s : `http://${s}`);
    const p = Number(u.port);
    return Number.isInteger(p) && p > 0 && p <= 65535 ? p : 0;
  } catch {
    return 0;
  }
}

function computeNextFreePort(projects: ProjectItem[], basePort = 9000): number {
  const used = new Set<number>([8080]);
  projects.forEach((p) => {
    if (p.status === 2) return;
    const p1 = extractUrlPort(p.test_env_url);
    const p2 = extractUrlPort(p.test_health_url);
    if (p1 > 0) used.add(p1);
    if (p2 > 0) used.add(p2);
  });
  for (let port = basePort; port < basePort + 500; port += 1) {
    if (!used.has(port)) return port;
  }
  return basePort;
}

function sanitizeSessionSlug(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '')
    .slice(0, 48);
}

function rewritePortInText(text: string, fromPort: number, toPort: number): string {
  if (!text || !fromPort || !toPort || fromPort === toPort) return text;
  const f = String(fromPort);
  const t = String(toPort);
  return text
    .replace(new RegExp(`(:)${f}(?=\\b|/|'|"|$)`, 'g'), `$1${t}`)
    .replace(new RegExp(`(\\$port\\s*=\\s*)${f}\\b`, 'g'), `$1${t}`)
    .replace(new RegExp(`(-LocalPort\\s+)${f}\\b`, 'g'), `$1${t}`)
    .replace(new RegExp(`(PORT\\s*=\\s*['"]?)${f}\\b`, 'g'), `$1${t}`)
    .replace(new RegExp(`((?:port|Port)\\s+)${f}\\b`, 'g'), `$1${t}`)
    .replace(new RegExp(`((?:端口为|测试端口|监听|兜底)\\s*)${f}\\b`, 'g'), `$1${t}`);
}

export const ProjectsPage: React.FC = () => {
  const navigate = useNavigate();
  const { user, hasPerm } = useAuthStore();
  const { setSelectedProjectId } = useUIStore();
  const canCreateProj = hasPerm('project:create');
  const canEditProj = hasPerm('project:edit') || hasPerm('project:edit_all');
  const canDeleteProj = hasPerm('project:delete');
  const canEditRow = (r: ProjectItem) =>
    r.can_edit !== undefined ? r.can_edit : canEditProj || (!!user && r.created_by === user.id);
  const canAssignMemberRow = (r: ProjectItem) =>
    r.can_assign_member !== undefined ? r.can_assign_member : canEditProj || (!!user && r.created_by === user.id);
  const canManageRow = (r: ProjectItem) =>
    canDeleteProj || (r.can_manage !== undefined ? r.can_manage : canEditRow(r) || canAssignMemberRow(r));
  const [deleteTarget, setDeleteTarget] = useState<ProjectItem | null>(null);
  const [deleteConfirmName, setDeleteConfirmName] = useState('');
  const [deletingProject, setDeletingProject] = useState(false);
  const [items, setItems] = useState<ProjectItem[]>([]);
  const [allProjects, setAllProjects] = useState<ProjectItem[]>([]);
  const [summary, setSummary] = useState<ProjectsSummary | null>(null);
  const [loading, setLoading] = useState(false);
  const [selectedFilterProjectId, setSelectedFilterProjectId] = useState<number | undefined>(undefined);
  const [statusFilter, setStatusFilter] = useState<number | undefined>(undefined);
  const [viewMode, setViewMode] = useState<'card' | 'list'>(() => {
    const saved = localStorage.getItem('aidev_projects_view_mode');
    return saved === 'card' || saved === 'list' ? saved : 'card';
  });

  const switchView = (m: 'card' | 'list') => {
    setViewMode(m);
    localStorage.setItem('aidev_projects_view_mode', m);
  };

  // Project create/edit modal
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ProjectItem | null>(null);
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  const [desc, setDesc] = useState('');
  const [repoMode, setRepoMode] = useState<'single' | 'multi'>('single');
  const [sourceMode, setSourceMode] = useState<'remote_git' | 'local_only'>('remote_git');
  const [gitUrl, setGitUrl] = useState('');
  const [gitCredentialId, setGitCredentialId] = useState<number>(0);
  const [gitCredOptions, setGitCredOptions] = useState<GitCredentialItem[]>([]);
  const [requireCodeReview, setRequireCodeReview] = useState(false);
  const [preMergeCheckCmd, setPreMergeCheckCmd] = useState('');
  const [branch, setBranch] = useState('main');
  const [workdir, setWorkdir] = useState('');
  const [preferredAgentId, setPreferredAgentId] = useState('');
  const [testWorkdir, setTestWorkdir] = useState('');
  const [showTestEnvConfig, setShowTestEnvConfig] = useState(false);
  const [agentOptions, setAgentOptions] = useState<
    { agent_id: string; name: string; hostname: string; os: string; online: boolean; is_shared?: boolean; public_host?: string }[]
  >([]);
  const [allCandidateUsers, setAllCandidateUsers] = useState<{ id: number; username: string; nickname: string }[]>([]);
  const [allProjRoles, setAllProjRoles] = useState<{ id: number; name: string; code: string }[]>([]);
  const [initMemberIds, setInitMemberIds] = useState<number[]>([]);
  const [initMemberRoleId, setInitMemberRoleId] = useState<number>(0);
  const [initializingRepo, setInitializingRepo] = useState(false);
  const [repoInitMsg, setRepoInitMsg] = useState('');
  const [scanningMultiDir, setScanningMultiDir] = useState(false);
  const [multiScanResult, setMultiScanResult] = useState<{
    parent_dir: string;
    agent_id: string;
    parent_exists: boolean;
    parent_is_git_repo: boolean;
    items: ProjectRepo[];
    total: number;
    valid: boolean;
    message: string;
  } | null>(null);
  const [savingProject, setSavingProject] = useState(false);
  const [enableRelease, setEnableRelease] = useState(true);
  const [skipReview, setSkipReview] = useState(false);
  const [autoWorkflow, setAutoWorkflow] = useState(false);
  const [autoStartDev, setAutoStartDev] = useState(false);
  const [autoDeployTest, setAutoDeployTest] = useState(false);
  const [autoSmokeTest, setAutoSmokeTest] = useState(false);
  const [autoGenTestCases, setAutoGenTestCases] = useState(false);
  const [qaGateMode, setQaGateMode] = useState<string>('observe');
  const [warnPendingTest, setWarnPendingTest] = useState<boolean>(true);
  const [workflowBindings, setWorkflowBindings] = useState<Record<string, number>>({});
  const [testStartCmd, setTestStartCmd] = useState('');
  const [testStopCmd, setTestStopCmd] = useState('');
  const [testEnvUrl, setTestEnvUrl] = useState('');
  const [testHealthUrl, setTestHealthUrl] = useState('');
  const [testSessionName, setTestSessionName] = useState('');
  const [testPort, setTestPort] = useState<number>(9000);
  const [testSessionManual, setTestSessionManual] = useState(false);
  const [gitBranchIsolate, setGitBranchIsolate] = useState(true);
  const [concurrencyMode, setConcurrencyMode] = useState('worktree');
  const [maxConcurrentRuns, setMaxConcurrentRuns] = useState<number>(50);
  const [techStack, setTechStack] = useState('auto');
  const [codingRules, setCodingRules] = useState('');
  const [defaultWorkflowId, setDefaultWorkflowId] = useState<number>(0);
  const [showAdvancedFlow, setShowAdvancedFlow] = useState(false);
  const [templates, setTemplates] = useState<ProjectStackTemplate[]>([]);
  const [recommendedPort, setRecommendedPort] = useState<number>(9000);
  const [usedPorts, setUsedPorts] = useState<number[]>([]);
  const [workflows, setWorkflows] = useState<WorkflowItem[]>([]);

  // Project config & members drawer
  const [manageProj, setManageProj] = useState<ProjectItem | null>(null);
  const [manageTab, setManageTab] = useState<string>('repos');
  const [workspaceProj, setWorkspaceProj] = useState<ProjectItem | null>(null);
  const [baselineRepoId, setBaselineRepoId] = useState<number | undefined>(undefined);
  const [members, setMembers] = useState<ProjectMemberView[]>([]);
  const [candidates, setCandidates] = useState<{ id: number; username: string; nickname: string }[]>([]);
  const [projectRoles, setProjectRoles] = useState<{ id: number; name: string }[]>([]);
  const [permTree, setPermTree] = useState<PermissionNode[]>([]);
  const [addUserIds, setAddUserIds] = useState<number[]>([]);
  const [addRoleId, setAddRoleId] = useState<number>(0);

  const [featureCats, setFeatureCats] = useState<FeatureCategory[]>([]);
  const [funcAreas, setFuncAreas] = useState<FuncArea[]>([]);
  const [newFcName, setNewFcName] = useState('');
  const [newFcReviewers, setNewFcReviewers] = useState<number[]>([]);
  const [newFaName, setNewFaName] = useState('');

  // Extra perms modal
  const [extraTarget, setExtraTarget] = useState<ProjectMemberView | null>(null);
  const [extraSelected, setExtraSelected] = useState<string[]>([]);

  const loadTemplates = useCallback(async () => {
    try {
      const r = await api.projectTemplates();
      setTemplates(r.items || []);
      if (r.recommended_port && r.recommended_port > 0) setRecommendedPort(r.recommended_port);
      if (Array.isArray(r.used_ports)) setUsedPorts(r.used_ports);
    } catch {
      // ignore
    }
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [filteredRes, allRes] = await Promise.all([
        api.listProjects({
          project_id: selectedFilterProjectId,
          status: statusFilter,
        }),
        selectedFilterProjectId || statusFilter ? api.listProjects() : Promise.resolve(null),
      ]);
      setItems(filteredRes.items);
      if (filteredRes.summary) setSummary(filteredRes.summary);
      setAllProjects(allRes ? allRes.items : filteredRes.items);
      loadTemplates();
      v1Api.listGitCredentials().then((r) => setGitCredOptions(r.items || [])).catch(() => {});
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, [selectedFilterProjectId, statusFilter, loadTemplates]);

  const drillToRequirements = (status?: number) => {
    const params = new URLSearchParams();
    params.set('tab', 'list');
    if (selectedFilterProjectId) {
      setSelectedProjectId(selectedFilterProjectId);
      params.set('project_id', String(selectedFilterProjectId));
    } else {
      setSelectedProjectId(undefined);
    }
    if (status !== undefined) {
      params.set('status', String(status));
    }
    navigate(`/?${params.toString()}`);
  };

  const drillToQA = () => {
    const targetPid = selectedFilterProjectId || items[0]?.id || allProjects[0]?.id;
    if (targetPid) {
      setSelectedProjectId(targetPid);
      navigate(`/qa?project_id=${targetPid}`);
    } else {
      navigate('/qa');
    }
  };

  useEffect(() => {
    load();
    v1Api.listWorkflows().then((r) => setWorkflows(r.items || [])).catch(() => {});
    api
      .projectCandidateOptions()
      .then((r) => {
        setAgentOptions(r.agents || []);
        setAllCandidateUsers(r.users || []);
        setAllProjRoles(r.project_roles || []);
      })
      .catch(() => {});
  }, [load]);

  const applyTemplate = useCallback(
    (key: string, opts?: { silent?: boolean; port?: number }) => {
      setTechStack(key);
      const tpl = templates.find((t) => t.key === key) || templates[0];
      if (!tpl) return;
      const tplPort = tpl.default_port || extractUrlPort(tpl.test_env_url) || 9000;
      const targetPort = opts?.port || (key === 'node_react' ? tplPort : testPort || tplPort);
      const rewrite = (s: string) => rewritePortInText(s, tplPort, targetPort);
      setTestPort(targetPort);
      setTestStartCmd(rewrite(tpl.test_start_cmd));
      setTestStopCmd(rewrite(tpl.test_stop_cmd));
      setTestEnvUrl(rewrite(tpl.test_env_url));
      setTestHealthUrl(rewrite(tpl.test_health_url));
      const tplConc = tpl.concurrency_mode || 'worktree';
      setConcurrencyMode(tplConc);
      setMaxConcurrentRuns(tplConc === 'serial' ? 1 : 50);
      setCodingRules(rewrite(tpl.coding_rules));
      setAutoDeployTest(tpl.auto_deploy_test !== false);
      setAutoSmokeTest(tpl.auto_smoke_test !== false);
      setAutoGenTestCases(tpl.auto_gen_test_cases !== false);
      setQaGateMode(tpl.qa_gate_mode || 'observe');
      setShowTestEnvConfig(true);
      if (!opts?.silent) {
        Toast.success(`已一键套用「${tpl.name}」配置模板（端口 ${targetPort}）`);
      }
    },
    [templates, testPort]
  );

  const handleChangeTestPort = (val: number | string) => {
    const nextPort = Number(val);
    if (!Number.isInteger(nextPort) || nextPort < 1024 || nextPort > 65535) return;
    const prevPort = testPort || extractUrlPort(testEnvUrl) || 9000;
    setTestPort(nextPort);
    setTestEnvUrl((prev) =>
      prev ? rewritePortInText(prev, prevPort, nextPort) : `http://127.0.0.1:${nextPort}`
    );
    setTestHealthUrl((prev) =>
      prev ? rewritePortInText(prev, prevPort, nextPort) : `http://127.0.0.1:${nextPort}/`
    );
    setTestStartCmd((prev) => rewritePortInText(prev, prevPort, nextPort));
    setTestStopCmd((prev) => rewritePortInText(prev, prevPort, nextPort));
    setCodingRules((prev) => rewritePortInText(prev, prevPort, nextPort));
    if (!editing && !testSessionManual && !sanitizeSessionSlug(code)) {
      setTestSessionName(`app-${nextPort}-test`);
    }
  };

  // If templates arrive right after user clicked "新建项目", populate the default test config automatically
  useEffect(() => {
    if (!editing && formOpen && templates.length > 0 && !testStartCmd.trim()) {
      const nextPort = recommendedPort > 0 ? recommendedPort : computeNextFreePort(allProjects, 9000);
      applyTemplate('auto', { silent: true, port: nextPort });
    }
  }, [editing, formOpen, templates, testStartCmd, recommendedPort, allProjects, applyTemplate]);

  const activePresetMode =
    skipReview && autoStartDev && autoWorkflow && autoDeployTest
      ? 'fast'
      : !skipReview && enableRelease && qaGateMode === 'block'
        ? 'strict'
        : !skipReview && !autoStartDev && gitBranchIsolate
          ? 'team'
          : 'custom';

  const applyDeliveryPreset = (mode: 'fast' | 'team' | 'strict') => {
    if (mode === 'fast') {
      setEnableRelease(false);
      setSkipReview(true);
      setAutoStartDev(true);
      setAutoWorkflow(true);
      setAutoDeployTest(true);
      setAutoSmokeTest(false);
      setAutoGenTestCases(true);
      setGitBranchIsolate(true);
      setWarnPendingTest(false);
      setQaGateMode('observe');
      setConcurrencyMode('worktree');
      setMaxConcurrentRuns((prev) => (prev <= 1 ? 50 : prev));
      Toast.success('已套用「极速自驱模式」：需求入库即自动开发、开发完自动起测试');
    } else if (mode === 'team') {
      setEnableRelease(false);
      setSkipReview(false);
      setAutoStartDev(false);
      setAutoWorkflow(true);
      setAutoDeployTest(true);
      setAutoSmokeTest(true);
      setAutoGenTestCases(true);
      setGitBranchIsolate(true);
      setWarnPendingTest(true);
      setQaGateMode('observe');
      setConcurrencyMode('worktree');
      setMaxConcurrentRuns((prev) => (prev <= 1 ? 50 : prev));
      Toast.success('已套用「多人协作标准模式」：保留审核、分支隔离与冒烟回归');
    } else {
      setEnableRelease(true);
      setSkipReview(false);
      setAutoStartDev(false);
      setAutoWorkflow(true);
      setAutoDeployTest(true);
      setAutoSmokeTest(true);
      setAutoGenTestCases(true);
      setGitBranchIsolate(true);
      setWarnPendingTest(true);
      setQaGateMode('block');
      setConcurrencyMode('serial');
      setMaxConcurrentRuns(1);
      Toast.success('已套用「严格发布管控模式」：全流程审核 + 待上线 + 质量闸门强拦截');
    }
  };

  const applyAgentHostToTestEnvUrl = useCallback(
    (agentId: string, portOverride?: number) => {
      const port = portOverride || testPort || extractUrlPort(testEnvUrl) || 9000;
      const node = agentOptions.find((a) => a.agent_id === agentId);
      const pubHost = (node?.public_host || '').replace(/^https?:\/\//i, '').replace(/\/+$/, '').trim();
      if (agentId && pubHost) {
        setTestEnvUrl(`http://${pubHost}:${port}`);
      } else if (!agentId) {
        setTestEnvUrl(`http://127.0.0.1:${port}`);
      }
    },
    [agentOptions, testPort, testEnvUrl]
  );

  const openCreate = () => {
    const nextPort = recommendedPort > 0 ? recommendedPort : computeNextFreePort(allProjects, 9000);
    const defaultTpl = templates.find((t) => t.key === 'auto') || templates[0];
    const tplPort = defaultTpl?.default_port || extractUrlPort(defaultTpl?.test_env_url) || nextPort;
    const rewrite = (s?: string) => rewritePortInText(s || '', tplPort, nextPort);
    const defaultSharedNode =
      agentOptions.find((a) => a.is_shared && a.online) || agentOptions.find((a) => a.is_shared) || null;
    const sharedHost = (defaultSharedNode?.public_host || '').replace(/^https?:\/\//i, '').replace(/\/+$/, '').trim();

    setEditing(null);
    setShowAdvancedFlow(false);
    setShowTestEnvConfig(true);
    setName('');
    setCode('');
    setDesc('');
    setRepoMode('single');
    setSourceMode('remote_git');
    setGitUrl('');
    setGitCredentialId(0);
    setRequireCodeReview(false);
    setPreMergeCheckCmd('');
    setBranch('main');
    setWorkdir('');
    setPreferredAgentId(defaultSharedNode ? defaultSharedNode.agent_id : '');
    setTestWorkdir('');
    setInitMemberIds([]);
    setInitMemberRoleId(0);
    setRepoInitMsg('');
    setMultiScanResult(null);
    setEnableRelease(true);
    setSkipReview(false);
    setAutoWorkflow(true);
    setAutoStartDev(false);
    setAutoDeployTest(defaultTpl ? defaultTpl.auto_deploy_test !== false : true);
    setAutoSmokeTest(defaultTpl ? defaultTpl.auto_smoke_test !== false : true);
    setAutoGenTestCases(defaultTpl ? defaultTpl.auto_gen_test_cases !== false : true);
    setQaGateMode(defaultTpl?.qa_gate_mode || 'observe');
    setWarnPendingTest(true);
    setWorkflowBindings({});
    setTestPort(nextPort);
    setTestSessionManual(false);
    setTestStartCmd(defaultTpl ? rewrite(defaultTpl.test_start_cmd) : '');
    setTestStopCmd(defaultTpl ? rewrite(defaultTpl.test_stop_cmd) : '');
    setTestEnvUrl(
      sharedHost
        ? `http://${sharedHost}:${nextPort}`
        : defaultTpl
          ? rewrite(defaultTpl.test_env_url)
          : `http://127.0.0.1:${nextPort}`
    );
    setTestHealthUrl(defaultTpl ? rewrite(defaultTpl.test_health_url) : `http://127.0.0.1:${nextPort}/`);
    setTestSessionName(`app-${nextPort}-test`);
    setGitBranchIsolate(true);
    const defaultConc = defaultTpl?.concurrency_mode || 'worktree';
    setConcurrencyMode(defaultConc);
    setMaxConcurrentRuns(defaultConc === 'serial' ? 1 : 50);
    setTechStack(defaultTpl?.key || 'auto');
    setCodingRules(defaultTpl ? rewrite(defaultTpl.coding_rules) : '');
    setDefaultWorkflowId(0);
    setFormOpen(true);
  };

  const openEdit = (p: ProjectItem) => {
    setEditing(p);
    setShowAdvancedFlow(false);
    setName(p.name);
    setCode(p.code);
    setDesc(p.description);
    const nextRepoMode = p.repo_mode === 'multi' || (p.repo_count || 0) > 0 ? 'multi' : 'single';
    const nextSourceMode: 'remote_git' | 'local_only' =
      p.source_mode === 'remote_git' || p.source_mode === 'local_only'
        ? p.source_mode
        : p.git_url
          ? 'remote_git'
          : nextRepoMode === 'multi' && (p.repo_count || 0) > 0
            ? 'remote_git'
            : 'local_only';
    setRepoMode(nextRepoMode);
    setSourceMode(nextSourceMode);
    setGitUrl(p.git_url);
    setGitCredentialId(p.git_credential_id || 0);
    setRequireCodeReview(!!p.require_code_review);
    setPreMergeCheckCmd(p.pre_merge_check_cmd || '');
    setBranch(p.default_branch || 'main');
    setWorkdir(p.local_workdir || '');
    setPreferredAgentId(p.preferred_agent_id || '');
    setTestWorkdir(p.test_workdir || '');
    setShowTestEnvConfig(Boolean(p.test_env_url || p.test_start_cmd || p.preferred_agent_id));
    setInitMemberIds([]);
    setInitMemberRoleId(0);
    setRepoInitMsg('');
    setMultiScanResult(null);
    setEnableRelease(p.enable_release_stage);
    setSkipReview(p.skip_review);
    setAutoWorkflow(p.auto_workflow);
    setAutoStartDev(!!p.auto_start_dev);
    setAutoDeployTest(!!p.auto_deploy_test);
    setAutoSmokeTest(!!p.auto_smoke_test);
    setAutoGenTestCases(!!p.auto_gen_test_cases);
    setQaGateMode(p.qa_gate_mode || 'observe');
    setWarnPendingTest(p.warn_pending_test_on_create !== false);
    setWorkflowBindings(p.workflow_bindings ? { ...p.workflow_bindings } : {});
    setTestPort(extractUrlPort(p.test_env_url) || extractUrlPort(p.test_health_url) || 9000);
    setTestSessionManual(true);
    setTestStartCmd(p.test_start_cmd || '');
    setTestStopCmd(p.test_stop_cmd || '');
    setTestEnvUrl(p.test_env_url || '');
    setTestHealthUrl(p.test_health_url || '');
    setTestSessionName(p.test_session_name || '');
    setGitBranchIsolate(!!p.git_branch_isolate);
    const editConc = p.concurrency_mode || 'serial';
    setConcurrencyMode(editConc);
    setMaxConcurrentRuns(editConc === 'serial' ? 1 : p.max_concurrent_runs && p.max_concurrent_runs > 0 ? p.max_concurrent_runs : 50);
    setTechStack(p.tech_stack || 'custom');
    setCodingRules(p.coding_rules || '');
    setDefaultWorkflowId(p.default_workflow_id || 0);
    setFormOpen(true);
  };

  const handleSaveProject = async () => {
    if (!name.trim()) {
      Toast.warning('请填写项目名称');
      return;
    }
    if (repoMode === 'single' && sourceMode === 'remote_git' && !gitUrl.trim()) {
      Toast.warning('单仓远端 Git 模式请填写远端 Git 仓库地址（若暂未托管远端，请切换为「仅本地目录开发」）');
      return;
    }
    if (sourceMode === 'local_only' && !workdir.trim()) {
      Toast.warning(repoMode === 'multi' ? '仅本地多仓模式请填写本地多仓总父目录' : '仅本地目录模式请填写本地代码目录');
      return;
    }
    const effectiveGitUrl = repoMode === 'single' && sourceMode === 'remote_git' ? gitUrl.trim() : '';
    const payload = {
      name: name.trim(),
      code: code.trim(),
      description: desc.trim(),
      repo_mode: repoMode,
      source_mode: sourceMode,
      git_url: effectiveGitUrl,
      git_credential_id: gitCredentialId,
      require_code_review: requireCodeReview,
      pre_merge_check_cmd: preMergeCheckCmd.trim(),
      default_branch: branch.trim() || 'main',
      local_workdir: workdir.trim(),
      preferred_agent_id: preferredAgentId,
      enable_release_stage: enableRelease,
      skip_review: skipReview,
      auto_workflow: autoWorkflow,
      auto_start_dev: autoStartDev,
      auto_deploy_test: autoDeployTest,
      auto_smoke_test: autoSmokeTest,
      auto_gen_test_cases: autoGenTestCases,
      qa_gate_mode: qaGateMode,
      warn_pending_test_on_create: warnPendingTest,
      workflow_bindings: workflowBindings,
      test_start_cmd: testStartCmd.trim(),
      test_stop_cmd: testStopCmd.trim(),
      test_env_url: testEnvUrl.trim(),
      test_health_url: testHealthUrl.trim(),
      test_session_name: testSessionName.trim(),
      test_workdir: testWorkdir.trim(),
      git_branch_isolate: gitBranchIsolate,
      concurrency_mode: concurrencyMode,
      max_concurrent_runs: concurrencyMode === 'serial' ? 1 : Math.max(1, Math.min(200, Number(maxConcurrentRuns) || 50)),
      tech_stack: techStack,
      coding_rules: codingRules.trim(),
      default_workflow_id: defaultWorkflowId,
      ...(editing
        ? {}
        : {
            initial_members: initMemberIds.map((uid) => ({
              user_id: uid,
              project_role_id: initMemberRoleId,
            })),
          }),
    };
    setSavingProject(true);
    try {
      const res = editing ? await api.updateProject(editing.id, payload) : await api.createProject(payload);
      const baseMsg = editing ? '项目配置已保存' : '项目已创建';
      if (res?.auto_init_warning) {
        Toast.warning({ content: res.auto_init_warning, duration: 5 });
      } else if (res?.auto_init_message) {
        Toast.success({ content: `${baseMsg}：${res.auto_init_message}`, duration: 4 });
      } else {
        Toast.success(baseMsg);
      }
      setFormOpen(false);
      load();
    } finally {
      setSavingProject(false);
    }
  };

  const loadManageData = useCallback(async (pid: number) => {
    const [mems, roles, tree, fcs, fas] = await Promise.all([
      api.listMembers(pid),
      api.roleOptions(2),
      api.permissionTree(),
      api.listFeatureCategories(pid),
      api.listFuncAreas(pid),
    ]);
    setMembers(mems);
    setProjectRoles(roles);
    setPermTree(tree);
    setFeatureCats(fcs);
    setFuncAreas(fas);
    api.assignableUsers(pid).then(setCandidates).catch(() => setCandidates([]));
  }, []);

  const openManage = (p: ProjectItem, defaultTab?: string) => {
    setManageProj(p);
    setBaselineRepoId(undefined);
    setManageTab(defaultTab || (p.repo_mode === 'multi' || (p.repo_count || 0) > 0 ? 'repos' : 'members'));
    loadManageData(p.id);
  };

  const projectScopedLeaves = permTree.flatMap((g) => (g.children || []).filter((c) => c.scope === 2));

  const handleQuickStartTest = async (r: ProjectItem) => {
    const res = await api.deployTestEnv(r.id);
    Toast.success(`已触发测试环境启动（会话 ${res.session_name}），正在自动健康探测`);
    load();
  };

  const handleQuickStopTest = async (r: ProjectItem) => {
    await api.stopTestEnv(r.id);
    Toast.success('已发送停止测试环境命令');
    load();
  };

  const renderFlowSwitches = (r: ProjectItem) => {
    const flowTags: { label: string; color: 'purple' | 'orange' | 'cyan' | 'green' }[] = [];
    if (r.enable_release_stage) flowTags.push({ label: '待上线', color: 'purple' });
    if (r.skip_review) flowTags.push({ label: '免审', color: 'orange' });
    if (r.auto_start_dev) flowTags.push({ label: '自动进开发', color: 'green' });
    if (r.auto_workflow) flowTags.push({ label: '自动工作流', color: 'cyan' });

    const opsTags: { label: string; color: 'teal' | 'lime' | 'indigo' | 'blue' | 'grey' | 'orange' | 'red' }[] = [];
    if (r.auto_deploy_test) opsTags.push({ label: '自动启测试', color: 'teal' });
    if (r.qa_gate_mode === 'block') opsTags.push({ label: '质量闸门:强拦截', color: 'red' });
    else if (r.qa_gate_mode === 'observe') opsTags.push({ label: '质量闸门:观察期', color: 'orange' });
    else if (r.auto_smoke_test) opsTags.push({ label: '冒烟门禁', color: 'lime' });
    if (r.warn_pending_test_on_create) opsTags.push({ label: '待测防呆', color: 'blue' });
    if (r.auto_gen_test_cases) opsTags.push({ label: '自动长用例', color: 'indigo' });
    if (r.git_branch_isolate) opsTags.push({ label: '分支隔离', color: 'blue' });
    opsTags.push(
      r.concurrency_mode === 'worktree'
        ? { label: `Worktree并行(${r.max_concurrent_runs || 50})`, color: 'indigo' }
        : r.concurrency_mode === 'parallel'
          ? { label: `自由并行(${r.max_concurrent_runs || 50})`, color: 'grey' }
          : { label: '串行排队(1)', color: 'grey' }
    );

    return (
      <div className="proj-switches-box">
        <div className="proj-switch-row">
          <span className="proj-switch-cat">流程</span>
          <div className="proj-switch-tags">
            {flowTags.length > 0 ? (
              flowTags.map((t) => (
                <Tag key={t.label} size="small" color={t.color} type="light">
                  {t.label}
                </Tag>
              ))
            ) : (
              <Tag size="small" color="grey" type="ghost">标准人工</Tag>
            )}
          </div>
        </div>
        <div className="proj-switch-row">
          <span className="proj-switch-cat">交付</span>
          <div className="proj-switch-tags">
            {opsTags.map((t) => (
              <Tag key={t.label} size="small" color={t.color} type="light">
                {t.label}
              </Tag>
            ))}
          </div>
        </div>
      </div>
    );
  };

  const renderMoreMenu = (r: ProjectItem) => (
    <Dropdown
      trigger="click"
      position="bottomRight"
      render={
        <Dropdown.Menu>
          {r.test_env_url && (
            <Dropdown.Item
              icon={<IconExternalOpen />}
              onClick={() => window.open(r.test_env_url, '_blank', 'noopener,noreferrer')}
            >
              打开测试环境
            </Dropdown.Item>
          )}
          {r.test_start_cmd && (
            <Dropdown.Item icon={<IconPlay />} onClick={() => handleQuickStartTest(r)}>
              启动 / 重启测试环境
            </Dropdown.Item>
          )}
          {r.test_stop_cmd && (
            <Dropdown.Item icon={<IconStop />} onClick={() => handleQuickStopTest(r)}>
              停止测试环境
            </Dropdown.Item>
          )}
          {(r.test_env_url || r.test_start_cmd || r.test_stop_cmd) && <Dropdown.Divider />}
          {r.status === 1 ? (
            <Dropdown.Item
              type="warning"
              onClick={async () => {
                await api.archiveProject(r.id);
                Toast.success('项目已归档');
                load();
              }}
            >
              归档项目
            </Dropdown.Item>
          ) : (
            <Dropdown.Item
              onClick={async () => {
                await api.unarchiveProject(r.id);
                Toast.success('已恢复为进行中');
                load();
              }}
            >
              恢复项目
            </Dropdown.Item>
          )}
          {canDeleteProj && (
            <>
              <Dropdown.Divider />
              <Dropdown.Item
                type="danger"
                icon={<IconDelete />}
                onClick={() => {
                  setDeleteTarget(r);
                  setDeleteConfirmName('');
                }}
              >
                删除项目
              </Dropdown.Item>
            </>
          )}
        </Dropdown.Menu>
      }
    >
      <Button size="small" theme="borderless" icon={<IconMore />} aria-label="更多操作" />
    </Dropdown>
  );

  return (
    <div>
      <div className="page-toolbar">
        <Space wrap>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            项目管理
          </Typography.Title>
          <Select
            style={{ width: 250 }}
            filter
            showClear
            placeholder="下拉搜索或选择项目..."
            value={selectedFilterProjectId}
            onChange={(v) => setSelectedFilterProjectId(v ? Number(v) : undefined)}
            optionList={allProjects.map((p) => ({
              value: p.id,
              label: `${p.name}${p.code ? ` (${p.code})` : ''}`,
            }))}
          />
          {statusFilter !== undefined && (
            <Tag
              size="small"
              color={statusFilter === 1 ? 'green' : 'grey'}
              closable
              onClose={() => setStatusFilter(undefined)}
            >
              状态：{statusFilter === 1 ? '仅进行中' : '仅已归档'}
            </Tag>
          )}
          <Tag size="small" type="light" color="blue">
            当前展示 {items.length} / 共 {allProjects.length} 个项目
          </Tag>
        </Space>
        <Space wrap>
          <ButtonGroup size="small" type="tertiary">
            <Button
              theme={viewMode === 'card' ? 'solid' : 'light'}
              type={viewMode === 'card' ? 'primary' : 'tertiary'}
              icon={<IconApps />}
              onClick={() => switchView('card')}
            >
              卡片
            </Button>
            <Button
              theme={viewMode === 'list' ? 'solid' : 'light'}
              type={viewMode === 'list' ? 'primary' : 'tertiary'}
              icon={<IconList />}
              onClick={() => switchView('list')}
            >
              列表
            </Button>
          </ButtonGroup>
          <Button icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          {canCreateProj && (
            <Button theme="solid" icon={<IconPlus />} onClick={openCreate}>
              新建项目
            </Button>
          )}
        </Space>
      </div>

      {/* Visible Projects Summary Row: Clickable & Drill-Down Enabled */}
      {summary && (
        <div className="kpi-grid proj-kpi-grid">
          <div
            className="kpi-card kpi-card-clickable"
            onClick={() => {
              setSelectedFilterProjectId(undefined);
              setStatusFilter(undefined);
            }}
            title="点击查看全部可见项目"
          >
            <div className="kpi-card-head">
              <div className="kpi-label">可见项目概览</div>
              <span className="kpi-drill-hint">查看全部 →</span>
            </div>
            <div className="kpi-value">
              {summary.active_projects}{' '}
              <span style={{ fontSize: 13, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>
                进行中 / 共 {summary.total_projects} 个
              </span>
            </div>
            <div className="kpi-sub-row">
              <span
                className={`kpi-sub-chip ${statusFilter === 1 ? 'active' : ''}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setStatusFilter(statusFilter === 1 ? undefined : 1);
                }}
              >
                进行中 {summary.active_projects}
              </span>
              <span
                className={`kpi-sub-chip ${statusFilter === 2 ? 'active' : ''}`}
                onClick={(e) => {
                  e.stopPropagation();
                  setStatusFilter(statusFilter === 2 ? undefined : 2);
                }}
              >
                已归档 {summary.archived_projects}
              </span>
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToQA();
                }}
              >
                测试环境在线 {summary.healthy_test_envs}
              </span>
            </div>
          </div>

          <div
            className="kpi-card kpi-card-clickable"
            onClick={() => drillToRequirements()}
            title="点击进入需求列表查看全部需求"
          >
            <div className="kpi-card-head">
              <div className="kpi-label">需求整体情况</div>
              <span className="kpi-drill-hint">进入需求列表 →</span>
            </div>
            <div className="kpi-value" style={{ color: '#2563eb' }}>
              {summary.total_reqs}{' '}
              <span style={{ fontSize: 13, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>
                条需求（完成率 {summary.total_reqs > 0 ? Math.round((summary.completed_reqs * 100) / summary.total_reqs) : 0}%）
              </span>
            </div>
            <div className="kpi-sub-row">
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToRequirements(REQ_STATUS.REVIEW_PENDING);
                }}
              >
                待审核 {summary.pending_review_reqs}
              </span>
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToRequirements(REQ_STATUS.COMPLETED);
                }}
              >
                已完成 {summary.completed_reqs}
              </span>
            </div>
          </div>

          <div
            className="kpi-card kpi-card-clickable"
            onClick={() => drillToRequirements(REQ_STATUS.IN_DEV)}
            title="点击下钻查看开发中需求"
          >
            <div className="kpi-card-head">
              <div className="kpi-label">开发交付进展</div>
              <span className="kpi-drill-hint">查看开发中 →</span>
            </div>
            <div className="kpi-value" style={{ color: '#7c3aed' }}>
              {summary.in_dev_reqs}{' '}
              <span style={{ fontSize: 13, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>开发中</span>
            </div>
            <div className="kpi-sub-row">
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToRequirements(REQ_STATUS.DEV_PENDING);
                }}
              >
                开发待审 {summary.dev_pending_reqs}
              </span>
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToRequirements(REQ_STATUS.PENDING_RELEASE);
                }}
              >
                待上线 {summary.pending_release_reqs}
              </span>
            </div>
          </div>

          <div
            className="kpi-card kpi-card-clickable"
            onClick={drillToQA}
            title="点击进入质量与测试中心"
          >
            <div className="kpi-card-head">
              <div className="kpi-label">测试与质量情况</div>
              <span className="kpi-drill-hint">进入测试中心 →</span>
            </div>
            <div className="kpi-value" style={{ color: '#10b981' }}>
              {summary.testing_reqs}{' '}
              <span style={{ fontSize: 13, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>待测试</span>
            </div>
            <div className="kpi-sub-row">
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToRequirements(REQ_STATUS.TESTING);
                }}
              >
                待测需求 {summary.testing_reqs}
              </span>
              <span
                className="kpi-sub-chip"
                onClick={(e) => {
                  e.stopPropagation();
                  drillToQA();
                }}
              >
                用例 {summary.total_test_cases} · 通过率 {summary.total_test_items > 0 ? `${summary.test_pass_rate}%` : '暂无'}
              </span>
            </div>
          </div>
        </div>
      )}

      {viewMode === 'card' ? (
        loading && items.length === 0 ? (
          <div style={{ textAlign: 'center', padding: 60 }}>
            <Spin size="large" />
          </div>
        ) : items.length === 0 ? (
          <Empty description="暂无项目，点击右上角「新建项目」开始" />
        ) : (
          <div className="proj-card-grid">
            {items.map((r) => {
              const testMeta = r.test_status ? TEST_STATUS_META[r.test_status] : undefined;
              const isMulti = r.repo_mode === 'multi' || (r.repo_count || 0) > 0;
              const isRemoteGit =
                r.source_mode === 'remote_git' ||
                (r.source_mode !== 'local_only' && (!!r.git_url || (isMulti && (r.repo_count || 0) > 0)));
              const sourceDetail = isMulti
                ? isRemoteGit
                  ? (r.repo_count || 0) > 0
                    ? `共 ${r.repo_count} 个独立子仓（按子仓维护 Git）`
                    : '待在「工作区与仓库」导入或添加子仓'
                  : r.local_workdir || '未填写本地总父目录'
                : isRemoteGit
                  ? r.git_url || '未填写远端 Git 地址'
                  : r.local_workdir || '未填写本地代码目录';
              return (
                <div key={r.id} className="proj-card">
                  {/* Card Header: Name on Left, Statuses cleanly separated on Right */}
                  <div className="proj-card-head">
                    <div className="proj-card-title-wrap">
                      <span className="proj-card-id">#{r.id}</span>
                      <Tooltip content={`点击进入「${r.name}」专属项目工作台`}>
                        <span
                          className="proj-card-name"
                          style={{ cursor: 'pointer' }}
                          onClick={() => {
                            setSelectedProjectId(r.id);
                            navigate(`/projects/${r.id}`);
                          }}
                        >
                          {r.name}
                        </span>
                      </Tooltip>
                      {r.code && (
                        <Tag size="small" type="light" color="blue" style={{ flexShrink: 0 }}>
                          {r.code}
                        </Tag>
                      )}
                      {(r.repo_mode === 'multi' || (r.repo_count || 0) > 0) && (
                        <Tag
                          size="small"
                          type="solid"
                          color="indigo"
                          style={{ cursor: 'pointer', flexShrink: 0 }}
                          onClick={() => openManage(r, 'repos')}
                        >
                          多仓库 · {r.repo_count || 0} 仓
                        </Tag>
                      )}
                    </div>
                    <Space spacing={5} style={{ flexShrink: 0 }}>
                      <Tag size="small" color={r.status === 1 ? 'green' : 'grey'} type="light">
                        {r.status === 1 ? '进行中' : '已归档'}
                      </Tag>
                      {testMeta && (
                        <Tag size="small" color={testMeta.color} type="solid">
                          {testMeta.label}
                        </Tag>
                      )}
                    </Space>
                  </div>

                  {/* Description */}
                  <div className="proj-card-desc">
                    {r.description || '暂无项目简介，可在「编辑」中补充项目说明与开发规范'}
                  </div>

                  {/* Clean 2-Layer Summary: Project Source Definition vs My Local Workspace */}
                  <div className="proj-card-meta-box">
                    <div className="proj-meta-row">
                      <span className="proj-meta-label">
                        {isRemoteGit ? <IconCloud size="small" /> : <IconFolder size="small" />}
                        {isMulti ? '多仓源码' : isRemoteGit ? '远端 Git' : '本地目录'}
                      </span>
                      <Space spacing={5} style={{ minWidth: 0, justifyContent: 'flex-end' }}>
                        <Tag size="small" color={isRemoteGit ? 'blue' : 'orange'} type="light" style={{ flexShrink: 0 }}>
                          {isRemoteGit ? '团队远端 Git' : '仅本地目录'}
                        </Tag>
                        {!isMulti && (
                          <Tag size="small" color="cyan" type="light" style={{ flexShrink: 0 }}>
                            {r.default_branch || 'main'}
                          </Tag>
                        )}
                        <Tooltip content={sourceDetail}>
                          <span className="proj-meta-value mono">{sourceDetail}</span>
                        </Tooltip>
                      </Space>
                    </div>
                    <div className="proj-meta-row">
                      <span className="proj-meta-label">
                        <IconDesktop size="small" /> 我的本机
                      </span>
                      <Space spacing={5} style={{ minWidth: 0, justifyContent: 'flex-end' }}>
                        {r.my_workspace_dir ? (
                          <>
                            {r.my_workspace_agent_id && (
                              <Tag size="small" color={r.my_workspace_agent_online ? 'green' : 'red'} type="light" style={{ flexShrink: 0 }}>
                                {r.my_workspace_agent_name || r.my_workspace_agent_id} ({r.my_workspace_agent_online ? '在线' : '离线'})
                              </Tag>
                            )}
                            <Tooltip content={`我的工作区目录：${r.my_workspace_dir} · 点击修改或同步`}>
                              <span
                                className="proj-meta-value mono"
                                style={{ cursor: 'pointer', color: 'var(--semi-color-primary)' }}
                                onClick={() => setWorkspaceProj(r)}
                              >
                                {r.my_workspace_dir}
                              </span>
                            </Tooltip>
                          </>
                        ) : (
                          <Typography.Text
                            link
                            size="small"
                            style={{ cursor: 'pointer', fontSize: 12 }}
                            onClick={() => setWorkspaceProj(r)}
                          >
                            未绑定本机目录 → 去绑定
                          </Typography.Text>
                        )}
                        {(r.workspace_count || 0) > 0 && (
                          <Tag
                            size="small"
                            color="indigo"
                            type="light"
                            style={{ cursor: 'pointer', flexShrink: 0 }}
                            onClick={() => setWorkspaceProj(r)}
                          >
                            {r.workspace_count} 人已绑
                          </Tag>
                        )}
                      </Space>
                    </div>
                  </div>

                  {/* Metrics Bar */}
                  <div className="proj-card-stats">
                    <Tooltip content={canAssignMemberRow(r) ? '点击查看或添加项目成员' : '点击查看项目成员名单'}>
                      <div
                        className="proj-stat-cell proj-stat-cell-clickable"
                        onClick={() => openManage(r, 'members')}
                      >
                        <span className="proj-stat-num">{r.member_count || 0}</span>
                        <span className="proj-stat-lbl">成员 ↗</span>
                      </div>
                    </Tooltip>
                    <div className="proj-stat-cell">
                      <span className="proj-stat-num">{r.req_count || 0}</span>
                      <span className="proj-stat-lbl">总需求</span>
                    </div>
                    <div className="proj-stat-cell">
                      <span className="proj-stat-num">{r.active_reqs || 0}</span>
                      <span className="proj-stat-lbl">进行中需求</span>
                    </div>
                    <div className="proj-stat-cell">
                      <span className="proj-stat-time">{formatDateTime(r.created_at).slice(0, 10)}</span>
                      <span className="proj-stat-lbl">创建日期</span>
                    </div>
                  </div>

                  {/* Panorama PRD & Active Epic Strip */}
                  {((r.doc_count || 0) > 0 || (r.epic_count || 0) > 0 || r.active_epic_title) && (
                    <div
                      onClick={() => navigate(`/planning?project_id=${r.id}`)}
                      style={{
                        cursor: 'pointer',
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: 'var(--app-subtle-bg)',
                        border: '1px solid var(--semi-color-border)',
                        marginBottom: 10,
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: r.active_epic_title ? 4 : 0 }}>
                        <Space spacing={5}>
                          <Tag size="small" color="violet" type="light">
                            PRD {r.doc_count || 0} 篇
                          </Tag>
                          <Tag size="small" color="indigo" type="light">
                            史诗 {r.epic_count || 0} 个
                          </Tag>
                        </Space>
                        {r.active_epic_title && (
                          <span style={{ fontSize: 11, fontWeight: 600, color: 'var(--semi-color-primary)' }}>
                            {r.active_epic_progress || 0}%
                          </span>
                        )}
                      </div>
                      {r.active_epic_title && (
                        <>
                          <div style={{ fontSize: 12, color: 'var(--semi-color-text-1)', marginBottom: 4, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                            主线：{r.active_epic_version ? `[${r.active_epic_version}] ` : ''}
                            {r.active_epic_title}
                          </div>
                          <Progress percent={r.active_epic_progress || 0} size="small" showInfo={false} />
                        </>
                      )}
                    </div>
                  )}

                  {/* Grouped Flow Switches */}
                  <div className="proj-card-switches">{renderFlowSwitches(r)}</div>

                  {/* Clean Action Footer (responsive wrap, never overflows card) */}
                  <div className="proj-card-footer">
                    <div className="proj-card-footer-group">
                      <Button
                        size="small"
                        theme="solid"
                        type="primary"
                        icon={<IconApps />}
                        onClick={() => {
                          setSelectedProjectId(r.id);
                          navigate(`/projects/${r.id}`);
                        }}
                      >
                        进入工作台
                      </Button>
                      <Button
                        size="small"
                        theme="light"
                        type={r.my_workspace_dir ? 'tertiary' : 'secondary'}
                        icon={<IconDesktop />}
                        onClick={() => setWorkspaceProj(r)}
                      >
                        工作区
                      </Button>
                      {(r.repo_mode === 'multi' || (r.repo_count || 0) > 0) && (
                        <Button size="small" icon={<IconBranch />} theme="light" type="secondary" onClick={() => openManage(r, 'repos')}>
                          仓库 ({r.repo_count || 0})
                        </Button>
                      )}
                      <TestEnvControlBar
                        project={r}
                        variant="compact"
                        reasonPrefix="项目管理一键启动/重启测试环境"
                        onRefresh={load}
                      />
                    </div>
                    {canManageRow(r) && (
                      <div className="proj-card-footer-group">
                        <Button size="small" icon={<IconUserGroup />} theme="light" onClick={() => openManage(r)}>
                          治理与发布
                        </Button>
                        {canEditRow(r) && (
                          <Button size="small" icon={<IconEdit />} theme="borderless" onClick={() => openEdit(r)}>
                            编辑
                          </Button>
                        )}
                        {renderMoreMenu(r)}
                      </div>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )
      ) : (
        <Table
          loading={loading}
          rowKey="id"
          dataSource={items}
          pagination={false}
          scroll={{ x: 1260 }}
          columns={[
            { title: 'ID', dataIndex: 'id', width: 64, render: (v) => <span className="proj-card-id">#{v}</span> },
            {
              title: '项目名称',
              dataIndex: 'name',
              width: 210,
              render: (t, r) => (
                <div>
                  <Space spacing={6} wrap>
                    <b style={{ fontSize: 13.5 }}>{t}</b>
                    {r.code && (
                      <Tag size="small" type="light" color="blue">
                        {r.code}
                      </Tag>
                    )}
                  </Space>
                  {r.description && (
                    <Typography.Text
                      type="tertiary"
                      size="small"
                      ellipsis={{ showTooltip: true }}
                      style={{ display: 'block', marginTop: 3, maxWidth: 190 }}
                    >
                      {r.description}
                    </Typography.Text>
                  )}
                </div>
              ),
            },
            {
              title: '项目状态',
              width: 128,
              render: (_, r) => {
                const testMeta = r.test_status ? TEST_STATUS_META[r.test_status] : undefined;
                return (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 5, alignItems: 'flex-start' }}>
                    <Tag size="small" color={r.status === 1 ? 'green' : 'grey'} type="light">
                      {r.status === 1 ? '进行中' : '已归档'}
                    </Tag>
                    {testMeta && (
                      <Tag size="small" color={testMeta.color} type="solid">
                        {testMeta.label}
                      </Tag>
                    )}
                  </div>
                );
              },
            },
            {
              title: '代码仓库 / 我的工作区',
              width: 245,
              render: (_, r) => {
                const repoText = r.git_url || r.local_workdir || '';
                return (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                    {repoText ? (
                      <Tooltip content={repoText}>
                        <span className="proj-table-repo">{repoText}</span>
                      </Tooltip>
                    ) : (
                      <Typography.Text type="tertiary" size="small">
                        未配置
                      </Typography.Text>
                    )}
                    {r.my_workspace_dir ? (
                      <Tooltip content={`我的工作区：${r.my_workspace_agent_name || r.my_workspace_agent_id} · ${r.my_workspace_dir}`}>
                        <Tag
                          size="small"
                          color={r.my_workspace_agent_online ? 'green' : 'red'}
                          type="light"
                          style={{ alignSelf: 'flex-start', cursor: 'pointer', maxWidth: 225, overflow: 'hidden', textOverflow: 'ellipsis' }}
                          onClick={() => setWorkspaceProj(r)}
                        >
                          我的: {r.my_workspace_dir}
                        </Tag>
                      </Tooltip>
                    ) : (
                      r.preferred_agent_id && (
                        <Tag size="small" color={r.preferred_agent_online ? 'green' : 'red'} type="light" style={{ alignSelf: 'flex-start' }}>
                          默认节点: {r.preferred_agent_name || r.preferred_agent_id} ({r.preferred_agent_online ? '在线' : '离线'})
                        </Tag>
                      )
                    )}
                  </div>
                );
              },
            },
            {
              title: '默认分支',
              dataIndex: 'default_branch',
              width: 105,
              render: (v) => (
                <Tag size="small" color="cyan" type="light" prefixIcon={<IconBranch />}>
                  {v || 'main'}
                </Tag>
              ),
            },
            {
              title: '流程开关',
              width: 280,
              render: (_, r) => renderFlowSwitches(r),
            },
            {
              title: '成员 / 需求',
              width: 115,
              render: (_, r) => (
                <div style={{ fontSize: 12, lineHeight: 1.6 }}>
                  <Typography.Text
                    link
                    size="small"
                    onClick={() => openManage(r, 'members')}
                    style={{ cursor: 'pointer', fontWeight: 500 }}
                  >
                    {r.member_count || 0} 位成员
                  </Typography.Text>
                  <div>
                    <Typography.Text type="tertiary" size="small">
                      {r.req_count || 0} 条需求
                    </Typography.Text>
                  </div>
                </div>
              ),
            },
            {
              title: '创建时间',
              dataIndex: 'created_at',
              width: 135,
              render: (v) => <span style={{ fontSize: 12 }}>{formatDateTime(v)}</span>,
            },
            {
              title: '操作',
              width: 280,
              fixed: 'right' as const,
              render: (_, r) => (
                <div className="proj-action-bar">
                  <Button
                    size="small"
                    icon={<IconApps />}
                    theme="solid"
                    type="primary"
                    onClick={() => {
                      setSelectedProjectId(r.id);
                      navigate(`/projects/${r.id}`);
                    }}
                  >
                    工作台
                  </Button>
                  <Button size="small" icon={<IconDesktop />} theme="light" onClick={() => setWorkspaceProj(r)}>
                    工作区
                  </Button>
                  {r.test_env_url && (
                    <Button
                      size="small"
                      icon={<IconExternalOpen />}
                      theme="light"
                      type="secondary"
                      onClick={() => window.open(r.test_env_url, '_blank', 'noopener,noreferrer')}
                    >
                      打开测试
                    </Button>
                  )}
                  {(r.repo_mode === 'multi' || (r.repo_count || 0) > 0) && (
                    <Button size="small" icon={<IconBranch />} theme="light" type="secondary" onClick={() => openManage(r, 'repos')}>
                      仓库 ({r.repo_count || 0})
                    </Button>
                  )}
                  {canManageRow(r) && (
                    <>
                      <Button size="small" icon={<IconUserGroup />} theme="light" onClick={() => openManage(r)}>
                        治理与发布
                      </Button>
                      {canEditRow(r) && (
                        <Button size="small" icon={<IconEdit />} theme="borderless" onClick={() => openEdit(r)}>
                          编辑
                        </Button>
                      )}
                      {renderMoreMenu(r)}
                    </>
                  )}
                </div>
              ),
            },
          ]}
        />
      )}

      {/* Create / Edit Project Modal */}
      <Modal
        title={editing ? `编辑项目「${editing.name}」` : '新建项目'}
        visible={formOpen}
        onCancel={() => setFormOpen(false)}
        onOk={handleSaveProject}
        confirmLoading={savingProject}
        width={700}
        bodyStyle={{ maxHeight: '72vh', overflowY: 'auto' }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {templates.length > 0 && (
            <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-primary-light-default)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
              <span style={{ fontSize: 12, fontWeight: 600 }}>技术栈一键初始化模板（自动填充测试启停脚本、健康检查与开发规范）</span>
              <Select
                size="small"
                style={{ width: 280 }}
                placeholder="选择技术栈模板一键套用"
                value={techStack !== 'custom' ? techStack : undefined}
                onChange={(v) => applyTemplate(String(v))}
                optionList={templates.map((t) => ({ value: t.key, label: t.name }))}
              />
            </div>
          )}
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>项目名称 *</div>
              <Input value={name} onChange={setName} placeholder="如：智能客服中台" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>项目标识（英文）</div>
              <Input
                value={code}
                onChange={(v) => {
                  setCode(v);
                  if (!editing && !testSessionManual) {
                    const slug = sanitizeSessionSlug(v);
                    setTestSessionName(slug ? `${slug}-test` : `app-${testPort || 9000}-test`);
                  }
                }}
                placeholder="如：smart-cs"
              />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>项目描述</div>
            <TextArea rows={2} value={desc} onChange={setDesc} />
          </div>
          {/* Clean 2x2 Project Codebase Definition (Team Shared; personal local dirs live in "我的工作区") */}
          <div
            style={{
              padding: 12,
              borderRadius: 10,
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
              display: 'flex',
              flexDirection: 'column',
              gap: 12,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
              <span style={{ fontSize: 12.5, fontWeight: 600 }}>代码工程与源码来源（全项目公共定义）</span>
              <Typography.Text type="tertiary" size="small">
                研发各自电脑的本地目录与节点在「我的工作区」中单独绑定
              </Typography.Text>
            </div>

            {/* Step 1 & Step 2 Segmented Cards */}
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
              <div>
                <div style={{ fontSize: 12, fontWeight: 500, marginBottom: 6, color: 'var(--semi-color-text-1)' }}>
                  ① 工程结构
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                  {[
                    {
                      key: 'single' as const,
                      title: '单代码仓库',
                      desc: '1 个仓库（含 Monorepo）',
                      icon: <IconBranch style={{ color: '#2563eb', flexShrink: 0 }} />,
                    },
                    {
                      key: 'multi' as const,
                      title: '多独立仓库',
                      desc: '多个独立子仓集群',
                      icon: <IconFolder style={{ color: '#7c3aed', flexShrink: 0 }} />,
                    },
                  ].map((opt) => {
                    const active = repoMode === opt.key;
                    return (
                      <div
                        key={opt.key}
                        onClick={() => {
                          setRepoMode(opt.key);
                          setMultiScanResult(null);
                        }}
                        style={{
                          cursor: 'pointer',
                          padding: '9px 10px',
                          borderRadius: 8,
                          border: active ? '1.5px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                          background: active ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-bg-1)',
                          transition: 'all 0.15s ease',
                        }}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', gap: 5, fontWeight: 600, fontSize: 12.5 }}>
                          {opt.icon}
                          <span>{opt.title}</span>
                        </div>
                        <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 3, lineHeight: 1.35 }}>
                          {opt.desc}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>

              <div>
                <div style={{ fontSize: 12, fontWeight: 500, marginBottom: 6, color: 'var(--semi-color-text-1)' }}>
                  ② 源码协作方式
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                  {[
                    {
                      key: 'remote_git' as const,
                      title: '远端 Git',
                      badge: '推荐',
                      desc: '团队共用 Git 协同拉推',
                      icon: <IconCloud style={{ color: '#0d9488', flexShrink: 0 }} />,
                    },
                    {
                      key: 'local_only' as const,
                      title: '仅本地目录',
                      badge: '',
                      desc: '暂未托管远端，本机直跑',
                      icon: <IconDesktop style={{ color: '#d97706', flexShrink: 0 }} />,
                    },
                  ].map((opt) => {
                    const active = sourceMode === opt.key;
                    return (
                      <div
                        key={opt.key}
                        onClick={() => {
                          setSourceMode(opt.key);
                          setMultiScanResult(null);
                        }}
                        style={{
                          cursor: 'pointer',
                          padding: '9px 10px',
                          borderRadius: 8,
                          border: active ? '1.5px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                          background: active ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-bg-1)',
                          transition: 'all 0.15s ease',
                        }}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 4 }}>
                          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontWeight: 600, fontSize: 12.5, whiteSpace: 'nowrap' }}>
                            {opt.icon}
                            <span>{opt.title}</span>
                          </span>
                          {opt.badge && (
                            <Tag size="small" color="teal" type="light" style={{ flexShrink: 0 }}>
                              {opt.badge}
                            </Tag>
                          )}
                        </div>
                        <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 3, lineHeight: 1.35 }}>
                          {opt.desc}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>

            {/* Dynamic Fields Strictly Matching Selected 2x2 Combination */}
            {repoMode === 'single' && sourceMode === 'remote_git' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div style={{ display: 'grid', gridTemplateColumns: '2.4fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>远端 Git 仓库地址 *</div>
                    <Input
                      prefix={<IconCloud />}
                      value={gitUrl}
                      onChange={setGitUrl}
                      placeholder="https://git.example.com/org/repo.git 或 git@github.com:org/repo.git"
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>主干分支</div>
                    <Input prefix={<IconBranch />} value={branch} onChange={setBranch} placeholder="main" />
                  </div>
                </div>
                <Typography.Text type="tertiary" size="small">
                  无需在此填写个人电脑目录 —— 项目建好后，每位研发在「我的工作区」绑定自己的本机路径并一键 Clone 即可开工。
                </Typography.Text>
              </div>
            )}

            {repoMode === 'single' && sourceMode === 'local_only' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div style={{ display: 'grid', gridTemplateColumns: '2.4fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>本地代码目录 *</div>
                    <Input
                      prefix={<IconFolder />}
                      value={workdir}
                      onChange={(v) => {
                        setWorkdir(v);
                        setRepoInitMsg('');
                      }}
                      placeholder="如：E:\git\device-booking 或 /Users/me/code/app"
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>默认分支</div>
                    <Input prefix={<IconBranch />} value={branch} onChange={setBranch} placeholder="main" />
                  </div>
                </div>
                {workdir.trim() && (
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      flexWrap: 'wrap',
                      gap: 8,
                      padding: '8px 10px',
                      borderRadius: 8,
                      background: 'var(--semi-color-bg-1)',
                      border: '1px solid var(--semi-color-border)',
                    }}
                  >
                    <div style={{ fontSize: 12, color: repoInitMsg ? '#059669' : 'var(--semi-color-text-2)', flex: 1, minWidth: 200 }}>
                      {repoInitMsg ||
                        (editing
                          ? '修改目录后保存时将自动检测并初始化本地 Git 仓库，也可先点右侧按钮立即检测'
                          : '点击确定创建项目时，将自动在在线节点创建该目录并执行 git init 建立初始基线（无需额外操作）')}
                    </div>
                    <Button
                      size="small"
                      theme="light"
                      type="primary"
                      icon={<IconBranch />}
                      loading={initializingRepo}
                      onClick={async () => {
                        setInitializingRepo(true);
                        try {
                          const res = await api.initProjectLocalRepo({
                            project_id: editing?.id,
                            local_workdir: workdir.trim(),
                            default_branch: branch.trim() || 'main',
                            project_name: name.trim(),
                            git_url: '',
                            preferred_agent_id: preferredAgentId,
                          });
                          setRepoInitMsg(res.message || `已初始化分支 ${res.branch}`);
                          Toast.success(res.message || '本地 Git 仓库已就绪');
                        } finally {
                          setInitializingRepo(false);
                        }
                      }}
                    >
                      立即检测 / 初始化
                    </Button>
                  </div>
                )}
                <Typography.Text type="tertiary" size="small">
                  适合原型、新空目录或单人本机开发（含前后端放同一仓库的 Monorepo）；后续托管到 GitLab / GitHub 后，随时可切换为「远端 Git」。
                </Typography.Text>
              </div>
            )}

            {repoMode === 'multi' && sourceMode === 'remote_git' && (
              <Banner
                type="info"
                fullMode={false}
                closeIcon={null}
                description="多仓库远端协同模式下，各子仓拥有独立的远端 Git 地址与主干分支，此处无需填写单一仓库或分支。保存项目后前往【工作区与仓库】添加子仓（或从本机父目录一键扫描导入），每位研发只需在「我的工作区」绑定各自的本机父目录即可一键同步全部子仓。"
              />
            )}

            {repoMode === 'multi' && sourceMode === 'local_only' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4, fontWeight: 500 }}>本地多仓库总父目录 *</div>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                    <Input
                      prefix={<IconFolder />}
                      style={{ flex: 1 }}
                      value={workdir}
                      onChange={(v) => {
                        setWorkdir(v);
                        setRepoInitMsg('');
                        setMultiScanResult(null);
                      }}
                      placeholder="如：E:\git\rayall（其第一层子目录须包含独立 .git，如 backend\.git、frontend\.git）"
                    />
                    <Button
                      theme="light"
                      type="primary"
                      icon={<IconRefresh />}
                      loading={scanningMultiDir}
                      disabled={!workdir.trim()}
                      onClick={async () => {
                        setScanningMultiDir(true);
                        try {
                          const res = await api.scanParentDirPreCreate({
                            parent_dir: workdir.trim(),
                            preferred_agent_id: preferredAgentId,
                            project_id: editing?.id,
                          });
                          setMultiScanResult(res);
                          if (res.valid) {
                            Toast.success(res.message);
                          } else {
                            Toast.warning(res.message);
                          }
                        } catch {
                          // handled by interceptor
                        } finally {
                          setScanningMultiDir(false);
                        }
                      }}
                    >
                      校验并扫描子仓
                    </Button>
                  </div>
                </div>

                {multiScanResult && multiScanResult.valid && (
                  <div
                    style={{
                      padding: '9px 11px',
                      borderRadius: 8,
                      background: 'rgba(16, 185, 129, 0.08)',
                      border: '1px solid rgba(16, 185, 129, 0.32)',
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 7,
                    }}
                  >
                    <div style={{ fontSize: 12, fontWeight: 600, color: '#10b981' }}>
                      ✓ {multiScanResult.message}
                    </div>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5 }}>
                      {multiScanResult.items.slice(0, 12).map((r) => (
                        <Tag key={r.code || r.name} size="small" color="green" type="light">
                          {r.name} · {r.default_branch || 'main'}
                          {r.tech_stack ? ` · ${r.tech_stack}` : ''}
                        </Tag>
                      ))}
                      {multiScanResult.total > 12 && (
                        <Tag size="small" color="grey" type="light">
                          + 其余 {multiScanResult.total - 12} 个子仓
                        </Tag>
                      )}
                    </div>
                  </div>
                )}

                {multiScanResult && !multiScanResult.valid && (
                  <div
                    style={{
                      padding: '9px 11px',
                      borderRadius: 8,
                      background: 'rgba(239, 68, 68, 0.08)',
                      border: '1px solid rgba(239, 68, 68, 0.32)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      flexWrap: 'wrap',
                      gap: 8,
                    }}
                  >
                    <div style={{ fontSize: 12, color: '#ef4444', flex: 1, minWidth: 220, lineHeight: 1.5 }}>
                      {multiScanResult.message}
                    </div>
                    {multiScanResult.parent_is_git_repo && (
                      <Button
                        size="small"
                        theme="solid"
                        type="warning"
                        icon={<IconBranch />}
                        onClick={() => {
                          setRepoMode('single');
                          setMultiScanResult(null);
                          Toast.info('已切换为「单代码仓库」模式，保存时将直接复用该本地仓库');
                        }}
                      >
                        切换为「单代码仓库」
                      </Button>
                    )}
                  </div>
                )}

                <Typography.Text type="tertiary" size="small">
                  多仓库模式仅扫描父目录下第一层带 .git 的独立子文件夹（如 backend/.git、frontend/.git），不会对父目录本身执行 git init；保存时将自动校验并批量导入识别到的子仓。若整个项目仅需 1 个 Git 仓库，请选择「单代码仓库」。
                </Typography.Text>
              </div>
            )}
          </div>
          {!editing && allCandidateUsers.length > 0 && (
            <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-fill-0)', display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ fontSize: 12, fontWeight: 600 }}>初始项目成员配置（创建人自动为项目负责人，可选同步拉入协作人员）</div>
              <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
                <Select
                  multiple
                  filter
                  style={{ width: '100%' }}
                  placeholder="勾选要加入本项目的成员"
                  value={initMemberIds}
                  onChange={(v) => setInitMemberIds((v as number[]) || [])}
                  optionList={allCandidateUsers
                    .filter((u) => u.id !== user?.id)
                    .map((u) => ({ value: u.id, label: `${u.nickname} (${u.username})` }))}
                />
                <Select
                  style={{ width: '100%' }}
                  placeholder="成员项目角色"
                  value={initMemberRoleId}
                  onChange={(v) => setInitMemberRoleId(Number(v) || 0)}
                  optionList={[
                    { value: 0, label: '继承全局角色' },
                    ...allProjRoles.map((r) => ({ value: r.id, label: r.name })),
                  ]}
                />
              </div>
            </div>
          )}
          {/* P0: 3-Preset Delivery Collaboration Modes + Collapsible Advanced Switches */}
          <div style={{ padding: 12, borderRadius: 10, background: 'var(--semi-color-fill-0)', border: '1px solid var(--semi-color-border)', display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <div style={{ fontSize: 12.5, fontWeight: 600 }}>交付协作模式（一键套用预设，无需逐个勾选开关）</div>
              <Button
                size="small"
                theme="borderless"
                icon={showAdvancedFlow ? <IconChevronUp /> : <IconChevronDown />}
                onClick={() => setShowAdvancedFlow((v) => !v)}
              >
                {showAdvancedFlow ? '收起高级细项' : '展开高级开关与场景路由'}
              </Button>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 8 }}>
              {[
                {
                  key: 'fast' as const,
                  title: '极速自驱模式',
                  icon: <IconBolt style={{ color: '#2563eb' }} />,
                  desc: '免审直通开发 · 自动触发 AI · Worktree 并行 · 完结自动启测试',
                },
                {
                  key: 'team' as const,
                  title: '多人协作模式',
                  icon: <IconUserGroup style={{ color: '#0d9488' }} />,
                  desc: '保留审核把关 · 分支隔离并行 · 冒烟回归 · 质量观察期',
                },
                {
                  key: 'strict' as const,
                  title: '严格发布管控',
                  icon: <IconSafe style={{ color: '#7c3aed' }} />,
                  desc: '需求/开发双审 · 待上线流转 · 串行排队 · 质量闸门强拦截',
                },
              ].map((m) => {
                const selected = activePresetMode === m.key;
                return (
                  <div
                    key={m.key}
                    onClick={() => applyDeliveryPreset(m.key)}
                    style={{
                      cursor: 'pointer',
                      padding: '10px 11px',
                      borderRadius: 8,
                      border: selected ? '1.5px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                      background: selected ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-bg-2)',
                      transition: 'all 0.15s ease',
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4 }}>
                      <Space spacing={5}>
                        {m.icon}
                        <strong style={{ fontSize: 12.5 }}>{m.title}</strong>
                      </Space>
                      {selected && <Tag size="small" color="blue" type="solid">当前</Tag>}
                    </div>
                    <div style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)', lineHeight: 1.45 }}>{m.desc}</div>
                  </div>
                );
              })}
            </div>

            <Collapsible isOpen={showAdvancedFlow}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingTop: 8, borderTop: '1px dashed var(--semi-color-border)' }}>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14 }}>
                  <Space>
                    <Switch size="small" checked={enableRelease} onChange={setEnableRelease} />
                    <span style={{ fontSize: 12.5 }}>启用「待上线」流程环节</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={skipReview} onChange={setSkipReview} />
                    <span style={{ fontSize: 12.5 }}>需求免审直通开发待审</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={autoWorkflow} onChange={setAutoWorkflow} />
                    <span style={{ fontSize: 12.5 }}>进入开发自动触发工作流</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={autoStartDev} onChange={setAutoStartDev} />
                    <span style={{ fontSize: 12.5 }}>开发待审自动进入开发</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={autoDeployTest} onChange={setAutoDeployTest} />
                    <span style={{ fontSize: 12.5 }}>开发完成自动启动/重启测试环境</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={autoSmokeTest} onChange={setAutoSmokeTest} />
                    <span style={{ fontSize: 12.5 }}>测试环境就绪自动执行冒烟回归</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={autoGenTestCases} onChange={setAutoGenTestCases} />
                    <span style={{ fontSize: 12.5 }}>新需求进待测试自动长用例并专项验证</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={gitBranchIsolate} onChange={setGitBranchIsolate} />
                    <span style={{ fontSize: 12.5 }}>开工自动切需求分支 (feat/req-ID)</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={requireCodeReview} onChange={setRequireCodeReview} />
                    <span style={{ fontSize: 12.5 }}>主干合入前强制 Code Review 审批</span>
                  </Space>
                  <Space>
                    <Switch size="small" checked={warnPendingTest} onChange={setWarnPendingTest} />
                    <span style={{ fontSize: 12.5 }}>录入新需求前防呆提醒待测需求</span>
                  </Space>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>私有 Git 仓库凭据（AES-256-GCM 托管）</div>
                    <Select
                      style={{ width: '100%' }}
                      value={gitCredentialId}
                      onChange={(v) => setGitCredentialId(Number(v) || 0)}
                      optionList={[
                        { value: 0, label: '不使用托管凭据（公开仓 / 使用节点本机 SSH）' },
                        ...gitCredOptions.map((gc) => ({
                          value: gc.id,
                          label: `${gc.name} (${gc.auth_type === 'ssh_key' ? 'SSH私钥' : 'HTTPS PAT'}${gc.host_pattern ? ` · ${gc.host_pattern}` : ''})`,
                        })),
                      ]}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>合入主干前预检门禁命令（可选，失败则自动回滚合入）</div>
                    <Input
                      value={preMergeCheckCmd}
                      onChange={setPreMergeCheckCmd}
                      placeholder="如：go test ./... 或 npm run build"
                    />
                  </div>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>三档质量闸门策略</div>
                    <Select
                      style={{ width: '100%' }}
                      value={qaGateMode}
                      onChange={(v) => setQaGateMode(String(v))}
                      optionList={[
                        { value: 'off', label: '关闭（不执行闸门判定）' },
                        { value: 'observe', label: '观察期（记录新/旧失败但放行）' },
                        { value: 'block', label: '强拦截（出现新增失败阻断验收）' },
                      ]}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>兜底默认工作流</div>
                    <Select
                      style={{ width: '100%' }}
                      value={defaultWorkflowId}
                      onChange={(v) => setDefaultWorkflowId(Number(v) || 0)}
                      optionList={[
                        { value: 0, label: '使用全局默认工作流' },
                        ...workflows.map((w) => ({ value: w.id, label: `#${w.id} ${w.name} (${w.model_name || '默认'})` })),
                      ]}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>同项目并发防冲突策略</div>
                    <Select
                      style={{ width: '100%' }}
                      value={concurrencyMode}
                      onChange={(v) => {
                        const next = String(v);
                        setConcurrencyMode(next);
                        if (next === 'serial') {
                          setMaxConcurrentRuns(1);
                        } else if (maxConcurrentRuns <= 1) {
                          setMaxConcurrentRuns(50);
                        }
                      }}
                      optionList={[
                        { value: 'serial', label: '串行排队（上限 1）' },
                        { value: 'worktree', label: 'Git Worktree 隔离并行（推荐）' },
                        { value: 'parallel', label: '自由并行（不排队）' },
                      ]}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>单节点最大并发工作流数（15 分钟无输出自动释放）</div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={1}
                      max={200}
                      disabled={concurrencyMode === 'serial'}
                      value={concurrencyMode === 'serial' ? 1 : maxConcurrentRuns}
                      onChange={(v) => setMaxConcurrentRuns(Math.max(1, Math.min(200, Number(v) || 50)))}
                    />
                  </div>
                </div>

                {/* Per-Scenario Workflow Bindings */}
                <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-bg-2)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ fontSize: 12, fontWeight: 600 }}>
                    场景化多工作流绑定（按需求类型/模式自动路由不同工作流引擎，留空走兜底默认）
                  </div>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 8 }}>
                    {WORKFLOW_SCENARIOS.map((sc) => (
                      <div key={sc.key}>
                        <div style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)', marginBottom: 3 }}>{sc.label}</div>
                        <Select
                          size="small"
                          style={{ width: '100%' }}
                          showClear
                          placeholder="跟随默认"
                          value={workflowBindings[sc.key] || undefined}
                          onChange={(v) => {
                            setWorkflowBindings((prev) => {
                              const next = { ...prev };
                              if (v) next[sc.key] = Number(v);
                              else delete next[sc.key];
                              return next;
                            });
                          }}
                          optionList={workflows.map((w) => ({ value: w.id, label: `#${w.id} ${w.name}` }))}
                        />
                      </div>
                    ))}
                  </div>
                </div>
              </div>
            </Collapsible>
          </div>
          <div
            style={{
              marginTop: 4,
              padding: 12,
              borderRadius: 10,
              background: 'var(--semi-color-fill-0)',
              border: '1px solid var(--semi-color-border)',
              display: 'flex',
              flexDirection: 'column',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <Space spacing={6}>
                <span style={{ fontSize: 12.5, fontWeight: 600 }}>测试环境自动启动与健康探测配置</span>
                {(testEnvUrl || testStartCmd) && (
                  <Tag size="small" color="green" type="light">
                    {editing ? `已配置 · 端口 ${testPort}` : `已默认预填 · 端口 ${testPort}`}
                  </Tag>
                )}
              </Space>
              <Space spacing={4}>
                {templates.length > 0 && (
                  <Button
                    size="small"
                    theme="borderless"
                    type="tertiary"
                    icon={<IconRefresh />}
                    onClick={() => {
                      const nextPort =
                        !editing && recommendedPort > 0
                          ? recommendedPort
                          : testPort || computeNextFreePort(allProjects, 9000);
                      applyTemplate(techStack && techStack !== 'custom' ? techStack : 'auto', {
                        port: nextPort,
                      });
                      const slug = sanitizeSessionSlug(code);
                      setTestSessionName(slug ? `${slug}-test` : `app-${nextPort}-test`);
                      setTestSessionManual(false);
                    }}
                  >
                    恢复默认配置
                  </Button>
                )}
                <Button
                  size="small"
                  theme="borderless"
                  icon={showTestEnvConfig ? <IconChevronUp /> : <IconChevronDown />}
                  onClick={() => setShowTestEnvConfig((v) => !v)}
                >
                  {showTestEnvConfig ? '收起测试环境配置' : '展开配置测试环境'}
                </Button>
              </Space>
            </div>
            <Collapsible isOpen={showTestEnvConfig}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 4 }}>
                {!editing && (
                  <Typography.Text type="tertiary" size="small">
                    已按「{templates.find((t) => t.key === techStack)?.name || '智能通用自适应'}」自动预填测试访问地址、健康探测、启停脚本与自动化测试开关；
                    {usedPorts.length > 0
                      ? `已自动避开已有项目占用的端口（${usedPorts.join('、')}），分配空闲端口 ${testPort}，可直接创建或按需调整。`
                      : `当前默认分配端口 ${testPort}（避开平台 8080 端口），可直接创建或按需调整。`}
                  </Typography.Text>
                )}
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>
                      测试环境部署节点（推荐绑定共享测试机，全员无需本地代码直接验收）
                    </div>
                    <Select
                      style={{ width: '100%' }}
                      value={preferredAgentId}
                      onChange={(v) => {
                        const nextId = String(v || '');
                        setPreferredAgentId(nextId);
                        applyAgentHostToTestEnvUrl(nextId);
                      }}
                      optionList={[
                        { value: '', label: '仅触发者本机（127.0.0.1，仅本机可打开）' },
                        ...agentOptions.map((a) => ({
                          value: a.agent_id,
                          label: `${a.is_shared ? '[共享测试机] ' : ''}${a.name || a.hostname || a.agent_id}${a.public_host ? ` (${a.public_host})` : ''} [${a.online ? '在线' : '离线'}]`,
                        })),
                      ]}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>
                      共享测试机部署目录（可选，留空在 Linux 测试机自动隔离分配）
                    </div>
                    <Input
                      prefix={<IconFolder />}
                      value={testWorkdir}
                      onChange={setTestWorkdir}
                      placeholder="留空自动分配（如 /opt/ai-dev-platform/test-workspaces/p1-app）"
                      disabled={!preferredAgentId}
                    />
                  </div>
                </div>
                {preferredAgentId && sourceMode === 'local_only' && (
                  <Banner
                    type="warning"
                    fullMode={false}
                    description="已选择共享测试机，但当前源码模式为「仅本地目录」。多人协作时请先在上方切换为「远端 Git 协作」并填写 Git 地址，共享测试机才能自动拉取团队最新代码。"
                  />
                )}
                {!preferredAgentId && (
                  <Typography.Text type="tertiary" size="small">
                    提示：未绑定共享测试机时，测试服务运行在触发者本地（127.0.0.1），未拉代码的测试/产品同学无法直接打开；多人协作建议上方选择「共享测试机」+ 远端 Git。
                  </Typography.Text>
                )}
                <div style={{ display: 'grid', gridTemplateColumns: '140px 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>测试服务端口（联动）</div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={1024}
                      max={65535}
                      hideButtons
                      value={testPort}
                      onChange={handleChangeTestPort}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>测试终端会话名（随项目标识自动生成）</div>
                    <Input
                      value={testSessionName}
                      onChange={(v) => {
                        setTestSessionManual(true);
                        setTestSessionName(v);
                      }}
                      placeholder={`app-${testPort}-test`}
                    />
                  </div>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境访问地址</div>
                    <Input
                      value={testEnvUrl}
                      onChange={(v) => {
                        setTestEnvUrl(v);
                        const p = extractUrlPort(v);
                        if (p >= 1024) setTestPort(p);
                      }}
                      placeholder={`http://127.0.0.1:${testPort}`}
                    />
                  </div>
                  <div>
                    <div style={{ fontSize: 12, marginBottom: 4 }}>健康探测 URL（留空同访问地址，支持逗号分隔多端点）</div>
                    <Input value={testHealthUrl} onChange={setTestHealthUrl} placeholder={`如：http://127.0.0.1:${testPort}/ 或 http://127.0.0.1:5173/,http://127.0.0.1:8000/health`} />
                  </div>
                </div>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境启动/重启命令（支持 {'{{workdir}}'} 动态工作区变量，建议后台启动）</div>
                  <TextArea rows={2} value={testStartCmd} onChange={setTestStartCmd} placeholder="powershell -NoProfile -Command ..." />
                </div>
                <div>
                  <div style={{ fontSize: 12, marginBottom: 4 }}>测试环境停止命令（可选）</div>
                  <TextArea rows={2} value={testStopCmd} onChange={setTestStopCmd} placeholder="powershell -NoProfile -Command ..." />
                </div>
              </div>
            </Collapsible>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>项目级开发规范 / 架构约束（自动注入到每次 AI 工作流 Prompt）</div>
            <TextArea
              rows={3}
              value={codingRules}
              onChange={setCodingRules}
              placeholder="如：使用 Python 标准库 + SQLite；每次改动必须补充 unittest；端口固定 9000；完成后调用 submit_test_report"
            />
          </div>
        </div>
      </Modal>

      {/* Project Members, Roles, Feature Categories & Func Areas Drawer */}
      <SideSheet
        title={manageProj ? `项目治理：${manageProj.name}` : '项目治理'}
        visible={!!manageProj}
        onCancel={() => setManageProj(null)}
        width={840}
      >
        {manageProj && (
          <Tabs type="line" activeKey={manageTab} onChange={setManageTab}>
            <TabPane tab={`多仓库 / 模块 (${manageProj.repo_count || 0})`} itemKey="repos">
              <ProjectReposTab
                project={manageProj}
                onChanged={load}
                onInspectBaseline={(rid) => {
                  setBaselineRepoId(rid);
                  setManageTab('baseline');
                }}
              />
            </TabPane>
            <TabPane tab={`团队工作区 (${manageProj.workspace_count || 0})`} itemKey="workspaces">
              <div style={{ paddingTop: 12 }}>
                <ProjectWorkspacePanel projectId={manageProj.id} projectName={manageProj.name} onChanged={load} />
              </div>
            </TabPane>
            <TabPane tab="AI Skills 按需装配" itemKey="skills">
              <ProjectSkillsPanel projectId={manageProj.id} projectName={manageProj.name} canEdit={canEditRow(manageProj)} onChanged={load} />
            </TabPane>
            <TabPane tab={`成员与双层权限 (${members.length})`} itemKey="members">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 14 }}>
                {canAssignMemberRow(manageProj) ? (
                  <>
                    <Typography.Text type="tertiary" size="small">
                      下方仅展示已启用且尚未加入本项目的账号；您也可前往「系统设置 → 用户管理」新建账号时直接勾选加入项目，或按用户维度批量分配。
                    </Typography.Text>
                    <div style={{ display: 'flex', gap: 8 }}>
                      <Select
                        multiple
                        filter
                        style={{ flex: 1 }}
                        placeholder={candidates.length > 0 ? '搜索并选择要加入项目的成员' : '当前所有启用用户均已在本项目中'}
                        value={addUserIds}
                        onChange={(v) => setAddUserIds(v as number[])}
                        optionList={candidates.map((u) => ({ value: u.id, label: `${u.nickname} (${u.username})` }))}
                      />
                      <Select
                        style={{ width: 150 }}
                        value={addRoleId}
                        onChange={(v) => setAddRoleId(Number(v))}
                        optionList={[
                          { value: 0, label: '沿用全局角色' },
                          ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                        ]}
                      />
                      <Button
                        theme="solid"
                        disabled={addUserIds.length === 0}
                        onClick={async () => {
                          await api.addMembers(manageProj.id, addUserIds, addRoleId);
                          Toast.success('成员已添加');
                          setAddUserIds([]);
                          loadManageData(manageProj.id);
                          load();
                        }}
                      >
                        添加成员
                      </Button>
                    </div>
                  </>
                ) : (
                  <Banner
                    type="info"
                    closeIcon={null}
                    description="当前账号仅具备本项目成员查看权限；如需添加新成员或调整项目角色，请联系本项目负责人或系统管理员。"
                  />
                )}

                <Table
                  size="small"
                  rowKey="user_id"
                  pagination={false}
                  dataSource={members}
                  columns={[
                    { title: '成员', render: (_, m) => <b>{m.nickname}</b> },
                    { title: '全局角色', dataIndex: 'global_role_name' },
                    {
                      title: '项目角色覆盖',
                      width: 170,
                      render: (_, m) => (
                        <Select
                          size="small"
                          style={{ width: 150 }}
                          disabled={!canAssignMemberRow(manageProj)}
                          value={m.project_role_id}
                          onChange={async (v) => {
                            await api.setMemberRole(manageProj.id, m.user_id, Number(v));
                            Toast.success('项目角色已更新');
                            loadManageData(manageProj.id);
                          }}
                          optionList={[
                            { value: 0, label: '沿用全局角色' },
                            ...projectRoles.map((r) => ({ value: r.id, label: r.name })),
                          ]}
                        />
                      ),
                    },
                    {
                      title: '补充权限（只加不减）',
                      render: (_, m) => (
                        <Button
                          size="small"
                          icon={<IconSetting />}
                          theme="light"
                          disabled={!canAssignMemberRow(manageProj)}
                          onClick={() => {
                            setExtraTarget(m);
                            setExtraSelected(m.extra_perms || []);
                          }}
                        >
                          已叠加 {m.extra_perms?.length || 0} 项
                        </Button>
                      ),
                    },
                    ...(canAssignMemberRow(manageProj)
                      ? [
                          {
                            title: '操作',
                            width: 70,
                            render: (_: unknown, m: ProjectMemberView) => (
                              <Button
                                size="small"
                                type="danger"
                                theme="borderless"
                                icon={<IconDelete />}
                                onClick={async () => {
                                  await api.removeMember(manageProj.id, m.user_id);
                                  Toast.success('已移出项目');
                                  loadManageData(manageProj.id);
                                  load();
                                }}
                              />
                            ),
                          },
                        ]
                      : []),
                  ]}
                />
              </div>
            </TabPane>

            <TabPane tab={`功能分类与审核收敛 (${featureCats.length})`} itemKey="fc">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 12 }}>
                <Typography.Text type="tertiary" size="small">
                  为某个功能分类配置专属审核人后，归属该分类的需求仅审核人名单内成员可审。
                </Typography.Text>
                <div style={{ display: 'flex', gap: 8 }}>
                  <Input placeholder="分类名，如：核心交易" value={newFcName} onChange={setNewFcName} style={{ width: 180 }} />
                  <Select
                    multiple
                    placeholder="专属审核人（可选）"
                    style={{ flex: 1 }}
                    value={newFcReviewers}
                    onChange={(v) => setNewFcReviewers(v as number[])}
                    optionList={members.map((m) => ({ value: m.user_id, label: m.nickname }))}
                  />
                  <Button
                    theme="solid"
                    disabled={!newFcName.trim()}
                    onClick={async () => {
                      await api.createFeatureCategory(manageProj.id, { name: newFcName.trim(), reviewer_ids: newFcReviewers });
                      setNewFcName('');
                      setNewFcReviewers([]);
                      loadManageData(manageProj.id);
                    }}
                  >
                    添加
                  </Button>
                </div>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={featureCats}
                  columns={[
                    { title: '分类名称', dataIndex: 'name' },
                    {
                      title: '专属审核人',
                      render: (_, fc) =>
                        fc.reviewer_ids?.length
                          ? fc.reviewer_ids.map((id) => members.find((m) => m.user_id === id)?.nickname || `#${id}`).join('、')
                          : '跟随项目「需求审核」权限',
                    },
                    {
                      title: '操作',
                      width: 70,
                      render: (_, fc) => (
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.deleteFeatureCategory(manageProj.id, fc.id);
                            loadManageData(manageProj.id);
                          }}
                        />
                      ),
                    },
                  ]}
                />
              </div>
            </TabPane>

            <TabPane tab={`功能区统计分类 (${funcAreas.length})`} itemKey="fa">
              <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div style={{ display: 'flex', gap: 8 }}>
                  <Input placeholder="新增功能区（建议对应系统一级菜单）" value={newFaName} onChange={setNewFaName} style={{ flex: 1 }} />
                  <Button
                    theme="solid"
                    disabled={!newFaName.trim()}
                    onClick={async () => {
                      await api.createFuncArea(manageProj.id, { name: newFaName.trim() });
                      setNewFaName('');
                      loadManageData(manageProj.id);
                    }}
                  >
                    新增功能区
                  </Button>
                </div>
                <Table
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={funcAreas}
                  columns={[
                    { title: '功能区名称', dataIndex: 'name' },
                    {
                      title: '类型',
                      render: (_, fa) => (fa.is_system ? <Tag size="small">系统默认</Tag> : <Tag size="small" color="blue">自定义</Tag>),
                    },
                    {
                      title: '操作',
                      width: 70,
                      render: (_, fa) => (
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          disabled={fa.is_system}
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.deleteFuncArea(manageProj.id, fa.id);
                            loadManageData(manageProj.id);
                          }}
                        />
                      ),
                    },
                  ]}
                />
              </div>
            </TabPane>
            <TabPane tab="环境与发布流水线" itemKey="environments">
              <ProjectEnvironmentsPanel projectId={manageProj.id} />
            </TabPane>
            <TabPane tab="开发基准 (CLAUDE.md)" itemKey="baseline">
              <ProjectBaselineTab projectId={manageProj.id} initialRepoId={baselineRepoId} />
            </TabPane>
          </Tabs>
        )}
      </SideSheet>

      {/* Extra Perms Modal */}
      <Modal
        title={extraTarget ? `项目补充权限：${extraTarget.nickname}` : '项目补充权限'}
        visible={!!extraTarget}
        onCancel={() => setExtraTarget(null)}
        onOk={async () => {
          if (!manageProj || !extraTarget) return;
          await api.setMemberExtraPerms(manageProj.id, extraTarget.user_id, extraSelected);
          Toast.success('补充权限已保存');
          setExtraTarget(null);
          loadManageData(manageProj.id);
        }}
        width={620}
      >
        <Typography.Text type="tertiary" size="small" style={{ display: 'block', marginBottom: 12 }}>
          补充权限在成员的项目角色或全局角色之上叠加（只加不减）。
        </Typography.Text>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, maxHeight: 380, overflowY: 'auto' }}>
          {projectScopedLeaves.map((leaf) => (
            <Checkbox
              key={leaf.key}
              checked={extraSelected.includes(leaf.key)}
              onChange={(e) => {
                if (e.target.checked) setExtraSelected([...extraSelected, leaf.key]);
                else setExtraSelected(extraSelected.filter((k) => k !== leaf.key));
              }}
            >
              {leaf.title}
            </Checkbox>
          ))}
        </div>
      </Modal>

      <Modal
        title={deleteTarget ? `永久删除项目「${deleteTarget.name}」` : '删除项目'}
        visible={!!deleteTarget}
        onCancel={() => {
          if (deletingProject) return;
          setDeleteTarget(null);
          setDeleteConfirmName('');
        }}
        okText="确认永久删除"
        okType="danger"
        okButtonProps={{
          loading: deletingProject,
          disabled: !deleteTarget || deleteConfirmName.trim() !== deleteTarget.name.trim(),
        }}
        onOk={async () => {
          if (!deleteTarget) return;
          setDeletingProject(true);
          try {
            const res = await api.deleteProject(deleteTarget.id, true);
            const reqTip = res?.deleted_requirements ? `（已同步清理 ${res.deleted_requirements} 条需求及关联数据）` : '';
            Toast.success(`项目「${deleteTarget.name}」已删除${reqTip}`);
            if (selectedFilterProjectId === deleteTarget.id) {
              setSelectedFilterProjectId(undefined);
            }
            if (manageProj?.id === deleteTarget.id) {
              setManageProj(null);
            }
            setDeleteTarget(null);
            setDeleteConfirmName('');
            load();
          } finally {
            setDeletingProject(false);
          }
        }}
        width={520}
      >
        {deleteTarget && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <Banner
              type="danger"
              fullMode={false}
              description={
                <div>
                  <div>
                    将永久删除平台中该项目的所有配置、成员、工作区、多仓库记录，以及其下{' '}
                    <strong>{deleteTarget.req_count || 0}</strong> 条需求、
                    <strong>{deleteTarget.doc_count || 0}</strong> 篇规划文档与{' '}
                    <strong>{deleteTarget.epic_count || 0}</strong> 个史诗规划（操作不可恢复）。
                  </div>
                  <div style={{ marginTop: 4 }}>
                    说明：仅清理平台数据库记录，<strong>不会删除</strong>本地磁盘或远端 Git 仓库中的源码文件。
                  </div>
                </div>
              }
            />
            <div>
              <div style={{ fontSize: 13, marginBottom: 6 }}>
                请输入项目名称 <code>{deleteTarget.name}</code> 以确认删除：
              </div>
              <Input
                value={deleteConfirmName}
                onChange={setDeleteConfirmName}
                placeholder={`请输入 ${deleteTarget.name}`}
                autoFocus
              />
            </div>
          </div>
        )}
      </Modal>

      <ProjectWorkspaceModal
        project={workspaceProj}
        onClose={() => setWorkspaceProj(null)}
        onChanged={load}
      />
    </div>
  );
};
