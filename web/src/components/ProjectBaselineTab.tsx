import React, { useCallback, useEffect, useState } from 'react';
import { Banner, Button, Card, Empty, Select, Space, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import { IconBranch, IconCode, IconRefresh } from '@douyinfe/semi-icons';
import { api, BaselineCommit, ProjectRepo } from '../api/client';
import { MarkdownView } from './MarkdownView';

const SOURCE_META: Record<string, { label: string; color: 'green' | 'blue' | 'purple' | 'grey' }> = {
  repo_claude_md: { label: '代码库 CLAUDE.md（实时读取）', color: 'green' },
  project_claude_md: { label: '代码库 CLAUDE.md（实时读取）', color: 'green' },
  coding_rules: { label: '项目开发规范 (coding_rules)', color: 'blue' },
  project_coding_rules: { label: '项目开发规范 (coding_rules)', color: 'blue' },
  global_rule_center: { label: '全局规则中心 (兜底)', color: 'purple' },
  empty: { label: '尚未配置基准', color: 'grey' },
};

export const ProjectBaselineTab: React.FC<{ projectId: number; initialRepoId?: number }> = ({ projectId, initialRepoId }) => {
  const [loading, setLoading] = useState(false);
  const [repos, setRepos] = useState<ProjectRepo[]>([]);
  const [selectedRepoId, setSelectedRepoId] = useState<number | undefined>(initialRepoId);
  const [source, setSource] = useState('empty');
  const [contentMd, setContentMd] = useState('');
  const [codingRules, setCodingRules] = useState('');
  const [commits, setCommits] = useState<BaselineCommit[]>([]);
  const [globalVersions, setGlobalVersions] = useState<
    { id: number; version_no: number; note: string; created_by_name: string; created_at: string; content: string }[]
  >([]);
  const [rawMode, setRawMode] = useState(false);

  const [fromSha, setFromSha] = useState('');
  const [toSha, setToSha] = useState('');
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffText, setDiffText] = useState('');

  useEffect(() => {
    if (initialRepoId) setSelectedRepoId(initialRepoId);
  }, [initialRepoId]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.projectBaseline(projectId, selectedRepoId);
      setRepos(res.repos || []);
      if (!selectedRepoId && res.active_repo_id) {
        setSelectedRepoId(res.active_repo_id);
      }
      setSource(res.source || 'empty');
      setContentMd(res.content_md || '');
      setCodingRules(res.coding_rules || '');
      const cs = res.commits || [];
      setCommits(cs);
      setGlobalVersions(res.global_versions || []);
      if (cs.length >= 2) {
        setFromSha(cs[1].sha);
        setToSha(cs[0].sha);
      } else if (cs.length === 1) {
        setFromSha(cs[0].sha);
        setToSha('HEAD');
      } else {
        setFromSha('');
        setToSha('');
      }
      setDiffText('');
    } finally {
      setLoading(false);
    }
  }, [projectId, selectedRepoId]);

  useEffect(() => {
    load();
  }, [load]);

  const loadDiff = async () => {
    if (!fromSha) return;
    setDiffLoading(true);
    try {
      const res = await api.projectBaselineDiff(projectId, fromSha, toSha || undefined, selectedRepoId);
      setDiffText(res.diff || '（这两个版本之间 CLAUDE.md 无实质内容变化）');
    } finally {
      setDiffLoading(false);
    }
  };

  if (loading && !contentMd && commits.length === 0) {
    return (
      <div style={{ textAlign: 'center', padding: 48 }}>
        <Spin />
      </div>
    );
  }

  const sMeta = SOURCE_META[source] || SOURCE_META.empty;

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14, paddingTop: 12 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
        <Space wrap>
          {repos.length > 0 && (
            <Select
              size="small"
              filter
              style={{ width: 250 }}
              placeholder="选择要查看基准的子仓库"
              value={selectedRepoId}
              onChange={(v) => setSelectedRepoId(Number(v))}
              optionList={repos.map((r) => ({
                value: r.id,
                label: `${r.name} [${r.group_name || 'default'}]${r.has_claude_md ? ' ✓ CLAUDE.md' : ''}`,
              }))}
            />
          )}
          <Tag color={sMeta.color} type="solid">
            基准来源：{sMeta.label}
          </Tag>
          {commits.length > 0 && (
            <Tag color="cyan" type="light" prefixIcon={<IconBranch />}>
              Git 演进记录 {commits.length} 次
            </Tag>
          )}
        </Space>
        <Space>
          <Button size="small" theme="light" onClick={() => setRawMode((v) => !v)}>
            {rawMode ? '渲染阅读' : '查看源码'}
          </Button>
          <Button size="small" icon={<IconRefresh />} onClick={load} loading={loading}>
            重新探测节点
          </Button>
        </Space>
      </div>

      <Banner
        type="info"
        fullMode={false}
        description="开发基准 (CLAUDE.md + 项目开发规范) 会自动注入每次 AI 编码工作流的上下文；如项目 Git 仓库根目录存在 CLAUDE.md，可直接在下方比对任意两次提交之间的规范演进 Diff。"
      />

      <Card title="当前生效开发基准内容" bodyStyle={{ padding: 14 }}>
        {contentMd ? (
          rawMode ? (
            <pre
              style={{
                margin: 0,
                maxHeight: 360,
                overflow: 'auto',
                whiteSpace: 'pre-wrap',
                fontFamily: 'ui-monospace, Consolas, monospace',
                fontSize: 12,
                lineHeight: 1.6,
              }}
            >
              {contentMd}
            </pre>
          ) : (
            <div style={{ maxHeight: 360, overflowY: 'auto' }}>
              <MarkdownView content={contentMd} compact />
            </div>
          )
        ) : (
          <Empty description="尚未在代码库中检测到 CLAUDE.md，且未配置项目级开发规范（可在「编辑项目」中补充）" />
        )}
      </Card>

      {codingRules && (source === 'repo_claude_md' || source === 'project_claude_md') && (
        <Card title="附加项目级开发约束 (coding_rules)" bodyStyle={{ padding: 12 }}>
          <MarkdownView content={codingRules} compact />
        </Card>
      )}

      {/* Git Diff Comparator for CLAUDE.md */}
      <Card title="CLAUDE.md Git 版本演进对比" bodyStyle={{ padding: 14 }}>
        {commits.length === 0 ? (
          <Typography.Text type="tertiary" size="small">
            当前节点未返回 CLAUDE.md 的 Git 提交历史（请确认项目已绑定在线执行节点且本地仓库已提交 CLAUDE.md）。
          </Typography.Text>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <Space wrap>
              <Select
                size="small"
                style={{ width: 260 }}
                placeholder="基准旧版本 (From)"
                value={fromSha || undefined}
                onChange={(v) => setFromSha(String(v || ''))}
                optionList={commits.map((c) => ({
                  value: c.sha,
                  label: `${c.short} · ${c.subject} (${c.date.slice(0, 10)})`,
                }))}
              />
              <span>→</span>
              <Select
                size="small"
                style={{ width: 260 }}
                placeholder="对比新版本 (To / HEAD)"
                value={toSha || undefined}
                onChange={(v) => setToSha(String(v || ''))}
                optionList={[
                  { value: 'HEAD', label: 'HEAD（当前最新）' },
                  ...commits.map((c) => ({
                    value: c.sha,
                    label: `${c.short} · ${c.subject} (${c.date.slice(0, 10)})`,
                  })),
                ]}
              />
              <Button size="small" theme="solid" icon={<IconCode />} loading={diffLoading} disabled={!fromSha} onClick={loadDiff}>
                查看 Diff
              </Button>
            </Space>

            {diffText && (
              <pre
                style={{
                  background: '#11161d',
                  color: '#d8dee9',
                  padding: 12,
                  borderRadius: 8,
                  fontSize: 12,
                  lineHeight: 1.5,
                  maxHeight: 340,
                  overflow: 'auto',
                  margin: 0,
                }}
              >
                {diffText.split('\n').map((line, i) => {
                  let color = '#d8dee9';
                  let bg = 'transparent';
                  if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('diff --git')) {
                    color = '#88c0d0';
                  } else if (line.startsWith('@@')) {
                    color = '#b48ead';
                  } else if (line.startsWith('+')) {
                    color = '#a3be8c';
                    bg = 'rgba(163, 190, 140, 0.12)';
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
            )}
          </div>
        )}
      </Card>

      {globalVersions.length > 0 && (
        <Card title={`全局规则中心历史版本参考 (${globalVersions.length})`} bodyStyle={{ padding: 12 }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            {globalVersions.slice(0, 5).map((gv) => (
              <div
                key={gv.id}
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  fontSize: 12,
                  padding: '6px 8px',
                  borderRadius: 6,
                  background: 'var(--app-subtle-bg)',
                }}
              >
                <Space spacing={6}>
                  <Tag size="small" color="purple">v{gv.version_no}</Tag>
                  <span>{gv.note || '常规规则发布'}</span>
                </Space>
                <Typography.Text type="tertiary" size="small">
                  {gv.created_by_name} · {gv.created_at?.slice(0, 16).replace('T', ' ')}
                </Typography.Text>
              </div>
            ))}
          </div>
        </Card>
      )}
    </div>
  );
};
