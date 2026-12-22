import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Collapse,
  Space,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconCheckCircleStroked, IconRefresh, IconSend } from '@douyinfe/semi-icons';
import { CodeReviewItem, v1Api } from '../api/v1';
import { MarkdownView } from './MarkdownView';

interface PlanProps {
  reqId: number;
  planStatus?: string;
  planMD?: string;
  planComment?: string;
  onUpdated: () => void;
}

export const ReqPlanApprovalCard: React.FC<PlanProps> = ({
  reqId,
  planStatus,
  planMD,
  planComment,
  onUpdated,
}) => {
  const [comment, setComment] = useState('');
  const [autoTrigger, setAutoTrigger] = useState(true);
  const [busy, setBusy] = useState(false);

  if (!planStatus && !planMD) return null;

  const statusMeta: Record<string, { label: string; color: 'orange' | 'green' | 'red' | 'blue' }> = {
    pending_approval: { label: '待人工审阅方案 (Phase 1)', color: 'orange' },
    approved: { label: '方案已批准 (Phase 2)', color: 'green' },
    rejected: { label: '已退回修改方案', color: 'red' },
  };
  const st = statusMeta[planStatus || ''] || { label: planStatus || '方案记录', color: 'blue' as const };

  return (
    <Card
      style={{ marginBottom: 12, borderColor: planStatus === 'pending_approval' ? 'var(--semi-color-warning)' : undefined }}
      bodyStyle={{ padding: 12 }}
      title={
        <Space>
          <span>先审后写 · AI 实施方案</span>
          <Tag color={st.color} size="small">{st.label}</Tag>
        </Space>
      }
    >
      {planStatus === 'pending_approval' && (
        <Banner
          type="warning"
          fullMode={false}
          closeIcon={null}
          style={{ marginBottom: 10 }}
          description="AI 已只读分析代码库并提交以下实施方案，当前工作流已暂停等待您的审阅。点击「批准方案并开始编码」将自动启动第二阶段编码；或填写修改意见退回重新规划。"
        />
      )}
      {planMD && (
        <div
          style={{
            maxHeight: 280,
            overflow: 'auto',
            padding: 10,
            borderRadius: 6,
            background: 'var(--app-subtle-bg)',
            marginBottom: 10,
          }}
        >
          <MarkdownView content={planMD} />
        </div>
      )}
      {planComment && planStatus !== 'pending_approval' && (
        <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginBottom: 8 }}>
          最新评审意见：{planComment}
        </div>
      )}
      {planStatus === 'pending_approval' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          <TextArea
            rows={2}
            value={comment}
            onChange={setComment}
            placeholder="评审说明或退回修改意见（批准可选填，退回必填）..."
          />
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
            <Checkbox checked={autoTrigger} onChange={(e) => setAutoTrigger(!!e.target.checked)}>
              审批/退回后自动触发 AI 工作流继续执行
            </Checkbox>
            <Space>
              <Button
                type="danger"
                loading={busy}
                onClick={async () => {
                  if (!comment.trim()) {
                    Toast.warning('退回方案请填写具体的修改意见');
                    return;
                  }
                  setBusy(true);
                  try {
                    const res = await v1Api.rejectReqPlan(reqId, comment.trim(), autoTrigger);
                    Toast.success(res.triggered_run_id ? `已退回方案并自动触发重规划 (Run #${res.triggered_run_id})` : '已退回方案修改');
                    setComment('');
                    onUpdated();
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                退回修改方案
              </Button>
              <Button
                theme="solid"
                type="primary"
                icon={<IconCheckCircleStroked />}
                loading={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    const res = await v1Api.approveReqPlan(reqId, comment.trim(), autoTrigger);
                    Toast.success(res.triggered_run_id ? `方案已批准，已自动启动 Phase 2 编码 (Run #${res.triggered_run_id})` : '方案已批准');
                    setComment('');
                    onUpdated();
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                批准方案并开始编码
              </Button>
            </Space>
          </div>
        </div>
      )}
    </Card>
  );
};

interface ReviewProps {
  reqId: number;
  onUpdated?: () => void;
}

export const ReqCodeReviewPanel: React.FC<ReviewProps> = ({ reqId, onUpdated }) => {
  const [items, setItems] = useState<CodeReviewItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [commentMap, setCommentMap] = useState<Record<number, string>>({});
  const [pushOnApprove, setPushOnApprove] = useState(false);
  const [autoFixOnReject, setAutoFixOnReject] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await v1Api.listCodeReviews(reqId);
      setItems(res.items || []);
    } catch {
      // ignore
    } finally {
      setLoading(false);
    }
  }, [reqId]);

  useEffect(() => {
    load();
  }, [load]);

  const statusTag = (st: string) => {
    if (st === 'merged') return <Tag color="green">已审批并合入</Tag>;
    if (st === 'approved') return <Tag color="cyan">已批准</Tag>;
    if (st === 'changes_requested') return <Tag color="red">已打回修改</Tag>;
    return <Tag color="orange">待评审审批</Tag>;
  };

  return (
    <Card
      style={{ marginBottom: 14 }}
      bodyStyle={{ padding: 12 }}
      title={`站内代码评审与合入门禁 (${items.length})`}
      headerExtraContent={
        <Space>
          <Button size="small" icon={<IconRefresh />} loading={loading} onClick={load}>
            刷新
          </Button>
          <Button
            size="small"
            theme="solid"
            icon={<IconSend />}
            loading={creating}
            onClick={async () => {
              setCreating(true);
              try {
                await v1Api.createCodeReview(reqId);
                Toast.success('已生成/刷新最新分支 Diff 代码评审单');
                load();
              } finally {
                setCreating(false);
              }
            }}
          >
            发起 / 刷新代码评审
          </Button>
        </Space>
      }
    >
      {items.length === 0 ? (
        <Typography.Text type="tertiary" size="small">
          暂无代码评审单。开启项目「主干合入前强制 Code Review 审批」后，合入前会自动创建评审单；也可随时点击右上角手动发起评审。
        </Typography.Text>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {items.map((cr) => (
            <div
              key={cr.id}
              style={{
                padding: 10,
                borderRadius: 8,
                border: '1px solid var(--semi-color-border)',
                background: 'var(--semi-color-fill-0)',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
                <Space wrap>
                  <strong>CR #{cr.id}</strong>
                  {statusTag(cr.status)}
                  <code>{cr.source_branch} → {cr.target_branch}</code>
                  {cr.changed_files?.length > 0 && (
                    <Tag size="small" type="light">{cr.changed_files.length} 个变更文件</Tag>
                  )}
                </Space>
                <span style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)' }}>
                  发起人：{cr.created_by_name}
                  {cr.reviewer_name ? ` · 评审人：${cr.reviewer_name}` : ''}
                </span>
              </div>

              {cr.diff_summary && (
                <pre style={{ margin: '8px 0 6px', fontSize: 11.5, background: 'var(--app-subtle-bg)', padding: 8, borderRadius: 6, overflow: 'auto', maxHeight: 120 }}>
                  {cr.diff_summary}
                </pre>
              )}

              {cr.diff_preview && (
                <Collapse style={{ marginBottom: 8 }}>
                  <Collapse.Panel header="展开完整 Diff 预览" itemKey="diff">
                    <pre style={{ margin: 0, fontSize: 11.5, maxHeight: 260, overflow: 'auto', whiteSpace: 'pre-wrap' }}>
                      {cr.diff_preview}
                    </pre>
                  </Collapse.Panel>
                </Collapse>
              )}

              {cr.pre_merge_check_output && (
                <Banner
                  type={cr.status === 'merged' ? 'success' : 'danger'}
                  fullMode={false}
                  closeIcon={null}
                  style={{ marginBottom: 8 }}
                  description={`合入前预检输出：${cr.pre_merge_check_output}`}
                />
              )}

              {cr.review_comment && cr.status !== 'pending' && (
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-1)', marginTop: 4 }}>
                  评审意见：{cr.review_comment}
                </div>
              )}

              {cr.status === 'pending' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginTop: 8 }}>
                  <TextArea
                    rows={2}
                    value={commentMap[cr.id] || ''}
                    onChange={(v) => setCommentMap((prev) => ({ ...prev, [cr.id]: v }))}
                    placeholder="填写评审意见（点击「打回 AI 修复」时必填）..."
                  />
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
                    <Space wrap>
                      <Checkbox checked={pushOnApprove} onChange={(e) => setPushOnApprove(!!e.target.checked)}>
                        合入后推送远端
                      </Checkbox>
                      <Checkbox checked={autoFixOnReject} onChange={(e) => setAutoFixOnReject(!!e.target.checked)}>
                        打回后自动派发 AI 修复
                      </Checkbox>
                    </Space>
                    <Space>
                      <Button
                        size="small"
                        type="danger"
                        loading={busyId === cr.id}
                        onClick={async () => {
                          const cmt = (commentMap[cr.id] || '').trim();
                          if (!cmt) {
                            Toast.warning('请填写具体的修改意见再打回');
                            return;
                          }
                          setBusyId(cr.id);
                          try {
                            const res = await v1Api.requestChangesCodeReview(cr.id, cmt, autoFixOnReject);
                            Toast.success(res.triggered_run_id ? `已打回并自动触发 AI 修复 (Run #${res.triggered_run_id})` : '已打回并记录修改意见');
                            load();
                            onUpdated?.();
                          } finally {
                            setBusyId(null);
                          }
                        }}
                      >
                        打回修改
                      </Button>
                      <Button
                        size="small"
                        theme="solid"
                        type="primary"
                        icon={<IconCheckCircleStroked />}
                        loading={busyId === cr.id}
                        onClick={async () => {
                          setBusyId(cr.id);
                          try {
                            await v1Api.approveCodeReview(cr.id, (commentMap[cr.id] || '').trim(), pushOnApprove);
                            Toast.success('评审通过，已执行预检并合入主干');
                            load();
                            onUpdated?.();
                          } finally {
                            setBusyId(null);
                          }
                        }}
                      >
                        审批通过并合入主干
                      </Button>
                    </Space>
                  </div>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </Card>
  );
};
