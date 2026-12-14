import React, { useEffect, useMemo, useState } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Button, Dropdown, Nav, Tag, Tooltip } from '@douyinfe/semi-ui';
import {
  IconApps,
  IconBolt,
  IconBranch,
  IconChevronRight,
  IconCode,
  IconComment,
  IconEdit,
  IconExit,
  IconFile,
  IconFolder,
  IconHistogram,
  IconKey,
  IconMoon,
  IconSafe,
  IconSend,
  IconServer,
  IconSetting,
  IconSidebar,
  IconSun,
  IconTerminal,
  IconTickCircle,
  IconUser,
  IconUserGroup,
} from '@douyinfe/semi-icons';
import { useAuthStore } from '../stores/authStore';
import { UIStyle, useUIStore } from '../stores/uiStore';
import { AvatarPickerModal, UserAvatar } from '../components/AvatarPickerModal';
import { AsyncJobsIndicator } from '../components/AsyncJobsIndicator';
import { MyTodosIndicator } from '../components/MyTodosIndicator';
import { PlatformLogo } from '../components/PlatformLogo';

interface NavEntry {
  key: string;
  text: string;
  path: string;
  icon: React.ReactNode;
  perm?: string | string[];
  badge?: string;
}

interface NavGroup {
  key: string;
  title: string;
  accent: 'blue' | 'purple' | 'teal' | 'amber';
  icon: React.ReactNode;
  directPath?: string;
  perm?: string | string[];
  items: NavEntry[];
}

const NAV_GROUPS: NavGroup[] = [
  {
    key: '/projects',
    title: '项目管理',
    accent: 'teal',
    icon: <IconFolder />,
    directPath: '/projects',
    perm: 'project:view',
    items: [
      { key: '/projects', text: '项目管理', path: '/projects', icon: <IconFolder />, perm: 'project:view' },
    ],
  },
  {
    key: 'group-delivery',
    title: '项目交付',
    accent: 'blue',
    icon: <IconApps />,
    items: [
      { key: '/smart-chat', text: '智能会话', path: '/smart-chat', icon: <IconComment />, perm: 'requirement:smart_chat' },
      { key: '/planning', text: '全景需求规划', path: '/planning', icon: <IconFile />, perm: 'planning:view' },
      { key: '/', text: '需求看板', path: '/', icon: <IconApps />, perm: ['dashboard:view', 'requirement:view'] },
      { key: '/qa', text: '质量与测试中心', path: '/qa', icon: <IconTickCircle />, perm: 'qa:view' },
    ],
  },
  {
    key: 'group-exec',
    title: 'AI 执行与节点',
    accent: 'purple',
    icon: <IconTerminal />,
    items: [
      { key: '/exec', text: 'WebTerm 终端', path: '/exec', icon: <IconTerminal />, perm: 'term:list' },
      { key: '/workflows', text: '工作流引擎', path: '/workflows', icon: <IconBranch />, perm: 'workflow:view' },
      { key: '/nodes', text: '节点与规则中心', path: '/nodes', icon: <IconServer />, perm: ['node:manage', 'node:governance'] },
      { key: '/mcp', text: 'MCP 接入', path: '/mcp', icon: <IconCode />, perm: 'mcp:use' },
    ],
  },
  {
    key: 'group-observe',
    title: '接入与观测',
    accent: 'teal',
    icon: <IconBolt />,
    items: [
      { key: '/model-access', text: '模型接入', path: '/model-access', icon: <IconBolt />, perm: 'model:manage' },
      { key: '/im-notify', text: '飞书/钉钉协同', path: '/im-notify', icon: <IconSend />, perm: 'im:manage' },
      { key: '/usage', text: 'Token 与额度', path: '/usage', icon: <IconHistogram />, perm: 'usage:view' },
    ],
  },
  {
    key: 'group-system',
    title: '账号与系统',
    accent: 'amber',
    icon: <IconSetting />,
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
  const { user, platformName, brand, hasPerm, fetchUser, logout } = useAuthStore();
  const { theme, uiStyle, siderCollapsed, setTheme, setUIStyle, toggleSider, applyDOM } = useUIStore();
  const location = useLocation();
  const navigate = useNavigate();

  // Default to empty: only Level-1 menus are shown until user clicks a Level-1 menu to expand Level-2
  const [openKeys, setOpenKeys] = useState<string[]>([]);
  const [avatarOpen, setAvatarOpen] = useState(false);

  useEffect(() => {
    applyDOM();
  }, [applyDOM]);

  const visibleGroups = useMemo(
    () =>
      NAV_GROUPS.map((g) => ({
        ...g,
        items: g.items
          .filter((it) => {
            if (!it.perm) return true;
            return Array.isArray(it.perm) ? it.perm.some((p) => hasPerm(p)) : hasPerm(it.perm);
          })
          .map((it) =>
            it.key === '/nodes' && !hasPerm('node:governance')
              ? { ...it, text: '执行节点管理' }
              : it
          ),
      })).filter((g) => g.items.length > 0),
    [hasPerm]
  );

  const activeEntry = useMemo(() => {
    const all = visibleGroups.flatMap((g) => g.items.map((it) => ({ group: g, item: it })));
    if (location.pathname === '/') {
      return all.find((x) => x.item.key === '/') || all[0];
    }
    return (
      all.find((x) => x.item.path !== '/' && location.pathname.startsWith(x.item.path)) ||
      all.find((x) => x.item.key === '/') ||
      all[0]
    );
  }, [location.pathname, visibleGroups]);

  const activeKey = activeEntry?.item.key || '/';
  const activeGroupKey = activeEntry?.group.key || '';

  const navItems = useMemo(
    () =>
      visibleGroups.map((g) => {
        const isCurrentGroup = g.key === activeGroupKey;
        const isExpanded = openKeys.includes(g.key);
        if (g.directPath) {
          return {
            itemKey: g.directPath,
            icon: (
              <span className={`app-nav-l1-icon accent-${g.accent} ${isCurrentGroup ? 'is-active-group' : ''}`}>
                {g.icon}
              </span>
            ),
            text: (
              <span className={`app-nav-l1-label ${isCurrentGroup ? 'is-current-group' : ''}`}>
                <span>{g.title}</span>
              </span>
            ),
          };
        }
        return {
          itemKey: g.key,
          icon: (
            <span className={`app-nav-l1-icon accent-${g.accent} ${isCurrentGroup ? 'is-active-group' : ''}`}>
              {g.icon}
            </span>
          ),
          text: (
            <span className={`app-nav-l1-label ${isCurrentGroup ? 'is-current-group' : ''}`}>
              <span>{g.title}</span>
              <span className="app-nav-l1-right">
                {isCurrentGroup && !isExpanded && <span className="app-nav-active-dot" title="当前所在模块" />}
                <span className="app-nav-l1-count">{g.items.length}</span>
              </span>
            </span>
          ),
          items: g.items.map((it) => ({
            itemKey: it.key,
            icon: it.icon,
            text: (
              <span className="app-nav-l2-label">
                <span>{it.text}</span>
                {it.badge && (
                  <Tag size="small" color="light-blue" type="light">
                    {it.badge}
                  </Tag>
                )}
              </span>
            ),
          })),
        };
      }),
    [visibleGroups, activeGroupKey, openKeys]
  );

  const handleOpenChange = (data: { itemKey?: string | number; openKeys?: (string | number)[] }) => {
    const clickedKey = data.itemKey !== undefined ? String(data.itemKey) : '';
    const nextKeys = (data.openKeys || []).map(String);
    if (!clickedKey) {
      setOpenKeys(nextKeys);
      return;
    }
    // Accordion behavior: clicking a Level-1 item expands only that group; clicking it again collapses it
    if (nextKeys.includes(clickedKey)) {
      setOpenKeys([clickedKey]);
    } else {
      setOpenKeys([]);
    }
  };

  return (
    <div className="app-shell">
      <aside className={`app-sider ${siderCollapsed ? 'collapsed' : ''}`}>
        <div className="app-brand" onClick={() => navigate('/')} style={{ cursor: 'pointer' }}>
          <PlatformLogo logo={brand.logo} size={34} radius={9} />
          {!siderCollapsed && (
            <div className="app-brand-meta">
              <Tooltip content={platformName}>
                <span className="app-brand-title">{platformName}</span>
              </Tooltip>
              <span className="app-brand-sub">{brand.sider_tagline || '研发自动化中枢'}</span>
            </div>
          )}
        </div>

        <div className="app-nav-scroll">
          <Nav
            className="app-side-nav"
            style={{ width: '100%', background: 'transparent', borderRight: 'none' }}
            bodyStyle={{ padding: 0 }}
            isCollapsed={siderCollapsed}
            selectedKeys={[activeKey]}
            openKeys={openKeys}
            onOpenChange={handleOpenChange}
            items={navItems}
            onSelect={(data) => {
              const key = String(data.itemKey);
              if (!key.startsWith('group-')) {
                navigate(key);
              }
            }}
          />
        </div>

        {!siderCollapsed ? (
          <div className="app-sider-footer">
            <div className="app-sider-status">
              <span className="app-status-dot" />
              <span>控制面运行正常</span>
            </div>
            <span className="app-sider-ver">{brand.version_label || 'v1.0'}</span>
          </div>
        ) : (
          <div className="app-sider-footer collapsed">
            <Tooltip content={`控制面运行正常 · ${brand.version_label || 'v1.0'}`} position="right">
              <span className="app-status-dot" />
            </Tooltip>
          </div>
        )}
      </aside>

      <div className="app-main">
        <header className="app-header">
          <div className="app-header-left">
            <Tooltip content={siderCollapsed ? '展开侧栏' : '收起侧栏'}>
              <Button
                className="app-header-icon-btn"
                theme="borderless"
                icon={<IconSidebar />}
                onClick={toggleSider}
                aria-label="切换侧栏"
              />
            </Tooltip>
            {activeEntry && (
              <div className="app-breadcrumb">
                {activeEntry.group.directPath ? (
                  <span className="app-breadcrumb-page">{activeEntry.item.text}</span>
                ) : (
                  <>
                    <span
                      className="app-breadcrumb-group"
                      onClick={() => {
                        if (!siderCollapsed) {
                          setOpenKeys([activeEntry.group.key]);
                        }
                      }}
                    >
                      {activeEntry.group.title}
                    </span>
                    <IconChevronRight size="small" className="app-breadcrumb-sep" />
                    <span className="app-breadcrumb-page">{activeEntry.item.text}</span>
                  </>
                )}
              </div>
            )}
          </div>

          <div className="app-header-right">
            <MyTodosIndicator />
            <AsyncJobsIndicator />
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
              <Button size="small" theme="light" className="app-style-pill">
                {UI_STYLES.find((s) => s.key === uiStyle)?.label}
              </Button>
            </Dropdown>

            <Tooltip content={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}>
              <Button
                className="app-header-icon-btn"
                theme="borderless"
                icon={theme === 'dark' ? <IconSun /> : <IconMoon />}
                onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
              />
            </Tooltip>

            <Dropdown
              trigger="click"
              render={
                <Dropdown.Menu>
                  <Dropdown.Title>
                    {user?.nickname}（{user?.role_name}）
                  </Dropdown.Title>
                  <Dropdown.Item icon={<IconEdit />} onClick={() => setAvatarOpen(true)}>
                    修改头像与昵称
                  </Dropdown.Item>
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
              <div className="app-user-chip">
                <UserAvatar avatar={user?.avatar} nickname={user?.nickname} size="extra-small" className="app-user-avatar" />
                <span className="app-user-name">{user?.nickname}</span>
              </div>
            </Dropdown>
          </div>
        </header>

        <main className="app-content">
          <Outlet />
        </main>
      </div>

      <AvatarPickerModal
        visible={avatarOpen}
        currentAvatar={user?.avatar}
        currentNickname={user?.nickname}
        onCancel={() => setAvatarOpen(false)}
        onSaved={() => {
          fetchUser();
        }}
      />
    </div>
  );
};
