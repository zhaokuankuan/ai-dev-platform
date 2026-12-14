import React, { useEffect, useState } from 'react';
import { Banner, Button, Checkbox, Input, InputNumber, Modal, Select, Space, Tag, TextArea, Toast } from '@douyinfe/semi-ui';
import { api, FeatureCategory, FuncArea, ProjectEpic, ProjectItem, ProjectRepo, RequirementItem } from '../api/client';
import { CREATE_CATEGORIES, EXEC_MODE_META, REQ_CATEGORY_META } from '../constants/requirement';

interface Props {
  visible: boolean;
  projects: ProjectItem[];
  defaultProjectId?: number;
  editTarget?: RequirementItem | null;
  onCancel: () => void;
  onSuccess: () => void;
  onSelectReq?: (reqId: number) => void;
}

export const RequirementFormModal: React.FC<Props> = ({
  visible,
  projects,
  defaultProjectId,
  editTarget,
  onCancel,
  onSuccess,
  onSelectReq,
}) => {
  const [projectId, setProjectId] = useState<number | undefined>(defaultProjectId);
  const [title, setTitle] = useState('');
  const [bodyMd, setBodyMd] = useState('');
  const [category, setCategory] = useState<number>(1);
  const [execMode, setExecMode] = useState<number>(0);
  const [featureCatId, setFeatureCatId] = useState<number | undefined>(undefined);
  const [funcAreaId, setFuncAreaId] = useState<number | undefined>(undefined);
  const [epicId, setEpicId] = useState<number | undefined>(undefined);
  const [repoIds, setRepoIds] = useState<number[]>([]);
  const [points, setPoints] = useState<number>(2);
  const [days, setDays] = useState<number>(1);
  const [saveAsDraft, setSaveAsDraft] = useState(false);
  const [featureCats, setFeatureCats] = useState<FeatureCategory[]>([]);
  const [funcAreas, setFuncAreas] = useState<FuncArea[]>([]);
  const [epics, setEpics] = useState<ProjectEpic[]>([]);
  const [projectRepos, setProjectRepos] = useState<ProjectRepo[]>([]);
  const [pendingTestWarn, setPendingTestWarn] = useState<{
    count: number;
    items: { id: number; title: string; status_changed_at: string }[];
  } | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!visible) return;
    if (editTarget) {
      setProjectId(editTarget.project_id);
      setTitle(editTarget.title);
      setBodyMd(editTarget.body_md);
      setCategory(editTarget.category);
      setExecMode(editTarget.exec_mode);
      setFeatureCatId(editTarget.feature_category_id || undefined);
      setFuncAreaId(editTarget.func_area_id || undefined);
      setEpicId(editTarget.epic_id || undefined);
      setRepoIds(editTarget.repo_ids || []);
      setPoints(editTarget.billing_points);
      setDays(editTarget.estimated_days);
      setSaveAsDraft(false);
    } else {
      setProjectId(defaultProjectId || projects[0]?.id);
      setTitle('');
      setBodyMd('');
      setCategory(1);
      setExecMode(0);
      setFeatureCatId(undefined);
      setFuncAreaId(undefined);
      setEpicId(undefined);
      setRepoIds([]);
      setPoints(2);
      setDays(1);
      setSaveAsDraft(false);
    }
  }, [visible, editTarget, defaultProjectId, projects]);

  useEffect(() => {
    if (!visible || !projectId) {
      setPendingTestWarn(null);
      return;
    }
    api.listFeatureCategories(projectId).then(setFeatureCats).catch(() => setFeatureCats([]));
    api.listFuncAreas(projectId).then(setFuncAreas).catch(() => setFuncAreas([]));
    api.planListEpics(projectId).then((r) => setEpics(r.items || [])).catch(() => setEpics([]));
    api.listProjectRepos(projectId).then((r) => setProjectRepos((r.items || []).filter((x) => x.enabled))).catch(() => setProjectRepos([]));
    if (!editTarget) {
      api
        .projectPendingTestSummary(projectId)
        .then((res) => {
          if (res.warn_pending_test_on_create && res.count > 0) {
            setPendingTestWarn({ count: res.count, items: res.items || [] });
          } else {
            setPendingTestWarn(null);
          }
        })
        .catch(() => setPendingTestWarn(null));
    } else {
      setPendingTestWarn(null);
    }
  }, [visible, projectId, editTarget]);

  const handleSubmit = async () => {
    if (!projectId) {
      Toast.warning('请选择所属项目');
      return;
    }
    if (!title.trim() && !bodyMd.trim()) {
      Toast.warning('请填写需求标题或需求描述');
      return;
    }
    setSaving(true);
    try {
      const payload = {
        project_id: projectId,
        title: title.trim(),
        body_md: bodyMd.trim(),
        category,
        exec_mode: execMode,
        feature_category_id: featureCatId || 0,
        func_area_id: funcAreaId || 0,
        epic_id: epicId || 0,
        repo_ids: repoIds,
        billing_points: points || 0,
        estimated_days: days || 0,
        save_as_draft: saveAsDraft,
      };
      if (editTarget) {
        await api.updateRequirement(editTarget.id, payload);
        Toast.success('需求已更新');
      } else {
        await api.createRequirement(payload);
        Toast.success(saveAsDraft ? '已存为草稿' : '需求已录入');
      }
      onSuccess();
    } catch {
      // handled
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={editTarget ? `编辑需求 #${editTarget.id}` : '录入新需求'}
      visible={visible}
      onCancel={onCancel}
      onOk={handleSubmit}
      confirmLoading={saving}
      width={680}
      okText={editTarget ? '保存修改' : saveAsDraft ? '保存草稿' : '提交需求'}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {!editTarget && pendingTestWarn && pendingTestWarn.count > 0 && (
          <Banner
            type="warning"
            fullMode={false}
            closeIcon={null}
            title={`防呆提醒：当前项目已有 ${pendingTestWarn.count} 条「待测试」需求尚未验收`}
            description={
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 4 }}>
                <div style={{ fontSize: 12 }}>
                  建议优先完成现有待测试需求的验收，避免在未验收的分支或代码状态上叠加新需求造成返工：
                </div>
                <Space wrap spacing={6}>
                  {pendingTestWarn.items.slice(0, 6).map((it) => (
                    <Tag
                      key={it.id}
                      size="small"
                      color="amber"
                      style={{ cursor: onSelectReq ? 'pointer' : 'default' }}
                      onClick={() => {
                        if (onSelectReq) {
                          onCancel();
                          onSelectReq(it.id);
                        }
                      }}
                    >
                      #{it.id} {it.title}
                    </Tag>
                  ))}
                  {pendingTestWarn.count > 6 && (
                    <Button size="small" theme="borderless" onClick={onCancel}>
                      等共 {pendingTestWarn.count} 条
                    </Button>
                  )}
                </Space>
              </div>
            }
          />
        )}

        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>所属项目 *</div>
            <Select
              style={{ width: '100%' }}
              disabled={!!editTarget}
              value={projectId}
              onChange={(v) => setProjectId(Number(v))}
              optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
            />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>需求分类</div>
            <Select
              style={{ width: '100%' }}
              value={category}
              onChange={(v) => setCategory(Number(v))}
              optionList={CREATE_CATEGORIES.map((c) => ({ value: c, label: REQ_CATEGORY_META[c]?.name || String(c) }))}
            />
          </div>
        </div>

        <div>
          <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>需求标题（留空将自动按正文首句生成）</div>
          <Input placeholder="简洁准确地描述本次交付目标" value={title} onChange={setTitle} />
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 12 }}>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>AI 执行方式</div>
            <Select
              style={{ width: '100%' }}
              value={execMode}
              onChange={(v) => setExecMode(Number(v))}
              optionList={Object.entries(EXEC_MODE_META).map(([k, v]) => ({ value: Number(k), label: v.name }))}
            />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>功能分类（审核收敛）</div>
            <Select
              style={{ width: '100%' }}
              showClear
              placeholder="可选"
              value={featureCatId}
              onChange={(v) => setFeatureCatId(v ? Number(v) : undefined)}
              optionList={featureCats.map((c) => ({ value: c.id, label: c.name }))}
            />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>功能区（统计分析）</div>
            <Select
              style={{ width: '100%' }}
              showClear
              placeholder="可选"
              value={funcAreaId}
              onChange={(v) => setFuncAreaId(v ? Number(v) : undefined)}
              optionList={funcAreas.map((a) => ({ value: a.id, label: a.name }))}
            />
          </div>
        </div>

        {projectRepos.length > 0 && (
          <div style={{ padding: 10, borderRadius: 8, background: 'var(--app-subtle-bg)', border: '1px solid var(--app-border)' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6, flexWrap: 'wrap', gap: 6 }}>
              <span style={{ fontSize: 12, fontWeight: 600 }}>
                涉及代码仓库 / 微服务模块（多选，自动切同名分支、注入对应 CLAUDE.md 并启用仓库级真并行）
              </span>
              <Space spacing={4} wrap>
                {projectRepos
                  .filter((r) => r.role_tag === 'gateway')
                  .sort((a, b) => (a.name === 'webapps' ? -1 : b.name === 'webapps' ? 1 : a.name.localeCompare(b.name)))
                  .slice(0, 6)
                  .map((gw) => (
                    <Tag
                      key={gw.id}
                      size="small"
                      color={repoIds.includes(gw.id) ? 'purple' : 'blue'}
                      type={repoIds.includes(gw.id) ? 'solid' : 'light'}
                      style={{ cursor: 'pointer' }}
                      onClick={() =>
                        setRepoIds((prev) => (prev.includes(gw.id) ? prev.filter((id) => id !== gw.id) : [...prev, gw.id]))
                      }
                    >
                      {repoIds.includes(gw.id) ? `✓ ${gw.name}` : `+ 联动网关 ${gw.name}`}
                    </Tag>
                  ))}
              </Space>
            </div>
            <Select
              multiple
              filter
              style={{ width: '100%' }}
              placeholder={`从 ${projectRepos.length} 个模块仓库中勾选涉及的 1~N 个仓库...`}
              value={repoIds}
              onChange={(v) => setRepoIds((v as number[]) || [])}
              optionList={projectRepos.map((r) => ({
                value: r.id,
                label: `${r.name} [${r.group_name || 'default'} · ${r.tech_stack || 'repo'} · ${r.default_branch}]`,
              }))}
            />
          </div>
        )}

        <div>
          <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>所属史诗 / 里程碑（Epic，可选）</div>
          <Select
            style={{ width: '100%' }}
            showClear
            placeholder="关联到项目全景规划中的某个里程碑 / 史诗"
            value={epicId}
            onChange={(v) => setEpicId(v ? Number(v) : undefined)}
            optionList={epics.map((ep) => ({
              value: ep.id,
              label: `${ep.version_tag ? `[${ep.version_tag}] ` : ''}${ep.title}`,
            }))}
          />
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>计费点数</div>
            <InputNumber style={{ width: '100%' }} min={0} step={0.5} value={points} onChange={(v) => setPoints(Number(v || 0))} />
          </div>
          <div>
            <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>预估工期（天）</div>
            <InputNumber style={{ width: '100%' }} min={0} step={0.5} value={days} onChange={(v) => setDays(Number(v || 0))} />
          </div>
        </div>

        <div>
          <div style={{ fontSize: 12, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>需求正文（支持 Markdown）</div>
          <TextArea
            rows={7}
            placeholder="写清业务背景、验收标准、接口/界面约束等..."
            value={bodyMd}
            onChange={setBodyMd}
          />
        </div>

        {!editTarget && (
          <Checkbox checked={saveAsDraft} onChange={(e) => setSaveAsDraft(!!e.target.checked)}>
            先保存为草稿（不立即进入审核队列）
          </Checkbox>
        )}
      </div>
    </Modal>
  );
};
