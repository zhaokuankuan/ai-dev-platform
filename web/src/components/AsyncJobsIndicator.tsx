import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Badge, Button, Empty, Popover, Space, Spin, Tag, Toast, Typography } from '@douyinfe/semi-ui';
import { IconBolt, IconDelete, IconRefresh } from '@douyinfe/semi-icons';
import { api, AsyncJob } from '../api/client';
import { formatDateTime } from '../constants/requirement';
import { useAuthStore } from '../stores/authStore';

const KIND_LABELS: Record<string, string> = {
  ai_decompose: 'AI 需求拆解',
  ai_bootstrap_prd: 'AI 生成 PRD',
  prd_sync: 'PRD 反哺同步',
  prd_import_doc: '导入文档补充 PRD',
  qa_ai_gen: 'AI 生成用例',
  qa_run: '自动化测试',
  qa_calibrate: 'AI 校准用例',
  release_note_polish: 'AI 润色发版说明',
  prd_smart_merge: 'AI 融合全景 PRD',
};

export const AsyncJobsIndicator: React.FC = () => {
  const navigate = useNavigate();
  const { user } = useAuthStore();
  const currentUserId = user?.id || 0;
  const [jobs, setJobs] = useState<AsyncJob[]>([]);
  const [runningCount, setRunningCount] = useState(0);
  const [open, setOpen] = useState(false);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const prevStatusRef = useRef<Map<number, string>>(new Map());
  const runningRef = useRef(0);

  // Clear cached job state whenever the logged-in operator changes
  useEffect(() => {
    prevStatusRef.current.clear();
    setJobs([]);
    setRunningCount(0);
    runningRef.current = 0;
  }, [currentUserId]);

  const poll = useCallback(async () => {
    if (!currentUserId) return;
    try {
      const res = await api.listJobs({ limit: 12 }, true);
      const list = (res.items || []).filter((j) => !j.created_by || j.created_by === currentUserId);
      setJobs(list);
      const myRunning = list.filter((j) => j.status === 'running').length;
      const rc = res.running_count ?? myRunning;
      setRunningCount(rc);
      runningRef.current = rc;

      // Detect running -> succeeded / failed transitions and notify ONLY the operator who started the job
      for (const j of list) {
        if (j.created_by && j.created_by !== currentUserId) continue;
        const prev = prevStatusRef.current.get(j.id);
        if (prev === 'running' && j.status !== 'running') {
          if (j.status === 'succeeded') {
            Toast.success({
              content: `后台任务完成：${j.title}`,
              duration: 5,
            });
          } else if (j.status === 'failed') {
            Toast.error({
              content: `后台任务失败：${j.title}（${j.error_msg || '请重试'}）`,
              duration: 6,
            });
          }
          window.dispatchEvent(new CustomEvent('aidev:job-finished', { detail: j }));
        }
        prevStatusRef.current.set(j.id, j.status);
      }
    } catch {
      // ignore silent poll errors
    }
  }, [currentUserId]);

  useEffect(() => {
    poll();
    let timer: number;
    const schedule = () => {
      const delay = runningRef.current > 0 ? 2500 : 12000;
      timer = window.setTimeout(async () => {
        await poll();
        schedule();
      }, delay);
    };
    schedule();

    const onStarted = (e: Event) => {
      const ce = e as CustomEvent<AsyncJob | undefined>;
      if (ce.detail?.id) {
        prevStatusRef.current.set(ce.detail.id, 'running');
      }
      runningRef.current = Math.max(1, runningRef.current);
      window.clearTimeout(timer);
      poll().then(schedule);
    };
    window.addEventListener('aidev:job-started', onStarted);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener('aidev:job-started', onStarted);
    };
  }, [poll]);

  useEffect(() => {
    if (runningCount === 0) return;
    const t = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [runningCount]);

  const formatElapsed = (j: AsyncJob) => {
    const start = new Date(j.started_at || j.created_at).getTime();
    const end = j.finished_at ? new Date(j.finished_at).getTime() : nowMs;
    const sec = Math.max(0, Math.round((end - start) / 1000));
    return sec >= 60 ? `${Math.floor(sec / 60)}分${sec % 60}秒` : `${sec}秒`;
  };

  const handleJump = (j: AsyncJob) => {
    setOpen(false);
    if (j.kind === 'ai_decompose' && j.status === 'succeeded') {
      navigate(`/planning?project_id=${j.project_id}&job_id=${j.id}`);
      return;
    }
    if (j.target_path) {
      navigate(j.target_path);
    }
  };

  const panel = (
    <div style={{ width: 390, maxHeight: 460, display: 'flex', flexDirection: 'column' }}>
      <div
        style={{
          padding: '10px 14px',
          borderBottom: '1px solid var(--semi-color-border)',
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
        }}
      >
        <Space spacing={6}>
          <Typography.Text strong>我的后台异步任务</Typography.Text>
          {runningCount > 0 && (
            <Tag size="small" color="blue" type="solid">
              {runningCount} 运行中
            </Tag>
          )}
        </Space>
        <Button size="small" theme="borderless" icon={<IconRefresh />} onClick={poll} />
      </div>
      <div style={{ overflowY: 'auto', padding: 10, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {jobs.length === 0 ? (
          <Empty description="暂无后台 AI / 测试任务记录" style={{ padding: 24 }} />
        ) : (
          jobs.map((j) => (
            <div
              key={j.id}
              style={{
                padding: '9px 11px',
                borderRadius: 8,
                border: '1px solid var(--semi-color-border)',
                background: j.status === 'running' ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-bg-1)',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                <Space spacing={5} style={{ minWidth: 0, flex: 1 }}>
                  {j.status === 'running' && <Spin size="small" />}
                  <Tag
                    size="small"
                    color={j.status === 'running' ? 'blue' : j.status === 'succeeded' ? 'green' : 'red'}
                    type="light"
                  >
                    {KIND_LABELS[j.kind] || j.kind}
                  </Tag>
                  <Typography.Text strong ellipsis={{ showTooltip: true }} style={{ fontSize: 12.5, maxWidth: 190 }}>
                    {j.title}
                  </Typography.Text>
                </Space>
                <Space spacing={2}>
                  <Typography.Text type="tertiary" size="small">
                    {formatElapsed(j)}
                  </Typography.Text>
                  {j.status !== 'running' && (
                    <Button
                      size="small"
                      theme="borderless"
                      type="tertiary"
                      icon={<IconDelete />}
                      onClick={async () => {
                        await api.deleteJob(j.id);
                        poll();
                      }}
                    />
                  )}
                </Space>
              </div>
              <div style={{ fontSize: 12, color: j.status === 'failed' ? 'var(--semi-color-danger)' : 'var(--semi-color-text-2)', marginTop: 4 }}>
                {j.status === 'failed' ? j.error_msg || '任务失败' : j.progress_msg || '处理中...'}
              </div>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 6 }}>
                <Typography.Text type="tertiary" size="small">
                  #{j.id} · {formatDateTime(j.started_at)}
                </Typography.Text>
                {j.status === 'succeeded' && (
                  <Button size="small" theme="light" type="primary" onClick={() => handleJump(j)}>
                    {j.kind === 'ai_decompose' ? '查看拆解并入库' : '查看结果'}
                  </Button>
                )}
              </div>
            </div>
          ))
        )}
      </div>
    </div>
  );

  return (
    <Popover
      trigger="click"
      position="bottomRight"
      visible={open}
      onVisibleChange={(v) => {
        setOpen(v);
        if (v) poll();
      }}
      content={panel}
    >
      <Badge count={runningCount > 0 ? runningCount : null} type="primary">
        <Button
          size="small"
          theme={runningCount > 0 ? 'light' : 'borderless'}
          type={runningCount > 0 ? 'primary' : 'tertiary'}
          icon={runningCount > 0 ? <Spin size="small" /> : <IconBolt />}
          className="app-style-pill"
        >
          {runningCount > 0 ? `后台运行 (${runningCount})` : '后台任务'}
        </Button>
      </Badge>
    </Popover>
  );
};
