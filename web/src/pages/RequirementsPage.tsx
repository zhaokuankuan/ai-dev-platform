import React, { useCallback, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Button, Checkbox, Input, Progress, Select, Space, Table, Tag, Toast, Typography } from '@douyinfe/semi-ui';
import { IconDownload, IconEdit, IconPlus, IconRefresh, IconSearch } from '@douyinfe/semi-icons';
import { api, ProjectEpic, ProjectItem, RequirementItem, RequirementTag } from '../api/client';
import { v1Api } from '../api/v1';
import {
  CREATE_CATEGORIES,
  EXEC_MODE_META,
  formatDateTime,
  REQ_CATEGORY_META,
  REQ_STATUS,
  REQ_STATUS_META,
} from '../constants/requirement';
import { RequirementDetailDrawer } from '../components/RequirementDetailDrawer';
import { RequirementFormModal } from '../components/RequirementFormModal';
import { useUIStore } from '../stores/uiStore';
import { useAuthStore } from '../stores/authStore';

export interface RequirementsPageProps {
  embedded?: boolean;
  externalEpicId?: number;
  externalFuncAreaId?: number;
  externalFuncAreaName?: string;
  onClearFuncArea?: () => void;
  refreshSignal?: number;
  onChanged?: () => void;
}

export const RequirementsPage: React.FC<RequirementsPageProps> = ({
  embedded = false,
  externalEpicId,
  externalFuncAreaId,
  externalFuncAreaName,
  onClearFuncArea,
  refreshSignal = 0,
  onChanged,
}) => {
  const [searchParams, setSearchParams] = useSearchParams();
  const { selectedProjectId, setSelectedProjectId } = useUIStore();
  const { hasPerm } = useAuthStore();
  const canCreateReq = hasPerm('requirement:create');
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [epicFilter, setEpicFilter] = useState<number | undefined>(externalEpicId);
  const effectiveEpicId = embedded ? externalEpicId : epicFilter;
  const [tags, setTags] = useState<RequirementTag[]>([]);
  const [items, setItems] = useState<RequirementItem[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);

  const [keyword, setKeyword] = useState('');
  const [statusFilter, setStatusFilter] = useState<string | undefined>(() => {
    const raw = searchParams.get('status');
    return raw && raw.trim() ? raw.trim() : undefined;
  });
  const [catFilter, setCatFilter] = useState<number | undefined>(undefined);
  const [tagFilter, setTagFilter] = useState<number | undefined>(undefined);
  const [onlyRework, setOnlyRework] = useState(false);
  const [selectedRowKeys, setSelectedRowKeys] = useState<(string | number)[]>([]);

  const [detailId, setDetailId] = useState<number | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<RequirementItem | null>(null);

  useEffect(() => {
    if (embedded) return;
    if (!selectedProjectId) {
      setEpics([]);
      setEpicFilter(undefined);
      return;
    }
    api
      .planListEpics(selectedProjectId)
      .then((r) => setEpics(r.items || []))
      .catch(() => setEpics([]));
  }, [embedded, selectedProjectId]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [projs, myTags, res] = await Promise.all([
        api.myProjects(),
        api.listTags(),
        api.listRequirements({
          project_id: selectedProjectId,
          epic_id: effectiveEpicId,
          func_area_id: externalFuncAreaId,
          keyword: keyword.trim() || undefined,
          statuses: statusFilter,
          category: catFilter,
          tag_id: tagFilter,
          min_back_count: onlyRework ? 1 : undefined,
          page_size: 100,
        }),
      ]);
      setProjects(projs);
      setTags(myTags);
      setItems(res.items);
      setTotal(res.total);
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, [selectedProjectId, effectiveEpicId, externalFuncAreaId, keyword, statusFilter, catFilter, tagFilter, onlyRework]);

  useEffect(() => {
    load();
  }, [load, refreshSignal]);

  useEffect(() => {
    const qStatus = searchParams.get('status');
    if (qStatus && qStatus.trim() && qStatus.trim() !== statusFilter) {
      setStatusFilter(qStatus.trim());
    }
    if (embedded) return;
    const pid = Number(searchParams.get('project_id') || 0);
    const rid = Number(searchParams.get('req_id') || 0);
    if (pid > 0 && pid !== selectedProjectId) {
      setSelectedProjectId(pid);
    }
    if (rid > 0) {
      setDetailId(rid);
      const next = new URLSearchParams(searchParams);
      next.delete('req_id');
      setSearchParams(next, { replace: true });
    }
  }, [embedded, searchParams, selectedProjectId, setSelectedProjectId, setSearchParams]); // eslint-disable-line react-hooks/exhaustive-deps

  const handleBatchStartDev = async () => {
    const ids = selectedRowKeys.map(Number);
    const res = await api.batchStartDev(ids);
    if (res.skipped && res.skipped.length > 0) {
      Toast.warning(`进入开发成功 ${res.succeeded} 条，跳过 ${res.skipped.length} 条（${res.skipped[0].reason}）`);
    } else {
      Toast.success(`批量进入开发成功 ${res.succeeded} 条`);
    }
    setSelectedRowKeys([]);
    load();
    onChanged?.();
  };

  const handleBatchRelease = async () => {
    const ids = selectedRowKeys.map(Number);
    const res = await api.batchRelease(ids, '批量发布上线');
    Toast.success(`批量发布上线成功 ${res.succeeded} 条`);
    setSelectedRowKeys([]);
    load();
    onChanged?.();
  };

  return (
    <div style={embedded ? { paddingTop: 12 } : undefined}>
      <div className="page-toolbar" style={embedded ? { marginBottom: 12 } : undefined}>
        <Space wrap>
          {!embedded && (
            <>
              <Typography.Title heading={4} style={{ margin: 0 }}>
                需求开发
              </Typography.Title>
              <Select
                style={{ width: 190 }}
                placeholder="全部项目"
                showClear
                value={selectedProjectId}
                onChange={(v) => {
                  setSelectedProjectId(v ? Number(v) : undefined);
                  setEpicFilter(undefined);
                }}
                optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
              />
              {selectedProjectId && epics.length > 0 && (
                <Select
                  style={{ width: 190 }}
                  placeholder="按史诗筛选"
                  showClear
                  value={epicFilter}
                  onChange={(v) => setEpicFilter(v ? Number(v) : undefined)}
                  optionList={epics.map((ep) => ({
                    value: ep.id,
                    label: `${ep.version_tag ? `[${ep.version_tag}] ` : ''}${ep.title}`,
                  }))}
                />
              )}
            </>
          )}
          <Select
            style={{ width: 140 }}
            placeholder="状态筛选"
            showClear
            value={statusFilter}
            onChange={(v) => setStatusFilter(v !== undefined ? String(v) : undefined)}
            optionList={Object.entries(REQ_STATUS_META).map(([k, v]) => ({ value: k, label: v.name }))}
          />
          <Select
            style={{ width: 130 }}
            placeholder="分类筛选"
            showClear
            value={catFilter}
            onChange={(v) => setCatFilter(v !== undefined ? Number(v) : undefined)}
            optionList={CREATE_CATEGORIES.map((c) => ({ value: c, label: REQ_CATEGORY_META[c].name }))}
          />
          {tags.length > 0 && (
            <Select
              style={{ width: 130 }}
              placeholder="我的标记"
              showClear
              value={tagFilter}
              onChange={(v) => setTagFilter(v !== undefined ? Number(v) : undefined)}
              optionList={tags.map((t) => ({ value: t.id, label: `${t.name} (${t.usage_count || 0})` }))}
            />
          )}
          {externalFuncAreaId !== undefined && (
            <Tag color="violet" closable onClose={() => onClearFuncArea?.()}>
              功能区：{externalFuncAreaName || `#${externalFuncAreaId}`}
            </Tag>
          )}
          <Input
            prefix={<IconSearch />}
            style={{ width: 210 }}
            placeholder="搜编号/标题/正文"
            showClear
            value={keyword}
            onChange={setKeyword}
            onEnterPress={load}
          />
          <Checkbox checked={onlyRework} onChange={(e) => setOnlyRework(!!e.target.checked)}>
            仅看返工
          </Checkbox>
        </Space>

        <Space>
          <Button
            icon={<IconDownload />}
            onClick={() =>
              window.open(
                v1Api.exportRequirementsCSVUrl({
                  project_id: selectedProjectId,
                  status: statusFilter,
                  keyword: keyword.trim() || undefined,
                }),
                '_blank'
              )
            }
          >
            导出 CSV
          </Button>
          {!embedded && (
            <>
              <Button icon={<IconRefresh />} onClick={load} loading={loading}>
                刷新
              </Button>
              {canCreateReq && (
                <Button
                  theme="solid"
                  icon={<IconPlus />}
                  onClick={() => {
                    setEditTarget(null);
                    setModalOpen(true);
                  }}
                >
                  录入需求
                </Button>
              )}
            </>
          )}
        </Space>
      </div>

      {selectedRowKeys.length > 0 && (
        <div
          style={{
            marginBottom: 12,
            padding: '8px 14px',
            background: 'var(--app-subtle-bg)',
            border: '1px solid var(--app-border)',
            borderRadius: 8,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
          }}
        >
          <span>已选择 <b>{selectedRowKeys.length}</b> 条需求</span>
          <Space>
            <Button size="small" theme="solid" onClick={handleBatchStartDev}>
              批量进入开发
            </Button>
            <Button size="small" theme="light" onClick={handleBatchRelease}>
              批量发布上线
            </Button>
            <Button size="small" theme="borderless" onClick={() => setSelectedRowKeys([])}>
              取消选择
            </Button>
          </Space>
        </div>
      )}

      <Table
        loading={loading}
        rowKey="id"
        dataSource={items}
        pagination={{ total, pageSize: 50 }}
        rowSelection={{
          selectedRowKeys,
          onChange: (keys) => setSelectedRowKeys(keys || []),
        }}
        onRow={(record) => ({
          onClick: () => record && setDetailId(record.id),
          style: { cursor: 'pointer' },
        })}
        columns={[
          { title: 'ID', dataIndex: 'id', width: 70, render: (id) => `#${id}` },
          {
            title: '需求标题',
            dataIndex: 'title',
            render: (t, r) => (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                <div style={{ fontWeight: 500 }}>{t}</div>
                <Space spacing={4} wrap>
                  <Tag size="small" color={REQ_CATEGORY_META[r.category]?.color || 'grey'} type="light">
                    {REQ_CATEGORY_META[r.category]?.name || r.category}
                  </Tag>
                  {(r.epic_version_tag || r.epic_title) && (
                    <Tag size="small" color="violet" type="light">
                      {r.epic_version_tag ? `[${r.epic_version_tag}] ` : ''}
                      {r.epic_title || ''}
                    </Tag>
                  )}
                  {r.exec_mode === 2 && (
                    <Tag size="small" color="indigo" type="light">
                      {EXEC_MODE_META[2].name}
                    </Tag>
                  )}
                  {r.module_count > 0 && (
                    <Tag size="small" color="cyan" type="light">
                      {r.module_count} 模块
                    </Tag>
                  )}
                  {r.prereq_blocked ? (
                    <Tag size="small" color="amber" type="solid">
                      前置阻塞 ({(r.unmet_prereq_ids || []).map((id) => `#${id}`).join(',')})
                    </Tag>
                  ) : r.prereq_ids.length > 0 ? (
                    <Tag size="small" color="amber" type="light">
                      前置 {r.prereq_ids.length}
                    </Tag>
                  ) : null}
                  {r.back_count > 0 && (
                    <Tag size="small" color="red">
                      返工 {r.back_count} 次
                    </Tag>
                  )}
                  {r.tags.map((tg) => (
                    <Tag key={tg.id} size="small" color="blue">
                      {tg.name}
                    </Tag>
                  ))}
                </Space>
              </div>
            ),
          },
          { title: '所属项目', dataIndex: 'project_name', width: 140 },
          {
            title: '状态',
            dataIndex: 'status',
            width: 100,
            render: (st) => (
              <Tag color={REQ_STATUS_META[st]?.color || 'grey'}>{REQ_STATUS_META[st]?.name || st}</Tag>
            ),
          },
          {
            title: '进度',
            dataIndex: 'progress',
            width: 120,
            render: (p) => <Progress percent={p} showInfo size="small" />,
          },
          {
            title: '点数/工期',
            width: 105,
            render: (_, r) => `${r.billing_points}点 / ${r.estimated_days}天`,
          },
          {
            title: '发起 / 开发',
            width: 145,
            render: (_, r) => `${r.creator_name || '-'} / ${r.developer_name || '-'}`,
          },
          {
            title: '更新时间',
            dataIndex: 'updated_at',
            width: 145,
            render: (v) => formatDateTime(v),
          },
          {
            title: '操作',
            width: 90,
            render: (_, r) => (
              <Button
                size="small"
                icon={<IconEdit />}
                theme="borderless"
                disabled={r.status === REQ_STATUS.COMPLETED || r.status === REQ_STATUS.DELETED}
                onClick={(e) => {
                  e.stopPropagation();
                  setEditTarget(r);
                  setModalOpen(true);
                }}
              >
                编辑
              </Button>
            ),
          },
        ]}
      />

      <RequirementDetailDrawer
        reqId={detailId}
        onClose={() => setDetailId(null)}
        onChanged={() => {
          load();
          onChanged?.();
        }}
        onSelectReq={(id) => setDetailId(id)}
      />

      <RequirementFormModal
        visible={modalOpen}
        projects={projects}
        defaultProjectId={selectedProjectId}
        editTarget={editTarget}
        onCancel={() => setModalOpen(false)}
        onSuccess={() => {
          setModalOpen(false);
          load();
          onChanged?.();
        }}
      />
    </div>
  );
};
