import React, { useEffect } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Avatar, Button, Dropdown, Nav, Tag, Tooltip } from '@douyinfe/semi-ui';
import {
  IconApps,
  IconBolt,
  IconBranch,
  IconCode,
  IconComment,
  IconExit,
  IconFolder,
  IconHistogram,
  IconKey,
  IconList,
  IconMoon,
  IconSafe,
  IconSend,
  IconServer,
  IconSetting,
  IconSidebar,
  IconSun,
  IconTerminal,
  IconUser,
  IconUserGroup,
} from '@douyinfe/semi-icons';
import { useAuthStore } from '../stores/authStore';
import { UIStyle, useUIStore } from '../stores/uiStore';

interface NavEntry {
  key: string;
  text: string;
  path: string;
  icon: React.ReactNode;
  perm?: string;
  badge?: string;
}

const NAV_SECTIONS: { title: string; items: NavEntry[] }[] = [
  {
    title: '项目交付',
    items: [
      { key: '/', text: '项目看板', path: '/', icon: <IconApps />, perm: 'dashboard:view' },
      { key: '/requirements', text: '需求开发', path: '/requirements', icon: <IconList />, perm: 'requirement:view' },
      { key: '/smart-chat', text: '智能会话', path: '/smart-chat', icon: <IconComment /> },
      { key: '/projects', text: '项目管理', path: '/projects', icon: <IconFolder />, perm: 'project:view' },
    ],
  },
  {
    title: 'AI 执行与节点',
    items: [
      { key: '/exec', text: 'WebTerm 终端', path: '/exec', icon: <IconTerminal /> },
      { key: '/workflows', text: '工作流引擎', path: '/workflows', icon: <IconBranch /> },
      { key: '/nodes', text: '节点与规则中心', path: '/nodes', icon: <IconServer /> },
      { key: '/mcp', text: 'MCP 接入', path: '/mcp', icon: <IconCode /> },
    ],
  },
  {
    title: '接入与观测',
    items: [
      { key: '/model-access', text: '模型接入', path: '/model-access', icon: <IconBolt /> },
      { key: '/im-notify', text: '飞书/钉钉协同', path: '/im-notify', icon: <IconSend /> },
      { key: '/usage', text: 'Token 与额度', path: '/usage', icon: <IconHistogram /> },
    ],
  },
  {
    title: '账号与系统',
    items: [
      { key: '/users', text: '用户管理', path: '/users', icon: <IconUserGroup />, perm: 'user:view' },
      { key: '/roles', text: '角色权限', path: '/roles', icon: <IconSafe />, perm: 'role:view' },
      { key: '/logs', text: '操作日志', path: '/logs', icon: <IconKey />, perm: 'log:view' },
      { key: '/settings', text: '系统设置', path: '/settings', icon: <IconSetting />, perm: 'system:settings' },
    ],
  },
];

const UI_STYLES: { key: UIStyle; label: string }[] = [
  { key: 'standard', label: '标准风格' },
  { key: 'compact', label: '紧凑风格' },
  { key: 'business', label: '商务藏青' },
  { key: 'eyecare', label: '护眼暖纸' },
];

export const AppShell: React.FC = () => {
  const { user, platformName, hasPerm, logout } = useAuthStore();
  const { theme, uiStyle, siderCollapsed, setTheme, setUIStyle, toggleSider, applyDOM } = useUIStore();
  const location = useLocation();
  const navigate = useNavigate();

  useEffect(() => {
    applyDOM();
  }, [applyDOM]);

  const activeKey =
    location.pathname === '/'
      ? '/'
      : NAV_SECTIONS.flatMap((s) => s.items).find((i) => i.path !== '/' && location.pathname.startsWith(i.path))?.key ||
        '/';

  return (
    <div className="app-shell">
      <aside className={`app-sider ${siderCollapsed ? 'collapsed' : ''}`}>
        <div className="app-brand">
          <div className="app-brand-logo">AI</div>
          {!siderCollapsed && (
            <Tooltip content={platformName}>
              <span className="app-brand-title">{platformName}</span>
            </Tooltip>
          )}
        </div>

        <div className="app-nav-scroll">
          {NAV_SECTIONS.map((sec) => {
            const visibleItems = sec.items.filter((it) => !it.perm || hasPerm(it.perm));
            if (visibleItems.length === 0) return null;
            return (
              <div key={sec.title}>
                {!siderCollapsed && <div className="app-nav-section-title">{sec.title}</div>}
                <Nav
                  style={{ width: '100%', background: 'transparent', borderRight: 'none' }}
                  bodyStyle={{ padding: 0 }}
                  isCollapsed={siderCollapsed}
                  selectedKeys={[activeKey]}
                  items={visibleItems.map((it) => ({
                    itemKey: it.key,
                    icon: it.icon,
                    text: (
                      <span style={{ display: 'inline-flex', alignItems: 'center', justifyContent: 'space-between', width: '100%', gap: 6 }}>
                        <span>{it.text}</span>
                        {it.badge && (
                          <Tag size="small" color="light-blue" type="light">
                            {it.badge}
                          </Tag>
                        )}
                      </span>
                    ),
                  }))}
                  onSelect={(data) => navigate(String(data.itemKey))}
                />
              </div>
            );
          })}
        </div>
      </aside>

      <div className="app-main">
        <header className="app-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <Button theme="borderless" icon={<IconSidebar />} onClick={toggleSider} aria-label="切换侧栏" />
            <Tag color="green" type="light">
              V1 全量模块运行中
            </Tag>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Dropdown
              trigger="click"
              render={
                <Dropdown.Menu>
                  {UI_STYLES.map((st) => (
                    <Dropdown.Item key={st.key} active={uiStyle === st.key} onClick={() => setUIStyle(st.key)}>
                      {st.label}
                    </Dropdown.Item>
                  ))}
                </Dropdown.Menu>
              }
            >
              <Button size="small" theme="light">
                {UI_STYLES.find((s) => s.key === uiStyle)?.label}
              </Button>
            </Dropdown>

            <Tooltip content={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}>
              <Button
                theme="borderless"
                icon={theme === 'dark' ? <IconSun /> : <IconMoon />}
                onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
              />
            </Tooltip>

            <Dropdown
              trigger="click"
              render={
                <Dropdown.Menu>
                  <Dropdown.Title>{user?.nickname}（{user?.role_name}）</Dropdown.Title>
                  <Dropdown.Item icon={<IconUser />} onClick={() => navigate('/settings')}>
                    账号与系统设置
                  </Dropdown.Item>
                  <Dropdown.Divider />
                  <Dropdown.Item icon={<IconExit />} type="danger" onClick={() => logout()}>
                    退出登录
                  </Dropdown.Item>
                </Dropdown.Menu>
              }
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', padding: '4px 8px' }}>
                <Avatar size="small" color="blue">
                  {(user?.nickname || 'U').slice(0, 1)}
                </Avatar>
                <span style={{ fontSize: 13, fontWeight: 500 }}>{user?.nickname}</span>
              </div>
            </Dropdown>
          </div>
        </header>

        <main className="app-content">
          <Outlet />
        </main>
      </div>
    </div>
  );
};
