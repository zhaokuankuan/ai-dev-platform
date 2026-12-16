import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Button,
  Card,
  Checkbox,
  Dropdown,
  Empty,
  Input,
  Modal,
  Progress,
  Select,
  Space,
  Spin,
  Switch,
  TabPane,
  Table,
  Tabs,
  Tag,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconAlertTriangle,
  IconBolt,
  IconBookmark,
  IconComment,
  IconDelete,
  IconExternalOpen,
  IconLink,
  IconPlus,
  IconRefresh,
  IconSearch,
} from '@douyinfe/semi-icons';
import { api, FlowCard, FlowColumn, ProjectEpic, ProjectItem, RequirementLog, UserFilterPreset } from '../api/client';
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
import { SmartChatPreviewModal } from '../components/SmartChatPreviewModal';
import { ProjectReadinessBar } from '../components/ProjectReadinessBar';
import { ImportDecomposeWizardModal } from '../components/ImportDecomposeWizardModal';
import { RequirementsPage } from './RequirementsPage';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';

const PROJECT_ACCENT_COLORS = [
  '#2563eb',
  '#7c3aed',
  '#0d9488',
  '#ea580c',
  '#db2777',
  '#0284c7',
  '#16a34a',
  '#ca8a04',
];

const ANALYTICS_RANGES: { key: string; label: string }[] = [
  { key: '7d', label: '近7天' },
  { key: '30d', label: '近30天' },
  { key: '90d', label: '近90天' },
  { key: '180d', label: '近180天' },
  { key: 'this_month', label: '本月' },
  { key: 'last_month', label: '上月' },
  { key: 'all', label: '全部' },
];

function formatTokens(n?: number): string {
  if (!n) return '0';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(n);
}

function formatDeltaBadge(delta?: number, show?: boolean) {
  if (!show || delta === undefined) return null;
  const rounded = Math.round(delta * 10) / 10;
  if (rounded === 0) return <Tag size="small" color="grey" type="light">环比 0%</Tag>;
  return (
    <Tag size="small" color={rounded > 0 ? 'green' : 'red'} type="light">
      {rounded > 0 ? `↑ +${rounded}%` : `↓ ${rounded}%`}
    </Tag>
  );
}

interface DashboardPageProps {
  embeddedProjectId?: number;
}

export const DashboardPage: React.FC<DashboardPageProps> = ({ embeddedProjectId }) => {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { selectedProjectId: storeProjectId, setSelectedProjectId } = useUIStore();
  const selectedProjectId = embeddedProjectId || storeProjectId;
  const { hasPerm } = useAuthStore();
  const canCreateReq = hasPerm('requirement:create');
  const canManagePlanning = hasPerm('planning:manage');
  const [wizardOpen, setWizardOpen] = useState(false);
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [epicFilter, setEpicFilter] = useState<number | undefined>(() => {
    const raw = Number(searchParams.get('epic_id') || 0);
    return raw > 0 ? raw : undefined;
  });
  const [funcAreaDrill, setFuncAreaDrill] = useState<{ id: number; name: string } | null>(null);

  // P0.1 Board controls & filter presets
  const [boardKeyword, setBoardKeyword] = useState('');
  const [excludeProjectIds, setExcludeProjectIds] = useState<number[]>([]);
  const [sortMode, setSortMode] = useState<'project_chain' | 'dwell'>('project_chain');
  const [compactView, setCompactView] = useState<boolean>(() => localStorage.getItem('aidev_board_compact') === '1');
  const [colorByProject, setColorByProject] = useState<boolean>(() => localStorage.getItem('aidev_board_color') !== '0');
  const [hideEmptyCols, setHideEmptyCols] = useState<boolean>(() => localStorage.getItem('aidev_board_hide_empty') === '1');
  const [presets, setPresets] = useState<UserFilterPreset[]>([]);
  const [savePresetOpen, setSavePresetOpen] = useState(false);
  const [presetName, setPresetName] = useState('');

  // P1.2 Analytics range
  const [analyticsRange, setAnalyticsRange] = useState<string>('30d');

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
  const [previewChatId, setPreviewChatId] = useState<number | null>(null);
  const [createOpen, setCreateOpen] = useState(false);

  useEffect(() => {
    if (!embeddedProjectId) {
      const qPid = Number(searchParams.get('project_id') || 0);
      if (qPid > 0 && qPid !== selectedProjectId) {
        setSelectedProjectId(qPid);
      }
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
  }, [searchParams, embeddedProjectId]); // eslint-disable-line react-hooks/exhaustive-deps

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

  const loadPresets = useCallback(async () => {
    try {
      const res = await api.listFilterPresets('board');
      setPresets(res.items || []);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadPresets();
  }, [loadPresets]);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [projs, sum, fb, ana, logs, gt] = await Promise.all([
        api.myProjects(),
        api.dashboardSummary(selectedProjectId),
        api.dashboardFlowBoard({
          project_id: selectedProjectId,
          epic_id: epicFilter,
          exclude_project_ids: !selectedProjectId && excludeProjectIds.length > 0 ? excludeProjectIds.join(',') : undefined,
          keyword: boardKeyword.trim() || undefined,
          sort_mode: sortMode,
          include_draft: includeDraft ? 1 : 0,
          include_deleted: includeDeleted ? 1 : 0,
        }),
        api.dashboardAnalytics(selectedProjectId, analyticsRange),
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
  }, [selectedProjectId, epicFilter, excludeProjectIds, boardKeyword, sortMode, includeDraft, includeDeleted, analyticsRange]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const handleSavePreset = async () => {
    if (!presetName.trim()) {
      Toast.warning('请填写筛选方案名称');
      return;
    }
    const cfg = {
      project_id: selectedProjectId || 0,
      exclude_project_ids: excludeProjectIds,
      keyword: boardKeyword,
      sort_mode: sortMode,
      compact: compactView,
      color_by_project: colorByProject,
      hide_empty: hideEmptyCols,
      include_draft: includeDraft,
      include_deleted: includeDeleted,
    };
    await api.saveFilterPreset({
      name: presetName.trim(),
      scope: 'board',
      config_json: JSON.stringify(cfg),
    });
    Toast.success(`已保存筛选方案「${presetName.trim()}」`);
    setPresetName('');
    setSavePresetOpen(false);
    loadPresets();
  };

  const applyPreset = (p: UserFilterPreset) => {
    try {
      const cfg = JSON.parse(p.config_json || '{}');
      setSelectedProjectId(cfg.project_id ? Number(cfg.project_id) : undefined);
      setExcludeProjectIds(Array.isArray(cfg.exclude_project_ids) ? cfg.exclude_project_ids : []);
      setBoardKeyword(typeof cfg.keyword === 'string' ? cfg.keyword : '');
      setSortMode(cfg.sort_mode === 'dwell' ? 'dwell' : 'project_chain');
      if (typeof cfg.compact === 'boolean') {
        setCompactView(cfg.compact);
        localStorage.setItem('aidev_board_compact', cfg.compact ? '1' : '0');
      }
      if (typeof cfg.color_by_project === 'boolean') {
        setColorByProject(cfg.color_by_project);
        localStorage.setItem('aidev_board_color', cfg.color_by_project ? '1' : '0');
      }
      if (typeof cfg.hide_empty === 'boolean') {
        setHideEmptyCols(cfg.hide_empty);
        localStorage.setItem('aidev_board_hide_empty', cfg.hide_empty ? '1' : '0');
      }
      if (typeof cfg.include_draft === 'boolean') setIncludeDraft(cfg.include_draft);
      if (typeof cfg.include_deleted === 'boolean') setIncludeDeleted(cfg.include_deleted);
      Toast.success(`已切换至筛选方案「${p.name}」`);
    } catch {
      Toast.error('方案配置解析失败');
    }
  };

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
    const base = compactView ? 'flow-card flow-card-compact' : 'flow-card';
    if (!highlightId) return base;
    if (card.id === highlightId) return `${base} chain-focus`;
    if (chainSets.up.has(card.id)) return `${base} chain-up`;
    if (chainSets.down.has(card.id)) return `${base} chain-down`;
    return `${base} chain-dim`;
  };

  const visibleColumns = useMemo(
    () => (hideEmptyCols ? columns.filter((c) => c.count > 0) : columns),
    [columns, hideEmptyCols]
  );

  const periodKPI = analytics?.period_kpi;
  const tokSum = analytics?.token_summary;
  const cacheHitPct =
    tokSum && tokSum.input_tokens + tokSum.cache_read > 0
      ? Math.round((tokSum.cache_read * 100) / (tokSum.input_tokens + tokSum.cache_read))
      : 0;

  const activeProject = useMemo(() => {
    if (selectedProjectId) return projects.find((p) => p.id === selectedProjectId) || null;
    return projects.length === 1 ? projects[0] : null;
  }, [projects, selectedProjectId]);

  return (
    <div>
      <div className="page-toolbar" style={embeddedProjectId ? { padding: '8px 12px', marginBottom: 10 } : undefined}>
        <Space wrap>
          {!embeddedProjectId && (
            <>
              <Typography.Title heading={4} style={{ margin: 0 }}>
                需求看板
              </Typography.Title>
              <Select
                style={{ width: 200 }}
                placeholder="全部可见项目"
                showClear
                filter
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
            </>
          )}
          {!embeddedProjectId && !selectedProjectId && projects.length > 1 && tab === 'board' && (
            <Select
              multiple
              maxTagCount={1}
              style={{ width: 170 }}
              placeholder="排除项目"
              value={excludeProjectIds}
              onChange={(v) => setExcludeProjectIds((v as number[]) || [])}
              optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
            />
          )}
          {selectedProjectId && epics.length > 0 && (
            <Select
              style={{ width: 195 }}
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
          {tab === 'board' && (
            <Input
              prefix={<IconSearch />}
              style={{ width: 175 }}
              placeholder="搜 #编号/标题"
              showClear
              value={boardKeyword}
              onChange={setBoardKeyword}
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
            <Dropdown
              trigger="click"
              position="bottomRight"
              render={
                <Dropdown.Menu style={{ minWidth: 220 }}>
                  <Dropdown.Title>已保存的看板筛选方案</Dropdown.Title>
                  {presets.length === 0 ? (
                    <Dropdown.Item disabled>暂无保存的方案</Dropdown.Item>
                  ) : (
                    presets.map((p) => (
                      <Dropdown.Item key={p.id} onClick={() => applyPreset(p)}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', width: '100%', gap: 8 }}>
                          <span>{p.name}</span>
                          <Button
                            size="small"
                            type="danger"
                            theme="borderless"
                            icon={<IconDelete />}
                            onClick={async (e) => {
                              e.stopPropagation();
                              await api.deleteFilterPreset(p.id);
                              Toast.success('方案已删除');
                              loadPresets();
                            }}
                          />
                        </div>
                      </Dropdown.Item>
                    ))
                  )}
                  <Dropdown.Divider />
                  <Dropdown.Item icon={<IconPlus />} onClick={() => setSavePresetOpen(true)}>
                    保存当前视图为新方案
                  </Dropdown.Item>
                </Dropdown.Menu>
              }
            >
              <Button icon={<IconBookmark />} theme="light">
                筛选方案 {presets.length > 0 ? `(${presets.length})` : ''}
              </Button>
            </Dropdown>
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
          {!embeddedProjectId && activeProject?.test_env_url && (
            <Button
              theme="light"
              type="secondary"
              icon={<IconExternalOpen />}
              onClick={() => window.open(activeProject.test_env_url, '_blank', 'noopener,noreferrer')}
            >
              打开测试环境
            </Button>
          )}
          {canManagePlanning && (selectedProjectId || projects.length > 0) && !embeddedProjectId && (
            <Button
              theme="light"
              type="primary"
              icon={<IconBolt />}
              onClick={() => setWizardOpen(true)}
            >
              导入并拆解
            </Button>
          )}
          {canCreateReq && (
            <Button theme="solid" icon={<IconPlus />} onClick={() => setCreateOpen(true)}>
              录入需求
            </Button>
          )}
        </Space>
      </div>

      {!embeddedProjectId && activeProject && (
        <ProjectReadinessBar project={activeProject} onWorkspaceChanged={loadAll} />
      )}

      {/* KPI Cards */}
      {summary && (
        <div className="kpi-grid">
          <div className="kpi-card">
            <div className="kpi-label">活跃项目 / 需求总数</div>
            <div className="kpi-value">
              {summary.active_projects}{' '}
              <span style={{ fontSize: 14, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>
                / {summary.total_requirements} 条
              </span>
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
              {summary.total_points}{' '}
              <span style={{ fontSize: 14, fontWeight: 400, color: 'var(--semi-color-text-2)' }}>
                点 / {summary.total_days}天
              </span>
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
          {/* P0.1 Secondary View-Mode Control Strip */}
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: 10,
              padding: '10px 12px',
              marginTop: 10,
              marginBottom: 10,
              borderRadius: 10,
              background: 'var(--app-surface-bg)',
              border: '1px solid var(--app-border)',
              fontSize: 12.5,
            }}
          >
            <Space wrap spacing={14}>
              <Space spacing={6}>
                <span style={{ color: 'var(--semi-color-text-2)' }}>排序</span>
                <Select
                  size="small"
                  style={{ width: 165 }}
                  value={sortMode}
                  onChange={(v) => setSortMode(v === 'dwell' ? 'dwell' : 'project_chain')}
                  optionList={[
                    { value: 'project_chain', label: '按项目与前置链归拢' },
                    { value: 'dwell', label: '按停留最久优先' },
                  ]}
                />
              </Space>
              <Space spacing={6}>
                <Switch
                  size="small"
                  checked={compactView}
                  onChange={(v) => {
                    setCompactView(v);
                    localStorage.setItem('aidev_board_compact', v ? '1' : '0');
                  }}
                />
                <span>紧凑视图</span>
              </Space>
              <Space spacing={6}>
                <Switch
                  size="small"
                  checked={colorByProject}
                  onChange={(v) => {
                    setColorByProject(v);
                    localStorage.setItem('aidev_board_color', v ? '1' : '0');
                  }}
                />
                <span>按项目上色</span>
              </Space>
              <Space spacing={6}>
                <Switch
                  size="small"
                  checked={hideEmptyCols}
                  onChange={(v) => {
                    setHideEmptyCols(v);
                    localStorage.setItem('aidev_board_hide_empty', v ? '1' : '0');
                  }}
                />
                <span>隐藏空列</span>
              </Space>
            </Space>
            <Space wrap spacing={12}>
              <Checkbox checked={includeDraft} onChange={(e) => setIncludeDraft(!!e.target.checked)}>
                显示草稿
              </Checkbox>
              <Checkbox checked={includeDeleted} onChange={(e) => setIncludeDeleted(!!e.target.checked)}>
                显示回收站
              </Checkbox>
            </Space>
          </div>

          <div>
            {loading && columns.length === 0 ? (
              <div style={{ textAlign: 'center', padding: 60 }}>
                <Spin size="large" />
              </div>
            ) : visibleColumns.length === 0 ? (
              <Empty description="暂无可见项目或符合筛选条件的需求" />
            ) : (
              <div className="flowboard-wrap">
                {visibleColumns.map((col) => {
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
                            中位 {formatDwell(col.median_dwell_seconds)} · 最久 {formatDwell(col.max_dwell_seconds)}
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
                            const projColor = PROJECT_ACCENT_COLORS[card.project_id % PROJECT_ACCENT_COLORS.length];
                            return (
                              <div
                                key={card.id}
                                className={cardClass(card)}
                                style={colorByProject ? { borderLeft: `3.5px solid ${projColor}` } : undefined}
                                onClick={() => setDetailId(card.id)}
                              >
                                <div style={{ display: 'flex', justifyContent: 'space-between', gap: 6, marginBottom: compactView ? 4 : 6 }}>
                                  <Space spacing={4} wrap>
                                    <Typography.Text type="tertiary" size="small">
                                      #{card.id}
                                    </Typography.Text>
                                    {cat && (
                                      <Tag size="small" color={cat.color} type="light">
                                        {cat.name}
                                      </Tag>
                                    )}
                                    {!compactView && (card.epic_version_tag || card.epic_title) && (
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
                                    {!compactView && card.repo_names && card.repo_names.length > 0 && (
                                      <>
                                        {card.repo_names.slice(0, 3).map((rn) => (
                                          <Tag key={rn} size="small" color="cyan" type="light">
                                            {rn}
                                          </Tag>
                                        ))}
                                        {card.repo_names.length > 3 && (
                                          <Tag size="small" color="grey" type="light">+{card.repo_names.length - 3}仓</Tag>
                                        )}
                                      </>
                                    )}
                                    {card.exec_mode === 2 && (
                                      <Tag size="small" color="indigo" type="light">
                                        {EXEC_MODE_META[2].name}
                                      </Tag>
                                    )}
                                    {(card.pending_bypass_count || 0) > 0 && (
                                      <Tag size="small" color="red" type="solid">
                                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
                                          <IconAlertTriangle size="extra-small" />
                                          待审高危权限×{card.pending_bypass_count}
                                        </span>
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
                                    {!compactView && card.status === 4 && card.test_env_url && (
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
                                    {!compactView && card.status === 4 && (card.test_session_name || card.has_test_cmd) && (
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

                                <div
                                  style={{
                                    fontWeight: 500,
                                    fontSize: compactView ? 12.5 : 13,
                                    lineHeight: 1.45,
                                    marginBottom: compactView ? 4 : 7,
                                  }}
                                >
                                  {card.title}
                                </div>

                                {!compactView && card.progress > 0 && card.progress < 100 && (
                                  <Progress percent={card.progress} size="small" style={{ marginBottom: 6 }} />
                                )}

                                {/* P0.1 Enriched Telemetry & Origin Chat Strip */}
                                {!compactView &&
                                  ((card.dev_seconds || 0) > 0 ||
                                    (card.total_tokens || 0) > 0 ||
                                    (card.context_pct || 0) > 0 ||
                                    (card.segment_count || 0) > 1 ||
                                    (card.source_chat_id || 0) > 0) && (
                                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginBottom: 6 }}>
                                      {(card.dev_seconds || 0) > 0 && (
                                        <Tag size="small" color="grey" type="light">
                                          AI耗时 {formatDwell(card.dev_seconds || 0)}
                                        </Tag>
                                      )}
                                      {(card.total_tokens || 0) > 0 && (
                                        <Tag size="small" color="blue" type="light">
                                          {formatTokens(card.total_tokens)} · ¥{(card.total_cost_cny || 0).toFixed(2)}
                                        </Tag>
                                      )}
                                      {((card.context_pct || 0) > 0 || (card.segment_count || 0) > 1) && (
                                        <Tag size="small" color={(card.context_pct || 0) >= 80 ? 'orange' : 'cyan'} type="light">
                                          {(card.context_pct || 0) > 0 ? `上下文 ${card.context_pct}%` : ''}
                                          {(card.context_pct || 0) > 0 && (card.segment_count || 0) > 1 ? ' · ' : ''}
                                          {(card.segment_count || 0) > 1 ? `${card.segment_count}段` : ''}
                                        </Tag>
                                      )}
                                      {(card.source_chat_id || 0) > 0 && (
                                        <Tooltip content="点击就地预览来源智能会话（不离开看板）">
                                          <Tag
                                            size="small"
                                            color="purple"
                                            type="light"
                                            style={{ cursor: 'pointer' }}
                                            onClick={(e) => {
                                              e.stopPropagation();
                                              setPreviewChatId(card.source_chat_id || null);
                                            }}
                                          >
                                            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 3 }}>
                                              <IconComment size="extra-small" />
                                              会话 #{card.source_chat_id}
                                            </span>
                                          </Tag>
                                        </Tooltip>
                                      )}
                                    </div>
                                  )}

                                <div
                                  style={{
                                    display: 'flex',
                                    justifyContent: 'space-between',
                                    fontSize: 11,
                                    color: 'var(--semi-color-text-2)',
                                  }}
                                >
                                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                                    {colorByProject && (
                                      <span
                                        style={{
                                          width: 7,
                                          height: 7,
                                          borderRadius: '50%',
                                          background: projColor,
                                          display: 'inline-block',
                                          flexShrink: 0,
                                        }}
                                      />
                                    )}
                                    {card.project_name}
                                  </span>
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
            externalFuncAreaId={funcAreaDrill?.id}
            externalFuncAreaName={funcAreaDrill?.name}
            onClearFuncArea={() => setFuncAreaDrill(null)}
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
                  const widthPct = Math.max(
                    4,
                    Math.min(100 - leftPct, ((new Date(item.end_at).getTime() - new Date(item.start_at).getTime()) / span) * 100)
                  );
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
                        {item.is_rework_waiting && (
                          <Tag size="small" color="red">
                            返工待开发
                          </Tag>
                        )}
                      </div>
                      <div style={{ position: 'relative', height: 22, background: 'var(--app-subtle-bg)', borderRadius: 4 }}>
                        <div
                          style={{
                            position: 'absolute',
                            left: `${leftPct}%`,
                            width: `${widthPct}%`,
                            height: '100%',
                            borderRadius: 4,
                            background: item.is_rework_waiting
                              ? '#ef4444'
                              : item.status === 5
                                ? '#10b981'
                                : 'var(--semi-color-primary)',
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
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16, paddingTop: 14 }}>
            {/* P1.2 Time Range Selector Bar */}
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
              <Space wrap spacing={6}>
                <Typography.Text strong size="small">
                  统计时间窗：
                </Typography.Text>
                {ANALYTICS_RANGES.map((r) => (
                  <Button
                    key={r.key}
                    size="small"
                    theme={analyticsRange === r.key ? 'solid' : 'light'}
                    type={analyticsRange === r.key ? 'primary' : 'tertiary'}
                    onClick={() => setAnalyticsRange(r.key)}
                  >
                    {r.label}
                  </Button>
                ))}
              </Space>
              {analytics?.range_label && (
                <Typography.Text type="tertiary" size="small">
                  当前口径：{analytics.range_label} {analytics.has_comparison ? '（含上周期环比）' : ''}
                </Typography.Text>
              )}
            </div>

            {/* P1.2 Period KPI & P50/P85 Cycle Time Cards */}
            {periodKPI && (
              <div className="kpi-grid" style={{ marginBottom: 0 }}>
                <div className="kpi-card">
                  <div className="kpi-label">周期新增需求</div>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                    <div className="kpi-value">{periodKPI.created}</div>
                    {formatDeltaBadge(periodKPI.created_delta_pct, analytics?.has_comparison)}
                  </div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">开发完成</div>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                    <div className="kpi-value" style={{ color: '#2563eb' }}>{periodKPI.dev_done}</div>
                    {formatDeltaBadge(periodKPI.dev_done_delta_pct, analytics?.has_comparison)}
                  </div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">验收闭环 / 交付点数</div>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                    <div className="kpi-value" style={{ color: '#10b981' }}>
                      {periodKPI.completed}
                      <span style={{ fontSize: 13, fontWeight: 500, color: 'var(--semi-color-text-2)', marginLeft: 4 }}>
                        / {periodKPI.completed_points}点
                      </span>
                    </div>
                    {formatDeltaBadge(periodKPI.completed_delta_pct, analytics?.has_comparison)}
                  </div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">端到端交付周期 (P50 / P85)</div>
                  <div className="kpi-value" style={{ fontSize: 21 }}>
                    {periodKPI.lead_time_p50_hours}h{' '}
                    <span style={{ fontSize: 13, fontWeight: 500, color: 'var(--semi-color-text-2)' }}>
                      / P85 {periodKPI.lead_time_p85_hours}h
                    </span>
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                    纯开发耗时中位：{periodKPI.dev_time_p50_hours}h
                  </div>
                </div>
                {tokSum && (
                  <div className="kpi-card">
                    <div className="kpi-label">AI Token 消耗与缓存复用</div>
                    <div className="kpi-value" style={{ fontSize: 21, color: '#7c3aed' }}>
                      ¥{tokSum.cost_cny.toFixed(2)}{' '}
                      <span style={{ fontSize: 12.5, fontWeight: 500, color: 'var(--semi-color-text-2)' }}>
                        ({formatTokens(tokSum.total_tokens)})
                      </span>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)', marginTop: 4 }}>
                      入 {formatTokens(tokSum.input_tokens)} · 出 {formatTokens(tokSum.output_tokens)} · 缓存命中 {cacheHitPct}%
                    </div>
                  </div>
                )}
              </div>
            )}

            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 16 }}>
              <Card
                title="功能区健康度与问题构成（点击可下钻需求明细）"
                headerExtraContent={
                  <Space spacing={4}>
                    <Tag size="small" color="red" type="light">Bug比 ≥ 0.6 预警</Tag>
                    <Tag size="small" color="orange" type="light">查询占比 ≥ 20% 预警</Tag>
                  </Space>
                }
                shadows="hover"
              >
                <Table
                  size="small"
                  pagination={false}
                  rowKey="func_area_id"
                  dataSource={analytics?.func_area_stats || []}
                  columns={[
                    {
                      title: '功能区',
                      dataIndex: 'name',
                      render: (v, r) => (
                        <Space spacing={6}>
                          <Button
                            size="small"
                            theme="borderless"
                            style={{ padding: 0, fontWeight: 600 }}
                            onClick={() => {
                              setFuncAreaDrill({ id: r.func_area_id, name: r.name });
                              setTab('list');
                            }}
                          >
                            {v}
                          </Button>
                          {(r.bug_alert || r.bug_ratio >= 0.6) && (
                            <Tag size="small" color="red" type="solid">质量预警</Tag>
                          )}
                          {(r.query_alert || r.query_ratio >= 20) && (
                            <Tag size="small" color="orange" type="solid">高频咨询</Tag>
                          )}
                        </Space>
                      ),
                    },
                    { title: '需求数', dataIndex: 'total', width: 70 },
                    { title: '功能/Bug/查询', render: (_, r) => `${r.feature_count} / ${r.bug_count} / ${r.query_count}` },
                    {
                      title: 'Bug 比',
                      dataIndex: 'bug_ratio',
                      width: 75,
                      render: (v) => (
                        <Tag color={v >= 0.6 ? 'red' : 'green'} size="small">
                          {v}
                        </Tag>
                      ),
                    },
                    {
                      title: '查询占比',
                      dataIndex: 'query_ratio',
                      width: 82,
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
                    {
                      title: '需求',
                      dataIndex: 'requirement_id',
                      width: 85,
                      render: (id) => (
                        <Button theme="borderless" size="small" onClick={() => setDetailId(id)}>
                          #{id}
                        </Button>
                      ),
                    },
                    { title: '操作人', dataIndex: 'created_by_name', width: 110 },
                    { title: '动作', dataIndex: 'action', width: 130, render: (a) => ACTION_LABELS[a] || a },
                    { title: '说明', dataIndex: 'note', render: (v) => v || '-' },
                  ]}
                />
              </Card>
            </div>
          </div>
        </TabPane>
      </Tabs>

      <Modal
        title="保存当前看板筛选方案"
        visible={savePresetOpen}
        onCancel={() => setSavePresetOpen(false)}
        onOk={handleSavePreset}
        width={420}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <Typography.Text type="secondary" size="small">
            将保存当前项目筛选、排除列表、排序方式、紧凑/上色/空列开关及草稿选项，随时一键切换。
          </Typography.Text>
          <Input
            placeholder="例如：我的主线项目（紧凑视图）"
            value={presetName}
            onChange={setPresetName}
            onEnterPress={handleSavePreset}
          />
        </div>
      </Modal>

      <SmartChatPreviewModal chatId={previewChatId} onClose={() => setPreviewChatId(null)} />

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
        onSelectReq={(id) => setDetailId(id)}
        onSuccess={() => {
          setCreateOpen(false);
          loadAll();
          setListRefreshTick((n) => n + 1);
        }}
      />

      {!embeddedProjectId && (
        <ImportDecomposeWizardModal
          visible={wizardOpen}
          projects={projects}
          defaultProjectId={selectedProjectId || projects[0]?.id}
          onClose={() => setWizardOpen(false)}
          onCompleted={() => {
            loadAll();
            setListRefreshTick((n) => n + 1);
          }}
        />
      )}
    </div>
  );
};
