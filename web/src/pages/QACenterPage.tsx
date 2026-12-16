import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Collapse,
  Empty,
  Input,
  Modal,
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
  IconAlertTriangle,
  IconBolt,
  IconDelete,
  IconEdit,
  IconExternalOpen,
  IconImage,
  IconPlay,
  IconPlus,
  IconRefresh,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import {
  api,
  AsyncJob,
  notifyJobStarted,
  ProjectItem,
  QATestCase,
  QATestFixture,
  QATestRun,
  QATestRunItem,
  QATestSuite,
  RequirementItem,
} from '../api/client';
import { formatDateTime } from '../constants/requirement';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';

const CASE_TYPE_META: Record<string, { label: string; color: 'blue' | 'purple' | 'teal' | 'grey' }> = {
  api: { label: 'API 接口', color: 'blue' },
  unit: { label: '单元测试', color: 'purple' },
  e2e: { label: 'Playwright E2E', color: 'teal' },
  manual: { label: '人工清单', color: 'grey' },
};

const FIXTURE_CAT_META: Record<string, { label: string; color: 'orange' | 'blue' | 'cyan' | 'purple' }> = {
  account: { label: '测试账号', color: 'orange' },
  env: { label: '环境变量', color: 'blue' },
  dataset: { label: '测试数据集', color: 'cyan' },
  doc: { label: '契约与资料', color: 'purple' },
};

const DEFAULT_CONFIG_BY_TYPE: Record<string, string> = {
  api: JSON.stringify(
    {
      method: 'GET',
      url: '/api/ping',
      headers: {},
      body: '',
      extract: [],
      assertions: [{ type: 'status', expected: '200' }],
    },
    null,
    2
  ),
  unit: JSON.stringify({ command: 'python -m unittest -v', timeout_sec: 120 }, null, 2),
  e2e: JSON.stringify(
    {
      steps: [
        { action: 'goto', value: '/login', name: '打开登录页' },
        { action: 'screenshot', value: 'login_page', name: '登录页截图' },
        { action: 'assert_text', value: '登录', name: '校验页面包含登录文案' },
      ],
    },
    null,
    2
  ),
  manual: JSON.stringify({ checklist: ['检查核心页面正常渲染', '检查无控制台报错'] }, null, 2),
};

const GATE_DECISION_META: Record<string, { label: string; color: 'green' | 'orange' | 'red' | 'grey' }> = {
  passed: { label: '闸门通过', color: 'green' },
  observed: { label: '观察期放行', color: 'orange' },
  blocked: { label: '闸门拦截', color: 'red' },
  skipped: { label: '闸门关闭', color: 'grey' },
};

interface QACenterPageProps {
  embeddedProjectId?: number;
}

export const QACenterPage: React.FC<QACenterPageProps> = ({ embeddedProjectId }) => {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { selectedProjectId, setSelectedProjectId } = useUIStore();
  const { hasPerm } = useAuthStore();
  const canManageQA = hasPerm('qa:manage');
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [projectId, setProjectId] = useState<number>(embeddedProjectId || selectedProjectId || 0);
  const [activeTab, setActiveTab] = useState('cases');
  const [loading, setLoading] = useState(false);

  // Data
  const [suites, setSuites] = useState<QATestSuite[]>([]);
  const [selectedSuiteId, setSelectedSuiteId] = useState<number>(0);
  const [cases, setCases] = useState<QATestCase[]>([]);
  const [typeFilter, setTypeFilter] = useState<string>('');
  const [reviewFilter, setReviewFilter] = useState<string>('');
  const [keyword, setKeyword] = useState('');
  const [fixtures, setFixtures] = useState<QATestFixture[]>([]);
  const [runs, setRuns] = useState<QATestRun[]>([]);
  const [reqs, setReqs] = useState<RequirementItem[]>([]);

  // Running states
  const [running, setRunning] = useState(false);
  const [aiGenerating, setAiGenerating] = useState(false);
  const [fixingRunId, setFixingRunId] = useState<number | null>(null);
  const [qaJobs, setQaJobs] = useState<AsyncJob[]>([]);

  // Suite modal
  const [suiteModalOpen, setSuiteModalOpen] = useState(false);
  const [editingSuite, setEditingSuite] = useState<QATestSuite | null>(null);
  const [suiteName, setSuiteName] = useState('');
  const [suiteDesc, setSuiteDesc] = useState('');
  const [suiteIsSmoke, setSuiteIsSmoke] = useState(false);

  // Case modal
  const [caseModalOpen, setCaseModalOpen] = useState(false);
  const [editingCase, setEditingCase] = useState<QATestCase | null>(null);
  const [caseSuiteId, setCaseSuiteId] = useState<number>(0);
  const [caseName, setCaseName] = useState('');
  const [caseType, setCaseType] = useState('api');
  const [casePriority, setCasePriority] = useState('P1');
  const [caseDesc, setCaseDesc] = useState('');
  const [caseConfig, setCaseConfig] = useState(DEFAULT_CONFIG_BY_TYPE.api);
  const [caseEnabled, setCaseEnabled] = useState(true);

  // Fixture modal
  const [fixModalOpen, setFixModalOpen] = useState(false);
  const [editingFix, setEditingFix] = useState<QATestFixture | null>(null);
  const [fixName, setFixName] = useState('');
  const [fixCat, setFixCat] = useState('account');
  const [fixKey, setFixKey] = useState('');
  const [fixContent, setFixContent] = useState('');
  const [fixDesc, setFixDesc] = useState('');

  // AI Generate modal
  const [aiModalOpen, setAiModalOpen] = useState(false);
  const [aiReqId, setAiReqId] = useState<number>(0);
  const [aiSuiteId, setAiSuiteId] = useState<number>(0);
  const [aiExtraPrompt, setAiExtraPrompt] = useState('');

  // Run Detail SideSheet & Screenshot Preview
  const [detailRun, setDetailRun] = useState<QATestRun | null>(null);
  const [detailItems, setDetailItems] = useState<QATestRunItem[]>([]);
  const [detailFilter, setDetailFilter] = useState<'all' | 'new' | 'existing' | 'passed'>('all');
  const [previewImg, setPreviewImg] = useState<string>('');

  const currentProject = projects.find((p) => p.id === projectId) || null;

  useEffect(() => {
    api.myProjects().then((ps) => {
      setProjects(ps);
      if (embeddedProjectId) {
        setProjectId(embeddedProjectId);
        return;
      }
      if (ps.length > 0) {
        const init = selectedProjectId && ps.some((p) => p.id === selectedProjectId) ? selectedProjectId : ps[0].id;
        setProjectId(init);
      }
    });
  }, [embeddedProjectId, selectedProjectId]);

  const loadAll = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    try {
      const [sRes, cRes, fRes, rRes, reqRes] = await Promise.all([
        api.qaListSuites(projectId),
        api.qaListCases(projectId, {
          suite_id: selectedSuiteId || undefined,
          case_type: typeFilter || undefined,
          review_status: reviewFilter || undefined,
          keyword: keyword.trim() || undefined,
        }),
        api.qaListFixtures(projectId),
        api.qaListRuns(projectId),
        api.listRequirements({ project_id: projectId, page_size: 50 }),
      ]);
      setSuites(sRes.items || []);
      setCases(cRes.items || []);
      setFixtures(fRes.items || []);
      setRuns(rRes.items || []);
      setReqs(reqRes.items || []);
    } finally {
      setLoading(false);
    }
  }, [projectId, selectedSuiteId, typeFilter, reviewFilter, keyword]);

  const loadQAJobs = useCallback(async () => {
    if (!projectId) return;
    try {
      const res = await api.listJobs({ project_id: projectId, kind: 'qa_run,qa_ai_gen,qa_calibrate', status: 'running', limit: 6 }, true);
      setQaJobs(res.items || []);
    } catch {
      // ignore
    }
  }, [projectId]);

  useEffect(() => {
    loadAll();
    loadQAJobs();
  }, [loadAll, loadQAJobs]);

  useEffect(() => {
    const pid = Number(searchParams.get('project_id') || 0);
    const runId = Number(searchParams.get('run_id') || 0);
    if (!embeddedProjectId && pid > 0 && pid !== projectId) {
      setProjectId(pid);
      setSelectedProjectId(pid);
    }
    if (runId > 0) {
      setActiveTab('runs');
      openRunDetail(runId).catch(() => {});
      const next = new URLSearchParams(searchParams);
      next.delete('run_id');
      setSearchParams(next, { replace: true });
    }
  }, [searchParams, projectId, setSelectedProjectId, setSearchParams]);

  useEffect(() => {
    if (!projectId || qaJobs.length === 0) return;
    const t = window.setInterval(loadQAJobs, 2500);
    return () => window.clearInterval(t);
  }, [projectId, qaJobs.length, loadQAJobs]);

  useEffect(() => {
    const onFinished = (e: Event) => {
      const job = (e as CustomEvent<AsyncJob>).detail;
      if (!job || job.project_id !== projectId) return;
      if (job.kind === 'qa_run' || job.kind === 'qa_ai_gen' || job.kind === 'qa_calibrate') {
        loadQAJobs();
        loadAll();
        if (job.kind === 'qa_calibrate' && detailRun) {
          openRunDetail(detailRun.id).catch(() => {});
        }
      }
    };
    window.addEventListener('aidev:job-finished', onFinished);
    return () => window.removeEventListener('aidev:job-finished', onFinished);
  }, [projectId, detailRun, loadAll, loadQAJobs]);

  const openRunDetail = async (runId: number) => {
    const res = await api.qaGetRunDetail(runId);
    setDetailRun(res.run);
    setDetailItems(res.items || []);
    setDetailFilter('all');
  };

  const changeQAGateMode = async (mode: string) => {
    if (!currentProject) return;
    await api.updateProject(currentProject.id, { qa_gate_mode: mode });
    setProjects((prev) => prev.map((p) => (p.id === currentProject.id ? { ...p, qa_gate_mode: mode } : p)));
    const labels: Record<string, string> = {
      off: '已关闭三档质量闸门',
      observe: '已切换为「观察期」：记录新增/存量失败但不拦截流转',
      block: '已切换为「强拦截」：出现新增失败时将阻断验收通过',
    };
    Toast.success(labels[mode] || '质量闸门档位已更新');
  };

  const triggerRun = async (opts: { suite_id?: number; case_ids?: number[]; smoke_only?: boolean }) => {
    if (!projectId) return;
    setRunning(true);
    try {
      const res = await api.qaRunTests(projectId, opts);
      notifyJobStarted(res.job);
      loadQAJobs();
      Toast.success('已提交后台执行自动化测试套件，完成后将自动刷新执行报告与截图');
    } finally {
      setRunning(false);
    }
  };

  const toggleAutoSmoke = async (checked: boolean) => {
    if (!currentProject) return;
    await api.updateProject(currentProject.id, { auto_smoke_test: checked });
    setProjects((prev) => prev.map((p) => (p.id === currentProject.id ? { ...p, auto_smoke_test: checked } : p)));
    Toast.success(checked ? '已开启：测试环境就绪后自动执行冒烟回归' : '已关闭自动冒烟质量门禁');
  };

  const toggleAutoGenCases = async (checked: boolean) => {
    if (!currentProject) return;
    await api.updateProject(currentProject.id, { auto_gen_test_cases: checked });
    setProjects((prev) => prev.map((p) => (p.id === currentProject.id ? { ...p, auto_gen_test_cases: checked } : p)));
    Toast.success(checked ? '已开启：新需求进「待测试」自动结合 Git Diff 生成待审用例并专项验证' : '已关闭新需求自动生成用例');
  };

  const handlePromoteCase = async (caseIds: number[], addToSmoke = false) => {
    if (!projectId || caseIds.length === 0) return;
    const res = await api.qaPromoteCases(projectId, { case_ids: caseIds, add_to_smoke: addToSmoke });
    Toast.success(`已晋升 ${res.promoted} 条用例为正式回归用例${addToSmoke ? '并加入 P0 冒烟套件' : ''}`);
    loadAll();
  };

  const handleCalibrateItem = async (itemId: number) => {
    const res = await api.qaCalibrateRunItem(itemId);
    notifyJobStarted(res.job);
    loadQAJobs();
    Toast.success('已启动后台 AI 按真实响应校准用例并自动复测');
  };

  // Suite CRUD
  const openCreateSuite = () => {
    setEditingSuite(null);
    setSuiteName('');
    setSuiteDesc('');
    setSuiteIsSmoke(false);
    setSuiteModalOpen(true);
  };
  const openEditSuite = (s: QATestSuite) => {
    setEditingSuite(s);
    setSuiteName(s.name);
    setSuiteDesc(s.description);
    setSuiteIsSmoke(s.is_smoke);
    setSuiteModalOpen(true);
  };
  const saveSuite = async () => {
    if (!suiteName.trim()) {
      Toast.warning('请填写套件名称');
      return;
    }
    if (editingSuite) {
      await api.qaUpdateSuite(projectId, editingSuite.id, { name: suiteName.trim(), description: suiteDesc.trim(), is_smoke: suiteIsSmoke });
      Toast.success('测试套件已更新');
    } else {
      await api.qaCreateSuite(projectId, { name: suiteName.trim(), description: suiteDesc.trim(), is_smoke: suiteIsSmoke });
      Toast.success('测试套件已创建');
    }
    setSuiteModalOpen(false);
    loadAll();
  };

  // Case CRUD
  const openCreateCase = () => {
    setEditingCase(null);
    setCaseSuiteId(selectedSuiteId || suites[0]?.id || 0);
    setCaseName('');
    setCaseType('api');
    setCasePriority('P1');
    setCaseDesc('');
    setCaseConfig(DEFAULT_CONFIG_BY_TYPE.api);
    setCaseEnabled(true);
    setCaseModalOpen(true);
  };
  const openEditCase = (tc: QATestCase) => {
    setEditingCase(tc);
    setCaseSuiteId(tc.suite_id);
    setCaseName(tc.name);
    setCaseType(tc.case_type);
    setCasePriority(tc.priority);
    setCaseDesc(tc.description);
    try {
      setCaseConfig(JSON.stringify(JSON.parse(tc.config_json || '{}'), null, 2));
    } catch {
      setCaseConfig(tc.config_json || '{}');
    }
    setCaseEnabled(tc.enabled);
    setCaseModalOpen(true);
  };
  const saveCase = async () => {
    if (!caseName.trim()) {
      Toast.warning('请填写用例名称');
      return;
    }
    try {
      JSON.parse(caseConfig || '{}');
    } catch {
      Toast.error('用例配置 JSON 格式有误，请检查括号与引号');
      return;
    }
    const payload = {
      suite_id: caseSuiteId,
      name: caseName.trim(),
      case_type: caseType,
      priority: casePriority,
      description: caseDesc.trim(),
      config_json: caseConfig.trim(),
      enabled: caseEnabled,
    };
    if (editingCase) {
      await api.qaUpdateCase(projectId, editingCase.id, payload);
      Toast.success('测试用例已更新');
    } else {
      await api.qaCreateCase(projectId, payload);
      Toast.success('测试用例已添加');
    }
    setCaseModalOpen(false);
    loadAll();
  };

  // Fixture CRUD
  const openCreateFix = () => {
    setEditingFix(null);
    setFixName('');
    setFixCat('account');
    setFixKey('');
    setFixContent('');
    setFixDesc('');
    setFixModalOpen(true);
  };
  const openEditFix = (f: QATestFixture) => {
    setEditingFix(f);
    setFixName(f.name);
    setFixCat(f.category);
    setFixKey(f.key_name);
    setFixContent(f.content);
    setFixDesc(f.description);
    setFixModalOpen(true);
  };
  const saveFix = async () => {
    if (!fixName.trim()) {
      Toast.warning('请填写资料名称');
      return;
    }
    const payload = {
      name: fixName.trim(),
      category: fixCat,
      key_name: fixKey.trim(),
      content: fixContent,
      description: fixDesc.trim(),
      enabled: true,
    };
    if (editingFix) {
      await api.qaUpdateFixture(projectId, editingFix.id, payload);
      Toast.success('测试资料已更新');
    } else {
      await api.qaCreateFixture(projectId, payload);
      Toast.success('测试资料已保存');
    }
    setFixModalOpen(false);
    loadAll();
  };

  const handleAIGenerate = async () => {
    setAiGenerating(true);
    try {
      const res = await api.qaAIGenerateCases(projectId, {
        suite_id: aiSuiteId || undefined,
        requirement_id: aiReqId || undefined,
        extra_prompt: aiExtraPrompt.trim() || undefined,
      });
      notifyJobStarted(res.job);
      loadQAJobs();
      Toast.success('已启动后台 AI 生成自动化测试用例，完成后将自动刷新用例列表');
      setAiModalOpen(false);
      setAiExtraPrompt('');
    } finally {
      setAiGenerating(false);
    }
  };

  const handleFixWithAI = async (runId: number) => {
    setFixingRunId(runId);
    try {
      const res = await api.qaFixWithAI(runId);
      if (res.workflow_error) {
        Toast.warning(`已生成/关联缺陷需求 #${res.requirement.id}，但自动启动工作流失败：${res.workflow_error}`);
      } else {
        Toast.success(`已将失败用例自动回传至需求 #${res.requirement.id} 并启动 AI 修复工作流！`);
      }
    } finally {
      setFixingRunId(null);
    }
  };

  const totalCases = suites.reduce((acc, s) => acc + (s.case_count || 0), 0);
  const latestRun = runs[0];

  return (
    <div>
      {/* Top Toolbar */}
      <div className="page-toolbar" style={embeddedProjectId ? { padding: '8px 12px', marginBottom: 10 } : undefined}>
        <Space wrap spacing={10}>
          {!embeddedProjectId && (
            <>
              <Typography.Title heading={4} style={{ margin: 0 }}>
                质量与测试中心
              </Typography.Title>
              <Select
                style={{ width: 210 }}
                value={projectId || undefined}
                placeholder="选择项目"
                onChange={(v) => {
                  const id = Number(v);
                  setProjectId(id);
                  setSelectedProjectId(id);
                  setSelectedSuiteId(0);
                }}
                optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
              />
            </>
          )}
          {currentProject && (
            <Space spacing={14} wrap>
              <Space spacing={6}>
                <Switch size="small" checked={!!currentProject.auto_smoke_test} onChange={toggleAutoSmoke} />
                <Typography.Text size="small" type="secondary">
                  就绪自动跑冒烟门禁
                </Typography.Text>
              </Space>
              <Space spacing={6}>
                <Switch size="small" checked={!!currentProject.auto_gen_test_cases} onChange={toggleAutoGenCases} />
                <Typography.Text size="small" type="secondary">
                  新需求进待测试自动长用例
                </Typography.Text>
              </Space>
              <Space spacing={6}>
                <Typography.Text size="small" type="secondary">质量闸门</Typography.Text>
                <Select
                  size="small"
                  style={{ width: 155 }}
                  value={currentProject.qa_gate_mode || 'observe'}
                  onChange={(v) => changeQAGateMode(String(v))}
                  optionList={[
                    { value: 'off', label: '关闭（不判定）' },
                    { value: 'observe', label: '观察期（记录放行）' },
                    { value: 'block', label: '强拦截（阻断新失败）' },
                  ]}
                />
              </Space>
            </Space>
          )}
        </Space>
        <Space wrap spacing={8}>
          {currentProject?.test_env_url && (
            <Button
              icon={<IconExternalOpen />}
              type="secondary"
              theme="light"
              onClick={() => window.open(currentProject.test_env_url, '_blank', 'noopener,noreferrer')}
            >
              打开测试环境
            </Button>
          )}
          {currentProject?.test_start_cmd && (
            <Button
              icon={<IconPlay />}
              type="tertiary"
              theme="light"
              onClick={async () => {
                const res = await api.deployTestEnv(currentProject.id, undefined, '质量中心一键启动/重启测试环境');
                Toast.success(`已触发测试环境启动/重启（会话 ${res.session_name}），正在自动探测状态`);
                loadAll();
              }}
            >
              {currentProject.test_status === 'healthy' ? '重启测试环境' : '启动测试环境'}
            </Button>
          )}
          <Button icon={<IconRefresh />} onClick={() => { loadAll(); loadQAJobs(); }} loading={loading} disabled={!projectId}>
            刷新
          </Button>
          {canManageQA && (
            <>
              <Button icon={<IconBolt />} type="secondary" theme="light" onClick={() => setAiModalOpen(true)} disabled={!projectId}>
                AI 一键生成用例
              </Button>
              <Button
                icon={<IconPlay />}
                type="warning"
                theme="light"
                loading={running}
                disabled={!projectId}
                onClick={() => triggerRun({ smoke_only: true })}
              >
                跑冒烟套件 (P0)
              </Button>
              <Button
                icon={<IconPlay />}
                theme="solid"
                loading={running}
                disabled={!projectId}
                onClick={() => triggerRun({ suite_id: selectedSuiteId || undefined })}
              >
                {selectedSuiteId ? '运行当前套件' : '运行全部用例'}
              </Button>
            </>
          )}
        </Space>
      </div>

      {qaJobs.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 12 }}>
          {qaJobs.map((j) => (
            <div
              key={j.id}
              style={{
                padding: '10px 14px',
                borderRadius: 8,
                background: 'var(--semi-color-primary-light-default)',
                border: '1px solid var(--semi-color-primary-light-active)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 12,
                flexWrap: 'wrap',
              }}
            >
              <Space spacing={8}>
                <Spin size="small" />
                <b>{j.title}</b>
                <span style={{ fontSize: 12.5, color: 'var(--semi-color-text-1)' }}>{j.progress_msg}</span>
              </Space>
              <Typography.Text type="tertiary" size="small">
                后台运行中，完成后自动刷新列表与测试报告
              </Typography.Text>
            </div>
          ))}
        </div>
      )}

      {/* KPI Strip */}
      <div className="kpi-grid">
        <div className="kpi-card">
          <div className="kpi-label">测试套件 / 沉淀用例</div>
          <div className="kpi-value">
            {suites.length} <span style={{ fontSize: 14, fontWeight: 500, color: 'var(--semi-color-text-2)' }}>套件 · {totalCases} 条</span>
          </div>
        </div>
        <div className="kpi-card">
          <div className="kpi-label">测试资料与夹具</div>
          <div className="kpi-value">
            {fixtures.length} <span style={{ fontSize: 14, fontWeight: 500, color: 'var(--semi-color-text-2)' }}>份</span>
          </div>
        </div>
        <div className="kpi-card">
          <div className="kpi-label">最近一次回归结果</div>
          <div className="kpi-value" style={{ fontSize: 18, marginTop: 4 }}>
            {latestRun ? (
              <Space spacing={6}>
                <Tag color={latestRun.status === 'passed' ? 'green' : 'red'} type="solid">
                  {latestRun.status === 'passed' ? '全部通过' : '存在失败'}
                </Tag>
                <span>
                  {latestRun.passed_count}/{latestRun.total_count}
                </span>
              </Space>
            ) : (
              <Typography.Text type="tertiary">尚未执行</Typography.Text>
            )}
          </div>
        </div>
        <div className="kpi-card">
          <div className="kpi-label">历史执行与截图沉淀</div>
          <div className="kpi-value">
            {runs.length}{' '}
            <span style={{ fontSize: 14, fontWeight: 500, color: 'var(--semi-color-text-2)' }}>
              次 · {runs.reduce((a, r) => a + (r.screenshots?.length || 0), 0)} 张 E2E 截图
            </span>
          </div>
        </div>
      </div>

      <Tabs type="line" activeKey={activeTab} onChange={setActiveTab}>
        {/* Tab 1: Test Case Repository */}
        <TabPane tab={`测试资料库与用例 (${cases.length})`} itemKey="cases">
          <div style={{ display: 'grid', gridTemplateColumns: '260px 1fr', gap: 14, paddingTop: 12 }}>
            {/* Left Suites Panel */}
            <Card
              title="测试套件目录"
              headerExtraContent={
                <Button size="small" theme="borderless" icon={<IconPlus />} onClick={openCreateSuite}>
                  新建
                </Button>
              }
              bodyStyle={{ padding: 8 }}
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                <div
                  onClick={() => setSelectedSuiteId(0)}
                  style={{
                    padding: '9px 10px',
                    borderRadius: 8,
                    cursor: 'pointer',
                    background: selectedSuiteId === 0 ? 'var(--app-primary-soft)' : 'transparent',
                    color: selectedSuiteId === 0 ? 'var(--app-primary)' : 'inherit',
                    fontWeight: selectedSuiteId === 0 ? 600 : 500,
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    fontSize: 13,
                  }}
                >
                  <span>全部测试用例</span>
                  <Tag size="small" type="light">{totalCases}</Tag>
                </div>

                {suites.map((s) => {
                  const active = selectedSuiteId === s.id;
                  return (
                    <div
                      key={s.id}
                      onClick={() => setSelectedSuiteId(s.id)}
                      style={{
                        padding: '9px 10px',
                        borderRadius: 8,
                        cursor: 'pointer',
                        border: '1px solid ' + (active ? 'var(--app-primary)' : 'var(--app-border)'),
                        background: active ? 'var(--app-primary-soft)' : 'var(--app-surface-bg)',
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 4,
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                        <span style={{ fontWeight: 600, fontSize: 13 }}>{s.name}</span>
                        <Tag size="small" type="light">{s.case_count || 0}</Tag>
                      </div>
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <Space spacing={4}>
                          {s.is_smoke && <Tag size="small" color="orange">P0 冒烟</Tag>}
                        </Space>
                        <div onClick={(e) => e.stopPropagation()}>
                          <Space spacing={2}>
                            <Button size="small" theme="borderless" icon={<IconPlay />} onClick={() => triggerRun({ suite_id: s.id })} />
                            <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEditSuite(s)} />
                            <Button
                              size="small"
                              type="danger"
                              theme="borderless"
                              icon={<IconDelete />}
                              onClick={() =>
                                Modal.confirm({
                                  title: `删除测试套件「${s.name}」？`,
                                  content: '将同时删除该套件下的全部测试用例。',
                                  onOk: async () => {
                                    await api.qaDeleteSuite(projectId, s.id);
                                    if (selectedSuiteId === s.id) setSelectedSuiteId(0);
                                    loadAll();
                                  },
                                })
                              }
                            />
                          </Space>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </Card>

            {/* Right Cases Table */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
                <Space wrap>
                  <Select
                    style={{ width: 150 }}
                    placeholder="按类型筛选"
                    showClear
                    value={typeFilter || undefined}
                    onChange={(v) => setTypeFilter(v ? String(v) : '')}
                    optionList={[
                      { value: 'api', label: 'API 接口自动化' },
                      { value: 'unit', label: '单元测试 CLI' },
                      { value: 'e2e', label: 'Playwright E2E' },
                      { value: 'manual', label: '人工验收清单' },
                    ]}
                  />
                  <Select
                    style={{ width: 140 }}
                    placeholder="按审核态筛选"
                    showClear
                    value={reviewFilter || undefined}
                    onChange={(v) => setReviewFilter(v ? String(v) : '')}
                    optionList={[
                      { value: 'pending', label: 'AI 自动待审' },
                      { value: 'approved', label: '正式回归用例' },
                    ]}
                  />
                  <Input
                    style={{ width: 220 }}
                    placeholder="搜索用例名称/描述"
                    showClear
                    value={keyword}
                    onChange={setKeyword}
                  />
                </Space>
                <Button theme="solid" icon={<IconPlus />} onClick={openCreateCase}>
                  新建测试用例
                </Button>
              </div>

              <Table
                loading={loading}
                rowKey="id"
                pagination={false}
                dataSource={cases}
                empty={<Empty description="当前暂无测试用例，可点击「新建测试用例」或「AI 一键生成用例」" />}
                columns={[
                  {
                    title: '优先级',
                    dataIndex: 'priority',
                    width: 72,
                    render: (v) => (
                      <Tag size="small" color={v === 'P0' ? 'red' : v === 'P1' ? 'orange' : 'grey'}>
                        {v}
                      </Tag>
                    ),
                  },
                  {
                    title: '类型',
                    dataIndex: 'case_type',
                    width: 118,
                    render: (v) => {
                      const m = CASE_TYPE_META[v] || { label: v, color: 'grey' as const };
                      return <Tag size="small" color={m.color} type="light">{m.label}</Tag>;
                    },
                  },
                  {
                    title: '用例名称与说明',
                    render: (_, r) => (
                      <div>
                        <Space spacing={6} wrap>
                          <span style={{ fontWeight: 600 }}>{r.name}</span>
                          {r.review_status === 'pending' && (
                            <Tag size="small" color="amber" type="solid">
                              AI 待审
                            </Tag>
                          )}
                          {r.source_req_id > 0 && (
                            <Tooltip content={r.source_req_title ? `来源需求：#${r.source_req_id} ${r.source_req_title}（点击跳转）` : `点击查看来源需求 #${r.source_req_id}`}>
                              <Tag
                                size="small"
                                color="violet"
                                type="light"
                                style={{ cursor: 'pointer' }}
                                onClick={() => navigate(`/?req_id=${r.source_req_id}`)}
                              >
                                来源需求 #{r.source_req_id}
                              </Tag>
                            </Tooltip>
                          )}
                        </Space>
                        {r.description && (
                          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 2 }}>{r.description}</div>
                        )}
                      </div>
                    ),
                  },
                  {
                    title: '最近结果 / 历史通过率',
                    width: 145,
                    render: (_, r) => (
                      <Space spacing={4} wrap>
                        {r.last_status === 'passed' ? (
                          <Tag size="small" color="green">通过</Tag>
                        ) : r.last_status === 'failed' ? (
                          <Tag size="small" color="red">失败</Tag>
                        ) : (
                          <Tag size="small" color="grey" type="light">未测</Tag>
                        )}
                        {(r.run_count || 0) > 0 && (
                          <Typography.Text type="tertiary" size="small">
                            {r.pass_count || 0}/{r.run_count} ({Math.round(((r.pass_count || 0) * 100) / (r.run_count || 1))}%)
                          </Typography.Text>
                        )}
                      </Space>
                    ),
                  },
                  {
                    title: '操作',
                    width: 220,
                    render: (_, r) => (
                      <Space spacing={4}>
                        {r.review_status === 'pending' && (
                          <Button
                            size="small"
                            type="secondary"
                            theme="light"
                            icon={<IconTickCircle />}
                            onClick={() => handlePromoteCase([r.id], false)}
                          >
                            晋升正式
                          </Button>
                        )}
                        <Button
                          size="small"
                          theme="light"
                          icon={<IconPlay />}
                          loading={running}
                          onClick={() => triggerRun({ case_ids: [r.id] })}
                        >
                          运行
                        </Button>
                        <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEditCase(r)} />
                        <Button
                          size="small"
                          type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={async () => {
                            await api.qaDeleteCase(projectId, r.id);
                            Toast.success('用例已删除');
                            loadAll();
                          }}
                        />
                      </Space>
                    ),
                  },
                ]}
              />
            </div>
          </div>
        </TabPane>

        {/* Tab 2: Test Fixtures & Knowledge Repository */}
        <TabPane tab={`测试资料与账号夹具库 (${fixtures.length})`} itemKey="fixtures">
          <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <Typography.Text type="secondary" size="small">
                托管项目测试账号、环境变量、种子数据与接口文档。在 API / E2E 用例中可通过 <code>{'{{key}}'}</code> 或 <code>{'{{key.field}}'}</code> 自动引用，同时自动注入 AI 开发工作流。
              </Typography.Text>
              <Button theme="solid" icon={<IconPlus />} onClick={openCreateFix}>
                新增测试资料
              </Button>
            </div>
            <Table
              rowKey="id"
              pagination={false}
              dataSource={fixtures}
              empty={<Empty description="暂无测试账号、环境变量或测试资料，点击右上角添加" />}
              columns={[
                {
                  title: '分类',
                  dataIndex: 'category',
                  width: 110,
                  render: (v) => {
                    const m = FIXTURE_CAT_META[v] || { label: v, color: 'blue' as const };
                    return <Tag size="small" color={m.color} type="light">{m.label}</Tag>;
                  },
                },
                { title: '名称', dataIndex: 'name', width: 170, render: (v) => <b>{v}</b> },
                {
                  title: '引用变量 Key',
                  dataIndex: 'key_name',
                  width: 140,
                  render: (v) => (v ? <code>{`{{${v}}}`}</code> : '-'),
                },
                {
                  title: '内容预览',
                  render: (_, r) => (
                    <pre style={{ margin: 0, fontSize: 12, maxHeight: 72, overflow: 'auto', whiteSpace: 'pre-wrap' }}>
                      {r.content}
                    </pre>
                  ),
                },
                {
                  title: '操作',
                  width: 110,
                  render: (_, r) => (
                    <Space spacing={4}>
                      <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEditFix(r)} />
                      <Button
                        size="small"
                        type="danger"
                        theme="borderless"
                        icon={<IconDelete />}
                        onClick={async () => {
                          await api.qaDeleteFixture(projectId, r.id);
                          Toast.success('已删除');
                          loadAll();
                        }}
                      />
                    </Space>
                  ),
                },
              ]}
            />
          </div>
        </TabPane>

        {/* Tab 3: Execution History & E2E Screenshots */}
        <TabPane tab={`执行报告与 E2E 截图 (${runs.length})`} itemKey="runs">
          <div style={{ paddingTop: 12 }}>
            <Table
              rowKey="id"
              pagination={false}
              dataSource={runs}
              empty={<Empty description="暂无自动化测试执行记录" />}
              columns={[
                { title: 'Run', dataIndex: 'id', width: 70, render: (v) => `#${v}` },
                {
                  title: '测试套件',
                  render: (_, r) => (
                    <div>
                      <b>{r.suite_name}</b>
                      {r.requirement_id > 0 && (
                        <Tag size="small" color="cyan" style={{ marginLeft: 6 }}>
                          需求 #{r.requirement_id}
                        </Tag>
                      )}
                    </div>
                  ),
                },
                {
                  title: '触发来源',
                  dataIndex: 'trigger_source',
                  width: 100,
                  render: (v) => (
                    <Tag size="small" color={v === 'auto_gate' ? 'purple' : 'blue'} type="light">
                      {v === 'auto_gate' ? '冒烟门禁' : v === 'ai' ? 'AI 触发' : '手动执行'}
                    </Tag>
                  ),
                },
                {
                  title: '结果（新增 / 存量失败）',
                  width: 230,
                  render: (_, r) => {
                    const gMeta = r.gate_decision ? GATE_DECISION_META[r.gate_decision] : null;
                    return (
                      <Space spacing={4} wrap>
                        <Tag size="small" color={r.status === 'passed' ? 'green' : 'red'} type="solid">
                          {r.status === 'passed' ? '通过' : '失败'} {r.passed_count}/{r.total_count}
                        </Tag>
                        {(r.new_failed_count || 0) > 0 && (
                          <Tag size="small" color="red" type="light">
                            新增失败 {r.new_failed_count}
                          </Tag>
                        )}
                        {(r.existing_failed_count || 0) > 0 && (
                          <Tag size="small" color="grey" type="light">
                            存量失败 {r.existing_failed_count}
                          </Tag>
                        )}
                        {gMeta && (
                          <Tag size="small" color={gMeta.color} type="light">
                            {gMeta.label}
                          </Tag>
                        )}
                      </Space>
                    );
                  },
                },
                {
                  title: 'E2E 截图',
                  width: 90,
                  render: (_, r) =>
                    r.screenshots?.length > 0 ? (
                      <Tag size="small" color="teal" prefixIcon={<IconImage />}>
                        {r.screenshots.length} 张
                      </Tag>
                    ) : (
                      '-'
                    ),
                },
                {
                  title: '耗时',
                  dataIndex: 'duration_ms',
                  width: 85,
                  render: (v) => `${(Number(v || 0) / 1000).toFixed(1)}s`,
                },
                { title: '执行时间', dataIndex: 'started_at', width: 140, render: (v) => formatDateTime(v) },
                {
                  title: '操作',
                  width: 185,
                  render: (_, r) => (
                    <Space spacing={4}>
                      <Button size="small" theme="light" onClick={() => openRunDetail(r.id)}>
                        查看报告
                      </Button>
                      {r.failed_count > 0 && (
                        <Button
                          size="small"
                          type="danger"
                          theme="solid"
                          loading={fixingRunId === r.id}
                          onClick={() => handleFixWithAI(r.id)}
                        >
                          AI 修复
                        </Button>
                      )}
                    </Space>
                  ),
                },
              ]}
            />
          </div>
        </TabPane>
      </Tabs>

      {/* Suite Modal */}
      <Modal
        title={editingSuite ? '编辑测试套件' : '新建测试套件'}
        visible={suiteModalOpen}
        onCancel={() => setSuiteModalOpen(false)}
        onOk={saveSuite}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>套件名称 *</div>
            <Input value={suiteName} onChange={setSuiteName} placeholder="如：核心冒烟回归套件" />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>描述</div>
            <TextArea rows={2} value={suiteDesc} onChange={setSuiteDesc} />
          </div>
          <Space>
            <Switch checked={suiteIsSmoke} onChange={setSuiteIsSmoke} />
            <span>标记为「P0 冒烟回归套件」（环境就绪门禁自动执行）</span>
          </Space>
        </div>
      </Modal>

      {/* Case Modal */}
      <Modal
        title={editingCase ? `编辑用例：${editingCase.name}` : '新建自动化测试用例'}
        visible={caseModalOpen}
        onCancel={() => setCaseModalOpen(false)}
        onOk={saveCase}
        width={680}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>用例名称 *</div>
              <Input value={caseName} onChange={setCaseName} placeholder="如：管理员登录并获取 Token" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>用例类型</div>
              <Select
                style={{ width: '100%' }}
                value={caseType}
                onChange={(v) => {
                  const t = String(v);
                  setCaseType(t);
                  if (!editingCase) setCaseConfig(DEFAULT_CONFIG_BY_TYPE[t] || '{}');
                }}
                optionList={[
                  { value: 'api', label: 'API 接口自动化' },
                  { value: 'unit', label: '单元测试 CLI' },
                  { value: 'e2e', label: 'Playwright E2E' },
                  { value: 'manual', label: '人工验收清单' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>优先级</div>
              <Select
                style={{ width: '100%' }}
                value={casePriority}
                onChange={(v) => setCasePriority(String(v))}
                optionList={[
                  { value: 'P0', label: 'P0 冒烟核心' },
                  { value: 'P1', label: 'P1 标准回归' },
                  { value: 'P2', label: 'P2 边界场景' },
                ]}
              />
            </div>
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr auto', gap: 10, alignItems: 'end' }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>所属套件</div>
              <Select
                style={{ width: '100%' }}
                value={caseSuiteId || undefined}
                onChange={(v) => setCaseSuiteId(Number(v) || 0)}
                optionList={suites.map((s) => ({ value: s.id, label: s.name }))}
              />
            </div>
            <Space style={{ paddingBottom: 6 }}>
              <Switch checked={caseEnabled} onChange={setCaseEnabled} />
              <span style={{ fontSize: 12 }}>启用</span>
            </Space>
          </div>

          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>用例说明</div>
            <Input value={caseDesc} onChange={setCaseDesc} placeholder="简述测试目标与验收点" />
          </div>

          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>
              执行配置 JSON（支持 <code>{'{{base_url}}'}</code>、<code>{'{{token}}'}</code> 及测试资料库变量）
            </div>
            <TextArea
              rows={10}
              value={caseConfig}
              onChange={setCaseConfig}
              style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12 }}
            />
          </div>
        </div>
      </Modal>

      {/* Fixture Modal */}
      <Modal
        title={editingFix ? '编辑测试资料' : '新增测试资料 / 夹具'}
        visible={fixModalOpen}
        onCancel={() => setFixModalOpen(false)}
        onOk={saveFix}
        width={560}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>名称 *</div>
              <Input value={fixName} onChange={setFixName} placeholder="如：管理员测试账号" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>分类</div>
              <Select
                style={{ width: '100%' }}
                value={fixCat}
                onChange={(v) => setFixCat(String(v))}
                optionList={[
                  { value: 'account', label: '测试账号' },
                  { value: 'env', label: '环境变量' },
                  { value: 'dataset', label: '测试数据集' },
                  { value: 'doc', label: '接口契约与资料' },
                ]}
              />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>引用变量 Key（如 admin，JSON 内字段可用 {'{{admin.username}}'} 引用）</div>
            <Input value={fixKey} onChange={setFixKey} placeholder="admin" />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>内容（支持 JSON 对象、纯文本或 Markdown）</div>
            <TextArea rows={5} value={fixContent} onChange={setFixContent} placeholder='{"username": "admin", "password": "admin123"}' />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>备注说明</div>
            <Input value={fixDesc} onChange={setFixDesc} />
          </div>
        </div>
      </Modal>

      {/* AI Generate Modal */}
      <Modal
        title="AI 一键生成结构化自动化测试用例"
        visible={aiModalOpen}
        onCancel={() => setAiModalOpen(false)}
        onOk={handleAIGenerate}
        confirmLoading={aiGenerating}
        width={540}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <Banner
            type="info"
            description="平台大模型将结合项目规范、已有测试账号/夹具与目标需求正文，自动生成可执行的 API 接口断言、单测命令与 Playwright E2E 步骤并直接入库。"
          />
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>关联需求（可选，选定后将针对该需求定向生成用例）</div>
            <Select
              style={{ width: '100%' }}
              showClear
              filter
              placeholder="选择需求（留空则生成项目通用回归用例）"
              value={aiReqId || undefined}
              onChange={(v) => setAiReqId(Number(v) || 0)}
              optionList={reqs.map((r) => ({ value: r.id, label: `#${r.id} ${r.title}` }))}
            />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>写入目标测试套件（留空自动创建新套件）</div>
            <Select
              style={{ width: '100%' }}
              showClear
              placeholder="选择已有套件或自动新建"
              value={aiSuiteId || undefined}
              onChange={(v) => setAiSuiteId(Number(v) || 0)}
              optionList={suites.map((s) => ({ value: s.id, label: s.name }))}
            />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>补充要求（可选）</div>
            <TextArea
              rows={3}
              value={aiExtraPrompt}
              onChange={setAiExtraPrompt}
              placeholder="如：重点覆盖越权访问拦截、错误密码 401 以及监控大屏接口字段校验"
            />
          </div>
        </div>
      </Modal>

      {/* Run Detail SideSheet */}
      <SideSheet
        title={detailRun ? `自动化测试报告 Run #${detailRun.id} · ${detailRun.suite_name}` : '测试报告'}
        visible={!!detailRun}
        onCancel={() => setDetailRun(null)}
        width={780}
      >
        {detailRun && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 8,
                padding: 12,
                borderRadius: 10,
                background: detailRun.status === 'passed' ? 'rgba(16, 185, 129, 0.1)' : 'rgba(239, 68, 68, 0.1)',
                border: '1px solid ' + (detailRun.status === 'passed' ? 'rgba(16, 185, 129, 0.3)' : 'rgba(239, 68, 68, 0.3)'),
              }}
            >
              <div>
                <Space spacing={6} wrap>
                  <Tag color={detailRun.status === 'passed' ? 'green' : 'red'} type="solid">
                    {detailRun.status === 'passed' ? '全部通过' : '存在失败'}
                  </Tag>
                  {detailRun.gate_decision && GATE_DECISION_META[detailRun.gate_decision] && (
                    <Tag color={GATE_DECISION_META[detailRun.gate_decision].color} type="light">
                      {GATE_DECISION_META[detailRun.gate_decision].label}
                    </Tag>
                  )}
                  {(detailRun.new_failed_count || 0) > 0 && (
                    <Tag color="red" type="solid">新增失败 {detailRun.new_failed_count}</Tag>
                  )}
                  {(detailRun.existing_failed_count || 0) > 0 && (
                    <Tag color="grey" type="light">存量失败 {detailRun.existing_failed_count}</Tag>
                  )}
                  <b>{detailRun.summary}</b>
                </Space>
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                  目标地址：{detailRun.base_url || '-'} · 节点：{detailRun.agent_id} · 耗时 {(detailRun.duration_ms / 1000).toFixed(2)}s
                </div>
              </div>
              {detailRun.failed_count > 0 && (
                <Button
                  type="danger"
                  theme="solid"
                  icon={<IconAlertTriangle />}
                  loading={fixingRunId === detailRun.id}
                  onClick={() => handleFixWithAI(detailRun.id)}
                >
                  失败用例一键回传 AI 自动修复
                </Button>
              )}
            </div>

            {detailRun.screenshots && detailRun.screenshots.length > 0 && (
              <Card title={`Playwright E2E 真机截图 (${detailRun.screenshots.length} 张)`} bodyStyle={{ padding: 12 }}>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(190px, 1fr))', gap: 10 }}>
                  {detailRun.screenshots.map((url, idx) => (
                    <div
                      key={idx}
                      onClick={() => setPreviewImg(url)}
                      style={{
                        cursor: 'pointer',
                        border: '1px solid var(--app-border)',
                        borderRadius: 8,
                        overflow: 'hidden',
                        background: 'var(--app-subtle-bg)',
                      }}
                    >
                      <img
                        src={url}
                        alt={`E2E 截图 ${idx + 1}`}
                        style={{ width: '100%', height: 120, objectFit: 'cover', display: 'block' }}
                      />
                      <div style={{ padding: '4px 8px', fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                        截图 #{idx + 1}（点击放大）
                      </div>
                    </div>
                  ))}
                </div>
              </Card>
            )}

            <Space wrap spacing={6}>
              {[
                { key: 'all' as const, label: `全部 (${detailItems.length})` },
                { key: 'new' as const, label: `新增失败 (${detailItems.filter((x) => x.status === 'failed' && x.failure_kind !== 'existing').length})` },
                { key: 'existing' as const, label: `存量失败 (${detailItems.filter((x) => x.status === 'failed' && x.failure_kind === 'existing').length})` },
                { key: 'passed' as const, label: `通过 (${detailItems.filter((x) => x.status === 'passed').length})` },
              ].map((f) => (
                <Button
                  key={f.key}
                  size="small"
                  theme={detailFilter === f.key ? 'solid' : 'light'}
                  type={f.key === 'new' && detailFilter === f.key ? 'danger' : 'primary'}
                  onClick={() => setDetailFilter(f.key)}
                >
                  {f.label}
                </Button>
              ))}
            </Space>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {detailItems
                .filter((it) => {
                  if (detailFilter === 'new') return it.status === 'failed' && it.failure_kind !== 'existing';
                  if (detailFilter === 'existing') return it.status === 'failed' && it.failure_kind === 'existing';
                  if (detailFilter === 'passed') return it.status === 'passed';
                  return true;
                })
                .map((it) => {
                let parsedList: { type?: string; target?: string; expected?: string; actual?: string; passed?: boolean; action?: string; name?: string; detail?: string }[] = [];
                try {
                  if (it.assertions_json) parsedList = JSON.parse(it.assertions_json);
                } catch {
                  // ignore
                }
                return (
                  <Card key={it.id} bodyStyle={{ padding: 12 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6, flexWrap: 'wrap', gap: 6 }}>
                      <Space spacing={6}>
                        <Tag
                          size="small"
                          color={it.status === 'passed' ? 'green' : it.status === 'failed' ? 'red' : 'grey'}
                          type="solid"
                        >
                          {it.status === 'passed' ? '通过' : it.status === 'failed' ? '失败' : '跳过'}
                        </Tag>
                        {it.status === 'failed' && (
                          <Tag size="small" color={it.failure_kind === 'existing' ? 'grey' : 'red'} type="light">
                            {it.failure_kind === 'existing' ? '存量失败' : '新增失败'}
                          </Tag>
                        )}
                        <Tag size="small" color={CASE_TYPE_META[it.case_type]?.color || 'grey'} type="light">
                          {CASE_TYPE_META[it.case_type]?.label || it.case_type}
                        </Tag>
                        <b>{it.case_name}</b>
                      </Space>
                      <Space spacing={6}>
                        {it.status === 'failed' && it.case_id > 0 && (
                          <Button
                            size="small"
                            theme="light"
                            type="warning"
                            icon={<IconBolt />}
                            onClick={() => handleCalibrateItem(it.id)}
                          >
                            AI 校准用例
                          </Button>
                        )}
                        <Typography.Text type="tertiary" size="small">
                          {it.status_code > 0 ? `HTTP ${it.status_code} · ` : ''}
                          {it.duration_ms}ms
                        </Typography.Text>
                      </Space>
                    </div>
                    {it.request_info && (
                      <div style={{ fontSize: 12, fontFamily: 'monospace', color: 'var(--semi-color-text-2)', marginBottom: 6 }}>
                        {it.request_info}
                      </div>
                    )}
                    {it.error_msg && <Banner type="danger" description={it.error_msg} style={{ marginBottom: 6 }} />}

                    {Array.isArray(parsedList) && parsedList.length > 0 && (
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 4, marginBottom: 6 }}>
                        {parsedList.map((a, idx) => (
                          <div key={idx} style={{ fontSize: 12, display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                            <IconTickCircle
                              style={{ color: a.passed ? 'var(--semi-color-success)' : 'var(--semi-color-danger)' }}
                            />
                            {a.action ? (
                              <span>
                                [{a.action}] {a.name} {a.detail ? `· ${a.detail}` : ''}
                              </span>
                            ) : (
                              <span>
                                {a.type} {a.target || ''} 期望=<code>{a.expected}</code> 实际=<code>{a.actual}</code>
                              </span>
                            )}
                          </div>
                        ))}
                      </div>
                    )}

                    {(it.response_snippet || it.output_log) && (
                      <Collapse>
                        <Collapse.Panel header="查看响应 / 执行日志" itemKey="log">
                          <pre style={{ margin: 0, fontSize: 11, maxHeight: 220, overflow: 'auto', whiteSpace: 'pre-wrap' }}>
                            {it.output_log || it.response_snippet}
                          </pre>
                        </Collapse.Panel>
                      </Collapse>
                    )}
                  </Card>
                );
              })}
            </div>
          </div>
        )}
      </SideSheet>

      <Modal title="E2E 验收截图预览" visible={!!previewImg} onCancel={() => setPreviewImg('')} footer={null} width={960}>
        {previewImg && <img src={previewImg} alt="E2E Screenshot" style={{ width: '100%', borderRadius: 8 }} />}
      </Modal>
    </div>
  );
};
