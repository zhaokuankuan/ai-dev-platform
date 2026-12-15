import React, { useEffect } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import { Button, Empty, Spin } from '@douyinfe/semi-ui';
import { IconSafe } from '@douyinfe/semi-icons';
import { useAuthStore } from './stores/authStore';
import { getStoredToken } from './api/client';
import { AppShell } from './layouts/AppShell';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { ProjectWorkspacePage } from './pages/ProjectWorkspacePage';
import { PlanningPage } from './pages/PlanningPage';
import { QACenterPage } from './pages/QACenterPage';
import { SmartChatPage } from './pages/SmartChatPage';
import { SmartChatSharePage } from './pages/SmartChatSharePage';
import { ModelAccessPage } from './pages/ModelAccessPage';
import { WebTermPage } from './pages/WebTermPage';
import { WorkflowsPage } from './pages/WorkflowsPage';
import { NodesAndGovernancePage } from './pages/NodesAndGovernancePage';
import { MCPPage } from './pages/MCPPage';
import { IMNotifyPage } from './pages/IMNotifyPage';
import { UsagePage } from './pages/UsagePage';
import {
  OpLogsPage,
  RolesPage,
  SettingsPage,
  UsersPage,
} from './pages/UsersRolesLogsSettings';

const ProtectedLayout: React.FC = () => {
  const { user, loading, fetchUser } = useAuthStore();

  useEffect(() => {
    if (!user) {
      fetchUser();
    }
  }, [user, fetchUser]);

  if (loading) {
    return (
      <div style={{ height: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
        <Spin size="large" tip="正在加载 AI自动化开发平台..." />
      </div>
    );
  }
  if (!user && !getStoredToken()) {
    return <Navigate to="/login" replace />;
  }
  if (!user) {
    return <Navigate to="/login" replace />;
  }
  return <AppShell />;
};

const RequirePerm: React.FC<{ perm: string | string[]; children: React.ReactNode }> = ({ perm, children }) => {
  const { hasPerm } = useAuthStore();
  const navigate = useNavigate();
  const perms = Array.isArray(perm) ? perm : [perm];
  if (!perms.some((p) => hasPerm(p))) {
    return (
      <div
        style={{
          minHeight: '60vh',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 14,
        }}
      >
        <Empty
          image={<IconSafe style={{ fontSize: 56, color: 'var(--semi-color-warning)' }} />}
          title="无权限访问该页面 (403)"
          description={`当前账号缺少所需权限（${perms.join(' / ')}），请联系系统管理员分配角色或返回项目看板。`}
        >
          <Button theme="solid" type="primary" onClick={() => navigate('/')}>
            返回需求看板
          </Button>
        </Empty>
      </div>
    );
  }
  return <>{children}</>;
};

const RequirementsRedirect: React.FC = () => {
  const location = useLocation();
  const params = new URLSearchParams(location.search);
  if (!params.get('tab')) {
    params.set('tab', 'list');
  }
  return <Navigate to={`/?${params.toString()}`} replace />;
};

export const App: React.FC = () => {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/" element={<ProtectedLayout />}>
          <Route index element={<RequirePerm perm={['dashboard:view', 'requirement:view']}><DashboardPage /></RequirePerm>} />
          <Route path="planning" element={<RequirePerm perm="planning:view"><PlanningPage /></RequirePerm>} />
          <Route path="requirements" element={<RequirePerm perm="requirement:view"><RequirementsRedirect /></RequirePerm>} />
          <Route path="qa" element={<RequirePerm perm="qa:view"><QACenterPage /></RequirePerm>} />
          <Route path="projects" element={<RequirePerm perm="project:view"><ProjectsPage /></RequirePerm>} />
          <Route path="projects/:projectId" element={<RequirePerm perm="project:view"><ProjectWorkspacePage /></RequirePerm>} />
          <Route path="smart-chat" element={<RequirePerm perm="requirement:smart_chat"><SmartChatPage /></RequirePerm>} />
          <Route path="smart-chat/share/:token" element={<SmartChatSharePage />} />
          <Route path="model-access" element={<RequirePerm perm="model:manage"><ModelAccessPage /></RequirePerm>} />
          <Route path="exec" element={<RequirePerm perm="term:list"><WebTermPage /></RequirePerm>} />
          <Route path="workflows" element={<RequirePerm perm="workflow:view"><WorkflowsPage /></RequirePerm>} />
          <Route path="nodes" element={<NodesAndGovernancePage />} />
          <Route path="mcp" element={<RequirePerm perm="mcp:use"><MCPPage /></RequirePerm>} />
          <Route path="im-notify" element={<RequirePerm perm="im:manage"><IMNotifyPage /></RequirePerm>} />
          <Route path="usage" element={<RequirePerm perm="usage:view"><UsagePage /></RequirePerm>} />
          <Route path="users" element={<RequirePerm perm="user:view"><UsersPage /></RequirePerm>} />
          <Route path="roles" element={<RequirePerm perm="role:view"><RolesPage /></RequirePerm>} />
          <Route path="logs" element={<RequirePerm perm="log:view"><OpLogsPage /></RequirePerm>} />
          <Route path="settings" element={<SettingsPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
};
