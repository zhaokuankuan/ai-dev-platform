import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Button,
  Card,
  Checkbox,
  Empty,
  Progress,
  Select,
  Space,
  Spin,
  TabPane,
  Table,
  Tabs,
  Tag,
  Typography,
} from '@douyinfe/semi-ui';
import { IconLink, IconPlus, IconRefresh } from '@douyinfe/semi-icons';
import { api, FlowCard, FlowColumn, ProjectEpic, ProjectItem, RequirementLog } from '../api/client';
import { GanttItem, v1Api } from '../api/v1';
import {
  ACTION_LABELS,
  EXEC_MODE_META,
  formatDateTime,
  formatDwell,
  REQ_CATEGORY_META,
  REQ_STATUS_META,
} from '../constants/requirement';
import { RequirementDetailDrawer } from '../components/RequirementDetailDrawer';
import { RequirementFormModal } from '../components/RequirementFormModal';
import { RequirementsPage } from './RequirementsPage';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';

export const DashboardPage: React.FC = () => {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { selectedProjectId, setSelectedProjectId } = useUIStore();
  const { hasPerm } = useAuthStore();
  const canCreateReq = hasPerm('requirement:create');
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [epicFilter, setEpicFilter] = useState<number | undefined>(() => {
    const raw = Number(searchParams.get('epic_id') || 0);
    return raw > 0 ? raw : undefined;
  });
  const [summary, setSummary] = useState<Awaited<ReturnType<typeof api.dashboardSummary>> | null>(null);
  const [columns, setColumns] = useState<FlowColumn[]>([]);
  const [edges, setEdges] = useState<{ requirement_id: number; prereq_id: number }[]>([]);
  const [analytics, setAnalytics] = useState<Awaited<ReturnType<typeof api.dashboardAnalytics>> | null>(null);
  const [recentLogs, setRecentLogs] = useState<RequirementLog[]>([]);
  const [ganttItems, setGanttItems] = useState<GanttItem[]>([]);
  const [ganttRange, setGanttRange] = useState<{ start: number; end: number }>({ start: 0, end: 1 });
  const [includeDraft, setIncludeDraft] = useState(false);
  const [includeDeleted, setIncludeDeleted] = useState(false);
  const [loading, setLoading] = useState(true);
  const [tab, setTab] = useState<string>(() => {
    const qTab = searchParams.get('tab');
    return qTab && ['board', 'list', 'gantt', 'analytics'].includes(qTab) ? qTab : 'board';
  });
  const [listRefreshTick, setListRefreshTick] = useState(0);

  const [highlightId, setHighlightId] = useState<number | null>(null);
  const [detailId, setDetailId] = useState<number | null>(null);
  const [createOpen, setCreateOpen] = useState(false);

  useEffect(() => {
    const qPid = Number(searchParams.get('project_id') || 0);
    if (qPid > 0 && qPid !== selectedProjectId) {
      setSelectedProjectId(qPid);
    }
    const qEpic = Number(searchParams.get('epic_id') || 0);
    if (qEpic > 0 && qEpic !== epicFilter) {
      setEpicFilter(qEpic);
    }
    const qTab = searchParams.get('tab');
    if (qTab && ['board', 'list', 'gantt', 'analytics'].includes(qTab) && qTab !== tab) {
      setTab(qTab);
    }
    const qReq = Number(searchParams.get('req_id') || 0);
    if (qReq > 0) {
      setDetailId(qReq);
      const next = new URLSearchParams(searchParams);
      next.delete('req_id');
      setSearchParams(next, { replace: true });
    }
  }, [searchParams]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!selectedProjectId) {
      setEpics([]);
      return;
    }
    api
      .planListEpics(selectedProjectId)
      .then((r) => setEpics(r.items || []))
      .catch(() => setEpics([]));
  }, [selectedProjectId]);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [projs, sum, fb, ana, logs, gt] = await Promise.all([
        api.myProjects(),
        api.dashboardSummary(selectedProjectId),
        api.dashboardFlowBoard({
          project_id: selectedProjectId,
          epic_id: epicFilter,
          include_draft: includeDraft ? 1 : 0,
          include_deleted: includeDeleted ? 1 : 0,
        }),
        api.dashboardAnalytics(selectedProjectId),
        api.dashboardRecentLogs(selectedProjectId),
        v1Api.dashboardGantt(selectedProjectId),
      ]);
      setProjects(projs);
      setSummary(sum);
      setColumns(fb.columns);
      setEdges(fb.prereq_edges);
      setAnalytics(ana);
      setRecentLogs(logs);
      setGanttItems(gt.items || []);
      setGanttRange({
        start: new Date(gt.range_start).getTime(),
        end: Math.max(new Date(gt.range_end).getTime(), new Date(gt.range_start).getTime() + 86400000),
      });
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, [selectedProjectId, epicFilter, includeDraft, includeDeleted]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  // Compute full transitive upstream & downstream chain for highlighted card
  const chainSets = useMemo(() => {
    const up = new Set<number>();
    const down = new Set<number>();
    if (!highlightId) return { up, down };

    const upAdj = new Map<number, number[]>();
    const downAdj = new Map<number, number[]>();
    for (const e of edges) {
      upAdj.set(e.requirement_id, [...(upAdj.get(e.requirement_id) || []), e.prereq_id]);
      downAdj.set(e.prereq_id, [...(downAdj.get(e.prereq_id) || []), e.requirement_id]);
    }
    const dfs = (start: number, adj: Map<number, number[]>, out: Set<number>) => {
      const stack = [...(adj.get(start) || [])];
      while (stack.length > 0) {
        const cur = stack.pop()!;
        if (!out.has(cur) && cur !== highlightId) {
          out.add(cur);
          stack.push(...(adj.get(cur) || []));
        }
      }
    };
    dfs(highlightId, upAdj, up);
    dfs(highlightId, downAdj, down);
    return { up, down };
  }, [highlightId, edges]);

  const cardClass = (card: FlowCard) => {
    if (!highlightId) return 'flow-card';
    if (card.id === highlightId) return 'flow-card chain-focus';
    if (chainSets.up.has(card.id)) return 'flow-card chain-up';
    if (chainSets.down.has(card.id)) return 'flow-card chain-down';
    return 'flow-card chain-dim';
  };

  return (
    <div>
      <div className="page-toolbar">
        <Space wrap>
          <Typography.Title heading={4} style={{ margin: 0 }}>
            需求看板
          </Typography.Title>
          <Select
            style={{ width: 220 }}
            placeholder="全部可见项目"
            showClear
            value={selectedProjectId}
            onChange={(v) => {
              setSelectedProjectId(v ? Number(v) : undefined);
              setEpicFilter(undefined);
              if (searchParams.has('epic_id') || searchParams.has('project_id')) {
                setSearchParams({}, { replace: true });
              }
            }}
            optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
          />
          {selectedProjectId && epics.length > 0 && (
            <Select
              style={{ width: 210 }}
              placeholder="按史诗 / 里程碑筛选"
              showClear
              value={epicFilter}
              onChange={(v) => {
                const next = v ? Number(v) : undefined;
                setEpicFilter(next);
                if (!next && searchParams.has('epic_id')) {
                  setSearchParams({}, { replace: true });
                }
              }}
              optionList={epics.map((ep) => ({
                value: ep.id,
                label: `${ep.version_tag ? `[${ep.version_tag}] ` : ''}${ep.title}`,
              }))}
            />
          )}
          {highlightId && (
            <Tag color="blue" closable onClose={() => setHighlightId(null)}>
              已高亮 #{highlightId} 前置链（上游 {chainSets.up.size} · 下游 {chainSets.down.size}）
            </Tag>
          )}
        </Space>

        <Space wrap>
          {tab === 'board' && (
            <>
              <Checkbox checked={includeDraft} onChange={(e) => setIncludeDraft(!!e.target.checked)}>
                显示草稿
              </Checkbox>
              <Checkbox checked={includeDeleted} onChange={(e) => setIncludeDeleted(!!e.target.checked)}>
                显示回收站
              </Checkbox>
            </>
          )}
          <Button
            icon={<IconRefresh />}
            onClick={() => {
              loadAll();
              setListRefreshTick((n) => n + 1);
            }}
            loading={loading}
          >
            刷新
          </Button>
          {canCreateReq && (
            <Button theme="solid" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>
              录入需求
            </Button>
          )}
        </Space>
      </div>

      {/* KPI Cards */}
      {summary && (
        <div className="kpi-grid">
          <div className="kpi-card">
            <div className="kpi-label">活跃项目 / 需求总数</div>
            <div className="kpi-value">
              {summary.active_projects} <span style={{ fontSize: 14, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>/ {summary.total_requirements} 条</span>
            </div>
          </div>
          <div className="kpi-card">
            <div className="kpi-label">待审核 / 进行中</div>
            <div className="kpi-value" style={{ color: '#0064fa' }}>
              {summary.pending_review} <span style={{ fontSize: 14, fontWeight: 400 }}>/ {summary.in_progress}</span>
            </div>
          </div>
          <div className="kpi-card">
            <div className="kpi-label">待测试 / 已完成</div>
            <div className="kpi-value" style={{ color: '#10b981' }}>
              {summary.pending_test} <span style={{ fontSize: 14, fontWeight: 400 }}>/ {summary.completed}</span>
            </div>
          </div>
          <div className="kpi-card">
            <div className="kpi-label">Bug 修复 / 返工需求</div>
            <div className="kpi-value" style={{ color: summary.rework_count > 0 ? '#ef4444' : undefined }}>
              {summary.bug_count} <span style={{ fontSize: 14, fontWeight: 400 }}>/ {summary.rework_count}</span>
            </div>
          </div>
          <div className="kpi-card">
            <div className="kpi-label">总计费点数 / 预估人天</div>
            <div className="kpi-value">
              {summary.total_points} <span style={{ fontSize: 14, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>点 / {summary.total_days}天</span>
            </div>
          </div>
        </div>
      )}

      <Tabs
        activeKey={tab}
        onChange={(k) => {
          setTab(k);
          const next = new URLSearchParams(searchParams);
          if (k === 'board') next.delete('tab');
          else next.set('tab', k);
          setSearchParams(next, { replace: true });
        }}
      >
        <TabPane tab="流转看板" itemKey="board">
          <div style={{ paddingTop: 12 }}>
            {loading && columns.length === 0 ? (
              <div style={{ textAlign: 'center', padding: 60 }}>
                <Spin size="large" />
              </div>
            ) : columns.length === 0 ? (
              <Empty description="暂无可见项目或需求，请先创建项目或录入需求" />
            ) : (
              <div className="flowboard-wrap">
                {columns.map((col) => {
                  const meta = REQ_STATUS_META[col.status];
                  return (
                    <div key={col.status} className="flowboard-col">
                      <div className="flowboard-col-head">
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                          <Space spacing={6}>
                            <Tag color={meta?.color || 'grey'} type="solid" size="small">
                              {col.name}
                            </Tag>
                            <Typography.Text strong>{col.count}</Typography.Text>
                          </Space>
                          <Typography.Text type="tertiary" size="small">
                            {col.total_points} 点
                          </Typography.Text>
                        </div>
                        {col.count > 0 && (
                          <Typography.Text type="tertiary" size="small">
                            停留中位 {formatDwell(col.median_dwell_seconds)} · 最久 {formatDwell(col.max_dwell_seconds)}
                          </Typography.Text>
                        )}
                      </div>

                      <div className="flowboard-col-body">
                        {col.cards.length === 0 ? (
                          <div style={{ textAlign: 'center', padding: '24px 8px', color: 'var(--semi-color-text-3)', fontSize: 12 }}>
                            暂无需求
                          </div>
                        ) : (
                          col.cards.map((card) => {
                            const cat = REQ_CATEGORY_META[card.category];
                            const hasChain = card.prereq_count > 0 || card.downstream_count > 0;
                            return (
                              <div
                                key={card.id}
                                className={cardClass(card)}
                                onClick={() => setDetailId(card.id)}
                              >
                                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 6, marginBottom: 6 }}>
                                  <Space spacing={4} wrap>
                                    <Typography.Text type="tertiary" size="small">
                                      #{card.id}
                                    </Typography.Text>
                                    {cat && (
                                      <Tag size="small" color={cat.color} type="light">
                                        {cat.name}
                                      </Tag>
                                    )}
                                    {(card.epic_version_tag || card.epic_title) && (
                                      <Tag
                                        size="small"
                                        color="violet"
                                        type="light"
                                        onClick={(e) => {
                                          e.stopPropagation();
                                          if (card.epic_id) setEpicFilter(card.epic_id);
                                        }}
                                      >
                                        {card.epic_version_tag || card.epic_title}
                                      </Tag>
                                    )}
                                    {card.exec_mode === 2 && (
                                      <Tag size="small" color="indigo" type="light">
                                        {EXEC_MODE_META[2].name}
                                      </Tag>
                                    )}
                                    {card.ai_locked && (
                                      <Tag
                                        size="small"
                                        color="blue"
                                        type="solid"
                                        style={{ cursor: 'pointer' }}
                                        onClick={(e) => {
                                          e.stopPropagation();
                                          navigate(`/exec?req_id=${card.id}`);
                                        }}
                                      >
                                        <span
                                          title="点击直达 WebTerm 终端并锁定该运行会话"
                                          style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}
                                        >
                                          <Spin size="small" style={{ transform: 'scale(0.6)', margin: -4 }} />
                                          AI 运行中 · 看终端
                                        </span>
                                      </Tag>
                                    )}
                                    {card.back_count > 0 && (
                                      <Tag size="small" color="red">
                                        返工×{card.back_count}
                                      </Tag>
                                    )}
                                    {card.queued_workflow && !card.ai_locked && (
                                      <Tag size="small" color="amber" type="light">
                                        串行排队中
                                      </Tag>
                                    )}
                                    {card.prereq_blocked && (
                                      <Tag size="small" color="amber" type="solid">
                                        前置阻塞 ({(card.unmet_prereq_ids || []).map((id) => `#${id}`).join(',')})
                                      </Tag>
                                    )}
                                    {card.latest_test_status && (
                                      <Tag
                                        size="small"
                                        color={card.latest_test_status === 'passed' ? 'green' : card.latest_test_status === 'failed' ? 'red' : 'orange'}
                                        type="light"
                                      >
                                        {card.latest_test_status === 'passed'
                                          ? `自测通过(${card.test_passed_count || 0})`
                                          : `自测失败(${card.test_failed_count || 0})`}
                                      </Tag>
                                    )}
                                    {card.status === 4 && card.test_env_url && (
                                      <Tag
                                        size="small"
                                        color={card.test_status === 'unhealthy' ? 'red' : 'teal'}
                                        type="solid"
                                        style={{ cursor: 'pointer' }}
                                        onClick={(e) => {
                                          e.stopPropagation();
                                          window.open(card.test_env_url, '_blank', 'noopener,noreferrer');
                                        }}
                                      >
                                        {card.test_status === 'unhealthy' ? '测试环境异常' : '打开测试环境'}
                                      </Tag>
                                    )}
                                    {card.status === 4 && (card.test_session_name || card.has_test_cmd) && (
                                      <Tag
                                        size="small"
                                        color="cyan"
                                        type="light"
                                        style={{ cursor: 'pointer' }}
                                        onClick={(e) => {
                                          e.stopPropagation();
                                          const sess = card.test_session_name || `p${card.project_id}-test`;
                                          navigate(`/exec?session=${encodeURIComponent(sess)}`);
                                        }}
                                      >
                                        测试终端
                                      </Tag>
                                    )}
                                  </Space>
                                  {hasChain && (
                                    <Button
                                      size="small"
                                      theme={highlightId === card.id ? 'solid' : 'borderless'}
                                      icon={<IconLink />}
                                      onClick={(e) => {
                                        e.stopPropagation();
                                        setHighlightId(highlightId === card.id ? null : card.id);
                                      }}
                                      title="高亮上下游前置需求链"
                                    />
                                  )}
                                </div>

                                <div style={{ fontWeight: 500, fontSize: 13, lineHeight: 1.45, marginBottom: 8 }}>
                                  {card.title}
                                </div>

                                {card.progress > 0 && card.progress < 100 && (
                                  <Progress percent={card.progress} size="small" style={{ marginBottom: 8 }} />
                                )}

                                <div
                                  style={{
                                    display: 'flex',
                                    justifyContent: 'space-between',
                                    fontSize: 11,
                                    color: 'var(--semi-color-text-2)',
                                  }}
                                >
                                  <span>{card.project_name}</span>
                                  <span>
                                    {card.developer_name || card.creator_name} · {formatDwell(card.dwell_seconds)}
                                  </span>
                                </div>
                              </div>
                            );
                          })
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </TabPane>

        <TabPane tab="需求列表" itemKey="list">
          <RequirementsPage
            embedded
            externalEpicId={epicFilter}
            refreshSignal={listRefreshTick}
            onChanged={loadAll}
          />
        </TabPane>

        <TabPane tab={`开发甘特图 (${ganttItems.length})`} itemKey="gantt">
          <div style={{ paddingTop: 14 }}>
            {ganttItems.length === 0 ? (
              <Empty description="暂无开发排期数据" />
            ) : (
              <Card>
                {ganttItems.map((item) => {
                  const span = Math.max(1, ganttRange.end - ganttRange.start);
                  const leftPct = Math.max(0, Math.min(95, ((new Date(item.start_at).getTime() - ganttRange.start) / span) * 100));
                  const widthPct = Math.max(4, Math.min(100 - leftPct, ((new Date(item.end_at).getTime() - new Date(item.start_at).getTime()) / span) * 100));
                  return (
                    <div
                      key={item.id}
                      onClick={() => setDetailId(item.id)}
                      style={{
                        display: 'grid',
                        gridTemplateColumns: '260px 1fr 70px',
                        alignItems: 'center',
                        gap: 12,
                        padding: '8px 4px',
                        borderBottom: '1px solid var(--semi-color-border)',
                        cursor: 'pointer',
                      }}
                    >
                      <div style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        <strong>#{item.id}</strong> {item.title}{' '}
                        {item.is_rework_waiting && <Tag size="small" color="red">返工待开发</Tag>}
                      </div>
                      <div style={{ position: 'relative', height: 22, background: 'var(--app-subtle-bg)', borderRadius: 4 }}>
                        <div
                          style={{
                            position: 'absolute',
                            left: `${leftPct}%`,
                            width: `${widthPct}%`,
                            height: '100%',
                            borderRadius: 4,
                            background: item.is_rework_waiting ? '#ef4444' : item.status === 5 ? '#10b981' : 'var(--semi-color-primary)',
                            display: 'flex',
                            alignItems: 'center',
                            paddingLeft: 6,
                            color: '#fff',
                            fontSize: 11,
                            overflow: 'hidden',
                          }}
                        >
                          {item.developer_name || item.project_name} ({item.progress}%)
                        </div>
                      </div>
                      <div style={{ fontSize: 12, textAlign: 'right', color: 'var(--semi-color-text-2)' }}>
                        {item.estimated_days || 1}天
                      </div>
                    </div>
                  );
                })}
              </Card>
            )}
          </div>
        </TabPane>

        <TabPane tab="统计分析与近期动态" itemKey="analytics">
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16, paddingTop: 14 }}>
            <Card title="功能区质量与问题构成" shadows="hover">
              <Table
                size="small"
                pagination={false}
                rowKey="func_area_id"
                dataSource={analytics?.func_area_stats || []}
                columns={[
                  { title: '功能区', dataIndex: 'name' },
                  { title: '需求数', dataIndex: 'total', width: 75 },
                  { title: '功能/Bug/查询', render: (_, r) => `${r.feature_count} / ${r.bug_count} / ${r.query_count}` },
                  {
                    title: 'Bug 比',
                    dataIndex: 'bug_ratio',
                    render: (v) => (
                      <Tag color={v >= 0.6 ? 'red' : 'green'} size="small">
                        {v}
                      </Tag>
                    ),
                  },
                  {
                    title: '查询占比',
                    dataIndex: 'query_ratio',
                    render: (v) => (
                      <Tag color={v >= 20 ? 'orange' : 'grey'} size="small">
                        {v}%
                      </Tag>
                    ),
                  },
                ]}
              />
            </Card>

            <Card title="成员需求工作量统计" shadows="hover">
              <Table
                size="small"
                pagination={false}
                rowKey="user_id"
                dataSource={analytics?.member_stats || []}
                columns={[
                  { title: '成员', dataIndex: 'name' },
                  { title: '开发中', dataIndex: 'in_dev' },
                  { title: '待上线', dataIndex: 'pending_release' },
                  { title: '待测试', dataIndex: 'testing' },
                  { title: '已完成', dataIndex: 'completed' },
                  { title: '合计', dataIndex: 'total' },
                ]}
              />
            </Card>

            <Card title="近期需求动态" shadows="hover" style={{ gridColumn: '1 / -1' }}>
              <Table
                size="small"
                pagination={false}
                rowKey="id"
                dataSource={recentLogs}
                columns={[
                  { title: '时间', dataIndex: 'created_at', width: 155, render: (v) => formatDateTime(v) },
                  { title: '需求', dataIndex: 'requirement_id', width: 85, render: (id) => <Button theme="borderless" size="small" onClick={() => setDetailId(id)}>#{id}</Button> },
                  { title: '操作人', dataIndex: 'created_by_name', width: 110 },
                  { title: '动作', dataIndex: 'action', width: 130, render: (a) => ACTION_LABELS[a] || a },
                  { title: '说明', dataIndex: 'note', render: (v) => v || '-' },
                ]}
              />
            </Card>
          </div>
        </TabPane>
      </Tabs>

      <RequirementDetailDrawer
        reqId={detailId}
        onClose={() => setDetailId(null)}
        onChanged={() => {
          loadAll();
          setListRefreshTick((n) => n + 1);
        }}
        onSelectReq={(id) => setDetailId(id)}
      />

      <RequirementFormModal
        visible={createOpen}
        projects={projects}
        defaultProjectId={selectedProjectId}
        onCancel={() => setCreateOpen(false)}
        onSuccess={() => {
          setCreateOpen(false);
          loadAll();
          setListRefreshTick((n) => n + 1);
        }}
      />
    </div>
  );
};
