import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Checkbox,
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
  Tabs,
  Tag,
  TextArea,
  Timeline,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconApps,
  IconBolt,
  IconCopy,
  IconDelete,
  IconDownload,
  IconEdit,
  IconHistory,
  IconPlus,
  IconRefresh,
  IconSave,
  IconSend,
  IconTickCircle,
  IconUpload,
} from '@douyinfe/semi-icons';
import {
  api,
  AsyncJob,
  DecomposedReqItem,
  DecomposeResult,
  DeploymentRecord,
  notifyJobStarted,
  ProjectDoc,
  ProjectDocRevision,
  ProjectEnvironment,
  ProjectEpic,
  ProjectItem,
} from '../api/client';
import { formatDateTime, REQ_STATUS_META } from '../constants/requirement';
import { RequirementDetailDrawer } from '../components/RequirementDetailDrawer';
import { MarkdownView } from '../components/MarkdownView';
import { ImportDecomposeWizardModal } from '../components/ImportDecomposeWizardModal';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';
import { copyToClipboard } from '../utils/clipboard';
import { v1Api } from '../api/v1';

const STANDARD_DOC_TYPES = ['overview', 'business_flow', 'modules', 'architecture', 'roadmap', 'ai_memory'] as const;

const DOC_TYPE_LABELS: Record<string, string> = {
  overview: '产品愿景与用户角色',
  business_flow: '核心业务流程与规则',
  modules: '功能模块蓝图',
  architecture: '数据模型与接口约定',
  roadmap: '非功能要求与版本路线图',
  ai_memory: 'AI 架构记忆与踩坑指南',
};

const isStandardDocType = (t?: string) => !!t && (STANDARD_DOC_TYPES as readonly string[]).includes(t);

const EPIC_STATUS_META: Record<string, { label: string; color: 'blue' | 'cyan' | 'green' | 'grey' }> = {
  planning: { label: '规划中', color: 'blue' },
  in_progress: { label: '进行中', color: 'cyan' },
  active: { label: '进行中', color: 'cyan' },
  completed: { label: '已完成', color: 'green' },
  done: { label: '已完成', color: 'green' },
  archived: { label: '已归档', color: 'grey' },
};

const normalizeEpicStatus = (s?: string) => {
  if (s === 'active') return 'in_progress';
  if (s === 'done') return 'completed';
  return s || 'planning';
};

interface PlanningPageProps {
  embeddedProjectId?: number;
}

export const PlanningPage: React.FC<PlanningPageProps> = ({ embeddedProjectId }) => {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { selectedProjectId, setSelectedProjectId } = useUIStore();
  const { hasPerm } = useAuthStore();
  const canManage = hasPerm('planning:manage');

  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [projectId, setProjectId] = useState<number>(embeddedProjectId || 0);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [activeTab, setActiveTab] = useState('prd');
  const [loading, setLoading] = useState(false);

  // Docs state
  const [docs, setDocs] = useState<ProjectDoc[]>([]);
  const [activeDocId, setActiveDocId] = useState<number>(0);
  const [editContent, setEditContent] = useState('');
  const [editPinned, setEditPinned] = useState(true);
  const [changeNote, setChangeNote] = useState('');
  const [previewMode, setPreviewMode] = useState(true);
  const [savingDoc, setSavingDoc] = useState(false);
  const [bootstrapping, setBootstrapping] = useState(false);

  // Import Document (.md / .docx / .doc / .txt) modal
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importMode, setImportMode] = useState<'merge' | 'overwrite'>('merge');
  const [importing, setImporting] = useState(false);

  // Revisions drawer
  const [revOpen, setRevOpen] = useState(false);
  const [revisions, setRevisions] = useState<ProjectDocRevision[]>([]);

  // Epics state
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [unassigned, setUnassigned] = useState<NonNullable<ProjectEpic['requirements']>>([]);
  const [detailReqId, setDetailReqId] = useState<number | null>(null);

  // Epic create/edit modal
  const [epicModalOpen, setEpicModalOpen] = useState(false);
  const [editingEpic, setEditingEpic] = useState<ProjectEpic | null>(null);
  const [epTitle, setEpTitle] = useState('');
  const [epVersion, setEpVersion] = useState('V1.0');
  const [epGoal, setEpGoal] = useState('');

  // M9: Epic Release Note & One-Click Deploy modal
  const [releaseOpen, setReleaseOpen] = useState(false);
  const [releaseLoading, setReleaseLoading] = useState(false);
  const [releaseEpic, setReleaseEpic] = useState<ProjectEpic | null>(null);
  const [releaseVer, setReleaseVer] = useState('');
  const [releaseMD, setReleaseMD] = useState('');
  const [releasePreview, setReleasePreview] = useState(true);
  const [releaseStats, setReleaseStats] = useState<any>(null);
  const [releaseEnvs, setReleaseEnvs] = useState<ProjectEnvironment[]>([]);
  const [releaseDeploys, setReleaseDeploys] = useState<DeploymentRecord[]>([]);
  const [releaseEnvId, setReleaseEnvId] = useState<number>(0);
  const [releaseSaveDoc, setReleaseSaveDoc] = useState(true);
  const [releaseMarkDone, setReleaseMarkDone] = useState(false);
  const [polishing, setPolishing] = useState(false);
  const [publishing, setPublishing] = useState(false);
  const [epStatus, setEpStatus] = useState('planning');
  const [epPriority, setEpPriority] = useState('P1');
  const [epTargetDate, setEpTargetDate] = useState('');

  // AI Decompose modal
  const [decOpen, setDecOpen] = useState(false);
  const [decDocId, setDecDocId] = useState<number>(0);
  const [decEpicId, setDecEpicId] = useState<number>(0);
  const [decPrompt, setDecPrompt] = useState('');
  const [decLoading, setDecLoading] = useState(false);
  const [decResult, setDecResult] = useState<DecomposeResult | null>(null);
  const [decSelectedIdx, setDecSelectedIdx] = useState<number[]>([]);
  const [decItems, setDecItems] = useState<DecomposedReqItem[]>([]);
  const [decCreateEpic, setDecCreateEpic] = useState(false);
  const [decEpicTitle, setDecEpicTitle] = useState('');
  const [decEpicVer, setDecEpicVer] = useState('');
  const [decEpicGoal, setDecEpicGoal] = useState('');
  const [decSubmitNow, setDecSubmitNow] = useState(true);
  const [decCommitting, setDecCommitting] = useState(false);
  const [decEditingIdx, setDecEditingIdx] = useState<number | null>(null);

  // Sync from Req modal
  const [syncOpen, setSyncOpen] = useState(false);
  const [syncReqId, setSyncReqId] = useState<number>(0);
  const [syncing, setSyncing] = useState(false);

  // Background async jobs for this project
  const [projJobs, setProjJobs] = useState<AsyncJob[]>([]);
  const [activeDecJobId, setActiveDecJobId] = useState<number | null>(null);
  const [activeDecJob, setActiveDecJob] = useState<AsyncJob<DecomposeResult> | null>(null);
  const [loadedDecomposeJobId, setLoadedDecomposeJobId] = useState<number | null>(null);

  useEffect(() => {
    if (embeddedProjectId) {
      setProjectId(embeddedProjectId);
      api.myProjects().then((ps) => setProjects(ps)).catch(() => {});
      return;
    }
    const qPid = Number(searchParams.get('project_id') || 0);
    api.myProjects().then((ps) => {
      setProjects(ps);
      if (ps.length > 0) {
        const init =
          (qPid && ps.some((p) => p.id === qPid) && qPid) ||
          (selectedProjectId && ps.some((p) => p.id === selectedProjectId) && selectedProjectId) ||
          ps[0].id;
        setProjectId(init);
        setSelectedProjectId(init);
      }
    });
  }, [embeddedProjectId, searchParams, selectedProjectId, setSelectedProjectId]);

  const selectDoc = useCallback((d: ProjectDoc | null) => {
    if (!d) {
      setActiveDocId(0);
      setEditContent('');
      setEditPinned(true);
      return;
    }
    setActiveDocId(d.id);
    setEditContent(d.content_md);
    setEditPinned(d.pinned_to_ai);
    setChangeNote('');
  }, []);

  const loadAll = useCallback(async (preferDocId?: number) => {
    if (!projectId) return;
    setLoading(true);
    try {
      const [dRes, eRes] = await Promise.all([api.planListDocs(projectId), api.planListEpics(projectId)]);
      const rawList = dRes.items || [];
      // Strictly keep 1 chapter per standard PRD type in canonical order
      const seenType = new Set<string>();
      const stdList: ProjectDoc[] = [];
      for (const t of STANDARD_DOC_TYPES) {
        const hit = rawList.find((x) => x.doc_type === t);
        if (hit && !seenType.has(t)) {
          seenType.add(t);
          stdList.push(hit);
        }
      }
      setDocs(stdList);
      setEpics(eRes.items || []);
      setUnassigned(eRes.unassigned_requirements || []);
      const targetId = preferDocId !== undefined ? preferDocId : activeDocId;
      const cur = stdList.find((x) => x.id === targetId) || stdList[0] || null;
      selectDoc(cur);
    } finally {
      setLoading(false);
    }
  }, [projectId, activeDocId, selectDoc]);

  const applyDecomposeResult = useCallback((res: DecomposeResult) => {
    setDecResult(res);
    setDecItems(res.requirements || []);
    setDecSelectedIdx((res.requirements || []).map((r) => r.index));
    if (res.doc_id) setDecDocId(res.doc_id);
    if (res.epic_id) {
      setDecEpicId(res.epic_id);
      setDecCreateEpic(false);
    } else if (res.suggested_epic) {
      setDecCreateEpic(true);
      setDecEpicTitle(res.suggested_epic.title || '');
      setDecEpicVer(res.suggested_epic.version_tag || 'V1.2');
      setDecEpicGoal(res.suggested_epic.goal_md || '');
    }
  }, []);

  const openDecomposeFromJob = useCallback(
    async (jobId: number) => {
      const full = await api.getJob<DecomposeResult>(jobId, false);
      if (full.status === 'succeeded' && full.result) {
        setActiveDecJobId(null);
        setActiveDecJob(null);
        setLoadedDecomposeJobId(full.id);
        applyDecomposeResult(full.result);
        setDecOpen(true);
      } else if (full.status === 'running') {
        setDecResult(null);
        setActiveDecJobId(full.id);
        setActiveDecJob(full);
        setDecOpen(true);
      } else if (full.status === 'failed') {
        Toast.error(full.error_msg || 'AI 拆解任务执行失败');
      }
    },
    [applyDecomposeResult]
  );

  const loadProjectJobs = useCallback(async () => {
    if (!projectId) return;
    try {
      const res = await api.listJobs(
        { project_id: projectId, kind: 'ai_decompose,ai_bootstrap_prd,prd_sync,prd_import_doc,qa_run', limit: 8 },
        true
      );
      setProjJobs(res.items || []);
    } catch {
      // ignore
    }
  }, [projectId]);

  useEffect(() => {
    loadAll();
    loadProjectJobs();
  }, [projectId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Auto-open completed/running decompose job when jumped from top-bar indicator (?job_id=...)
  useEffect(() => {
    const qJob = Number(searchParams.get('job_id') || 0);
    if (qJob > 0 && projectId > 0) {
      openDecomposeFromJob(qJob);
      const next = new URLSearchParams(searchParams);
      next.delete('job_id');
      setSearchParams(next, { replace: true });
    }
  }, [searchParams, projectId, openDecomposeFromJob, setSearchParams]);

  // Poll project jobs while any job is running
  const hasRunningJob = projJobs.some((j) => j.status === 'running') || !!activeDecJobId;
  useEffect(() => {
    if (!projectId || !hasRunningJob) return;
    const t = window.setInterval(async () => {
      loadProjectJobs();
      if (activeDecJobId) {
        try {
          const j = await api.getJob<DecomposeResult>(activeDecJobId, true);
          setActiveDecJob(j);
          if (j.status === 'succeeded' && j.result) {
            setActiveDecJobId(null);
            setLoadedDecomposeJobId(j.id);
            applyDecomposeResult(j.result);
            Toast.success(`AI 后台拆解完成，共 ${j.result.requirements?.length || 0} 条带依赖子需求，请审核入库！`);
          } else if (j.status === 'failed') {
            setActiveDecJobId(null);
            Toast.error(`AI 拆解失败：${j.error_msg || '请重试'}`);
          }
        } catch {
          // ignore
        }
      }
    }, 2500);
    return () => window.clearInterval(t);
  }, [projectId, hasRunningJob, activeDecJobId, loadProjectJobs, applyDecomposeResult]);

  // Auto-refresh docs/epics when background jobs finish (triggered globally)
  useEffect(() => {
    const onFinished = (e: Event) => {
      const job = (e as CustomEvent<AsyncJob>).detail;
      if (!job || job.project_id !== projectId) return;
      loadProjectJobs();
      if (job.kind === 'ai_bootstrap_prd' || job.kind === 'prd_sync' || job.kind === 'prd_import_doc') {
        loadAll();
      }
      if (job.kind === 'ai_decompose' && activeDecJobId === job.id) {
        openDecomposeFromJob(job.id);
      }
    };
    window.addEventListener('aidev:job-finished', onFinished);
    return () => window.removeEventListener('aidev:job-finished', onFinished);
  }, [projectId, activeDecJobId, loadAll, loadProjectJobs, openDecomposeFromJob]);

  const activeDoc = docs.find((d) => d.id === activeDocId) || null;
  const allProjectReqs = [
    ...epics.flatMap((e) => e.requirements || []),
    ...unassigned,
  ];

  const handleSaveDoc = async () => {
    if (!activeDoc) return;
    setSavingDoc(true);
    try {
      const updated = await api.planUpdateDoc(projectId, activeDoc.id, {
        content_md: editContent,
        pinned_to_ai: editPinned,
        change_note: changeNote.trim() || '补充/更新全景文档正文',
      });
      Toast.success(`已保存「${updated.title}」(v${updated.version})`);
      setChangeNote('');
      await loadAll();
    } finally {
      setSavingDoc(false);
    }
  };

  const handleImportDoc = async () => {
    if (!projectId) {
      Toast.warning('请先选择项目');
      return;
    }
    if (!importFile) {
      Toast.warning('请选择要导入的 .md、.docx 或 .doc 文档');
      return;
    }
    setImporting(true);
    try {
      const res = await api.planImportDoc(projectId, importFile, importMode);
      notifyJobStarted(res.job);
      Toast.success(`已读取「${importFile.name}」（${res.extracted_chars || 0} 字），后台正在自动解析并归类补充至 5 大标准章节`);
      setImportOpen(false);
      setImportFile(null);
      loadProjectJobs();
    } finally {
      setImporting(false);
    }
  };

  const handleTogglePinned = async (checked: boolean) => {
    setEditPinned(checked);
    if (!activeDoc || !projectId) return;
    try {
      await api.planUpdateDoc(projectId, activeDoc.id, { pinned_to_ai: checked });
      setDocs((prev) => prev.map((d) => (d.id === activeDoc.id ? { ...d, pinned_to_ai: checked } : d)));
      Toast.success(checked ? '已开启：该章节自动注入 AI 上下文' : '已关闭：该章节不再自动注入 AI 上下文');
    } catch {
      setEditPinned(!checked);
    }
  };

  const handleInitTemplate = async () => {
    if (!projectId) {
      Toast.warning('请先选择或加入一个项目');
      return;
    }
    setLoading(true);
    try {
      await api.planInitTemplate(projectId);
      Toast.success('已初始化 5 章节标准全景 PRD 与初始史诗');
      await loadAll();
    } finally {
      setLoading(false);
    }
  };

  const handleAIBootstrap = async () => {
    if (!projectId) {
      Toast.warning('请先选择或加入一个项目');
      return;
    }
    setBootstrapping(true);
    try {
      const res = await api.planAIBootstrapPRD(projectId);
      notifyJobStarted(res.job);
      Toast.success('已启动后台 AI 逆向生成全景 PRD，完成后将自动刷新文档（可自由切换页面）');
      loadProjectJobs();
    } finally {
      setBootstrapping(false);
    }
  };

  const openRevisions = async () => {
    if (!activeDoc) return;
    const res = await api.planListDocRevisions(projectId, activeDoc.id);
    setRevisions(res.items || []);
    setRevOpen(true);
  };

  const openCreateEpic = () => {
    if (!projectId) {
      Toast.warning('请先选择或加入一个项目');
      return;
    }
    setEditingEpic(null);
    setEpTitle('');
    setEpVersion(`V1.${epics.length}`);
    setEpGoal('');
    setEpStatus('planning');
    setEpPriority('P1');
    setEpTargetDate('');
    setEpicModalOpen(true);
  };

  const openEditEpic = (ep: ProjectEpic) => {
    setEditingEpic(ep);
    setEpTitle(ep.title);
    setEpVersion(ep.version_tag || '');
    setEpGoal(ep.goal_md || '');
    setEpStatus(normalizeEpicStatus(ep.status));
    setEpPriority(ep.priority || 'P1');
    setEpTargetDate(ep.target_date || '');
    setEpicModalOpen(true);
  };

  const handleSaveEpic = async () => {
    if (!epTitle.trim()) {
      Toast.warning('请填写史诗/里程碑名称');
      return;
    }
    const payload = {
      title: epTitle.trim(),
      version_tag: epVersion.trim(),
      goal_md: epGoal.trim(),
      status: epStatus,
      priority: epPriority,
      target_date: epTargetDate.trim(),
    };
    if (editingEpic) {
      await api.planUpdateEpic(projectId, editingEpic.id, payload);
      Toast.success('史诗规划已更新');
    } else {
      await api.planCreateEpic(projectId, payload);
      Toast.success('史诗规划已创建');
    }
    setEpicModalOpen(false);
    loadAll();
  };

  const openDecomposeModal = (opts?: { docId?: number; epicId?: number }) => {
    if (!projectId) {
      Toast.warning('请先选择或加入一个项目');
      return;
    }
    setDecDocId(opts?.docId || 0);
    setDecEpicId(opts?.epicId || 0);
    setDecPrompt('');
    setDecResult(null);
    setActiveDecJobId(null);
    setActiveDecJob(null);
    setLoadedDecomposeJobId(null);
    setDecItems([]);
    setDecSelectedIdx([]);
    setDecCreateEpic(!opts?.epicId);
    setDecSubmitNow(true);
    setDecOpen(true);
  };

  const runAIDecompose = async () => {
    setDecLoading(true);
    try {
      const res = await api.planAIDecompose(projectId, {
        doc_id: decDocId || undefined,
        epic_id: decEpicId || undefined,
        extra_prompt: decPrompt.trim() || undefined,
      });
      notifyJobStarted(res.job);
      setActiveDecJobId(res.job.id);
      setActiveDecJob(res.job);
      loadProjectJobs();
      Toast.info('已转入后台异步拆解（不会超时），可留在弹窗等待或随时关闭先处理其他工作');
    } finally {
      setDecLoading(false);
    }
  };

  const commitDecomposed = async () => {
    const chosen = decItems.filter((it) => decSelectedIdx.includes(it.index));
    if (chosen.length === 0) {
      Toast.warning('请至少勾选一条子需求');
      return;
    }
    setDecCommitting(true);
    try {
      const res = await api.planBatchCommit(projectId, {
        epic_id: decCreateEpic ? 0 : decEpicId,
        create_epic: decCreateEpic,
        epic_title: decEpicTitle.trim(),
        epic_version_tag: decEpicVer.trim(),
        epic_goal_md: decEpicGoal.trim(),
        doc_id: decDocId,
        submit_immediately: decSubmitNow,
        items: chosen,
      });
      Toast.success(`成功入库 ${res.count} 条子需求，自动建立 ${res.prereq_links} 条前置依赖链！`);
      if (loadedDecomposeJobId) {
        api.deleteJob(loadedDecomposeJobId).catch(() => {});
        setLoadedDecomposeJobId(null);
      }
      setDecOpen(false);
      setActiveTab('epics');
      loadAll();
      loadProjectJobs();
    } finally {
      setDecCommitting(false);
    }
  };

  const assignReqToEpic = async (reqId: number, epicId: number) => {
    await api.planAssignEpicReqs(projectId, epicId, [reqId]);
    Toast.success(`已将需求 #${reqId} 归属到史诗`);
    loadAll();
  };

  const openReleaseModal = async (ep: ProjectEpic) => {
    setReleaseEpic(ep);
    setReleaseOpen(true);
    setReleaseLoading(true);
    setReleasePreview(true);
    setReleaseEnvId(0);
    setReleaseSaveDoc(true);
    setReleaseMarkDone(normalizeEpicStatus(ep.status) !== 'completed');
    try {
      const data = await api.planGetEpicReleaseNote(projectId, ep.id);
      setReleaseVer(data.version_tag || ep.version_tag || '');
      setReleaseMD(data.markdown || '');
      setReleaseStats(data.stats || null);
      setReleaseEnvs(data.environments || []);
      setReleaseDeploys(data.recent_deployments || []);
    } finally {
      setReleaseLoading(false);
    }
  };

  const handleAIPolishReleaseNote = async () => {
    if (!releaseEpic || !projectId) return;
    setPolishing(true);
    try {
      const ack = await api.planAIPolishReleaseNote(projectId, releaseEpic.id, { draft_md: releaseMD });
      notifyJobStarted(ack.job);
      loadProjectJobs();
      Toast.info('AI 润色任务已在后台启动，完成后将自动回填正文');
      const jobId = ack.job?.id;
      if (jobId) {
        for (let i = 0; i < 60; i++) {
          await new Promise((r) => setTimeout(r, 2500));
          const j = await api.getJob<{ markdown?: string }>(jobId, true);
          if (j.status === 'succeeded') {
            if (j.result?.markdown) {
              setReleaseMD(j.result.markdown);
              Toast.success('AI 已完成 Release Note 润色并回填');
            }
            break;
          }
          if (j.status === 'failed') {
            Toast.error('AI 润色失败：' + (j.error_msg || '未知错误'));
            break;
          }
        }
      }
    } finally {
      setPolishing(false);
    }
  };

  const handleDownloadReleaseMD = () => {
    const blob = new Blob([releaseMD], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `release-note-${releaseVer || releaseEpic?.id || 'epic'}.md`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handlePublishRelease = async () => {
    if (!releaseEpic || !projectId) return;
    setPublishing(true);
    try {
      const res = await api.planPublishEpicRelease(projectId, releaseEpic.id, {
        version_tag: releaseVer.trim(),
        release_note_md: releaseMD,
        save_to_doc: releaseSaveDoc,
        mark_epic_completed: releaseMarkDone,
        env_id: releaseEnvId || 0,
      });
      if (res.deploy_error) {
        Toast.warning(`发布说明已处理，但环境部署返回异常：${res.deploy_error}`);
      } else if (res.deployment) {
        Toast.success(`已触发环境「${res.deployment.env_name}」部署并归档发布说明`);
      } else {
        Toast.success('版本发布说明已归档');
      }
      await loadAll();
      const refreshed = await api.planGetEpicReleaseNote(projectId, releaseEpic.id);
      setReleaseDeploys(refreshed.recent_deployments || []);
    } finally {
      setPublishing(false);
    }
  };

  return (
    <div>
      {/* Top Toolbar: Clean project selector & refresh only; tab actions stay inside each tab */}
      {!embeddedProjectId && (
        <div className="page-toolbar">
          <Space wrap spacing={10}>
            <Typography.Title heading={4} style={{ margin: 0 }}>
              全景需求规划
            </Typography.Title>
            <Select
              style={{ width: 210 }}
              value={projectId || undefined}
              placeholder="选择项目"
              onChange={(v) => {
                const id = Number(v);
                setProjectId(id);
                setSelectedProjectId(id);
                setActiveDocId(0);
              }}
              optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
            />
            <Tag size="small" color="blue" type="light">
              {docs.length}/5 标准章节 · {epics.length} 个史诗
            </Tag>
          </Space>
          <Space wrap spacing={8}>
            {canManage && projectId > 0 && (
              <Button
                theme="solid"
                type="primary"
                icon={<IconBolt />}
                onClick={() => setWizardOpen(true)}
              >
                导入并拆解向导
              </Button>
            )}
            {canManage && projectId > 0 && (
              <Button
                onClick={async () => {
                  try {
                    const res = await v1Api.syncProjectMemory(projectId);
                    Toast.success(`已刷新「${res.title}」(v${res.version}，共 ${res.length} 字)，已自动钉选注入后续 AI 工作流`);
                    loadAll(res.doc_id);
                  } catch {
                    // handled
                  }
                }}
              >
                刷新 AI 架构记忆
              </Button>
            )}
            <Button icon={<IconRefresh />} onClick={() => { loadAll(); loadProjectJobs(); }} loading={loading} disabled={!projectId}>
              刷新
            </Button>
          </Space>
        </div>
      )}

      {/* Compact Workflow Guide Strip */}
      {!embeddedProjectId && (
        <div
          style={{
            marginBottom: 12,
            padding: '8px 12px',
            borderRadius: 8,
            background: 'var(--app-subtle-bg)',
            border: '1px solid var(--app-border)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 8,
            fontSize: 12.5,
            color: 'var(--semi-color-text-2)',
          }}
        >
          <span>
            <b style={{ color: 'var(--semi-color-text-0)' }}>流转定位：</b>
            智能会话探讨沉淀 → 本页维护「全景 PRD 章节」与「史诗里程碑」→ 拆解子需求进入「需求看板」研发 → 质量测试中心回归验收 → 归档版本发布说明
          </span>
          <Space spacing={6}>
            <Button size="small" theme="borderless" onClick={() => navigate('/smart-chat')}>
              去智能会话
            </Button>
            <Button size="small" theme="borderless" onClick={() => navigate(`/?project_id=${projectId}`)}>
              去需求看板
            </Button>
            <Button size="small" theme="borderless" onClick={() => navigate(`/qa?project_id=${projectId}`)}>
              去测试中心
            </Button>
          </Space>
        </div>
      )}

      {/* Live Project Background Jobs Strip */}
      {(() => {
        const runningJobs = projJobs.filter((j) => j.status === 'running');
        const readyDecompose = projJobs.find((j) => j.kind === 'ai_decompose' && j.status === 'succeeded');
        if (runningJobs.length === 0 && !readyDecompose) return null;
        return (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 12 }}>
            {runningJobs.map((j) => (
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
                  后台持久运行中（可安全切换页面或刷新）
                </Typography.Text>
              </div>
            ))}
            {readyDecompose && (
              <div
                style={{
                  padding: '9px 14px',
                  borderRadius: 8,
                  background: 'rgba(16, 185, 129, 0.1)',
                  border: '1px solid rgba(16, 185, 129, 0.35)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 12,
                  flexWrap: 'wrap',
                }}
              >
                <Space spacing={8}>
                  <Tag color="green" type="solid" size="small">拆解就绪</Tag>
                  <b>{readyDecompose.title}</b>
                  <Typography.Text type="tertiary" size="small">
                    完成于 {formatDateTime(readyDecompose.finished_at || readyDecompose.updated_at)}
                  </Typography.Text>
                </Space>
                <Space spacing={6}>
                  <Button size="small" theme="solid" icon={<IconTickCircle />} onClick={() => openDecomposeFromJob(readyDecompose.id)}>
                    查看拆解结果并入库
                  </Button>
                  <Button
                    size="small"
                    theme="borderless"
                    onClick={async () => {
                      await api.deleteJob(readyDecompose.id);
                      loadProjectJobs();
                    }}
                  >
                    忽略
                  </Button>
                </Space>
              </div>
            )}
          </div>
        );
      })()}

      <Tabs type="line" activeKey={activeTab} onChange={setActiveTab}>
        {/* Tab 1: Panorama PRD Docs (5 Standard Types, 1 per type, locked title/type) */}
        <TabPane tab={`全景需求文档 PRD (${docs.length}/5)`} itemKey="prd">
          {docs.length === 0 ? (
            <Card style={{ marginTop: 12, textAlign: 'center', padding: 36 }}>
              <Empty description="该项目尚未初始化 5 大标准全景 PRD 章节，可一键初始化标准结构、直接导入 Word/Markdown 文档解析填充，或让 AI 基于已有需求反推生成" />
              {canManage && (
                <Space style={{ marginTop: 16 }} wrap>
                  <Button theme="solid" onClick={handleInitTemplate}>
                    初始化 5 大标准 PRD 章节
                  </Button>
                  <Button theme="light" type="primary" icon={<IconUpload />} onClick={() => setImportOpen(true)}>
                    导入文档 (.md / .docx / .doc)
                  </Button>
                  <Button theme="light" icon={<IconBolt />} loading={bootstrapping} onClick={handleAIBootstrap}>
                    AI 反推填充
                  </Button>
                </Space>
              )}
            </Card>
          ) : (
            <div style={{ display: 'grid', gridTemplateColumns: '270px 1fr', gap: 14, paddingTop: 12 }}>
              {/* Left Standard 5-Chapter Directory */}
              <Card
                title="全景文档目录 (5 类标准)"
                headerExtraContent={
                  canManage ? (
                    <Button
                      size="small"
                      theme="light"
                      type="primary"
                      icon={<IconUpload />}
                      onClick={() => setImportOpen(true)}
                    >
                      导入文档
                    </Button>
                  ) : null
                }
                bodyStyle={{ padding: 10 }}
              >
                <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                  {docs.map((d) => {
                    const active = d.id === activeDocId;
                    const typeLabel = DOC_TYPE_LABELS[d.doc_type] || d.doc_type;
                    return (
                      <div
                        key={d.id}
                        onClick={() => selectDoc(d)}
                        style={{
                          padding: '10px 11px',
                          borderRadius: 9,
                          cursor: 'pointer',
                          border: '1px solid ' + (active ? 'var(--app-primary)' : 'var(--app-border)'),
                          background: active ? 'var(--app-primary-soft)' : 'var(--app-surface-bg)',
                          display: 'flex',
                          flexDirection: 'column',
                          gap: 5,
                        }}
                      >
                        <div style={{ fontWeight: 600, fontSize: 13 }}>{d.title}</div>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                          <Space spacing={4} wrap>
                            <Tag size="small" color="blue" type="light">{typeLabel}</Tag>
                            <Tag size="small" type="light">v{d.version}</Tag>
                            {d.pinned_to_ai && <Tag size="small" color="teal">注入AI</Tag>}
                          </Space>
                        </div>
                      </div>
                    );
                  })}
                </div>
                {canManage && (
                  <div style={{ marginTop: 12, paddingTop: 10, borderTop: '1px solid var(--app-border)', display: 'flex', flexDirection: 'column', gap: 6 }}>
                    {docs.length < STANDARD_DOC_TYPES.length && (
                      <Button block size="small" theme="light" onClick={handleInitTemplate}>
                        补齐缺失标准章节 ({docs.length}/5)
                      </Button>
                    )}
                    <Button block size="small" theme="borderless" icon={<IconBolt />} loading={bootstrapping} onClick={handleAIBootstrap}>
                      AI 反推已有需求补充 PRD
                    </Button>
                    <Typography.Text type="tertiary" size="small" style={{ fontSize: 11.5, lineHeight: 1.5 }}>
                      5 类标准章节各唯一对应 1 篇，名称与类型已锁定；支持直接编辑正文或导入 .md / .docx / .doc 自动解析归类补充。
                    </Typography.Text>
                  </div>
                )}
              </Card>

              {/* Right Editor / Preview */}
              {activeDoc && (
                <Card bodyStyle={{ padding: 16 }}>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                      <Space wrap spacing={8}>
                        <Typography.Title heading={5} style={{ margin: 0 }}>
                          {activeDoc.title}
                        </Typography.Title>
                        <Tag color="blue" type="light">
                          {DOC_TYPE_LABELS[activeDoc.doc_type] || activeDoc.doc_type}
                        </Tag>
                        {isStandardDocType(activeDoc.doc_type) && (
                          <Tag size="small" color="grey" type="ghost">
                            标准章节（名称/类型锁定）
                          </Tag>
                        )}
                        <Space spacing={5}>
                          <Switch size="small" checked={editPinned} onChange={handleTogglePinned} />
                          <Typography.Text size="small" type="secondary">自动注入 AI 上下文</Typography.Text>
                        </Space>
                      </Space>
                      <Space wrap spacing={6}>
                        {canManage && (
                          <Button
                            size="small"
                            theme={previewMode ? 'light' : 'solid'}
                            type="primary"
                            onClick={() => setPreviewMode(!previewMode)}
                          >
                            {previewMode ? '编辑正文' : '完成预览'}
                          </Button>
                        )}
                        <Button size="small" theme="light" icon={<IconHistory />} onClick={openRevisions}>
                          修订历史 (v{activeDoc.version})
                        </Button>
                        {canManage && (
                          <>
                            <Button
                              size="small"
                              theme="light"
                              icon={<IconRefresh />}
                              onClick={() => {
                                setSyncReqId(0);
                                setSyncOpen(true);
                              }}
                            >
                              反哺同步需求
                            </Button>
                            <Button
                              size="small"
                              type="secondary"
                              theme="light"
                              icon={<IconBolt />}
                              onClick={() => openDecomposeModal({ docId: activeDoc.id })}
                            >
                              拆解此章为需求
                            </Button>
                          </>
                        )}
                      </Space>
                    </div>

                    {previewMode ? (
                      <div
                        style={{
                          padding: '20px 24px',
                          borderRadius: 10,
                          background: 'var(--app-surface-bg)',
                          border: '1px solid var(--app-border)',
                          minHeight: 420,
                        }}
                      >
                        <MarkdownView content={editContent} emptyText="（该章节暂无正文内容，点击右上角「编辑正文」开始撰写）" />
                      </div>
                    ) : (
                      <TextArea
                        rows={18}
                        value={editContent}
                        onChange={setEditContent}
                        style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 13, lineHeight: 1.6 }}
                      />
                    )}

                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                      {canManage ? (
                        <Input
                          style={{ flex: 1, minWidth: 220 }}
                          placeholder="填写本次修订说明（选填，将记入修订历史）"
                          value={changeNote}
                          onChange={setChangeNote}
                        />
                      ) : (
                        <div />
                      )}
                      <Space>
                        <Typography.Text size="small" type="tertiary">
                          最近更新：{activeDoc.updated_by_name} · {formatDateTime(activeDoc.updated_at)}
                        </Typography.Text>
                        {canManage && (
                          <Button theme="solid" icon={<IconSave />} loading={savingDoc} onClick={handleSaveDoc}>
                            保存文档
                          </Button>
                        )}
                      </Space>
                    </div>
                  </div>
                </Card>
              )}
            </div>
          )}
        </TabPane>

        {/* Tab 2: Epics & Milestones Roadmap */}
        <TabPane tab={`史诗与里程碑规划 (${epics.length})`} itemKey="epics">
          <div style={{ paddingTop: 12, display: 'flex', flexDirection: 'column', gap: 14 }}>
            {canManage && epics.length > 0 && (
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                <Typography.Text type="secondary" size="small">
                  按版本里程碑组织大需求范围、跟踪整体进度与成本，并在版本验收后归档发布说明。
                </Typography.Text>
                <Button theme="solid" icon={<IconPlus />} onClick={openCreateEpic} disabled={!projectId}>
                  新建史诗 Epic
                </Button>
              </div>
            )}
            {epics.length === 0 ? (
              <Card style={{ textAlign: 'center', padding: 36 }}>
                <Empty description="暂无史诗/版本里程碑，你可以手工创建版本里程碑，或基于全景 PRD 一键拆解生成史诗与子需求" />
                {canManage && (
                  <Space style={{ marginTop: 16 }}>
                    <Button theme="solid" icon={<IconPlus />} onClick={openCreateEpic} disabled={!projectId}>
                      新建史诗 Epic
                    </Button>
                    <Button theme="light" type="secondary" icon={<IconBolt />} onClick={() => openDecomposeModal()} disabled={!projectId}>
                      从 PRD 一键拆解并建史诗
                    </Button>
                  </Space>
                )}
              </Card>
            ) : (
              epics.map((ep) => {
                const sm = EPIC_STATUS_META[ep.status] || EPIC_STATUS_META.planning;
                return (
                  <Card key={ep.id} bodyStyle={{ padding: 16 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12, flexWrap: 'wrap', marginBottom: 10 }}>
                      <div style={{ flex: 1, minWidth: 260 }}>
                        <Space spacing={6} wrap>
                          {ep.version_tag && (
                            <Tag color="indigo" type="solid" size="small">
                              {ep.version_tag}
                            </Tag>
                          )}
                          <strong style={{ fontSize: 15 }}>{ep.title}</strong>
                          <Tag size="small" color={sm.color} type="light">{sm.label}</Tag>
                          <Tag size="small" color={ep.priority === 'P0' ? 'red' : ep.priority === 'P1' ? 'orange' : 'grey'}>
                            {ep.priority}
                          </Tag>
                          {ep.target_date && (
                            <Typography.Text type="tertiary" size="small">
                              目标日期：{ep.target_date}
                            </Typography.Text>
                          )}
                        </Space>
                        {ep.goal_md && (
                          <div style={{ marginTop: 8, padding: '8px 12px', borderRadius: 8, background: 'var(--app-subtle-bg)', border: '1px solid var(--app-border)' }}>
                            <MarkdownView content={ep.goal_md} compact />
                          </div>
                        )}
                      </div>
                      <Space wrap spacing={6}>
                        {canManage && (
                          <Button size="small" type="secondary" theme="light" icon={<IconBolt />} onClick={() => openDecomposeModal({ epicId: ep.id })}>
                            AI 拆解子需求
                          </Button>
                        )}
                        <Button size="small" theme="light" type="primary" icon={<IconSend />} onClick={() => openReleaseModal(ep)}>
                          版本发布 & Release Note
                        </Button>
                        <Button size="small" theme="light" icon={<IconApps />} onClick={() => navigate(`/?project_id=${projectId}&epic_id=${ep.id}`)}>
                          需求看板
                        </Button>
                        {canManage && (
                          <>
                            <Button size="small" theme="borderless" icon={<IconEdit />} onClick={() => openEditEpic(ep)} />
                            <Button
                              size="small"
                              type="danger"
                          theme="borderless"
                          icon={<IconDelete />}
                          onClick={() =>
                            Modal.confirm({
                              title: `删除史诗「${ep.title}」？`,
                              content: '旗下子需求不会被删除，将转为未归属状态。',
                              onOk: async () => {
                                await api.planDeleteEpic(projectId, ep.id);
                                    loadAll();
                                  },
                                })
                              }
                            />
                          </>
                        )}
                      </Space>
                    </div>

                    {/* Aggregated Metrics & Progress */}
                    <div style={{ display: 'flex', alignItems: 'center', gap: 16, flexWrap: 'wrap', marginBottom: 10 }}>
                      <div style={{ flex: 1, minWidth: 200 }}>
                        <Progress percent={ep.progress_percent} showInfo size="small" />
                      </div>
                      <Space spacing={12} style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                        <span>子需求：{ep.completed_reqs}/{ep.total_reqs} 已完成</span>
                        <span>开发中：{ep.in_dev_reqs}</span>
                        <span>待测：{ep.testing_reqs}</span>
                        <span>总点数：{ep.total_points}</span>
                        {ep.total_cost_cny > 0 && <span>AI 成本：¥{ep.total_cost_cny.toFixed(2)}</span>}
                      </Space>
                    </div>

                    {/* Child Requirements List */}
                    {ep.requirements && ep.requirements.length > 0 ? (
                      <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 8 }}>
                        {ep.requirements.map((r) => {
                          const st = REQ_STATUS_META[r.status];
                          return (
                            <div
                              key={r.id}
                              onClick={() => setDetailReqId(r.id)}
                              style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                alignItems: 'center',
                                padding: '8px 12px',
                                borderRadius: 8,
                                cursor: 'pointer',
                                background: 'var(--app-subtle-bg)',
                                border: '1px solid var(--app-border)',
                                gap: 10,
                              }}
                            >
                              <Space spacing={8}>
                                <Typography.Text type="tertiary" size="small">#{r.id}</Typography.Text>
                                <span style={{ fontWeight: 500, fontSize: 13 }}>{r.title}</span>
                              </Space>
                              <Space spacing={8}>
                                <Typography.Text type="tertiary" size="small">{r.billing_points} 点 · {r.progress}%</Typography.Text>
                                {st && <Tag size="small" color={st.color}>{st.name}</Tag>}
                              </Space>
                            </div>
                          );
                        })}
                      </div>
                    ) : (
                      <Typography.Text type="tertiary" size="small">
                        暂无子需求，点击右上角「AI 拆解子需求」自动拆解并建立前置依赖链
                      </Typography.Text>
                    )}
                  </Card>
                );
              })
            )}

            {/* Unassigned Requirements Bucket */}
            {unassigned.length > 0 && (
              <Card title={`未归属史诗的零散需求 (${unassigned.length})`} bodyStyle={{ padding: 12 }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  {unassigned.map((r) => (
                    <div
                      key={r.id}
                      style={{
                        display: 'flex',
                        justifyContent: 'space-between',
                        alignItems: 'center',
                        padding: '8px 12px',
                        borderRadius: 8,
                        background: 'var(--app-subtle-bg)',
                        border: '1px solid var(--app-border)',
                        gap: 10,
                      }}
                    >
                      <div style={{ cursor: 'pointer' }} onClick={() => setDetailReqId(r.id)}>
                        <Space spacing={8}>
                          <Typography.Text type="tertiary" size="small">#{r.id}</Typography.Text>
                          <b>{r.title}</b>
                          {REQ_STATUS_META[r.status] && (
                            <Tag size="small" color={REQ_STATUS_META[r.status].color}>{REQ_STATUS_META[r.status].name}</Tag>
                          )}
                        </Space>
                      </div>
                      <Select
                        size="small"
                        style={{ width: 200 }}
                        placeholder="归属到某个史诗 Epic..."
                        onChange={(v) => assignReqToEpic(r.id, Number(v))}
                        optionList={epics.map((e) => ({ value: e.id, label: `${e.version_tag ? `[${e.version_tag}] ` : ''}${e.title}` }))}
                      />
                    </div>
                  ))}
                </div>
              </Card>
            )}
          </div>
        </TabPane>
      </Tabs>

      {/* Import Document (.md / .docx / .doc / .txt) Modal */}
      <Modal
        title="导入需求文档解析补充全景 PRD"
        visible={importOpen}
        onCancel={() => {
          if (!importing) {
            setImportOpen(false);
            setImportFile(null);
          }
        }}
        confirmLoading={importing}
        okText="开始解析并补充至标准章节"
        onOk={handleImportDoc}
        width={580}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Banner
            type="info"
            fullMode={false}
            description="支持导入 .md、.markdown、.docx、.doc、.txt 文档（≤15MB）。系统将在后台自动提取正文与表格，智能归类补充到左侧 5 大标准章节（每个类型严格仅保留 1 篇），并自动保存修订版本，随时可回滚。"
          />
          <label
            style={{
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              justifyContent: 'center',
              gap: 8,
              padding: '26px 16px',
              borderRadius: 10,
              border: '1.5px dashed var(--app-primary)',
              background: 'var(--app-subtle-bg)',
              cursor: 'pointer',
              textAlign: 'center',
            }}
          >
            <IconUpload size="extra-large" style={{ color: 'var(--app-primary)' }} />
            <div style={{ fontWeight: 600, fontSize: 14 }}>
              {importFile ? importFile.name : '点击选择本地文档文件（.md / .docx / .doc / .txt）'}
            </div>
            <Typography.Text type="tertiary" size="small">
              {importFile
                ? `文件大小 ${(importFile.size / 1024).toFixed(1)} KB · 点击可重新选择`
                : '推荐优先使用 .md 或 .docx 格式，表格与多级标题解析更精准'}
            </Typography.Text>
            <input
              type="file"
              accept=".md,.markdown,.docx,.doc,.txt"
              style={{ display: 'none' }}
              onChange={(e) => {
                const f = e.target.files?.[0] || null;
                setImportFile(f);
              }}
            />
          </label>
          <div>
            <div style={{ fontSize: 12.5, fontWeight: 600, marginBottom: 6 }}>写入方式</div>
            <Select
              style={{ width: '100%' }}
              value={importMode}
              onChange={(v) => setImportMode(v === 'overwrite' ? 'overwrite' : 'merge')}
              optionList={[
                { value: 'merge', label: '增量补充融合（保留原章节有效内容，推荐）' },
                { value: 'overwrite', label: '覆盖重写命中章节（以本次导入文档为准重构对应章节）' },
              ]}
            />
          </div>
        </div>
      </Modal>

      {/* Revisions Drawer */}
      <SideSheet title={`文档修订历史：${activeDoc?.title || ''}`} visible={revOpen} onCancel={() => setRevOpen(false)} width={600}>
        <Timeline>
          {revisions.map((rev) => (
            <Timeline.Item key={rev.id} time={`${rev.changed_by_name} · ${formatDateTime(rev.created_at)}`}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                <Space>
                  <Tag color="blue">v{rev.version}</Tag>
                  <b>{rev.change_note || '更新文档'}</b>
                </Space>
                <Button
                  size="small"
                  theme="light"
                  onClick={async () => {
                    if (!activeDoc) return;
                    await api.planRestoreDocRevision(projectId, activeDoc.id, rev.id);
                    Toast.success(`已回滚至 v${rev.version}`);
                    setRevOpen(false);
                    loadAll();
                  }}
                >
                  回滚到此版本
                </Button>
              </div>
              <div style={{ maxHeight: 180, overflow: 'auto', background: 'var(--app-subtle-bg)', padding: '10px 12px', borderRadius: 8, border: '1px solid var(--app-border)' }}>
                <MarkdownView content={rev.content_md} compact />
              </div>
            </Timeline.Item>
          ))}
        </Timeline>
      </SideSheet>

      {/* Sync from Delivered Req Modal */}
      <Modal
        title="将已交付需求反哺同步到当前全景文档"
        visible={syncOpen}
        onCancel={() => setSyncOpen(false)}
        confirmLoading={syncing}
        onOk={async () => {
          if (!activeDoc || !syncReqId) {
            Toast.warning('请选择要同步的需求');
            return;
          }
          setSyncing(true);
          try {
            const res = await api.planSyncFromReq(projectId, activeDoc.id, syncReqId);
            notifyJobStarted(res.job);
            Toast.success('已启动后台 AI 反哺全景文档，完成后将自动刷新当前章节');
            setSyncOpen(false);
            loadProjectJobs();
          } finally {
            setSyncing(false);
          }
        }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <Banner type="info" description="AI 将增量读取所选需求的交付变更并合并到当前文档对应小节，自动生成新修订版本，不覆盖历史内容。" />
          <Select
            style={{ width: '100%' }}
            filter
            placeholder="选择要反哺的需求"
            value={syncReqId || undefined}
            onChange={(v) => setSyncReqId(Number(v) || 0)}
            optionList={allProjectReqs.map((r) => ({ value: r.id, label: `#${r.id} ${r.title}` }))}
          />
        </div>
      </Modal>

      {/* Epic Create/Edit Modal */}
      <Modal
        title={editingEpic ? `编辑史诗「${editingEpic.title}」` : '新建史诗 / 版本里程碑'}
        visible={epicModalOpen}
        onCancel={() => setEpicModalOpen(false)}
        onOk={handleSaveEpic}
        width={560}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>史诗/大需求名称 *</div>
              <Input value={epTitle} onChange={setEpTitle} placeholder="如：V1.2 知识库与工单流转体系" />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>版本标识</div>
              <Input value={epVersion} onChange={setEpVersion} placeholder="如：V1.2" />
            </div>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 10 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>状态</div>
              <Select
                style={{ width: '100%' }}
                value={epStatus}
                onChange={(v) => setEpStatus(String(v))}
                optionList={[
                  { value: 'planning', label: '规划中' },
                  { value: 'in_progress', label: '进行中' },
                  { value: 'completed', label: '已完成' },
                  { value: 'archived', label: '已归档' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>优先级</div>
              <Select
                style={{ width: '100%' }}
                value={epPriority}
                onChange={(v) => setEpPriority(String(v))}
                optionList={[
                  { value: 'P0', label: 'P0 最高' },
                  { value: 'P1', label: 'P1 重要' },
                  { value: 'P2', label: 'P2 常规' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>目标交付日期</div>
              <Input value={epTargetDate} onChange={setEpTargetDate} placeholder="2026-12-31" />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>业务目标与整体验收标准</div>
            <TextArea rows={4} value={epGoal} onChange={setEpGoal} placeholder="描述本史诗要达成的业务闭环和整体验收标准" />
          </div>
        </div>
      </Modal>

      {/* AI One-Click Decompose & Batch Commit Modal */}
      <Modal
        title="AI 一键拆解大需求（自动生成前置依赖链）"
        visible={decOpen}
        onCancel={() => setDecOpen(false)}
        width={780}
        footer={
          decResult ? (
            <Space>
              <Button onClick={() => setDecResult(null)}>重新拆解</Button>
              <Button theme="solid" icon={<IconTickCircle />} loading={decCommitting} onClick={commitDecomposed}>
                确认批量入库 ({decSelectedIdx.length} 条)
              </Button>
            </Space>
          ) : activeDecJobId ? (
            <Space>
              <Button theme="light" onClick={() => setDecOpen(false)}>
                切到后台继续运行（关闭弹窗）
              </Button>
            </Space>
          ) : (
            <Space>
              <Button onClick={() => setDecOpen(false)}>取消</Button>
              <Button theme="solid" icon={<IconBolt />} loading={decLoading} onClick={runAIDecompose}>
                开始 AI 后台智能拆解
              </Button>
            </Space>
          )
        }
      >
        {activeDecJobId && !decResult ? (
          <div style={{ padding: '28px 16px', textAlign: 'center', display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 14 }}>
            <Spin size="large" />
            <Typography.Title heading={5} style={{ margin: 0 }}>
              AI 正在后台深度拆解需求（任务 #{activeDecJobId}）
            </Typography.Title>
            <Typography.Text type="secondary">
              {activeDecJob?.progress_msg || '正在结合项目全景 PRD 与已有需求规划原子子需求与 DAG 依赖链...'}
            </Typography.Text>
            <Banner
              type="info"
              fullMode={false}
              description="任务已在服务端后台持久化执行，完全不受超时限制。你可以留在此处等待自动弹出结果，也可以直接关闭弹窗去处理其他工作——完成后顶部「后台任务」与页面状态条都会自动提醒你一键审核入库。"
            />
          </div>
        ) : !decResult ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <Banner
              type="info"
              description="AI 将结合项目全景 PRD、已有需求（自动去重）与你的补充要求，拆解出粒度合理的原子子需求与先后依赖关系。确认入库后可按串行队列全自动开发！"
            />
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>重点参考 PRD 章节（可选）</div>
                <Select
                  style={{ width: '100%' }}
                  showClear
                  value={decDocId || undefined}
                  onChange={(v) => setDecDocId(Number(v) || 0)}
                  optionList={docs.map((d) => ({ value: d.id, label: d.title }))}
                />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>归属目标史诗 Epic（留空则由 AI 建议新建）</div>
                <Select
                  style={{ width: '100%' }}
                  showClear
                  value={decEpicId || undefined}
                  onChange={(v) => {
                    const id = Number(v) || 0;
                    setDecEpicId(id);
                    setDecCreateEpic(!id);
                  }}
                  optionList={epics.map((e) => ({ value: e.id, label: `${e.version_tag ? `[${e.version_tag}] ` : ''}${e.title}` }))}
                />
              </div>
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>拆解目标与补充说明（必填或参考上方 PRD）</div>
              <TextArea
                rows={4}
                value={decPrompt}
                onChange={setDecPrompt}
                placeholder="如：请把 V2.0 知识库管理与工单流转功能拆解为 4 条有序需求，先建数据模型与接口，再做管理页面与导出统计"
              />
            </div>
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12, maxHeight: '65vh', overflowY: 'auto' }}>
            <div style={{ padding: 10, borderRadius: 8, background: 'var(--app-subtle-bg)', display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                <Checkbox checked={decCreateEpic} onChange={(e) => setDecCreateEpic(!!e.target.checked)}>
                  同时新建史诗 Epic 归类这批子需求
                </Checkbox>
                <Checkbox checked={decSubmitNow} onChange={(e) => setDecSubmitNow(!!e.target.checked)}>
                  入库后立即提交（开启自动工作流的项目将按依赖队列自动开发）
                </Checkbox>
              </div>
              {decCreateEpic ? (
                <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 8 }}>
                  <Input size="small" value={decEpicTitle} onChange={setDecEpicTitle} placeholder="新史诗名称" />
                  <Input size="small" value={decEpicVer} onChange={setDecEpicVer} placeholder="版本如 V1.2" />
                </div>
              ) : (
                <Select
                  size="small"
                  style={{ width: 280 }}
                  placeholder="选择归属的已有史诗"
                  value={decEpicId || undefined}
                  onChange={(v) => setDecEpicId(Number(v) || 0)}
                  optionList={epics.map((e) => ({ value: e.id, label: `${e.version_tag ? `[${e.version_tag}] ` : ''}${e.title}` }))}
                />
              )}
            </div>

            {decItems.map((it, idx) => {
              const checked = decSelectedIdx.includes(it.index);
              return (
                <Card key={it.index} bodyStyle={{ padding: 12 }}>
                  <div style={{ display: 'flex', alignItems: 'flex-start', gap: 10 }}>
                    <Checkbox
                      checked={checked}
                      onChange={(e) => {
                        if (e.target.checked) setDecSelectedIdx([...decSelectedIdx, it.index]);
                        else setDecSelectedIdx(decSelectedIdx.filter((x) => x !== it.index));
                      }}
                    />
                    <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 6 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                        <Tag color="blue">#{it.index}</Tag>
                        <Input
                          size="small"
                          style={{ flex: 1, minWidth: 220, fontWeight: 600 }}
                          value={it.title}
                          onChange={(v) => {
                            const next = [...decItems];
                            next[idx] = { ...next[idx], title: v };
                            setDecItems(next);
                          }}
                        />
                        <InputNumber
                          size="small"
                          min={0.5}
                          step={0.5}
                          style={{ width: 76 }}
                          value={it.billing_points}
                          onChange={(v) => {
                            const next = [...decItems];
                            next[idx] = { ...next[idx], billing_points: Number(v) || 1 };
                            setDecItems(next);
                          }}
                        />
                        <span style={{ fontSize: 12 }}>点</span>
                        {it.depends_on_indices && it.depends_on_indices.length > 0 && (
                          <Tag size="small" color="orange">
                            前置依赖：{it.depends_on_indices.map((d) => `#${d}`).join(', ')}
                          </Tag>
                        )}
                        <Button
                          size="small"
                          theme="borderless"
                          onClick={() => setDecEditingIdx(decEditingIdx === it.index ? null : it.index)}
                        >
                          {decEditingIdx === it.index ? '完成编辑' : '编辑正文'}
                        </Button>
                      </div>
                      {decEditingIdx === it.index ? (
                        <TextArea
                          rows={5}
                          value={it.body_md}
                          onChange={(v) => {
                            const next = [...decItems];
                            next[idx] = { ...next[idx], body_md: v };
                            setDecItems(next);
                          }}
                          style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12 }}
                        />
                      ) : (
                        <div
                          style={{
                            padding: '8px 12px',
                            borderRadius: 8,
                            background: 'var(--app-subtle-bg)',
                            border: '1px solid var(--app-border)',
                            maxHeight: 160,
                            overflowY: 'auto',
                          }}
                        >
                          <MarkdownView content={it.body_md} compact />
                        </div>
                      )}
                    </div>
                  </div>
                </Card>
              );
            })}
          </div>
        )}
      </Modal>

      <SideSheet
        title={
          releaseEpic
            ? `版本发布 & Release Note · ${releaseVer || releaseEpic.version_tag || ''} ${releaseEpic.title}`
            : '版本发布 & Release Note'
        }
        visible={releaseOpen}
        onCancel={() => setReleaseOpen(false)}
        width={820}
        bodyStyle={{ paddingBottom: 32 }}
      >
        {releaseLoading ? (
          <div style={{ textAlign: 'center', padding: 60 }}>
            <Spin size="large" tip="正在汇总史诗交付清单、Git 提交与 QA 通过率..." />
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            {releaseStats && (
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 10 }}>
                <Card bodyStyle={{ padding: 12 }}>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>需求交付</div>
                  <div style={{ fontSize: 20, fontWeight: 700, marginTop: 2 }}>
                    {releaseStats.completed_reqs}/{releaseStats.total_reqs}
                  </div>
                  <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                    {releaseStats.pending_reqs > 0 ? `${releaseStats.pending_reqs} 条尚未验收` : '已全部验收'}
                  </div>
                </Card>
                <Card bodyStyle={{ padding: 12 }}>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>QA 回归通过率</div>
                  <div style={{ fontSize: 20, fontWeight: 700, marginTop: 2, color: releaseStats.qa_failed > 0 ? '#ef4444' : '#10b981' }}>
                    {releaseStats.qa_total > 0 ? `${releaseStats.qa_pass_rate}%` : '暂无'}
                  </div>
                  <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                    通过 {releaseStats.qa_passed} / 失败 {releaseStats.qa_failed}
                  </div>
                </Card>
                <Card bodyStyle={{ padding: 12 }}>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>工期与点数</div>
                  <div style={{ fontSize: 20, fontWeight: 700, marginTop: 2 }}>{releaseStats.total_points} 点</div>
                  <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>预估 {releaseStats.total_days} 人天</div>
                </Card>
                <Card bodyStyle={{ padding: 12 }}>
                  <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>AI 研发成本</div>
                  <div style={{ fontSize: 20, fontWeight: 700, marginTop: 2 }}>¥{Number(releaseStats.total_cost_cny || 0).toFixed(2)}</div>
                  <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>累计 Token 核算</div>
                </Card>
              </div>
            )}

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <Space>
                <span style={{ fontSize: 12, fontWeight: 600 }}>版本号：</span>
                <Input size="small" style={{ width: 140 }} value={releaseVer} onChange={setReleaseVer} placeholder="如 V1.2.0" />
              </Space>
              <Space wrap spacing={6}>
                <Button size="small" theme={releasePreview ? 'light' : 'solid'} onClick={() => setReleasePreview(!releasePreview)}>
                  {releasePreview ? '编辑 Markdown' : '预览效果'}
                </Button>
                {canManage && (
                  <Button size="small" type="secondary" theme="light" icon={<IconBolt />} loading={polishing} onClick={handleAIPolishReleaseNote}>
                    AI 润色文案
                  </Button>
                )}
                <Button
                  size="small"
                  theme="light"
                  icon={<IconCopy />}
                  onClick={() => copyToClipboard(releaseMD, '已复制 Release Note 到剪贴板')}
                >
                  复制
                </Button>
                <Button size="small" theme="light" icon={<IconDownload />} onClick={handleDownloadReleaseMD}>
                  下载 .md
                </Button>
              </Space>
            </div>

            {releasePreview ? (
              <div
                style={{
                  padding: '16px 20px',
                  borderRadius: 10,
                  background: 'var(--app-surface-bg)',
                  border: '1px solid var(--app-border)',
                  maxHeight: 380,
                  overflowY: 'auto',
                }}
              >
                <MarkdownView content={releaseMD} />
              </div>
            ) : (
              <TextArea
                rows={15}
                value={releaseMD}
                onChange={setReleaseMD}
                style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12.5, lineHeight: 1.6 }}
              />
            )}

            {canManage && (
              <Card title="归档与一键发布部署" bodyStyle={{ padding: 14 }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <Space wrap spacing={18}>
                    <Checkbox checked={releaseSaveDoc} onChange={(e) => setReleaseSaveDoc(!!e.target.checked)}>
                      归档到项目全景文档（版本发布说明）
                    </Checkbox>
                    <Checkbox checked={releaseMarkDone} onChange={(e) => setReleaseMarkDone(!!e.target.checked)}>
                      同步标记该史诗为「已完成」
                    </Checkbox>
                  </Space>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                    <span style={{ fontSize: 12, fontWeight: 600 }}>联动触发多环境部署（可选）：</span>
                    <Select
                      style={{ width: 320 }}
                      value={releaseEnvId}
                      onChange={(v) => setReleaseEnvId(Number(v) || 0)}
                      optionList={[
                        { value: 0, label: '仅归档 Release Note，暂不触发环境部署' },
                        ...releaseEnvs.map((env) => ({
                          value: env.id,
                          label: `${env.name} (${env.env_type.toUpperCase()} · ${env.deploy_mode})`,
                        })),
                      ]}
                    />
                    <Button theme="solid" type="primary" icon={<IconSend />} loading={publishing} onClick={handlePublishRelease}>
                      {releaseEnvId > 0 ? '归档并一键触发部署' : '确认归档发布说明'}
                    </Button>
                  </div>
                  {releaseEnvs.length === 0 && (
                    <Typography.Text type="tertiary" size="small">
                      提示：尚未配置多环境目标，可前往「项目管理 → 治理与发布 → 多环境发布」配置 Staging / Prod 环境后即可一键触发部署。
                    </Typography.Text>
                  )}
                </div>
              </Card>
            )}

            {releaseDeploys.length > 0 && (
              <Card title={`本史诗发版部署历史 (${releaseDeploys.length})`} bodyStyle={{ padding: 12 }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  {releaseDeploys.map((d) => (
                    <div
                      key={d.id}
                      style={{
                        display: 'flex',
                        justifyContent: 'space-between',
                        alignItems: 'center',
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: 'var(--semi-color-fill-0)',
                      }}
                    >
                      <Space spacing={6}>
                        <Tag size="small" color={d.status === 'success' ? 'green' : d.status === 'failed' ? 'red' : 'blue'}>
                          {d.status}
                        </Tag>
                        <b>{d.env_name}</b>
                        {d.version_tag && <Tag size="small" color="indigo">{d.version_tag}</Tag>}
                        <Typography.Text type="tertiary" size="small">{d.triggered_by_name}</Typography.Text>
                      </Space>
                      <Typography.Text type="tertiary" size="small">{formatDateTime(d.started_at)}</Typography.Text>
                    </div>
                  ))}
                </div>
              </Card>
            )}
          </div>
        )}
      </SideSheet>

      <RequirementDetailDrawer
        reqId={detailReqId}
        onClose={() => setDetailReqId(null)}
        onChanged={loadAll}
        onSelectReq={(id) => setDetailReqId(id)}
      />

      {!embeddedProjectId && (
        <ImportDecomposeWizardModal
          visible={wizardOpen}
          projects={projects}
          defaultProjectId={projectId || projects[0]?.id}
          onClose={() => setWizardOpen(false)}
          onCompleted={() => {
            loadAll();
            loadProjectJobs();
          }}
        />
      )}
    </div>
  );
};
