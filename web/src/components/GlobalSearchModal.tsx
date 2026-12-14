import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Input, Modal, Tag, Typography } from '@douyinfe/semi-ui';
import { IconSearch } from '@douyinfe/semi-icons';
import { useAuthStore } from '../stores/authStore';

interface SearchEntry {
  key: string;
  title: string;
  group: string;
  path: string;
  keywords: string;
  perm?: string | string[];
}

const SEARCH_CATALOG: SearchEntry[] = [
  { key: 'projects', title: '项目管理', group: '项目', path: '/projects', keywords: '项目 仓库 分支 开发基准 claude.md 质量闸门 场景工作流', perm: 'project:view' },
  { key: 'board', title: '需求看板 · 流转看板', group: '项目交付', path: '/', keywords: '看板 kanban 需求 前置链 筛选方案 紧凑视图 上色', perm: ['dashboard:view', 'requirement:view'] },
  { key: 'req-list', title: '需求看板 · 需求列表', group: '项目交付', path: '/?tab=list', keywords: '需求 列表 批量 开发 导出 csv', perm: ['dashboard:view', 'requirement:view'] },
  { key: 'gantt', title: '需求看板 · 开发甘特图', group: '项目交付', path: '/?tab=gantt', keywords: '甘特图 排期 返工 进度', perm: ['dashboard:view', 'requirement:view'] },
  { key: 'analytics', title: '需求看板 · 统计分析与环比 (P50/P85)', group: '项目交付', path: '/?tab=analytics', keywords: '统计 分析 环比 p50 p85 交付周期 功能区 预警 bug比 token 缓存', perm: ['dashboard:view', 'requirement:view'] },
  { key: 'smart-chat', title: '智能会话 (SmartChat)', group: '项目交付', path: '/smart-chat', keywords: '智能会话 对话 fork 分叉 需求草稿 补丁 脱敏 环境变量 沉淀 prd', perm: 'requirement:smart_chat' },
  { key: 'planning', title: '全景需求规划 (PRD & 史诗 Epic)', group: '项目交付', path: '/planning', keywords: '全景 prd 文档 史诗 epic 导入 word md 拆解', perm: 'planning:view' },
  { key: 'qa', title: '质量与测试中心 (三档闸门 / E2E)', group: '项目交付', path: '/qa', keywords: '测试 质量 闸门 观察期 强拦截 新增失败 存量失败 用例 套件 playwright', perm: 'qa:view' },
  { key: 'exec', title: 'WebTerm 终端与流水线', group: 'AI 执行与节点', path: '/exec', keywords: '终端 webterm pty 会话 流水线 定时', perm: 'term:list' },
  { key: 'workflows', title: '工作流引擎与编排', group: 'AI 执行与节点', path: '/workflows', keywords: '工作流 workflow claude codex gemini agy 并行 泳道 收口线', perm: 'workflow:view' },
  { key: 'nodes', title: '节点与规则中心 (CLAUDE.md / Skill / Env)', group: 'AI 执行与节点', path: '/nodes', keywords: '节点 agent 对接码 全局规则 skill 环境变量', perm: ['node:manage', 'node:governance'] },
  { key: 'mcp', title: 'MCP 接入与 3 级密钥管理', group: 'AI 执行与节点', path: '/mcp', keywords: 'mcp key 密钥 工具 claude cursor cline continue', perm: 'mcp:use' },
  { key: 'model-access', title: '模型接入与费率结算', group: '接入与观测', path: '/model-access', keywords: '模型 渠道 api key 费率 价格 gemini claude codex', perm: 'model:manage' },
  { key: 'im-notify', title: '飞书 / 钉钉协同与 16 类事件推送', group: '接入与观测', path: '/im-notify', keywords: '飞书 钉钉 im webhook 机器人 16 事件 提及 替换 规则', perm: 'im:manage' },
  { key: 'usage', title: 'Token 计量与额度治理', group: '接入与观测', path: '/usage', keywords: 'token 费用 成本 缓存 额度 plan quota', perm: 'usage:view' },
  { key: 'users', title: '用户管理', group: '账号与系统', path: '/users', keywords: '用户 账号 启用 禁用 角色', perm: 'user:view' },
  { key: 'roles', title: '角色权限 (双层 RBAC)', group: '账号与系统', path: '/roles', keywords: '角色 权限 rbac 项目角色 全局角色', perm: 'role:view' },
  { key: 'logs', title: '操作审计日志', group: '账号与系统', path: '/logs', keywords: '日志 审计 敏感 操作', perm: 'log:view' },
  { key: 'settings-me', title: '个人账号 / 头像 / 我的私有推送通道', group: '账号与系统', path: '/settings', keywords: '个人 密码 头像 昵称 私有推送 水印 品牌 设置' },
];

interface Props {
  visible: boolean;
  onClose: () => void;
}

export const GlobalSearchModal: React.FC<Props> = ({ visible, onClose }) => {
  const navigate = useNavigate();
  const { hasPerm } = useAuthStore();
  const [query, setQuery] = useState('');
  const [activeIdx, setActiveIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const permitted = useMemo(
    () =>
      SEARCH_CATALOG.filter((e) => {
        if (!e.perm) return true;
        return Array.isArray(e.perm) ? e.perm.some((p) => hasPerm(p)) : hasPerm(e.perm);
      }),
    [hasPerm]
  );

  const results = useMemo(() => {
    const terms = query
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean);
    if (terms.length === 0) return permitted;
    return permitted.filter((e) => {
      const hay = `${e.title} ${e.group} ${e.keywords} ${e.path}`.toLowerCase();
      return terms.every((t) => hay.includes(t));
    });
  }, [permitted, query]);

  useEffect(() => {
    if (visible) {
      setQuery('');
      setActiveIdx(0);
      setTimeout(() => inputRef.current?.focus(), 60);
    }
  }, [visible]);

  useEffect(() => {
    setActiveIdx(0);
  }, [query]);

  const jump = (entry?: SearchEntry) => {
    if (!entry) return;
    onClose();
    navigate(entry.path);
  };

  return (
    <Modal
      visible={visible}
      onCancel={onClose}
      footer={null}
      closable={false}
      width={580}
      style={{ top: 88 }}
      bodyStyle={{ padding: '14px 16px' }}
    >
      <Input
        ref={inputRef}
        prefix={<IconSearch />}
        size="large"
        placeholder="输入空格分隔多关键词快捷直达页面与功能（如：qa 闸门 / 私有 推送 / 基准 claude）..."
        value={query}
        onChange={setQuery}
        showClear
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') {
            e.preventDefault();
            setActiveIdx((i) => Math.min(results.length - 1, i + 1));
          } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            setActiveIdx((i) => Math.max(0, i - 1));
          } else if (e.key === 'Enter') {
            e.preventDefault();
            jump(results[activeIdx]);
          }
        }}
      />

      <div style={{ marginTop: 10, maxHeight: 380, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 4 }}>
        {results.length === 0 ? (
          <div style={{ padding: '24px 8px', textAlign: 'center', color: 'var(--semi-color-text-2)', fontSize: 13 }}>
            未找到匹配的功能入口
          </div>
        ) : (
          results.map((item, idx) => {
            const active = idx === activeIdx;
            return (
              <div
                key={item.key}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => jump(item)}
                style={{
                  padding: '9px 12px',
                  borderRadius: 8,
                  cursor: 'pointer',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 10,
                  background: active ? 'var(--app-primary-soft)' : 'transparent',
                  border: '1px solid ' + (active ? 'var(--app-primary)' : 'transparent'),
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                  <Tag size="small" color="blue" type="light">{item.group}</Tag>
                  <span style={{ fontWeight: active ? 600 : 500, fontSize: 13.5 }}>{item.title}</span>
                </div>
                <Typography.Text type="tertiary" size="small" style={{ fontFamily: 'monospace' }}>
                  {item.path}
                </Typography.Text>
              </div>
            );
          })
        )}
      </div>

      <div
        style={{
          marginTop: 10,
          paddingTop: 8,
          borderTop: '1px solid var(--app-border)',
          display: 'flex',
          justifyContent: 'space-between',
          fontSize: 11.5,
          color: 'var(--semi-color-text-2)',
        }}
      >
        <span>↑↓ 选择 · Enter 直达 · Esc 关闭</span>
        <span>已按当前账号 RBAC 权限自动过滤</span>
      </div>
    </Modal>
  );
};
