import React, { Component, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import { Button, Dropdown, Empty, Nav, Spin, Tag, Tooltip } from '@douyinfe/semi-ui';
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
  IconSearch,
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
import { GlobalSearchModal } from '../components/GlobalSearchModal';
import { WatermarkOverlay } from '../components/WatermarkOverlay';
import { FloatingPageNav } from '../components/FloatingPageNav';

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

class RouteErrorBoundary extends Component<
  { resetKey: string; children: React.ReactNode },
  { hasError: boolean; message: string }
> {
  constructor(props: { resetKey: string; children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, message: '' };
  }

  static getDerivedStateFromError(error: Error) {
    return { hasError: true, message: error?.message || '页面模块加载失败' };
  }

  componentDidUpdate(prevProps: { resetKey: string }) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.hasError) {
      this.setState({ hasError: false, message: '' });
    }
  }

  render() {
    if (this.state.hasError) {
      return (
        <div style={{ minHeight: '55vh', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
          <Empty
            title="页面模块加载异常"
            description={`${this.state.message}（若平台刚完成新版本发布，请点击下方按钮刷新加载最新静态资源）`}
          >
            <Button theme="solid" type="primary" onClick={() => window.location.reload()}>
              刷新加载最新版本
            </Button>
          </Empty>
        </div>
      );
    }
    return this.props.children;
  }
}

const NODE_ACCESS_PERMS = ['term:list', 'workflow:run', 'node:manage', 'node:governance'];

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
      { key: '/nodes', text: '节点与规则中心', path: '/nodes', icon: <IconServer />, perm: NODE_ACCESS_PERMS },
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

  const [openKeys, setOpenKeys] = useState<string[]>([]);
  const [avatarOpen, setAvatarOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [isMobileViewport, setIsMobileViewport] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.innerWidth <= 768 : false
  );
  const [siderWidth, setSiderWidth] = useState<number>(() => {
    const saved = Number(localStorage.getItem('aidev_sider_width') || 244);
    return saved >= 196 && saved <= 360 ? saved : 244;
  });
  const [draggingSider, setDraggingSider] = useState(false);
  const contentRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    applyDOM();
  }, [applyDOM]);

  // 监听视口宽度变化：窄屏 <=768px 切抽屉模式，拉宽回 >768px 时自动关闭抽屉遮罩防止界面异常
  useEffect(() => {
    const onResize = () => {
      const mobile = window.innerWidth <= 768;
      setIsMobileViewport(mobile);
      if (!mobile) {
        setMobileNavOpen(false);
      }
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  // P2.2 Global Ctrl+K / Cmd+K shortcut
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setSearchOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  // P2.2 Resizable sidebar drag handler
  const startResizeSider = (e: React.MouseEvent) => {
    if (siderCollapsed) return;
    e.preventDefault();
    setDraggingSider(true);
    const startX = e.clientX;
    const startW = siderWidth;
    const onMove = (ev: MouseEvent) => {
      const next = Math.max(196, Math.min(360, startW + (ev.clientX - startX)));
      setSiderWidth(next);
    };
    const onUp = (ev: MouseEvent) => {
      setDraggingSider(false);
      const finalW = Math.max(196, Math.min(360, startW + (ev.clientX - startX)));
      localStorage.setItem('aidev_sider_width', String(finalW));
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    };
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  const isAdmin = Boolean(user?.is_system_admin);
  const visibleGroups = useMemo(() => {
    const filterItems = (items: NavEntry[]) =>
      items
        .filter((it) => {
          if (!it.perm) return true;
          return Array.isArray(it.perm) ? it.perm.some((p) => hasPerm(p)) : hasPerm(it.perm);
        })
        .map((it) => {
          if (it.key !== '/nodes') return it;
          if (hasPerm('node:governance')) return it;
          if (hasPerm('node:manage')) return { ...it, text: '执行节点管理' };
          return { ...it, text: '我的执行节点' };
        });

    // For non-admin developers (e.g. rd_member), consolidate low-frequency tools & usage
    // into a single clean "我的开发工具" group so the sidebar stays focused on 3 top-level entries.
    if (!isAdmin && !hasPerm('model:manage') && !hasPerm('im:manage') && !hasPerm('user:view')) {
      const devGroups: NavGroup[] = [
        NAV_GROUPS[0], // 项目管理
        {
          key: 'group-delivery',
          title: '项目交付',
          accent: 'blue',
          icon: <IconApps />,
          items: [
            { key: '/', text: '需求看板', path: '/', icon: <IconApps />, perm: ['dashboard:view', 'requirement:view'] },
            { key: '/planning', text: '全景需求规划', path: '/planning', icon: <IconFile />, perm: 'planning:view' },
            { key: '/smart-chat', text: '智能会话', path: '/smart-chat', icon: <IconComment />, perm: 'requirement:smart_chat' },
            { key: '/qa', text: '质量与测试中心', path: '/qa', icon: <IconTickCircle />, perm: 'qa:view' },
          ],
        },
        {
          key: 'group-dev-tools',
          title: '我的开发工具',
          accent: 'purple',
          icon: <IconTerminal />,
          items: [
            { key: '/nodes', text: '我的执行节点', path: '/nodes', icon: <IconServer />, perm: NODE_ACCESS_PERMS },
            { key: '/exec', text: 'WebTerm 终端', path: '/exec', icon: <IconTerminal />, perm: 'term:list' },
            { key: '/usage', text: 'Token 与额度', path: '/usage', icon: <IconHistogram />, perm: 'usage:view' },
            { key: '/workflows', text: '工作流引擎 (高级)', path: '/workflows', icon: <IconBranch />, perm: 'workflow:view' },
            { key: '/mcp', text: 'MCP 接入 (高级)', path: '/mcp', icon: <IconCode />, perm: 'mcp:use' },
          ],
        },
      ];
      return devGroups.map((g) => ({ ...g, items: filterItems(g.items) })).filter((g) => g.items.length > 0);
    }

    return NAV_GROUPS.map((g) => ({
      ...g,
      items: filterItems(g.items),
    })).filter((g) => g.items.length > 0);
  }, [hasPerm, isAdmin]);

  const isPersonalSettingsPage =
    location.pathname.startsWith('/settings') &&
    !visibleGroups.some((g) => g.items.some((it) => it.key === '/settings'));

  const activeEntry = useMemo(() => {
    if (isPersonalSettingsPage) {
      return undefined;
    }
    const all = visibleGroups.flatMap((g) => g.items.map((it) => ({ group: g, item: it })));
    if (location.pathname === '/') {
      return all.find((x) => x.item.key === '/') || all[0];
    }
    return (
      all.find((x) => x.item.path !== '/' && location.pathname.startsWith(x.item.path)) ||
      all.find((x) => x.item.key === '/') ||
      all[0]
    );
  }, [location.pathname, visibleGroups, isPersonalSettingsPage]);

  const activeKey = isPersonalSettingsPage ? '' : activeEntry?.item.key || '/';
  const activeGroupKey = activeEntry?.group.key || '';

  // 路由切换或首次加载时自动展开当前所在一级分组，避免二级菜单全部隐藏看不见
  useEffect(() => {
    if (!siderCollapsed && activeGroupKey && activeGroupKey.startsWith('group-')) {
      setOpenKeys((prev) => (prev.includes(activeGroupKey) ? prev : [activeGroupKey]));
    }
  }, [activeGroupKey, siderCollapsed]);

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
      {mobileNavOpen && <div className="app-mobile-backdrop" onClick={() => setMobileNavOpen(false)} />}
      <aside
        className={`app-sider ${siderCollapsed ? 'collapsed' : ''} ${mobileNavOpen ? 'mobile-open' : ''} ${draggingSider ? 'is-resizing' : ''}`}
        style={!siderCollapsed ? { width: siderWidth } : undefined}
      >
        <div className="app-brand" onClick={() => { navigate('/'); setMobileNavOpen(false); }} style={{ cursor: 'pointer' }}>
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
            selectedKeys={activeKey ? [activeKey] : []}
            openKeys={openKeys}
            onOpenChange={handleOpenChange}
            items={navItems}
            onSelect={(data) => {
              const key = String(data.itemKey);
              if (!key.startsWith('group-')) {
                navigate(key);
                setMobileNavOpen(false);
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

        {!siderCollapsed && (
          <div
            className="app-sider-resizer"
            title="拖拽调整侧栏宽度（双击恢复默认 244px）"
            onMouseDown={startResizeSider}
            onDoubleClick={() => {
              setSiderWidth(244);
              localStorage.setItem('aidev_sider_width', '244');
            }}
          />
        )}
      </aside>

      <div className="app-main">
        <header className="app-header">
          <div className="app-header-left">
            <Tooltip
              content={
                isMobileViewport
                  ? mobileNavOpen
                    ? '关闭导航菜单'
                    : '展开导航菜单'
                  : siderCollapsed
                    ? '展开侧栏'
                    : '收起侧栏'
              }
            >
              <Button
                className="app-header-icon-btn"
                theme={isMobileViewport ? 'light' : 'borderless'}
                icon={<IconSidebar />}
                onClick={() => {
                  if (isMobileViewport) {
                    setMobileNavOpen((v) => !v);
                  } else {
                    toggleSider();
                  }
                }}
                aria-label="切换侧栏"
              >
                {isMobileViewport ? '菜单' : undefined}
              </Button>
            </Tooltip>
            {isPersonalSettingsPage ? (
              <div className="app-breadcrumb">
                <span className="app-breadcrumb-page">个人与账号设置</span>
              </div>
            ) : activeEntry ? (
              <div className="app-breadcrumb">
                {activeEntry.group.directPath ? (
                  location.pathname.startsWith('/projects/') ? (
                    <>
                      <span
                        className="app-breadcrumb-group"
                        onClick={() => navigate('/projects')}
                      >
                        {activeEntry.item.text}
                      </span>
                      <IconChevronRight size="small" className="app-breadcrumb-sep" />
                      <span className="app-breadcrumb-page">项目工作台</span>
                    </>
                  ) : (
                    <span className="app-breadcrumb-page">{activeEntry.item.text}</span>
                  )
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
            ) : null}
          </div>

          <div className="app-header-right">
            <button
              type="button"
              className="app-search-trigger"
              onClick={() => setSearchOpen(true)}
              title="全局快捷搜索跳转 (Ctrl+K)"
            >
              <IconSearch size="small" />
              <span className="app-search-placeholder">快捷搜索...</span>
              <kbd className="app-search-kbd">Ctrl K</kbd>
            </button>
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

        <main className="app-content" ref={contentRef}>
          <RouteErrorBoundary resetKey={location.pathname}>
            <Suspense
              fallback={
                <div style={{ minHeight: '55vh', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                  <Spin size="large" tip="页面模块加载中..." />
                </div>
              }
            >
              <Outlet />
            </Suspense>
          </RouteErrorBoundary>
        </main>
      </div>

      <FloatingPageNav containerRef={contentRef} onOpenSearch={() => setSearchOpen(true)} />
      <GlobalSearchModal visible={searchOpen} onClose={() => setSearchOpen(false)} />
      <WatermarkOverlay />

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
