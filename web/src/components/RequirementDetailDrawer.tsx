import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Banner,
  Button,
  Checkbox,
  Collapsible,
  Divider,
  Input,
  InputNumber,
  Modal,
  Progress,
  Select,
  SideSheet,
  Space,
  Spin,
  TabPane,
  Tabs,
  Tag,
  TextArea,
  Timeline,
  Toast,
  Tooltip,
  Typography,
  Upload,
} from '@douyinfe/semi-ui';
import { IconAlertTriangle, IconChevronDown, IconChevronUp, IconComment, IconEyeOpened, IconDelete, IconDownload, IconExternalOpen, IconPlay, IconPlus, IconRefresh, IconStop, IconTerminal, IconTickCircle, IconUpload } from '@douyinfe/semi-icons';
import { RequirementComplexPanel, RequirementWorkflowPanel } from './RequirementAutomationTabs';
import { RequirementGitDiffTab, RequirementTestReportsTab } from './RequirementDeliveryTabs';
import { MarkdownView } from './MarkdownView';
import { SmartChatPreviewModal } from './SmartChatPreviewModal';
import { api, getStoredToken, notifyJobStarted, ProjectRepo, RequirementDetailResp, RequirementItem } from '../api/client';
import { BypassAuthReq, v1Api } from '../api/v1';
import {
  ACTION_LABELS,
  EXEC_MODE_META,
  formatDateTime,
  REQ_CATEGORY_META,
  REQ_STATUS,
  REQ_STATUS_META,
} from '../constants/requirement';

interface Props {
  reqId: number | null;
  onClose: () => void;
  onChanged: () => void;
  onSelectReq?: (id: number) => void;
}

export const RequirementDetailDrawer: React.FC<Props> = ({ reqId, onClose, onChanged, onSelectReq }) => {
  const navigate = useNavigate();
  const [detail, setDetail] = useState<RequirementDetailResp | null>(null);
  const [loading, setLoading] = useState(false);
  const [deployingTest, setDeployingTest] = useState(false);
  const [checkingHealth, setCheckingHealth] = useState(false);
  const [fixingTestErr, setFixingTestErr] = useState(false);
  const loadAcceptPrefs = () => {
    try {
      const raw = localStorage.getItem('aidev_accept_prefs_v2');
      if (raw) return JSON.parse(raw);
    } catch {
      // ignore
    }
    return null;
  };
  const savedPrefs = loadAcceptPrefs();
  const [confirmAutoCommit, setConfirmAutoCommit] = useState<boolean>(savedPrefs?.autoCommit ?? true);
  const [confirmCommitMsg, setConfirmCommitMsg] = useState('');
  const [confirmAutoPush, setConfirmAutoPush] = useState<boolean>(savedPrefs?.autoPush ?? true);
  const [confirmMergeDef, setConfirmMergeDef] = useState<boolean>(savedPrefs?.mergeDef ?? true);
  const [confirmSyncPRD, setConfirmSyncPRD] = useState<boolean>(savedPrefs?.syncPRD ?? true);
  const [confirmPromoteQA, setConfirmPromoteQA] = useState<boolean>(savedPrefs?.promoteQA ?? true);
  const [confirmAddToSmoke, setConfirmAddToSmoke] = useState<boolean>(savedPrefs?.addToSmoke ?? true);
  const [confirmGenQA, setConfirmGenQA] = useState<boolean>(savedPrefs?.genQA ?? true);
  const [showAcceptAdvanced, setShowAcceptAdvanced] = useState(false);
  const [drawerTab, setDrawerTab] = useState<string>('content');
  const [showModulesSec, setShowModulesSec] = useState(false);
  const [showPrereqsSec, setShowPrereqsSec] = useState(false);
  const [showAttachSec, setShowAttachSec] = useState(false);
  const [showComplexSec, setShowComplexSec] = useState(false);
  const [runningSelfTest, setRunningSelfTest] = useState(false);

  // Action modal state
  const [actionModal, setActionModal] = useState<{
    type: 'reject' | 'review_reject' | 'review_back' | 'dev_back' | 'test_back' | 'done_back' | 'progress' | 'release' | 'test_confirm';
    title: string;
    requireNote: boolean;
  } | null>(null);
  const [actionNote, setActionNote] = useState('');
  const [progressVal, setProgressVal] = useState<number>(100);
  const [busy, setBusy] = useState(false);

  // Modules / Supplements / Prereqs / Tags
  const [supText, setSupText] = useState('');
  const [modName, setModName] = useState('');
  const [modPts, setModPts] = useState<number>(2);
  const [modDays, setModDays] = useState<number>(1);
  const [projectReqs, setProjectReqs] = useState<RequirementItem[]>([]);
  const [projectRepos, setProjectRepos] = useState<ProjectRepo[]>([]);
  const [prereqVal, setPrereqVal] = useState<number[]>([]);
  const [tagInput, setTagInput] = useState('');
  const [previewAtt, setPreviewAtt] = useState<{ file_name: string; file_key: string; mime_type: string } | null>(null);
  const [showRawBody, setShowRawBody] = useState(false);
  const [previewChatId, setPreviewChatId] = useState<number | null>(null);
  const [pendingBypasses, setPendingBypasses] = useState<BypassAuthReq[]>([]);
  const [decidingBypassId, setDecidingBypassId] = useState<number | null>(null);
  const [downloadingZip, setDownloadingZip] = useState(false);

  const load = useCallback(async () => {
    if (!reqId) return;
    setLoading(true);
    try {
      const raw = await api.requirementDetail(reqId);
      const d: RequirementDetailResp = {
        ...raw,
        requirement: {
          ...raw.requirement,
          tags: raw.requirement?.tags || [],
        },
        modules: raw.modules || [],
        supplements: raw.supplements || [],
        history: raw.history || [],
        attachments: raw.attachments || [],
        prereqs: raw.prereqs || [],
        downstream_reqs: raw.downstream_reqs || [],
      };
      setDetail(d);
      setPrereqVal(d.prereqs.map((p) => p.id));
      try {
        const list = await api.listRequirements({ project_id: d.requirement.project_id, page_size: 200 });
        setProjectReqs((list.items || []).filter((i) => i.id !== reqId));
      } catch {
        setProjectReqs([]);
      }
      try {
        const rpRes = await api.listProjectRepos(d.requirement.project_id);
        setProjectRepos((rpRes.items || []).filter((x) => x.enabled));
      } catch {
        setProjectRepos([]);
      }
      try {
        const bpRes = await v1Api.listBypassRequests();
        setPendingBypasses((bpRes.items || []).filter((b) => b.requirement_id === reqId && b.status === 'pending'));
      } catch {
        setPendingBypasses([]);
      }
    } catch {
      setDetail(null);
    } finally {
      setLoading(false);
    }
  }, [reqId]);

  useEffect(() => {
    if (reqId) load();
    else setDetail(null);
  }, [reqId, load]);

  // Smart default stage tab based on requirement status when switching requirements
  useEffect(() => {
    if (!detail) return;
    const st = detail.requirement.status;
    if (st === REQ_STATUS.IN_DEV) setDrawerTab('dev');
    else if (st === REQ_STATUS.TESTING) setDrawerTab('verify');
    else setDrawerTab('content');
    setShowModulesSec(detail.modules.length > 0);
    setShowPrereqsSec(detail.prereqs.length > 0 || detail.downstream_reqs.length > 0);
    setShowAttachSec(detail.attachments.length > 0);
    setShowComplexSec(detail.requirement.exec_mode === 2);
  }, [detail?.requirement.id]); // eslint-disable-line react-hooks/exhaustive-deps

  const runDirectAction = async (fn: () => Promise<unknown>, okMsg: string) => {
    setBusy(true);
    try {
      await fn();
      Toast.success(okMsg);
      await load();
      onChanged();
    } catch {
      // handled
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmAction = async () => {
    if (!detail || !actionModal) return;
    const id = detail.requirement.id;
    if (actionModal.requireNote && !actionNote.trim()) {
      Toast.warning('请填写原因或说明');
      return;
    }
    setBusy(true);
    try {
      switch (actionModal.type) {
        case 'review_reject':
          await api.reviewReject(id, actionNote.trim());
          break;
        case 'review_back':
          await api.reviewBack(id, actionNote.trim());
          break;
        case 'reject':
          await api.rejectDev(id, actionNote.trim());
          break;
        case 'dev_back':
          await api.devBack(id, actionNote.trim());
          break;
        case 'progress':
          await api.updateProgress(id, progressVal, actionNote.trim());
          break;
        case 'release':
          await api.releaseReq(id, actionNote.trim());
          break;
        case 'test_confirm':
          try {
            localStorage.setItem(
              'aidev_accept_prefs_v2',
              JSON.stringify({
                autoCommit: confirmAutoCommit,
                autoPush: confirmAutoPush,
                mergeDef: confirmMergeDef,
                syncPRD: confirmSyncPRD,
                promoteQA: confirmPromoteQA,
                addToSmoke: confirmAddToSmoke,
                genQA: confirmGenQA,
              })
            );
          } catch {
            // ignore
          }
          await api.testConfirm(id, actionNote.trim(), {
            auto_commit: confirmAutoCommit,
            commit_message: confirmCommitMsg.trim() || `feat(req-${id}): ${detail.requirement.title}`,
            auto_push: confirmAutoPush,
            merge_to_default: confirmMergeDef,
            sync_prd: confirmSyncPRD,
            promote_qa_cases: (detail.pending_qa_case_count || 0) > 0 && confirmPromoteQA,
            add_to_smoke: confirmAddToSmoke,
            gen_qa_cases: (detail.total_qa_case_count || 0) === 0 && confirmGenQA,
          });
          if (confirmSyncPRD || ((detail.total_qa_case_count || 0) === 0 && confirmGenQA)) {
            notifyJobStarted();
          }
          break;
        case 'test_back':
          await api.testBack(id, actionNote.trim());
          break;
        case 'done_back':
          await api.doneBack(id, actionNote.trim());
          break;
      }
      Toast.success('状态已更新');
      setActionModal(null);
      setActionNote('');
      await load();
      onChanged();
    } catch {
      // handled
    } finally {
      setBusy(false);
    }
  };

  const handleStartDev = async (force = false) => {
    if (!detail) return;
    setBusy(true);
    try {
      await api.startDev(detail.requirement.id, undefined, undefined, force);
      Toast.success(force ? '已强制跳过前置门禁并进入开发' : '已进入开发');
      await load();
      onChanged();
    } catch (err: any) {
      if (err?.code === 40901 && err?.data?.prereq_blocked) {
        const unmet: { id: number; title: string; status: number; progress: number }[] =
          err.data.unmet_prereqs || [];
        Modal.confirm({
          title: '前置依赖尚未就绪',
          content: (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <Typography.Text type="secondary">
                以下前置需求尚未进入「待测试 / 待上线 / 已完成」，建议待上游代码就绪后再开始开发（届时系统会自动唤醒本需求）：
              </Typography.Text>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 4 }}>
                {unmet.map((u) => (
                  <div
                    key={u.id}
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      padding: '6px 10px',
                      borderRadius: 6,
                      background: 'var(--semi-color-fill-0)',
                    }}
                  >
                    <Typography.Text strong>
                      #{u.id} {u.title}
                    </Typography.Text>
                    <Tag size="small" color={REQ_STATUS_META[u.status]?.color || 'grey'}>
                      {REQ_STATUS_META[u.status]?.name || u.status} · {u.progress}%
                    </Tag>
                  </div>
                ))}
              </div>
            </div>
          ),
          okText: '仍强制跳过门禁进入开发',
          okButtonProps: { type: 'warning', theme: 'solid' },
          cancelText: '取消，继续等待上游',
          onOk: () => handleStartDev(true),
        });
      }
    } finally {
      setBusy(false);
    }
  };

  const handleAddSupplement = async () => {
    if (!detail || !supText.trim()) return;
    await runDirectAction(() => api.addSupplement(detail.requirement.id, supText.trim()), '已追加补充信息');
    setSupText('');
  };

  const handleAddModule = async () => {
    if (!detail || !modName.trim()) return;
    await runDirectAction(
      () =>
        api.splitModules(detail.requirement.id, [
          { name: modName.trim(), billing_points: modPts, estimated_days: modDays },
        ]),
      '已添加功能模块'
    );
    setModName('');
  };

  const handleSavePrereqs = async () => {
    if (!detail) return;
    await runDirectAction(() => api.setPrereqs(detail.requirement.id, prereqVal), '前置需求已更新');
  };

  const handleAddTag = async () => {
    if (!detail || !tagInput.trim()) return;
    const names = Array.from(new Set([...detail.requirement.tags.map((t) => t.name), tagInput.trim()]));
    await runDirectAction(() => api.setReqTags(detail.requirement.id, names), '已添加个人标记');
    setTagInput('');
  };

  const handleRemoveTag = async (name: string) => {
    if (!detail) return;
    const names = detail.requirement.tags.map((t) => t.name).filter((n) => n !== name);
    await runDirectAction(() => api.setReqTags(detail.requirement.id, names), '已移除标记');
  };

  const handleDecideBypass = async (bp: BypassAuthReq, decision: 'approved' | 'rejected') => {
    setDecidingBypassId(bp.id);
    try {
      let keys: string[] = [];
      try {
        const items = JSON.parse(bp.items_json || '[]');
        if (Array.isArray(items)) keys = items.map((x: any) => String(x.key || '')).filter(Boolean);
      } catch {
        // ignore
      }
      const res = await v1Api.decideBypassRequest(
        bp.id,
        decision,
        decision === 'approved' ? keys : [],
        decision === 'approved' ? '需求详情抽屉一键批准并续跑' : '人工拒绝高危权限申请'
      );
      if (decision === 'approved') {
        Toast.success(
          res?.resumed_run_id
            ? `已批准高危权限并自动续跑工作流 Run #${res.resumed_run_id}`
            : '已批准高危权限申请'
        );
      } else {
        Toast.info('已拒绝该高危权限申请');
      }
      load();
      onChanged();
    } finally {
      setDecidingBypassId(null);
    }
  };

  const handleDownloadBundle = async () => {
    if (!req) return;
    setDownloadingZip(true);
    try {
      const tok = getStoredToken();
      const resp = await fetch(api.reqAttachmentsBundleUrl(req.id), {
        headers: tok ? { Authorization: `Bearer ${tok}` } : undefined,
      });
      if (!resp.ok) {
        Toast.error('打包下载失败，请确认存在有效附件');
        return;
      }
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `req-${req.id}-attachments.zip`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      Toast.success(`已打包下载需求 #${req.id} 分阶段附件 (.zip)`);
    } finally {
      setDownloadingZip(false);
    }
  };

  const req = detail?.requirement;
  const stMeta = req ? REQ_STATUS_META[req.status] : undefined;
  const catMeta = req ? REQ_CATEGORY_META[req.category] : undefined;

  return (
    <>
      <SideSheet
        title={
          req ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span>#{req.id} {req.title}</span>
              {stMeta && <Tag color={stMeta.color}>{stMeta.name}</Tag>}
              {catMeta && <Tag color={catMeta.color} type="light">{catMeta.name}</Tag>}
              {req.epic_id ? (
                <Tag
                  color="violet"
                  type="light"
                  style={{ cursor: 'pointer' }}
                  onClick={() => {
                    onClose();
                    navigate(`/planning?project_id=${req.project_id}`);
                  }}
                >
                  史诗：{req.epic_version_tag ? `[${req.epic_version_tag}] ` : ''}
                  {req.epic_title || `#${req.epic_id}`}
                </Tag>
              ) : null}
              {req.back_count > 0 && <Tag color="red" type="solid">返工 {req.back_count} 次</Tag>}
              {(req.source_chat_id || 0) > 0 && (
                <Tag
                  color="purple"
                  type="light"
                  style={{ cursor: 'pointer' }}
                  onClick={() => setPreviewChatId(req.source_chat_id || null)}
                >
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    <IconComment size="extra-small" />
                    来源会话 #{req.source_chat_id}
                  </span>
                </Tag>
              )}
              {req.prereq_blocked && (
                <Tag color="amber" type="solid">
                  前置阻塞（等待 {(req.unmet_prereq_ids || []).map((id) => `#${id}`).join('、')}）
                </Tag>
              )}
            </div>
          ) : (
            '需求详情'
          )
        }
        visible={!!reqId}
        onCancel={onClose}
        width={780}
        bodyStyle={{ paddingBottom: 40 }}
      >
        {loading && !detail ? (
          <div style={{ textAlign: 'center', padding: 60 }}>
            <Spin size="large" />
          </div>
        ) : !detail || !req ? (
          <Typography.Text type="tertiary">未能加载需求详情</Typography.Text>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            {/* Action Bar */}
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', justifyContent: 'space-between' }}>
              <Space wrap>
                {req.status === REQ_STATUS.DRAFT && (
                  <Button theme="solid" loading={busy} onClick={() => runDirectAction(() => api.submitDraft(req.id), '草稿已提交')}>
                    提交需求
                  </Button>
                )}
                {req.status === REQ_STATUS.REVIEW_PENDING && detail.can_review && (
                  <>
                    <Button theme="solid" type="primary" loading={busy} onClick={() => runDirectAction(() => api.reviewPass(req.id), '审核通过，已转开发待审')}>
                      审核通过
                    </Button>
                    <Button type="danger" onClick={() => { setActionNote(''); setActionModal({ type: 'review_reject', title: '审核打回', requireNote: true }); }}>
                      审核打回
                    </Button>
                  </>
                )}
                {(req.status === REQ_STATUS.REVIEW_PENDING || req.status === REQ_STATUS.DEV_PENDING) && (
                  <Button onClick={() => runDirectAction(() => api.withdrawDraft(req.id), '已撤回为草稿')}>撤回草稿</Button>
                )}
                {req.status === REQ_STATUS.DEV_PENDING && (
                  <>
                    <Button theme="solid" type="primary" loading={busy} onClick={() => handleStartDev(false)}>
                      进入开发
                    </Button>
                    <Button onClick={() => { setActionNote(''); setActionModal({ type: 'review_back', title: '退回需求待审', requireNote: true }); }}>
                      退回待审
                    </Button>
                    <Button type="danger" onClick={() => { setActionNote(''); setActionModal({ type: 'reject', title: '拒绝开发', requireNote: true }); }}>
                      拒绝开发
                    </Button>
                  </>
                )}
                {req.status === REQ_STATUS.REJECTED && (
                  <Button theme="solid" loading={busy} onClick={() => runDirectAction(() => api.resubmitReq(req.id), '已重新提交')}>
                    重新提交
                  </Button>
                )}
                {req.status === REQ_STATUS.IN_DEV && (
                  <>
                    {detail.modules.length === 0 && (
                      <Button
                        theme="solid"
                        type="primary"
                        onClick={() => {
                          setProgressVal(Math.min(100, Math.max(req.progress, 50)));
                          setActionNote('');
                          setActionModal({ type: 'progress', title: '更新开发进度（100% 自动完结开发）', requireNote: false });
                        }}
                      >
                        更新进度 ({req.progress}%)
                      </Button>
                    )}
                    <Button type="warning" onClick={() => { setActionNote(''); setActionModal({ type: 'dev_back', title: '退回开发待审', requireNote: true }); }}>
                      退回开发待审
                    </Button>
                  </>
                )}
                {req.status === REQ_STATUS.PENDING_RELEASE && (
                  <>
                    <Button theme="solid" type="primary" onClick={() => { setActionNote(''); setActionModal({ type: 'release', title: '发布上线（转待测试）', requireNote: false }); }}>
                      发布上线
                    </Button>
                    <Button type="danger" onClick={() => { setActionNote(''); setActionModal({ type: 'test_back', title: '退回开发', requireNote: true }); }}>
                      退回开发
                    </Button>
                  </>
                )}
                {req.status === REQ_STATUS.TESTING && detail.can_test_confirm && (
                  <>
                    <Button
                      theme="solid"
                      type="secondary"
                      onClick={() => {
                        const prefs = loadAcceptPrefs();
                        setActionNote('');
                        setConfirmAutoCommit(prefs?.autoCommit ?? true);
                        setConfirmCommitMsg(`feat(req-${req.id}): ${req.title}`);
                        setConfirmAutoPush(prefs?.autoPush ?? true);
                        setConfirmMergeDef(prefs?.mergeDef ?? true);
                        setConfirmSyncPRD(prefs?.syncPRD ?? true);
                        setConfirmPromoteQA(prefs?.promoteQA ?? true);
                        setConfirmAddToSmoke(prefs?.addToSmoke ?? true);
                        setConfirmGenQA(prefs?.genQA ?? true);
                        setActionModal({ type: 'test_confirm', title: '测试确认通过', requireNote: false });
                      }}
                    >
                      测试确认通过
                    </Button>
                    <Button type="danger" onClick={() => { setActionNote(''); setActionModal({ type: 'test_back', title: '测试退回开发（计入返工）', requireNote: true }); }}>
                      退回开发
                    </Button>
                  </>
                )}
                {req.status === REQ_STATUS.COMPLETED && detail.can_test_confirm && (
                  <Button type="warning" onClick={() => { setActionNote(''); setActionModal({ type: 'done_back', title: '回退至待测试', requireNote: false }); }}>
                    回退待测试
                  </Button>
                )}
                {req.status === REQ_STATUS.DELETED ? (
                  <Button theme="solid" loading={busy} onClick={() => runDirectAction(() => api.restoreRequirement(req.id), '已从回收站恢复')}>
                    恢复需求
                  </Button>
                ) : (
                  (req.status === REQ_STATUS.DRAFT || req.status === REQ_STATUS.REVIEW_PENDING || req.status === REQ_STATUS.DEV_PENDING || req.status === REQ_STATUS.REJECTED || req.status === REQ_STATUS.COMPLETED) && (
                    <Button
                      icon={<IconDelete />}
                      type="danger"
                      theme="borderless"
                      onClick={() =>
                        Modal.confirm({
                          title: `确认将需求 #${req.id} 移入回收站？`,
                          content: '删除后可在回收站恢复。',
                          onOk: () => runDirectAction(() => api.deleteRequirement(req.id), '已移入回收站'),
                        })
                      }
                    >
                      删除
                    </Button>
                  )
                )}
              </Space>

              <Button icon={<IconRefresh />} theme="borderless" onClick={load} />
            </div>

            {pendingBypasses.length > 0 && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                {pendingBypasses.map((bp) => {
                  let parsedItems: { key?: string; label?: string; reason?: string }[] = [];
                  try {
                    const arr = JSON.parse(bp.items_json || '[]');
                    if (Array.isArray(arr)) parsedItems = arr;
                  } catch {
                    // ignore
                  }
                  return (
                    <Banner
                      key={bp.id}
                      type="danger"
                      fullMode={false}
                      closeIcon={null}
                      title={`AI 工作流高危权限待审批（申请 #${bp.id} · 会话 ${bp.session_name || '-'}）`}
                      description={
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 4 }}>
                          {parsedItems.length > 0 ? (
                            parsedItems.map((it, idx) => (
                              <div key={idx} style={{ fontSize: 12.5 }}>
                                • <b>{it.label || it.key}</b>：{it.reason || 'AI 请求越权执行该动作'}
                              </div>
                            ))
                          ) : (
                            <div style={{ fontSize: 12.5 }}>AI 请求人工批准高危操作后继续执行</div>
                          )}
                          <Space>
                            <Button
                              size="small"
                              theme="solid"
                              type="primary"
                              loading={decidingBypassId === bp.id}
                              onClick={() => handleDecideBypass(bp, 'approved')}
                            >
                              批准并自动续跑工作流
                            </Button>
                            <Button
                              size="small"
                              type="danger"
                              theme="light"
                              loading={decidingBypassId === bp.id}
                              onClick={() => handleDecideBypass(bp, 'rejected')}
                            >
                              拒绝
                            </Button>
                          </Space>
                        </div>
                      }
                    />
                  );
                })}
              </div>
            )}

            {req.ai_locked && (
              <Banner
                type="info"
                description="本需求处于 AI 开发锁定状态，需求正文暂不可直接修改；可通过下方「补充信息」实时追加变更。"
              />
            )}

            {(detail.project.test_env_url || detail.project.test_start_cmd) && (
              <div
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 8,
                  padding: '10px 12px',
                  borderRadius: 8,
                  background:
                    detail.project.test_status === 'unhealthy'
                      ? 'rgba(245, 63, 63, 0.08)'
                      : req.status === REQ_STATUS.TESTING
                        ? 'rgba(0, 180, 42, 0.08)'
                        : 'var(--semi-color-fill-0)',
                  border:
                    detail.project.test_status === 'unhealthy'
                      ? '1px solid rgba(245, 63, 63, 0.35)'
                      : req.status === REQ_STATUS.TESTING
                        ? '1px solid rgba(0, 180, 42, 0.25)'
                        : '1px solid var(--semi-color-border)',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
                  <Space spacing={6} wrap>
                    <Tag
                      size="small"
                      type="solid"
                      color={
                        detail.project.test_status === 'healthy'
                          ? 'green'
                          : detail.project.test_status === 'unhealthy'
                            ? 'red'
                            : detail.project.test_status === 'starting'
                              ? 'blue'
                              : 'grey'
                      }
                    >
                      {detail.project.test_status === 'healthy'
                        ? '测试环境运行中'
                        : detail.project.test_status === 'unhealthy'
                          ? '测试环境启动异常'
                          : detail.project.test_status === 'starting'
                            ? '测试环境启动中...'
                            : detail.project.test_status === 'stopped'
                              ? '测试环境已停止'
                              : '状态未知'}
                    </Tag>
                    {detail.project.preferred_agent_id ? (
                      <Tag size="small" color="teal" type="light">
                        共享测试机 · {detail.project.preferred_agent_name || detail.project.preferred_agent_id}
                      </Tag>
                    ) : (
                      detail.project.test_env_url &&
                      /\/\/(127\.0\.0\.1|localhost)(:|\/|$)/i.test(detail.project.test_env_url) && (
                        <Tooltip content="未配置共享测试机，当前地址仅运行服务的本机可打开；多人验收请在项目设置中配置「远端 Git + 共享测试机」。">
                          <Tag size="small" color="amber" type="light">仅本机 (127.0.0.1)</Tag>
                        </Tooltip>
                      )
                    )}
                    {detail.project.auto_deploy_test && (
                      <Tag size="small" color="teal" type="light">开发完成自动启测试</Tag>
                    )}
                    {detail.project.test_env_url && (
                      <Typography.Text size="small" type="secondary">
                        {detail.project.test_env_url}
                      </Typography.Text>
                    )}
                  </Space>
                  <Space spacing={6} wrap>
                    {detail.project.test_env_url && (
                      <Button
                        size="small"
                        theme="solid"
                        type="secondary"
                        icon={<IconExternalOpen />}
                        onClick={() => window.open(detail.project.test_env_url, '_blank', 'noopener,noreferrer')}
                      >
                        打开测试环境
                      </Button>
                    )}
                    {detail.project.test_start_cmd && (
                      <Button
                        size="small"
                        theme="light"
                        icon={<IconPlay />}
                        loading={deployingTest}
                        onClick={async () => {
                          setDeployingTest(true);
                          try {
                            const res = await api.deployTestEnv(detail.project.id, req.id, `需求 #${req.id} 详情页手动重启测试环境`);
                            Toast.success(`已触发测试环境启动/重启（会话 ${res.session_name}），正在自动探测状态`);
                            load();
                          } finally {
                            setDeployingTest(false);
                          }
                        }}
                      >
                        重启测试
                      </Button>
                    )}
                    {detail.project.test_stop_cmd && (
                      <Button
                        size="small"
                        type="warning"
                        theme="borderless"
                        icon={<IconStop />}
                        onClick={async () => {
                          await api.stopTestEnv(detail.project.id, req.id);
                          Toast.success('已停止测试环境');
                          load();
                        }}
                      >
                        停止
                      </Button>
                    )}
                    {(detail.project.test_health_url || detail.project.test_env_url) && (
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconRefresh />}
                        loading={checkingHealth}
                        onClick={async () => {
                          setCheckingHealth(true);
                          try {
                            const res = await api.checkTestHealth(detail.project.id, req.id);
                            if (res.healthy) Toast.success(`测试环境健康 (${res.test_status_msg})`);
                            else Toast.error(`测试环境异常：${res.test_status_msg}`);
                            load();
                          } finally {
                            setCheckingHealth(false);
                          }
                        }}
                      >
                        探测
                      </Button>
                    )}
                    {(detail.project.test_session_name || detail.project.test_start_cmd) && (
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconTerminal />}
                        onClick={() => {
                          const sess = detail.project.test_session_name || `${detail.project.code || `p${detail.project.id}`}-test`;
                          onClose();
                          navigate(`/exec?session=${encodeURIComponent(sess)}`);
                        }}
                      >
                        测试终端
                      </Button>
                    )}
                  </Space>
                </div>

                {detail.project.test_status === 'unhealthy' && (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                    {detail.project.test_status_msg && (
                      <pre
                        style={{
                          margin: 0,
                          padding: 8,
                          borderRadius: 6,
                          background: 'rgba(0,0,0,0.06)',
                          fontSize: 11,
                          maxHeight: 120,
                          overflow: 'auto',
                          whiteSpace: 'pre-wrap',
                        }}
                      >
                        {detail.project.test_status_msg}
                      </pre>
                    )}
                    <div>
                      <Button
                        size="small"
                        type="danger"
                        theme="solid"
                        icon={<IconAlertTriangle />}
                        loading={fixingTestErr}
                        onClick={async () => {
                          setFixingTestErr(true);
                          try {
                            const res = await api.fixTestError(req.id);
                            if (res.workflow_error) {
                              Toast.warning(`已回传报错并转开发，但自动启动工作流失败：${res.workflow_error}`);
                            } else {
                              Toast.success('已将测试环境启动报错自动回传 AI 并重新启动修复工作流！');
                            }
                            load();
                            onChanged();
                          } finally {
                            setFixingTestErr(false);
                          }
                        }}
                      >
                        把启动报错发给 AI 自动修复
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Metadata grid */}
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(3, 1fr)',
                gap: 10,
                background: 'var(--app-subtle-bg)',
                padding: 12,
                borderRadius: 8,
                fontSize: 13,
              }}
            >
              <div>项目：<b>{req.project_name}</b></div>
              <div>执行方式：<b>{EXEC_MODE_META[req.exec_mode]?.name || '自动'}</b></div>
              <div>点数 / 工期：<b>{req.billing_points} 点 / {req.estimated_days} 天</b></div>
              <div>发起人：{req.creator_name || '-'}</div>
              <div>开发人：{req.developer_name || '-'}</div>
              <div>功能区：{req.func_area_name || '待判定'}</div>
              <div>首次开工：{formatDateTime(req.dev_started_at)}</div>
              <div>开发完成：{formatDateTime(req.dev_done_at)}</div>
              <div>验收时间：{formatDateTime(req.tested_at)}</div>
            </div>

            {projectRepos.length > 0 && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <Typography.Text type="tertiary" size="small">涉及代码仓库：</Typography.Text>
                <Select
                  multiple
                  filter
                  size="small"
                  style={{ flex: 1, minWidth: 260 }}
                  placeholder="勾选本需求涉及的子仓库（支持跨仓同步分支与联动提交）"
                  value={req.repo_ids || []}
                  onChange={async (v) => {
                    const nextIds = (v as number[]) || [];
                    await runDirectAction(() => api.updateRequirement(req.id, { repo_ids: nextIds }), '已更新涉及代码仓库');
                  }}
                  optionList={projectRepos.map((r) => ({
                    value: r.id,
                    label: `${r.name} [${r.group_name || 'default'} · ${r.default_branch}]`,
                  }))}
                />
              </div>
            )}

            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4, fontSize: 12 }}>
                <span>整体开发进度</span>
                <span><b>{req.progress}%</b></span>
              </div>
              <Progress percent={req.progress} showInfo={false} />
            </div>

            {/* Personal Tags */}
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <Typography.Text type="tertiary" size="small">我的标记：</Typography.Text>
              {req.tags.map((t) => (
                <Tag key={t.id} color="blue" closable onClose={() => handleRemoveTag(t.name)}>
                  {t.name}
                </Tag>
              ))}
              <Input
                size="small"
                style={{ width: 130 }}
                placeholder="+ 新建/添加标记"
                value={tagInput}
                onChange={setTagInput}
                onEnterPress={handleAddTag}
              />
            </div>

            <Tabs type="line" activeKey={drawerTab} onChange={setDrawerTab}>
              {/* Stage 1: Requirement Definition (Body + Supplements + Modules + Prereqs + Attachments) */}
              <TabPane tab="① 需求定义" itemKey="content">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14, paddingTop: 12 }}>
                  {detail.supplements.length > 0 && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                      <Typography.Text strong>补充信息（与正文冲突时以补充为准）</Typography.Text>
                      {detail.supplements.map((s) => (
                        <div
                          key={s.id}
                          style={{
                            padding: 10,
                            borderLeft: '3px solid #f59e0b',
                            background: 'var(--app-subtle-bg)',
                            borderRadius: 6,
                          }}
                        >
                          <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginBottom: 6 }}>
                            {s.created_by_name} · {formatDateTime(s.created_at)}
                          </div>
                          <MarkdownView content={s.content_md} compact />
                        </div>
                      ))}
                    </div>
                  )}

                  <div>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <Typography.Text strong>需求正文</Typography.Text>
                      <Button size="small" theme="borderless" onClick={() => setShowRawBody((v) => !v)}>
                        {showRawBody ? '排版阅读' : '查看源码'}
                      </Button>
                    </div>
                    <div
                      style={{
                        marginTop: 6,
                        padding: '14px 16px',
                        background: 'var(--app-surface-bg)',
                        border: '1px solid var(--app-border)',
                        borderRadius: 8,
                        minHeight: 80,
                      }}
                    >
                      {showRawBody ? (
                        <pre style={{ margin: 0, whiteSpace: 'pre-wrap', fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12.5, lineHeight: 1.6 }}>
                          {req.body_md || '（无正文内容）'}
                        </pre>
                      ) : (
                        <MarkdownView content={req.body_md} emptyText="（无正文内容）" />
                      )}
                    </div>
                  </div>

                  <div>
                    <Typography.Text strong>追加补充信息</Typography.Text>
                    <div style={{ display: 'flex', gap: 8, marginTop: 8 }}>
                      <TextArea
                        rows={2}
                        placeholder="新增变更或澄清说明..."
                        value={supText}
                        onChange={setSupText}
                        style={{ flex: 1 }}
                      />
                      <Button theme="solid" onClick={handleAddSupplement} disabled={!supText.trim()}>
                        提交补充
                      </Button>
                    </div>
                  </div>

                  {/* Collapsible Sub-Sections: Modules / Prereqs / Attachments */}
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                    {/* Modules */}
                    <div style={{ border: '1px solid var(--app-border)', borderRadius: 8, padding: '8px 12px', background: 'var(--app-subtle-bg)' }}>
                      <div
                        style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer' }}
                        onClick={() => setShowModulesSec((v) => !v)}
                      >
                        <Space spacing={6}>
                          <Typography.Text strong size="small">功能模块拆解</Typography.Text>
                          <Tag size="small" color={detail.modules.length > 0 ? 'blue' : 'grey'} type="light">{detail.modules.length}</Tag>
                        </Space>
                        {showModulesSec ? <IconChevronUp size="small" /> : <IconChevronDown size="small" />}
                      </div>
                      <Collapsible isOpen={showModulesSec}>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 10 }}>
                          {detail.modules.map((m) => (
                            <div
                              key={m.id}
                              style={{
                                border: '1px solid var(--app-border)',
                                borderRadius: 8,
                                padding: 10,
                                background: 'var(--app-surface-bg)',
                                display: 'flex',
                                flexDirection: 'column',
                                gap: 6,
                              }}
                            >
                              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                                <div>
                                  <b>{m.name}</b>
                                  <Typography.Text type="tertiary" size="small" style={{ marginLeft: 8 }}>
                                    {m.billing_points} 点 · {m.estimated_days} 天
                                  </Typography.Text>
                                </div>
                                <Space>
                                  {req.status === REQ_STATUS.IN_DEV && (
                                    <Button
                                      size="small"
                                      theme="light"
                                      onClick={() =>
                                        runDirectAction(
                                          () => api.updateModuleProgress(m.id, m.progress >= 100 ? 50 : 100),
                                          `模块「${m.name}」进度已更新`
                                        )
                                      }
                                    >
                                      {m.progress >= 100 ? '设为 50%' : '标记 100%'}
                                    </Button>
                                  )}
                                  <Button
                                    size="small"
                                    type="danger"
                                    theme="borderless"
                                    icon={<IconDelete />}
                                    onClick={() => runDirectAction(() => api.deleteModule(m.id), '已删除模块')}
                                  />
                                </Space>
                              </div>
                              <Progress percent={m.progress} showInfo />
                            </div>
                          ))}
                          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                            <Input size="small" placeholder="新增模块名称" value={modName} onChange={setModName} style={{ flex: 1 }} />
                            <InputNumber size="small" prefix="点" min={0} step={0.5} value={modPts} onChange={(v) => setModPts(Number(v || 0))} style={{ width: 92 }} />
                            <InputNumber size="small" prefix="天" min={0} step={0.5} value={modDays} onChange={(v) => setModDays(Number(v || 0))} style={{ width: 88 }} />
                            <Button size="small" icon={<IconPlus />} theme="solid" onClick={handleAddModule} disabled={!modName.trim()}>
                              添加
                            </Button>
                          </div>
                        </div>
                      </Collapsible>
                    </div>

                    {/* Prerequisites */}
                    <div style={{ border: '1px solid var(--app-border)', borderRadius: 8, padding: '8px 12px', background: 'var(--app-subtle-bg)' }}>
                      <div
                        style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer' }}
                        onClick={() => setShowPrereqsSec((v) => !v)}
                      >
                        <Space spacing={6}>
                          <Typography.Text strong size="small">上下游前置依赖</Typography.Text>
                          <Tag size="small" color={detail.prereqs.length > 0 ? 'amber' : 'grey'} type="light">
                            上游 {detail.prereqs.length} / 下游 {detail.downstream_reqs.length}
                          </Tag>
                        </Space>
                        {showPrereqsSec ? <IconChevronUp size="small" /> : <IconChevronDown size="small" />}
                      </div>
                      <Collapsible isOpen={showPrereqsSec}>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 10 }}>
                          <div style={{ display: 'flex', gap: 8 }}>
                            <Select
                              multiple
                              filter
                              size="small"
                              style={{ flex: 1 }}
                              placeholder="选择同项目的前置需求"
                              value={prereqVal}
                              onChange={(v) => setPrereqVal(v as number[])}
                              optionList={projectReqs.map((r) => ({
                                value: r.id,
                                label: `#${r.id} [${REQ_STATUS_META[r.status]?.name}] ${r.title}`,
                              }))}
                            />
                            <Button size="small" theme="solid" onClick={handleSavePrereqs}>
                              保存前置
                            </Button>
                          </div>
                          {detail.prereqs.length > 0 && (
                            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
                              <Typography.Text type="tertiary" size="small">上游：</Typography.Text>
                              {detail.prereqs.map((p) => (
                                <Tag key={p.id} color="amber" style={{ cursor: 'pointer' }} onClick={() => onSelectReq?.(p.id)}>
                                  #{p.id} {p.title} ({REQ_STATUS_META[p.status]?.name})
                                </Tag>
                              ))}
                            </div>
                          )}
                          {detail.downstream_reqs.length > 0 && (
                            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
                              <Typography.Text type="tertiary" size="small">下游：</Typography.Text>
                              {detail.downstream_reqs.map((d) => (
                                <Tag key={d.id} color="green" style={{ cursor: 'pointer' }} onClick={() => onSelectReq?.(d.id)}>
                                  #{d.id} {d.title} ({REQ_STATUS_META[d.status]?.name})
                                </Tag>
                              ))}
                            </div>
                          )}
                        </div>
                      </Collapsible>
                    </div>

                    {/* Attachments */}
                    <div style={{ border: '1px solid var(--app-border)', borderRadius: 8, padding: '8px 12px', background: 'var(--app-subtle-bg)' }}>
                      <div
                        style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer' }}
                        onClick={() => setShowAttachSec((v) => !v)}
                      >
                        <Space spacing={6}>
                          <Typography.Text strong size="small">附件与原型资料</Typography.Text>
                          <Tag size="small" color={detail.attachments.length > 0 ? 'cyan' : 'grey'} type="light">{detail.attachments.length}</Tag>
                        </Space>
                        {showAttachSec ? <IconChevronUp size="small" /> : <IconChevronDown size="small" />}
                      </div>
                      <Collapsible isOpen={showAttachSec}>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 10 }}>
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                            <Upload
                              action=""
                              customRequest={async ({ fileInstance, onSuccess, onError }) => {
                                try {
                                  await api.uploadAttachment(fileInstance, req.id);
                                  Toast.success('附件上传成功');
                                  onSuccess({});
                                  load();
                                } catch {
                                  onError({ status: 400 });
                                }
                              }}
                              showUploadList={false}
                            >
                              <Button size="small" icon={<IconUpload />} theme="light">
                                上传附件
                              </Button>
                            </Upload>
                            {detail.attachments.length > 0 && (
                              <Button
                                size="small"
                                icon={<IconDownload />}
                                theme="light"
                                type="primary"
                                loading={downloadingZip}
                                onClick={handleDownloadBundle}
                              >
                                打包下载全部 ({detail.attachments.length})
                              </Button>
                            )}
                          </div>
                          {detail.attachments.length === 0 ? (
                            <Typography.Text type="tertiary" size="small">暂无上传附件</Typography.Text>
                          ) : (
                            detail.attachments.map((a) => (
                              <div
                                key={a.id}
                                style={{
                                  display: 'flex',
                                  justifyContent: 'space-between',
                                  alignItems: 'center',
                                  padding: '6px 10px',
                                  background: 'var(--app-surface-bg)',
                                  border: '1px solid var(--app-border)',
                                  borderRadius: 6,
                                }}
                              >
                                <div>
                                  <b style={{ fontSize: 12.5 }}>{a.file_name}</b>
                                  <Typography.Text type="tertiary" size="small" style={{ marginLeft: 8 }}>
                                    {(a.size_bytes / 1024).toFixed(1)} KB
                                  </Typography.Text>
                                </div>
                                <Space>
                                  <Button size="small" icon={<IconEyeOpened />} onClick={() => setPreviewAtt(a)}>
                                    预览
                                  </Button>
                                  <Button
                                    size="small"
                                    icon={<IconDownload />}
                                    onClick={() => window.open(`/api/v1/files/${a.file_key}?download=1`, '_blank')}
                                  >
                                    下载
                                  </Button>
                                </Space>
                              </div>
                            ))
                          )}
                        </div>
                      </Collapsible>
                    </div>
                  </div>
                </div>
              </TabPane>

              {/* Stage 2: AI Development + Embedded Terminal Log + Complex Parallel */}
              <TabPane tab="② AI 开发与终端" itemKey="dev">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <RequirementWorkflowPanel reqId={req.id} onChanged={() => { load(); onChanged(); }} />
                  <div style={{ border: '1px solid var(--app-border)', borderRadius: 8, padding: '8px 12px', background: 'var(--app-subtle-bg)' }}>
                    <div
                      style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer' }}
                      onClick={() => setShowComplexSec((v) => !v)}
                    >
                      <Space spacing={6}>
                        <Typography.Text strong size="small">高级：复杂功能多泳道并行开发</Typography.Text>
                        {req.exec_mode === 2 && <Tag size="small" color="purple" type="light">并行模式</Tag>}
                      </Space>
                      {showComplexSec ? <IconChevronUp size="small" /> : <IconChevronDown size="small" />}
                    </div>
                    <Collapsible isOpen={showComplexSec}>
                      <RequirementComplexPanel reqId={req.id} onChanged={() => { load(); onChanged(); }} />
                    </Collapsible>
                  </div>
                </div>
              </TabPane>

              {/* Stage 3: Code Diff + Self-Test & Acceptance */}
              <TabPane tab={`③ 代码与自测验收 (${detail.test_reports?.length || 0})`} itemKey="verify">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14, paddingTop: 12 }}>
                  {/* Quick One-Click Self-Test Strip */}
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      flexWrap: 'wrap',
                      gap: 8,
                      padding: '10px 12px',
                      borderRadius: 8,
                      background: 'var(--semi-color-primary-light-default)',
                      border: '1px solid var(--semi-color-primary-light-active)',
                    }}
                  >
                    <Space spacing={6}>
                      <IconTickCircle style={{ color: 'var(--semi-color-primary)' }} />
                      <span style={{ fontSize: 12.5, fontWeight: 600 }}>一站式自测与验收</span>
                      <Typography.Text type="secondary" size="small">
                        可直接触发项目自动化回归并在此查看代码 Diff 与验收报告
                      </Typography.Text>
                    </Space>
                    <Space spacing={6}>
                      <Button
                        size="small"
                        theme="solid"
                        type="primary"
                        icon={<IconPlay />}
                        loading={runningSelfTest}
                        onClick={async () => {
                          setRunningSelfTest(true);
                          try {
                            const res = await api.qaRunTests(detail.project.id, {
                              requirement_id: req.id,
                            });
                            if (res.job) notifyJobStarted(res.job);
                            Toast.success('已触发本需求自动化回归自测，完成后自动更新验收报告');
                            load();
                          } finally {
                            setRunningSelfTest(false);
                          }
                        }}
                      >
                        一键运行自动化自测
                      </Button>
                      <Button
                        size="small"
                        theme="light"
                        onClick={() => {
                          onClose();
                          navigate(`/projects/${detail.project.id}?view=qa`);
                        }}
                      >
                        测试中心 ↗
                      </Button>
                    </Space>
                  </div>

                  <RequirementGitDiffTab reqId={req.id} reqTitle={req.title} onCommitted={() => { load(); onChanged(); }} />
                  <Divider margin="4px" />
                  <RequirementTestReportsTab reqId={req.id} initialReports={detail.test_reports} onUpdated={load} />
                </div>
              </TabPane>

              {/* Stage 4: Timeline */}
              <TabPane tab={`④ 动态记录 (${detail.history.length})`} itemKey="history">
                <div style={{ paddingTop: 14 }}>
                  <Timeline>
                    {detail.history.map((h) => (
                      <Timeline.Item key={h.id} time={formatDateTime(h.created_at)}>
                        <b>{h.created_by_name}</b> · {ACTION_LABELS[h.action] || h.action}
                        {h.from_status !== h.to_status && h.to_status > 0 && (
                          <Tag size="small" style={{ marginLeft: 8 }} color={REQ_STATUS_META[h.to_status]?.color}>
                            {REQ_STATUS_META[h.to_status]?.name}
                          </Tag>
                        )}
                        {h.note && <div style={{ marginTop: 4, color: 'var(--semi-color-text-1)' }}>{h.note}</div>}
                      </Timeline.Item>
                    ))}
                  </Timeline>
                </div>
              </TabPane>
            </Tabs>
          </div>
        )}
      </SideSheet>

      <Modal
        title={actionModal?.title}
        visible={!!actionModal}
        onCancel={() => setActionModal(null)}
        onOk={handleConfirmAction}
        confirmLoading={busy}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {actionModal?.type === 'progress' && (
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>当前进度（0~100%，100% 自动完结开发）</div>
              <InputNumber min={0} max={100} value={progressVal} onChange={(v) => setProgressVal(Number(v || 0))} style={{ width: '100%' }} />
            </div>
          )}
          <TextArea
            rows={4}
            placeholder={actionModal?.requireNote ? '请填写原因（必填）' : '填写说明（选填）'}
            value={actionNote}
            onChange={setActionNote}
          />
          {actionModal?.type === 'test_confirm' && (
            <div style={{ border: '1px solid var(--semi-color-border)', borderRadius: 8, padding: '8px 12px', background: 'var(--semi-color-fill-0)', display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div
                style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer' }}
                onClick={() => setShowAcceptAdvanced((v) => !v)}
              >
                <Space spacing={5} wrap>
                  <Typography.Text strong size="small">自动提交与沉淀偏好（已记住上次选择）</Typography.Text>
                  {confirmAutoCommit && <Tag size="small" color="blue" type="light">自动 Commit</Tag>}
                  {confirmMergeDef && <Tag size="small" color="cyan" type="light">合并主分支</Tag>}
                  {confirmAutoPush && <Tag size="small" color="purple" type="light">自动 Push</Tag>}
                  {confirmSyncPRD && <Tag size="small" color="teal" type="light">反哺 PRD</Tag>}
                  {(detail?.pending_qa_case_count || 0) > 0 && confirmPromoteQA && <Tag size="small" color="green" type="light">晋升用例</Tag>}
                  {(detail?.pending_qa_case_count || 0) === 0 && (detail?.total_qa_case_count || 0) === 0 && confirmGenQA && (
                    <Tag size="small" color="green" type="light">沉淀用例</Tag>
                  )}
                </Space>
                <Button size="small" theme="borderless" icon={showAcceptAdvanced ? <IconChevronUp /> : <IconChevronDown />}>
                  {showAcceptAdvanced ? '收起' : '调整'}
                </Button>
              </div>
              <Collapsible isOpen={showAcceptAdvanced}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingTop: 6 }}>
                  <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-primary-light-default)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                    <Checkbox checked={confirmSyncPRD} onChange={(e) => setConfirmSyncPRD(!!e.target.checked)}>
                      后台同步本次交付变更到项目全景 PRD（AI 自动反哺活文档）
                    </Checkbox>
                    {(detail?.pending_qa_case_count || 0) > 0 ? (
                      <>
                        <Checkbox checked={confirmPromoteQA} onChange={(e) => setConfirmPromoteQA(!!e.target.checked)}>
                          将本需求已生成的 {detail?.pending_qa_case_count} 条 AI 待审用例晋升为正式回归用例
                        </Checkbox>
                        {confirmPromoteQA && (
                          <div style={{ paddingLeft: 22 }}>
                            <Checkbox checked={confirmAddToSmoke} onChange={(e) => setConfirmAddToSmoke(!!e.target.checked)}>
                              同时加入项目 P0 冒烟门禁套件
                            </Checkbox>
                          </div>
                        )}
                      </>
                    ) : (detail?.total_qa_case_count || 0) === 0 ? (
                      <Checkbox checked={confirmGenQA} onChange={(e) => setConfirmGenQA(!!e.target.checked)}>
                        后台为本需求沉淀自动化回归测试用例（结合本次代码变更）
                      </Checkbox>
                    ) : null}
                  </div>
                  {(detail?.project.local_workdir || detail?.project.git_url) && (
                    <div style={{ padding: 10, borderRadius: 8, background: 'var(--semi-color-bg-2)', border: '1px solid var(--semi-color-border)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                      <Checkbox checked={confirmAutoCommit} onChange={(e) => setConfirmAutoCommit(!!e.target.checked)}>
                        验收通过时自动 Git Commit 本地仓库代码
                      </Checkbox>
                      {confirmAutoCommit && (
                        <>
                          <Input
                            size="small"
                            value={confirmCommitMsg}
                            onChange={setConfirmCommitMsg}
                            placeholder="Commit 说明"
                          />
                          <Space spacing={14}>
                            <Checkbox checked={confirmAutoPush} onChange={(e) => setConfirmAutoPush(!!e.target.checked)}>
                              同步 git push 到远端
                            </Checkbox>
                            <Checkbox checked={confirmMergeDef} onChange={(e) => setConfirmMergeDef(!!e.target.checked)}>
                              合并回默认分支 ({detail.project.default_branch || 'main'})
                            </Checkbox>
                          </Space>
                        </>
                      )}
                    </div>
                  )}
                </div>
              </Collapsible>
            </div>
          )}
        </div>
      </Modal>
      <Modal
        title={previewAtt ? `附件预览：${previewAtt.file_name}` : ''}
        visible={!!previewAtt}
        onCancel={() => setPreviewAtt(null)}
        footer={null}
        width={760}
      >
        {previewAtt && (
          previewAtt.mime_type?.startsWith('image/') ? (
            <img
              src={`/api/v1/files/${previewAtt.file_key}`}
              alt={previewAtt.file_name}
              style={{ maxWidth: '100%', maxHeight: '70vh', display: 'block', margin: '0 auto', borderRadius: 6 }}
            />
          ) : (
            <iframe
              title={previewAtt.file_name}
              src={`/api/v1/files/${previewAtt.file_key}`}
              style={{ width: '100%', height: '65vh', border: '1px solid var(--semi-color-border)', borderRadius: 6 }}
            />
          )
        )}
      </Modal>
      <SmartChatPreviewModal chatId={previewChatId} onClose={() => setPreviewChatId(null)} />
    </>
  );
};
