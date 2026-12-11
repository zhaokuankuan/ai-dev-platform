import React, { useEffect } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { Spin } from '@douyinfe/semi-ui';
import { useAuthStore } from './stores/authStore';
import { getStoredToken } from './api/client';
import { AppShell } from './layouts/AppShell';
import { LoginPage } from './pages/LoginPage';
import { DashboardPage } from './pages/DashboardPage';
import { RequirementsPage } from './pages/RequirementsPage';
import { ProjectsPage } from './pages/ProjectsPage';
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

export const App: React.FC = () => {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/" element={<ProtectedLayout />}>
          <Route index element={<DashboardPage />} />
          <Route path="planning" element={<PlanningPage />} />
          <Route path="requirements" element={<RequirementsPage />} />
          <Route path="qa" element={<QACenterPage />} />
          <Route path="projects" element={<ProjectsPage />} />
          <Route path="smart-chat" element={<SmartChatPage />} />
          <Route path="smart-chat/share/:token" element={<SmartChatSharePage />} />
          <Route path="model-access" element={<ModelAccessPage />} />
          <Route path="exec" element={<WebTermPage />} />
          <Route path="workflows" element={<WorkflowsPage />} />
          <Route path="nodes" element={<NodesAndGovernancePage />} />
          <Route path="mcp" element={<MCPPage />} />
          <Route path="im-notify" element={<IMNotifyPage />} />
          <Route path="usage" element={<UsagePage />} />
          <Route path="users" element={<UsersPage />} />
          <Route path="roles" element={<RolesPage />} />
          <Route path="logs" element={<OpLogsPage />} />
          <Route path="settings" element={<SettingsPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
};
