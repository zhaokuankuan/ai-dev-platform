import React, { useCallback, useEffect, useState } from 'react';
import {
  Banner,
  Button,
  Empty,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import { IconRefresh, IconSave } from '@douyinfe/semi-icons';
import { ProjectSkillView, v1Api } from '../api/v1';

const CAT_COLORS: Record<string, 'blue' | 'green' | 'orange' | 'purple' | 'cyan' | 'grey'> = {
  backend: 'blue',
  frontend: 'cyan',
  testing: 'green',
  devops: 'orange',
  security: 'purple',
  general: 'grey',
};

interface Props {
  projectId: number;
  projectName?: string;
  canEdit?: boolean;
  onChanged?: () => void;
}

export const ProjectSkillsPanel: React.FC<Props> = ({ projectId, canEdit = true, onChanged }) => {
  const [items, setItems] = useState<ProjectSkillView[]>([]);
  const [techStack, setTechStack] = useState('');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [catFilter, setCatFilter] = useState('all');
  const [kw, setKw] = useState('');
  const [previewSkill, setPreviewSkill] = useState<ProjectSkillView | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await v1Api.listProjectSkills(projectId);
      setItems(res.items || []);
      setTechStack(res.project_tech_stack || '');
    } catch {
      // handled
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    load();
  }, [load]);

  const patchItem = (skillId: number, patch: Partial<ProjectSkillView>) => {
    setItems((prev) =>
      prev.map((it) => {
        if (it.skill_id !== skillId) return it;
        const next = { ...it, ...patch };
        next.effective_mode = next.load_mode_override || next.skill.load_mode || 'on_demand';
        return next;
      })
    );
  };

  const handleSave = async () => {
    setSaving(true);
    try {
      const res = await v1Api.saveProjectSkills(
        projectId,
        items.map((it) => ({
          skill_id: it.skill_id,
          enabled: it.enabled,
          load_mode_override: it.load_mode_override || '',
          pinned_version_id: it.pinned_version_id || 0,
          custom_note: it.custom_note || '',
        }))
      );
      Toast.success(`已保存项目 AI Skills 配置，当前启用 ${res.enabled_count} 项`);
      onChanged?.();
      load();
    } finally {
      setSaving(false);
    }
  };

  const filtered = items.filter((it) => {
    if (catFilter !== 'all' && (it.skill.category || 'general') !== catFilter) return false;
    if (kw.trim()) {
      const q = kw.trim().toLowerCase();
      const hay = `${it.skill.name} ${it.skill.description} ${it.skill.trigger_hint || ''}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  const enabledCount = items.filter((i) => i.enabled).length;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12, paddingTop: 10 }}>
      <Banner
        type="info"
        fullMode={false}
        closeIcon={null}
        description="两级按需加载机制：「按需加载 (on_demand)」仅在 AI 开工时注入极简触发索引，AI 命中对应场景时再通过 MCP get_skill 拉取全文，节省 70%+ 上下文 Token；「每次必载 (always)」会直接全文内联进 Prompt。"
      />
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <Space wrap>
          <Input
            size="small"
            style={{ width: 200 }}
            value={kw}
            onChange={setKw}
            placeholder="搜索技能名 / 触发场景..."
            showClear
          />
          <Select
            size="small"
            style={{ width: 130 }}
            value={catFilter}
            onChange={(v) => setCatFilter(String(v))}
            optionList={[
              { value: 'all', label: '全部分类' },
              { value: 'backend', label: '后端 (backend)' },
              { value: 'frontend', label: '前端 (frontend)' },
              { value: 'testing', label: '测试 (testing)' },
              { value: 'devops', label: '运维 (devops)' },
              { value: 'security', label: '安全 (security)' },
              { value: 'general', label: '通用 (general)' },
            ]}
          />
          <Tag color="blue" size="small">已启用 {enabledCount} / 共 {items.length} 项</Tag>
          {techStack && techStack !== 'custom' && (
            <Tag color="green" size="small">项目技术栈：{techStack}</Tag>
          )}
        </Space>
        <Space>
          <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading}>
            刷新
          </Button>
          {canEdit && (
            <Button size="small" theme="solid" icon={<IconSave />} loading={saving} onClick={handleSave}>
              保存装配
            </Button>
          )}
        </Space>
      </div>

      {loading ? (
        <div style={{ textAlign: 'center', padding: 36 }}><Spin /></div>
      ) : filtered.length === 0 ? (
        <Empty
          title="暂无可装配的全局 Skill"
          description="请管理员前往「节点与规则中心 → Skill 中心」创建或导入 SKILL.md 技能包后即可在此按项目勾选装配。"
        />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {filtered.map((it) => (
            <div
              key={it.skill_id}
              style={{
                padding: '10px 12px',
                borderRadius: 8,
                border: it.enabled ? '1.5px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                background: it.enabled ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-bg-2)',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <Space wrap spacing={6}>
                  <Switch
                    size="small"
                    disabled={!canEdit}
                    checked={it.enabled}
                    onChange={(checked) => patchItem(it.skill_id, { enabled: checked })}
                  />
                  <strong style={{ fontSize: 13.5 }}>{it.skill.name}</strong>
                  <Tag size="small" color={CAT_COLORS[it.skill.category || 'general'] || 'grey'}>
                    {it.skill.category || 'general'}
                  </Tag>
                  <Tag size="small" color={it.effective_mode === 'always' ? 'orange' : 'cyan'}>
                    {it.effective_mode === 'always' ? '每次必载' : '按需加载'}
                  </Tag>
                  {it.recommended && <Tag size="small" color="green" type="solid">技术栈推荐</Tag>}
                  {(it.skill.usage_count || 0) > 0 && (
                    <span style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>
                      AI 累计调用 {it.skill.usage_count} 次
                    </span>
                  )}
                </Space>
                <Button size="small" theme="borderless" onClick={() => setPreviewSkill(it)}>
                  预览 SKILL.md
                </Button>
              </div>
              <div style={{ fontSize: 12, color: 'var(--semi-color-text-1)', marginTop: 6 }}>
                {it.skill.description || '无描述'}
                {it.skill.trigger_hint && (
                  <span style={{ color: 'var(--semi-color-text-2)', marginLeft: 8 }}>
                    · 触发提示：{it.skill.trigger_hint}
                  </span>
                )}
              </div>
              {it.enabled && (
                <div style={{ display: 'grid', gridTemplateColumns: '180px 1fr', gap: 8, marginTop: 8 }}>
                  <Select
                    size="small"
                    disabled={!canEdit}
                    value={it.load_mode_override || ''}
                    onChange={(v) => patchItem(it.skill_id, { load_mode_override: String(v || '') })}
                    optionList={[
                      { value: '', label: `跟随全局 (${it.skill.load_mode === 'always' ? '每次必载' : '按需加载'})` },
                      { value: 'on_demand', label: '覆盖：按需加载 (省 Token)' },
                      { value: 'always', label: '覆盖：每次开工必载' },
                    ]}
                  />
                  <Input
                    size="small"
                    disabled={!canEdit}
                    value={it.custom_note || ''}
                    onChange={(v) => patchItem(it.skill_id, { custom_note: v })}
                    placeholder="项目级补充说明（可选，会随 Skill 一并注入给 AI）"
                  />
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      <Modal
        title={previewSkill ? `Skill 规范正文：${previewSkill.skill.name}` : 'Skill 预览'}
        visible={!!previewSkill}
        onCancel={() => setPreviewSkill(null)}
        footer={null}
        width={680}
      >
        {previewSkill && (
          <div>
            <Space style={{ marginBottom: 8 }}>
              <Tag color="blue">{previewSkill.skill.category || 'general'}</Tag>
              <Tag color={previewSkill.effective_mode === 'always' ? 'orange' : 'cyan'}>
                {previewSkill.effective_mode === 'always' ? '每次必载' : '按需加载 (MCP get_skill)'}
              </Tag>
            </Space>
            <Typography.Paragraph type="secondary" size="small">
              触发提示：{previewSkill.skill.trigger_hint || previewSkill.skill.description || '-'}
            </Typography.Paragraph>
            <pre
              style={{
                background: 'var(--app-subtle-bg)',
                padding: 12,
                borderRadius: 6,
                maxHeight: 420,
                overflow: 'auto',
                whiteSpace: 'pre-wrap',
                fontSize: 12.5,
              }}
            >
              {previewSkill.latest_md || '(暂无 SKILL.md 内容)'}
            </pre>
          </div>
        )}
      </Modal>
    </div>
  );
};
