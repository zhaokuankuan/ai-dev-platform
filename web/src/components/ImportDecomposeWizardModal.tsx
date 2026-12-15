import React, { useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Checkbox,
  Input,
  Modal,
  Progress,
  Select,
  Space,
  Spin,
  Steps,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconBolt,
  IconFile,
  IconPlay,
  IconTickCircle,
  IconUpload,
} from '@douyinfe/semi-icons';
import {
  api,
  DecomposedReqItem,
  DecomposeResult,
  notifyJobStarted,
  ProjectEpic,
  ProjectItem,
} from '../api/client';

interface Props {
  visible: boolean;
  projects: ProjectItem[];
  defaultProjectId?: number;
  onClose: () => void;
  onCompleted?: (info: { projectId: number; startedDev: boolean; firstReqId?: number }) => void;
}

export const ImportDecomposeWizardModal: React.FC<Props> = ({
  visible,
  projects,
  defaultProjectId,
  onClose,
  onCompleted,
}) => {
  const [step, setStep] = useState(0);
  const [projectId, setProjectId] = useState<number>(0);
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [file, setFile] = useState<File | null>(null);
  const [importMode, setImportMode] = useState<'merge' | 'overwrite'>('merge');
  const [extraPrompt, setExtraPrompt] = useState('');

  // Step 1 running progress
  const [stageLabel, setStageLabel] = useState('');
  const [progressPct, setProgressPct] = useState(15);
  const [runningError, setRunningError] = useState('');
  const [importJobId, setImportJobId] = useState<number | null>(null);
  const [decJobId, setDecJobId] = useState<number | null>(null);

  // Step 2 commit review
  const [items, setItems] = useState<DecomposedReqItem[]>([]);
  const [selectedIdx, setSelectedIdx] = useState<number[]>([]);
  const [createEpic, setCreateEpic] = useState(true);
  const [targetEpicId, setTargetEpicId] = useState<number>(0);
  const [epicTitle, setEpicTitle] = useState('');
  const [epicVersion, setEpicVersion] = useState('V1.0');
  const [epicGoal, setEpicGoal] = useState('');
  const [committing, setCommitting] = useState(false);

  useEffect(() => {
    if (!visible) return;
    const pid = defaultProjectId || projects[0]?.id || 0;
    setProjectId(pid);
    setStep(0);
    setFile(null);
    setExtraPrompt('');
    setRunningError('');
    setImportJobId(null);
    setDecJobId(null);
    setItems([]);
    setSelectedIdx([]);
    if (pid > 0) {
      api.planListEpics(pid).then((r) => setEpics(r.items || [])).catch(() => setEpics([]));
    }
  }, [visible, defaultProjectId, projects]);

  useEffect(() => {
    if (!visible || !projectId) return;
    api.planListEpics(projectId).then((r) => setEpics(r.items || [])).catch(() => setEpics([]));
  }, [visible, projectId]);

  const applyDecomposeResult = (res: DecomposeResult) => {
    const reqs = res.requirements || [];
    setItems(reqs);
    setSelectedIdx(reqs.map((r, i) => r.index || i + 1));
    if (res.suggested_epic?.title) {
      setCreateEpic(true);
      setEpicTitle(res.suggested_epic.title);
      setEpicVersion(res.suggested_epic.version_tag || 'V1.0');
      setEpicGoal(res.suggested_epic.goal_md || '');
    } else if (epics.length > 0) {
      setCreateEpic(false);
      setTargetEpicId(epics[0].id);
    } else {
      setCreateEpic(true);
      setEpicTitle('核心业务迭代');
      setEpicVersion('V1.0');
    }
    setStep(2);
  };

  // Poll Import Job -> auto-chain AI Decompose Job -> auto-open Step 2
  useEffect(() => {
    if (!visible || step !== 1) return;
    if (!importJobId && !decJobId) return;

    const timer = window.setInterval(async () => {
      try {
        if (importJobId) {
          const j = await api.getJob(importJobId, true);
          if (j.progress_msg) setStageLabel(j.progress_msg);
          if (j.status === 'succeeded') {
            setImportJobId(null);
            setProgressPct(55);
            setStageLabel('文档已融合至全景 PRD，正在自动启动 AI 拆解子需求与前置依赖链...');
            const decRes = await api.planAIDecompose(projectId, {
              extra_prompt: extraPrompt.trim() || undefined,
            });
            notifyJobStarted(decRes.job);
            setDecJobId(decRes.job.id);
          } else if (j.status === 'failed') {
            setImportJobId(null);
            setRunningError(j.error_msg || '文档解析任务失败，请重试');
          }
        } else if (decJobId) {
          const j = await api.getJob<DecomposeResult>(decJobId, true);
          if (j.progress_msg) setStageLabel(j.progress_msg);
          setProgressPct((p) => (p < 90 ? p + 5 : p));
          if (j.status === 'succeeded' && j.result) {
            setDecJobId(null);
            setProgressPct(100);
            Toast.success(`拆解完成：共生成 ${j.result.requirements?.length || 0} 条带依赖链的需求`);
            applyDecomposeResult(j.result);
          } else if (j.status === 'failed') {
            setDecJobId(null);
            setRunningError(j.error_msg || 'AI 拆解失败，请重试');
          }
        }
      } catch {
        // ignore transient poll errors
      }
    }, 2200);

    return () => window.clearInterval(timer);
  }, [visible, step, importJobId, decJobId, projectId, extraPrompt]); // eslint-disable-line react-hooks/exhaustive-deps

  const handleStartPipeline = async () => {
    if (!projectId) {
      Toast.warning('请先选择目标项目');
      return;
    }
    setRunningError('');
    setStep(1);
    try {
      if (file) {
        setProgressPct(15);
        setStageLabel(`正在上传并解析「${file.name}」，归类融合至项目 5 大全景 PRD 章节...`);
        const res = await api.planImportDoc(projectId, file, importMode);
        notifyJobStarted(res.job);
        setImportJobId(res.job.id);
      } else {
        setProgressPct(45);
        setStageLabel('正在读取项目全景 PRD 与已有需求，AI 拆解原子需求与依赖链...');
        const decRes = await api.planAIDecompose(projectId, {
          extra_prompt: extraPrompt.trim() || undefined,
        });
        notifyJobStarted(decRes.job);
        setDecJobId(decRes.job.id);
      }
    } catch (e: any) {
      setRunningError(e?.message || '启动任务失败');
    }
  };

  const handleCommit = async (startDev: boolean) => {
    const chosen = items.filter((it, idx) => selectedIdx.includes(it.index || idx + 1));
    if (chosen.length === 0) {
      Toast.warning('请至少勾选一条需求');
      return;
    }
    setCommitting(true);
    try {
      const res = await api.planBatchCommit(projectId, {
        epic_id: createEpic ? 0 : targetEpicId,
        create_epic: createEpic,
        epic_title: epicTitle.trim() || '新建版本迭代',
        epic_version_tag: epicVersion.trim() || 'V1.0',
        epic_goal_md: epicGoal.trim(),
        epic_priority: 'P1',
        submit_immediately: true,
        start_dev_immediately: startDev,
        items: chosen,
      });
      if (startDev) {
        const started = res.started_workflows || 0;
        const warns = res.workflow_warnings || [];
        if (warns.length > 0 && started === 0) {
          Toast.warning(`已入库 ${res.count} 条需求并置为开发中，但自动启动工作流提示：${warns[0]}`);
        } else {
          Toast.success(
            `已一键入库 ${res.count} 条需求（${res.prereq_links} 条依赖），已自动启动 ${started} 条就绪需求的 AI 开发！`
          );
        }
      } else {
        Toast.success(`已入库 ${res.count} 条需求（含 ${res.prereq_links} 条依赖）到需求看板`);
      }
      onClose();
      onCompleted?.({
        projectId,
        startedDev: startDev,
        firstReqId: res.requirements?.[0]?.id,
      });
    } finally {
      setCommitting(false);
    }
  };

  return (
    <Modal
      title="导入需求文档 → AI 拆解 → 一键开工"
      visible={visible}
      onCancel={onClose}
      footer={null}
      width={780}
      bodyStyle={{ maxHeight: '78vh', overflowY: 'auto' }}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <Steps type="basic" size="small" current={step}>
          <Steps.Step title="上传文档 / 选项目" description="支持 .md / .docx 或直接拆 PRD" />
          <Steps.Step title="自动解析与拆解" description="更新全景 PRD 并规划 DAG 依赖" />
          <Steps.Step title="勾选入库并开工" description="一键进看板或直接启动 AI 开发" />
        </Steps>

        {/* Step 0: Input */}
        {step === 0 && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <Banner
              type="info"
              fullMode={false}
              description="一步打通「导入文档 → 更新全景 PRD → AI 拆解带依赖子需求 → 批量入库并启动开发」，无需跨页面来回跳转与手动建史诗。"
            />
            <div>
              <div style={{ fontSize: 12.5, fontWeight: 500, marginBottom: 4 }}>目标项目 *</div>
              <Select
                style={{ width: '100%' }}
                filter
                value={projectId || undefined}
                onChange={(v) => setProjectId(Number(v) || 0)}
                optionList={projects.map((p) => ({ value: p.id, label: `${p.name}${p.code ? ` (${p.code})` : ''}` }))}
              />
            </div>

            <div
              style={{
                padding: 16,
                borderRadius: 10,
                border: '1.5px dashed var(--app-border-strong)',
                background: 'var(--app-subtle-bg)',
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                gap: 8,
              }}
            >
              <IconUpload style={{ fontSize: 26, color: 'var(--app-primary)' }} />
              <div style={{ fontSize: 13, fontWeight: 600 }}>
                {file ? `已选择文档：${file.name} (${(file.size / 1024).toFixed(1)} KB)` : '上传需求文档（可选：.md / .docx / .doc / .txt）'}
              </div>
              <Typography.Text type="tertiary" size="small">
                上传后自动融合到全景 PRD 并衔接 AI 拆解；若项目已有全景 PRD，也可留空直接拆解
              </Typography.Text>
              <Space>
                <label
                  style={{
                    cursor: 'pointer',
                    padding: '5px 14px',
                    borderRadius: 6,
                    background: 'var(--semi-color-primary)',
                    color: '#fff',
                    fontSize: 12.5,
                    fontWeight: 500,
                  }}
                >
                  选择文档文件
                  <input
                    type="file"
                    accept=".md,.markdown,.docx,.doc,.txt"
                    style={{ display: 'none' }}
                    onChange={(e) => setFile(e.target.files?.[0] || null)}
                  />
                </label>
                {file && (
                  <Button size="small" theme="borderless" type="danger" onClick={() => setFile(null)}>
                    清除文件
                  </Button>
                )}
              </Space>
            </div>

            {file && (
              <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                <span style={{ fontSize: 12.5 }}>PRD 写入方式：</span>
                <Select
                  size="small"
                  style={{ width: 240 }}
                  value={importMode}
                  onChange={(v) => setImportMode(v === 'overwrite' ? 'overwrite' : 'merge')}
                  optionList={[
                    { value: 'merge', label: '智能增量融合（保留原有章节内容）' },
                    { value: 'overwrite', label: '以此文档覆盖重写全景 PRD' },
                  ]}
                />
              </div>
            )}

            <div>
              <div style={{ fontSize: 12.5, fontWeight: 500, marginBottom: 4 }}>拆解粒度与重点要求（可选）</div>
              <TextArea
                rows={2}
                value={extraPrompt}
                onChange={setExtraPrompt}
                placeholder="如：仅拆出 V1.0 核心 MVP 闭环，按每个需求 1~2 天粒度拆分，先数据层与接口再前端页面"
              />
            </div>

            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, paddingTop: 4 }}>
              <Button onClick={onClose}>取消</Button>
              <Button theme="solid" type="primary" icon={<IconBolt />} onClick={handleStartPipeline}>
                {file ? '上传解析并自动 AI 拆解 →' : '直接基于全景 PRD 启动拆解 →'}
              </Button>
            </div>
          </div>
        )}

        {/* Step 1: Running Pipeline */}
        {step === 1 && (
          <div
            style={{
              padding: '28px 20px',
              borderRadius: 10,
              background: 'var(--app-subtle-bg)',
              border: '1px solid var(--app-border)',
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              gap: 14,
              textAlign: 'center',
            }}
          >
            {runningError ? (
              <>
                <Banner type="danger" fullMode={false} description={runningError} style={{ width: '100%' }} />
                <Space>
                  <Button onClick={() => setStep(0)}>返回修改</Button>
                  <Button theme="solid" onClick={handleStartPipeline}>重试</Button>
                </Space>
              </>
            ) : (
              <>
                <Spin size="large" />
                <div style={{ fontSize: 14, fontWeight: 600 }}>
                  {importJobId ? '阶段 1/2：AI 正在解析文档并补充全景 PRD...' : '阶段 2/2：AI 正在拆解原子需求与依赖链...'}
                </div>
                <Typography.Text type="secondary" size="small" style={{ maxWidth: 520 }}>
                  {stageLabel}
                </Typography.Text>
                <div style={{ width: '80%', maxWidth: 460 }}>
                  <Progress percent={progressPct} showInfo />
                </div>
                <Typography.Text type="tertiary" size="small">
                  拆解完成后将自动跳至第 3 步预览清单；您也可以先关闭弹窗，任务会在右上角「后台任务」继续执行。
                </Typography.Text>
              </>
            )}
          </div>
        )}

        {/* Step 2: Review & Commit / Start Dev */}
        {step === 2 && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div
              style={{
                padding: 10,
                borderRadius: 8,
                background: 'var(--app-subtle-bg)',
                border: '1px solid var(--app-border)',
                display: 'flex',
                flexDirection: 'column',
                gap: 8,
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
                <Checkbox checked={createEpic} onChange={(e) => setCreateEpic(!!e.target.checked)}>
                  自动创建归属史诗 / 版本里程碑
                </Checkbox>
                {!createEpic && epics.length > 0 && (
                  <Select
                    size="small"
                    style={{ width: 260 }}
                    value={targetEpicId || undefined}
                    onChange={(v) => setTargetEpicId(Number(v) || 0)}
                    optionList={epics.map((ep) => ({ value: ep.id, label: `${ep.version_tag ? `[${ep.version_tag}] ` : ''}${ep.title}` }))}
                  />
                )}
              </div>
              {createEpic && (
                <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 8 }}>
                  <Input size="small" value={epicTitle} onChange={setEpicTitle} placeholder="史诗名称，如：V1.0 核心业务闭环" />
                  <Input size="small" value={epicVersion} onChange={setEpicVersion} placeholder="版本标签，如：V1.0" />
                </div>
              )}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Space>
                <Tag color="green" type="light" prefixIcon={<IconTickCircle />}>
                  共拆解 {items.length} 条子需求 · 已选 {selectedIdx.length} 条
                </Tag>
              </Space>
              <Button
                size="small"
                theme="borderless"
                onClick={() =>
                  setSelectedIdx(
                    selectedIdx.length === items.length ? [] : items.map((it, i) => it.index || i + 1)
                  )
                }
              >
                {selectedIdx.length === items.length ? '取消全选' : '全选'}
              </Button>
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 320, overflowY: 'auto' }}>
              {items.map((it, i) => {
                const idx = it.index || i + 1;
                const checked = selectedIdx.includes(idx);
                return (
                  <div
                    key={idx}
                    style={{
                      padding: '10px 12px',
                      borderRadius: 8,
                      border: checked ? '1px solid var(--semi-color-primary)' : '1px solid var(--app-border)',
                      background: checked ? 'var(--semi-color-primary-light-default)' : 'var(--app-surface-bg)',
                      display: 'flex',
                      gap: 10,
                      alignItems: 'flex-start',
                    }}
                  >
                    <Checkbox
                      checked={checked}
                      onChange={(e) => {
                        if (e.target.checked) setSelectedIdx((p) => Array.from(new Set([...p, idx])));
                        else setSelectedIdx((p) => p.filter((x) => x !== idx));
                      }}
                      style={{ marginTop: 2 }}
                    />
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginBottom: 4 }}>
                        <Tag size="small" color="blue">#{idx}</Tag>
                        <strong style={{ fontSize: 13 }}>{it.title}</strong>
                        <Tag size="small" color="grey" type="light">
                          {it.billing_points || 2}点 / {it.estimated_days || 1}天
                        </Tag>
                        {(it.depends_on_indices || []).length > 0 ? (
                          <Tag size="small" color="amber" type="light">
                            前置依赖：{(it.depends_on_indices || []).map((d) => `#${d}`).join('、')}
                          </Tag>
                        ) : (
                          <Tag size="small" color="green" type="light">
                            可直接开工
                          </Tag>
                        )}
                      </div>
                      <Typography.Text type="secondary" size="small" ellipsis={{ rows: 2 }}>
                        {it.body_md}
                      </Typography.Text>
                    </div>
                  </div>
                );
              })}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8, paddingTop: 6 }}>
              <Button onClick={() => setStep(0)}>重新上传 / 拆解</Button>
              <Space>
                <Button
                  theme="light"
                  icon={<IconFile />}
                  loading={committing}
                  disabled={selectedIdx.length === 0}
                  onClick={() => handleCommit(false)}
                >
                  仅入库到看板 ({selectedIdx.length})
                </Button>
                <Button
                  theme="solid"
                  type="primary"
                  icon={<IconPlay />}
                  loading={committing}
                  disabled={selectedIdx.length === 0}
                  onClick={() => handleCommit(true)}
                >
                  入库并立即启动 AI 开发 ({selectedIdx.length})
                </Button>
              </Space>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
};
