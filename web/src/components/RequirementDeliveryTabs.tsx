import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Collapse,
  Empty,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Spin,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconCode, IconPlus, IconRefresh, IconTickCircle, IconUpload } from '@douyinfe/semi-icons';
import { api, GitDiffResp, QATestCase, QATestRun, QATestRunItem, RequirementTestReport } from '../api/client';
import { formatDateTime } from '../constants/requirement';

// ==================== Item 1: Git Diff & One-Click Commit/Push Tab ====================

export const RequirementGitDiffTab: React.FC<{
  reqId: number;
  reqTitle: string;
  onCommitted?: () => void;
}> = ({ reqId, reqTitle, onCommitted }) => {
  const [data, setData] = useState<GitDiffResp | null>(null);
  const [loading, setLoading] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [commitMsg, setCommitMsg] = useState(`feat(req-${reqId}): ${reqTitle}`);
  const [push, setPush] = useState(false);
  const [mergeDefault, setMergeDefault] = useState(false);
  const [committing, setCommitting] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setErrMsg('');
    try {
      const res = await api.reqGitDiff(reqId);
      setData(res);
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : '无法获取仓库变更（请检查执行节点是否在线且已配置本地代码目录）');
    } finally {
      setLoading(false);
    }
  }, [reqId]);

  useEffect(() => {
    load();
  }, [load]);

  const handleCommit = async () => {
    setCommitting(true);
    try {
      const res = await api.reqGitCommit(reqId, {
        message: commitMsg.trim() || `feat(req-${reqId}): ${reqTitle}`,
        push,
        merge_to_default: mergeDefault,
      });
      Toast.success(
        `已提交（分支 ${res.branch} · ${res.commit_hash}${res.merged ? ' · 已合并主干' : ''}${res.pushed ? ' · 已推送远端' : ''}）`
      );
      load();
      onCommitted?.();
    } finally {
      setCommitting(false);
    }
  };

  if (loading && !data) {
    return (
      <div style={{ textAlign: 'center', padding: 36 }}>
        <Spin />
      </div>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <Space wrap>
          {data && (
            <>
              <Tag color="blue" type="light">当前分支：{data.branch || '-'}</Tag>
              <Tag color="grey" type="light">HEAD: {data.head_commit || '-'}</Tag>
              <Tag color={data.clean ? 'green' : 'orange'}>
                {data.clean ? '工作区干净' : `${data.files.length} 个文件待提交`}
              </Tag>
            </>
          )}
        </Space>
        <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading}>
          刷新 Diff
        </Button>
      </div>

      {errMsg && <Banner type="warning" description={errMsg} />}

      {data && !data.clean && (
        <Card bodyStyle={{ padding: 12 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <div style={{ fontSize: 12, fontWeight: 600 }}>一键提交当前代码变更</div>
            <Input
              value={commitMsg}
              onChange={setCommitMsg}
              placeholder="输入 Git Commit 说明"
            />
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <Space spacing={14}>
                <Checkbox checked={push} onChange={(e) => setPush(!!e.target.checked)}>
                  提交后推送到远端 (git push)
                </Checkbox>
                {data.default_branch && data.branch !== data.default_branch && (
                  <Checkbox checked={mergeDefault} onChange={(e) => setMergeDefault(!!e.target.checked)}>
                    合并回默认分支 ({data.default_branch})
                  </Checkbox>
                )}
              </Space>
              <Button theme="solid" icon={<IconUpload />} loading={committing} onClick={handleCommit}>
                {push ? '提交并推送' : '一键提交'}
              </Button>
            </div>
          </div>
        </Card>
      )}

      {data && data.files.length > 0 && (
        <Card title={`变更文件列表 (${data.files.length})`} bodyStyle={{ padding: 10 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4, maxHeight: 180, overflowY: 'auto' }}>
            {data.files.map((f, idx) => (
              <div key={idx} style={{ display: 'flex', alignItems: 'center', gap: 8, fontFamily: 'monospace', fontSize: 12 }}>
                <Tag
                  size="small"
                  color={f.status.includes('D') ? 'red' : f.status.includes('A') || f.status === '??' ? 'green' : 'amber'}
                >
                  {f.status}
                </Tag>
                <span>{f.path}</span>
              </div>
            ))}
          </div>
        </Card>
      )}

      {data && data.diff ? (
        <div>
          <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 6 }}>
            <IconCode style={{ marginRight: 4 }} />
            代码 Diff 预览 {data.truncated && <Tag size="small" color="orange">已截断</Tag>}
          </div>
          <pre
            style={{
              background: '#11161d',
              color: '#d8dee9',
              padding: 12,
              borderRadius: 8,
              fontSize: 12,
              lineHeight: 1.5,
              maxHeight: 380,
              overflow: 'auto',
              margin: 0,
            }}
          >
            {data.diff.split('\n').map((line, i) => {
              let color = '#d8dee9';
              let bg = 'transparent';
              if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('diff --git')) {
                color = '#88c0d0';
              } else if (line.startsWith('@@')) {
                color = '#b48ead';
              } else if (line.startsWith('+')) {
                color = '#a3be8c';
                bg = 'rgba(163, 190, 140, 0.10)';
              } else if (line.startsWith('-')) {
                color = '#bf616a';
                bg = 'rgba(191, 97, 106, 0.12)';
              }
              return (
                <div key={i} style={{ color, background: bg, padding: '0 4px', whiteSpace: 'pre' }}>
                  {line}
                </div>
              );
            })}
          </pre>
        </div>
      ) : data ? (
        <Empty description="当前工作区无未提交的 Diff 变更" />
      ) : null}

      {data?.recent_commits && (
        <Card title="最近 5 次提交" bodyStyle={{ padding: 10 }}>
          <pre style={{ margin: 0, fontSize: 12, color: 'var(--semi-color-text-1)', whiteSpace: 'pre-wrap' }}>
            {data.recent_commits}
          </pre>
        </Card>
      )}
    </div>
  );
};

// ==================== Item 4: Test Reports & Screenshot Gallery Tab ====================

export const RequirementTestReportsTab: React.FC<{
  reqId: number;
  initialReports?: RequirementTestReport[];
  onUpdated?: () => void;
}> = ({ reqId, initialReports, onUpdated }) => {
  const [reports, setReports] = useState<RequirementTestReport[]>(initialReports || []);
  const [qaTimeline, setQaTimeline] = useState<{
    gate_mode: string;
    runs: QATestRun[];
    latest_items: QATestRunItem[];
    coverage: { case_type: string; total_cases: number; ran_cases: number; passed: number; failed: number }[];
    created_cases: QATestCase[];
  } | null>(null);
  const [itemFilter, setItemFilter] = useState<'all' | 'new' | 'existing'>('all');
  const [loading, setLoading] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [status, setStatus] = useState('passed');
  const [summary, setSummary] = useState('');
  const [command, setCommand] = useState('');
  const [passedCount, setPassedCount] = useState(1);
  const [failedCount, setFailedCount] = useState(0);
  const [outputLog, setOutputLog] = useState('');
  const [screenshotsText, setScreenshotsText] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [res, tl] = await Promise.all([
        api.listTestReports(reqId),
        api.reqQATimeline(reqId).catch(() => null),
      ]);
      setReports(res.items || []);
      setQaTimeline(tl);
    } finally {
      setLoading(false);
    }
  }, [reqId]);

  useEffect(() => {
    if (initialReports) setReports(initialReports);
  }, [initialReports]);

  useEffect(() => {
    api.reqQATimeline(reqId).then(setQaTimeline).catch(() => setQaTimeline(null));
  }, [reqId]);

  const handleCreate = async () => {
    if (!summary.trim()) {
      Toast.warning('请填写测试结论摘要');
      return;
    }
    const shots = screenshotsText
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
    await api.createTestReport(reqId, {
      status,
      summary: summary.trim(),
      command: command.trim(),
      passed_count: passedCount,
      failed_count: failedCount,
      output_log: outputLog,
      screenshots: shots,
    });
    Toast.success('测试报告已录入');
    setAddOpen(false);
    setSummary('');
    setOutputLog('');
    setScreenshotsText('');
    load();
    onUpdated?.();
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <Typography.Text type="secondary" size="small">
          AI 自测完成后自动通过 MCP `submit_test_report` 沉淀测试结论、日志与截图，也支持人工补充录入。
        </Typography.Text>
        <Space>
          <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading}>刷新</Button>
          <Button size="small" theme="solid" icon={<IconPlus />} onClick={() => setAddOpen(true)}>
            录入报告
          </Button>
        </Space>
      </div>

      {/* P0.3: Three-Tier QA Gate & 4-Type Coverage Timeline */}
      {qaTimeline && (
        <Card
          title={
            <Space spacing={8}>
              <span>质量闸门与测试时间线</span>
              <Tag
                size="small"
                color={qaTimeline.gate_mode === 'block' ? 'red' : qaTimeline.gate_mode === 'observe' ? 'orange' : 'grey'}
                type="solid"
              >
                {qaTimeline.gate_mode === 'block'
                  ? '强拦截闸门'
                  : qaTimeline.gate_mode === 'observe'
                    ? '观察期（记录放行）'
                    : '闸门已关闭'}
              </Tag>
            </Space>
          }
          bodyStyle={{ padding: 12 }}
        >
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            {/* 4-Type Coverage Cards */}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 8 }}>
              {[
                { key: 'api', label: 'API 接口' },
                { key: 'unit', label: '单元测试' },
                { key: 'e2e', label: 'Playwright E2E' },
                { key: 'manual', label: '人工清单' },
              ].map((t) => {
                const cov = qaTimeline.coverage?.find((c) => c.case_type === t.key);
                return (
                  <div
                    key={t.key}
                    style={{
                      padding: '8px 10px',
                      borderRadius: 8,
                      background: 'var(--app-subtle-bg)',
                      border: '1px solid var(--app-border)',
                    }}
                  >
                    <div style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)' }}>{t.label}</div>
                    <div style={{ fontSize: 15, fontWeight: 700, marginTop: 2 }}>
                      {cov?.total_cases || 0}{' '}
                      <span style={{ fontSize: 11.5, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>条用例</span>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 2 }}>
                      通过 {cov?.passed || 0} · 失败 <span style={{ color: (cov?.failed || 0) > 0 ? '#ef4444' : undefined }}>{cov?.failed || 0}</span>
                    </div>
                  </div>
                );
              })}
            </div>

            {/* Round-by-Round Runs */}
            {qaTimeline.runs && qaTimeline.runs.length > 0 ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                <div style={{ fontSize: 12, fontWeight: 600 }}>多轮测试回归记录 ({qaTimeline.runs.length})</div>
                {qaTimeline.runs.slice(0, 6).map((r) => (
                  <div
                    key={r.id}
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      flexWrap: 'wrap',
                      gap: 6,
                      padding: '6px 10px',
                      borderRadius: 6,
                      border: '1px solid var(--app-border)',
                      fontSize: 12,
                    }}
                  >
                    <Space spacing={6} wrap>
                      <b>Run #{r.id}</b>
                      <Tag size="small" color={r.status === 'passed' ? 'green' : 'red'} type="solid">
                        {r.passed_count}/{r.total_count}
                      </Tag>
                      {(r.new_failed_count || 0) > 0 && (
                        <Tag size="small" color="red" type="light">新增失败 {r.new_failed_count}</Tag>
                      )}
                      {(r.existing_failed_count || 0) > 0 && (
                        <Tag size="small" color="grey" type="light">存量失败 {r.existing_failed_count}</Tag>
                      )}
                      {r.gate_decision && (
                        <Tag
                          size="small"
                          color={r.gate_decision === 'passed' ? 'green' : r.gate_decision === 'blocked' ? 'red' : r.gate_decision === 'observed' ? 'orange' : 'grey'}
                          type="light"
                        >
                          {r.gate_decision === 'passed' ? '闸门通过' : r.gate_decision === 'blocked' ? '闸门拦截' : r.gate_decision === 'observed' ? '观察放行' : '未启用'}
                        </Tag>
                      )}
                      <span>{r.suite_name}</span>
                    </Space>
                    <Typography.Text type="tertiary" size="small">
                      {formatDateTime(r.started_at)}
                    </Typography.Text>
                  </div>
                ))}
              </div>
            ) : (
              <Typography.Text type="tertiary" size="small">
                尚无关联自动化测试套件执行记录（可在「质量与测试中心」执行冒烟/全量回归）。
              </Typography.Text>
            )}

            {/* Latest Failed Items Split */}
            {qaTimeline.latest_items && qaTimeline.latest_items.some((x) => x.status === 'failed') && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                <Space spacing={6}>
                  <span style={{ fontSize: 12, fontWeight: 600 }}>最近一轮明细：</span>
                  {(['all', 'new', 'existing'] as const).map((f) => (
                    <Button
                      key={f}
                      size="small"
                      theme={itemFilter === f ? 'solid' : 'light'}
                      onClick={() => setItemFilter(f)}
                    >
                      {f === 'all' ? '全部失败' : f === 'new' ? '仅新增失败' : '仅存量失败'}
                    </Button>
                  ))}
                </Space>
                {qaTimeline.latest_items
                  .filter((it) => {
                    if (it.status !== 'failed') return false;
                    if (itemFilter === 'new') return it.failure_kind !== 'existing';
                    if (itemFilter === 'existing') return it.failure_kind === 'existing';
                    return true;
                  })
                  .map((it) => (
                    <div
                      key={it.id}
                      style={{
                        padding: '6px 10px',
                        borderRadius: 6,
                        background: it.failure_kind === 'existing' ? 'var(--app-subtle-bg)' : 'rgba(239, 68, 68, 0.08)',
                        border: '1px solid ' + (it.failure_kind === 'existing' ? 'var(--app-border)' : 'rgba(239, 68, 68, 0.25)'),
                        fontSize: 12,
                      }}
                    >
                      <Space spacing={6}>
                        <Tag size="small" color={it.failure_kind === 'existing' ? 'grey' : 'red'} type="solid">
                          {it.failure_kind === 'existing' ? '存量失败' : '新增失败'}
                        </Tag>
                        <b>{it.case_name}</b>
                        {it.error_msg && <Typography.Text type="danger" size="small">{it.error_msg}</Typography.Text>}
                      </Space>
                    </div>
                  ))}
              </div>
            )}
          </div>
        </Card>
      )}

      {reports.length === 0 ? (
        <Empty description="暂无结构化验收测试报告" />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {reports.map((rep) => (
            <Card key={rep.id} bodyStyle={{ padding: 12 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8, flexWrap: 'wrap', gap: 6 }}>
                <Space spacing={6} wrap>
                  <Tag
                    color={rep.status === 'passed' ? 'green' : rep.status === 'failed' ? 'red' : 'orange'}
                    type="solid"
                  >
                    {rep.status === 'passed' ? '测试通过' : rep.status === 'failed' ? '存在失败' : '部分通过'}
                  </Tag>
                  <Tag color="green" type="light">通过 {rep.passed_count}</Tag>
                  {rep.failed_count > 0 && <Tag color="red" type="light">失败 {rep.failed_count}</Tag>}
                  {rep.skipped_count > 0 && <Tag color="grey" type="light">跳过 {rep.skipped_count}</Tag>}
                  {rep.duration_ms > 0 && (
                    <Typography.Text type="tertiary" size="small">
                      耗时 {(rep.duration_ms / 1000).toFixed(1)}s
                    </Typography.Text>
                  )}
                </Space>
                <Typography.Text type="tertiary" size="small">
                  {rep.created_by_name} · {formatDateTime(rep.created_at)}
                </Typography.Text>
              </div>

              <div style={{ fontWeight: 500, marginBottom: 6 }}>{rep.summary}</div>
              {rep.command && (
                <div style={{ fontSize: 12, fontFamily: 'monospace', color: 'var(--semi-color-text-2)', marginBottom: 6 }}>
                  命令：$ {rep.command}
                </div>
              )}

              {rep.checks && rep.checks.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4, marginBottom: 8 }}>
                  {rep.checks.map((ck, i) => (
                    <div key={i} style={{ fontSize: 12, display: 'flex', alignItems: 'center', gap: 6 }}>
                      <IconTickCircle style={{ color: ck.passed ? 'var(--semi-color-success)' : 'var(--semi-color-danger)' }} />
                      <span>{ck.name}</span>
                      {ck.detail && <Typography.Text type="tertiary" size="small">({ck.detail})</Typography.Text>}
                    </div>
                  ))}
                </div>
              )}

              {rep.screenshots && rep.screenshots.length > 0 && (
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                  {rep.screenshots.map((url, idx) => (
                    <a key={idx} href={url} target="_blank" rel="noreferrer">
                      <img
                        src={url}
                        alt={`验收截图 ${idx + 1}`}
                        style={{ maxWidth: 180, maxHeight: 110, borderRadius: 6, border: '1px solid var(--semi-color-border)', objectFit: 'cover' }}
                      />
                    </a>
                  ))}
                </div>
              )}

              {rep.output_log && (
                <Collapse>
                  <Collapse.Panel header="查看完整测试输出日志" itemKey="log">
                    <pre style={{ margin: 0, fontSize: 11, maxHeight: 240, overflow: 'auto', whiteSpace: 'pre-wrap' }}>
                      {rep.output_log}
                    </pre>
                  </Collapse.Panel>
                </Collapse>
              )}
            </Card>
          ))}
        </div>
      )}

      <Modal title="手工录入验收测试报告" visible={addOpen} onCancel={() => setAddOpen(false)} onOk={handleCreate} width={540}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 8 }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>测试结论</div>
              <Select
                style={{ width: '100%' }}
                value={status}
                onChange={(v) => setStatus(String(v))}
                optionList={[
                  { value: 'passed', label: '测试通过' },
                  { value: 'partial', label: '部分通过' },
                  { value: 'failed', label: '测试失败' },
                ]}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>通过数</div>
              <InputNumber min={0} value={passedCount} onChange={(v) => setPassedCount(Number(v) || 0)} style={{ width: '100%' }} />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>失败数</div>
              <InputNumber min={0} value={failedCount} onChange={(v) => setFailedCount(Number(v) || 0)} style={{ width: '100%' }} />
            </div>
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>摘要结论 *</div>
            <Input value={summary} onChange={setSummary} placeholder="如：14 个自动化用例全部通过，登录与大屏页面验收正常" />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>执行命令（可选）</div>
            <Input value={command} onChange={setCommand} placeholder="python -m unittest -v" />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>测试日志（可选）</div>
            <TextArea rows={3} value={outputLog} onChange={setOutputLog} />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4 }}>验收截图 URL（可选，每行一个）</div>
            <TextArea rows={2} value={screenshotsText} onChange={setScreenshotsText} placeholder="https://..." />
          </div>
        </div>
      </Modal>
    </div>
  );
};
