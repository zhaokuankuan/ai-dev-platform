import axios from 'axios';
import { Toast } from '@douyinfe/semi-ui';

const TOKEN_KEY = 'aidev_jwt_token';

export function getStoredToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) || '';
  } catch {
    return '';
  }
}

export function setStoredToken(token: string) {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token);
    else localStorage.removeItem(TOKEN_KEY);
  } catch {
    // ignore
  }
}

export const http = axios.create({
  baseURL: '/api/v1',
  timeout: 20000,
  withCredentials: true,
});

http.interceptors.request.use((cfg) => {
  const token = getStoredToken();
  if (token) {
    cfg.headers.Authorization = `Bearer ${token}`;
  }
  return cfg;
});

http.interceptors.response.use(
  (res) => {
    const body = res.data;
    if (body && typeof body === 'object' && 'code' in body) {
      if (body.code === 0) return body.data;
      const msg = body.msg || '请求失败';
      Toast.error(msg);
      return Promise.reject(new Error(msg));
    }
    return body;
  },
  (err) => {
    const status = err?.response?.status;
    const msg = err?.response?.data?.msg || err?.message || '网络异常，请稍后重试';
    if (status === 401) {
      setStoredToken('');
      if (!window.location.pathname.startsWith('/login')) {
        window.location.href = '/login';
      }
    } else if (!(err?.config as { silent?: boolean })?.silent) {
      Toast.error(msg);
    }
    return Promise.reject(new Error(msg));
  }
);

// ==================== Types ====================

export interface CurrentUser {
  id: number;
  tenant_id: number;
  username: string;
  nickname: string;
  avatar?: string;
  source: string;
  status: number;
  role_id: number;
  role_name: string;
  role_code: string;
  is_system_admin: boolean;
  permissions: string[];
  project_count: number;
  platform_name: string;
  last_login_at?: string;
}

export interface LoginConfig {
  platform_name: string;
  subtitle: string;
  password_login_enabled: boolean;
  register_enabled: boolean;
  feishu_oauth_enabled: boolean;
  dingtalk_oauth_enabled: boolean;
  version: string;
}

export interface ProjectItem {
  id: number;
  name: string;
  code: string;
  description: string;
  status: number;
  git_url: string;
  default_branch: string;
  local_workdir: string;
  enable_release_stage: boolean;
  skip_review: boolean;
  auto_workflow: boolean;
  auto_start_dev: boolean;
  auto_deploy_test?: boolean;
  test_start_cmd?: string;
  test_env_url?: string;
  test_session_name?: string;
  created_by: number;
  creator_name?: string;
  member_count?: number;
  req_count?: number;
  active_reqs?: number;
  created_at: string;
}

export interface ProjectMemberView {
  id: number;
  project_id: number;
  user_id: number;
  username: string;
  nickname: string;
  global_role_name: string;
  project_role_id: number;
  project_role_name: string;
  extra_perms: string[];
  joined_at: string;
}

export interface FeatureCategory {
  id: number;
  project_id: number;
  name: string;
  sort: number;
  reviewer_ids: number[];
}

export interface FuncArea {
  id: number;
  project_id: number;
  name: string;
  sort: number;
  is_system: boolean;
}

export interface RequirementTag {
  id: number;
  name: string;
  color: string;
  usage_count?: number;
}

export interface RequirementItem {
  id: number;
  project_id: number;
  project_name: string;
  title: string;
  body_md: string;
  category: number;
  status: number;
  exec_mode: number;
  feature_category_id: number;
  feature_category_name: string;
  func_area_id: number;
  func_area_name: string;
  billing_points: number;
  estimated_days: number;
  progress: number;
  back_count: number;
  ai_locked: boolean;
  remark: string;
  created_by: number;
  creator_name: string;
  reviewer_id: number;
  reviewer_name: string;
  developer_id: number;
  developer_name: string;
  tester_id: number;
  tester_name: string;
  module_count: number;
  prereq_ids: number[];
  downstream_ids: number[];
  tags: RequirementTag[];
  status_changed_at: string;
  submitted_at?: string;
  dev_started_at?: string;
  dev_done_at?: string;
  released_at?: string;
  tested_at?: string;
  created_at: string;
  updated_at: string;
}

export interface RequirementModule {
  id: number;
  requirement_id: number;
  name: string;
  description: string;
  sort: number;
  billing_points: number;
  estimated_days: number;
  progress: number;
  depends_on?: number[];
  downstream_ready: boolean;
}

export interface RequirementSupplement {
  id: number;
  requirement_id: number;
  content_md: string;
  created_by: number;
  created_by_name: string;
  created_at: string;
}

export interface RequirementLog {
  id: number;
  requirement_id: number;
  project_id: number;
  action: string;
  from_status: number;
  to_status: number;
  note: string;
  created_by: number;
  created_by_name: string;
  created_at: string;
}

export interface RequirementAttachment {
  id: number;
  requirement_id: number;
  kind: string;
  file_name: string;
  file_key: string;
  mime_type: string;
  size_bytes: number;
  sha256: string;
  uploaded_by: number;
  created_at: string;
}

export interface RequirementDetailResp {
  requirement: RequirementItem;
  project: ProjectItem;
  modules: RequirementModule[];
  supplements: RequirementSupplement[];
  history: RequirementLog[];
  attachments: RequirementAttachment[];
  prereqs: { id: number; title: string; status: number; progress: number }[];
  downstream_reqs: { id: number; title: string; status: number; progress: number }[];
  can_review: boolean;
  can_test_confirm: boolean;
}

export interface FlowCard {
  id: number;
  project_id: number;
  project_name: string;
  title: string;
  category: number;
  status: number;
  exec_mode: number;
  progress: number;
  billing_points: number;
  back_count: number;
  ai_locked: boolean;
  creator_name: string;
  developer_name: string;
  dwell_seconds: number;
  prereq_count: number;
  downstream_count: number;
  status_changed_at: string;
  test_env_url?: string;
  test_session_name?: string;
  has_test_cmd?: boolean;
}

export interface FlowColumn {
  status: number;
  name: string;
  count: number;
  total_points: number;
  median_dwell_seconds: number;
  max_dwell_seconds: number;
  cards: FlowCard[];
}

export interface PermissionNode {
  key: string;
  title: string;
  scope: number;
  risk?: string;
  is_leaf: boolean;
  children?: PermissionNode[];
}

export interface RoleItem {
  id: number;
  name: string;
  code: string;
  scope: number;
  description: string;
  permissions: string[];
  is_builtin: boolean;
  priority: number;
  user_count: number;
}

export interface UserItem {
  id: number;
  username: string;
  nickname: string;
  source: string;
  role_id: number;
  role_name: string;
  status: number;
  remark: string;
  is_seed_admin: boolean;
  last_login_at?: string;
  created_at: string;
}

export interface OpLogItem {
  id: number;
  module: string;
  action: string;
  content: string;
  sensitive_category: string;
  operator_id: number;
  operator_name: string;
  client_ip: string;
  created_at: string;
}

// ==================== API Modules ====================

export const api = {
  // Auth
  loginConfig: () => http.get<never, LoginConfig>('/auth/login-config'),
  login: (username: string, password: string) =>
    http.post<never, { token: string; user: CurrentUser }>('/auth/login', { username, password }),
  register: (username: string, nickname: string, password: string) =>
    http.post<never, { id: number }>('/auth/register', { username, nickname, password }),
  logout: () => http.post('/auth/logout'),
  currentUser: () => http.get<never, CurrentUser>('/auth/current-user'),
  oauthAuthorize: (provider: 'feishu' | 'dingtalk') =>
    http.get<never, { authorize_url: string }>(`/auth/oauth/${provider}/authorize`),
  updateMyNickname: (nickname: string) => http.put('/auth/me/nickname', { nickname }),
  updateMyPassword: (old_password: string, new_password: string) =>
    http.put('/auth/me/password', { old_password, new_password }),

  // Dashboard
  dashboardSummary: (project_id?: number) =>
    http.get<never, {
      active_projects: number;
      total_requirements: number;
      in_progress: number;
      pending_review: number;
      pending_test: number;
      completed: number;
      bug_count: number;
      rework_count: number;
      total_points: number;
      total_days: number;
      clickhouse_enabled: boolean;
    }>('/dashboard/summary', { params: project_id ? { project_id } : undefined }),
  dashboardFlowBoard: (params?: { project_id?: number; include_draft?: number; include_deleted?: number }) =>
    http.get<never, { columns: FlowColumn[]; prereq_edges: { requirement_id: number; prereq_id: number }[] }>(
      '/dashboard/flowboard',
      { params }
    ),
  dashboardAnalytics: (project_id?: number) =>
    http.get<never, {
      status_distribution: { status: number; count: number; points: number }[];
      member_stats: { user_id: number; name: string; in_dev: number; pending_release: number; testing: number; completed: number; total: number }[];
      func_area_stats: { func_area_id: number; name: string; total: number; feature_count: number; bug_count: number; query_count: number; bug_ratio: number; query_ratio: number }[];
      monthly_trend: { month: string; created: number; completed: number }[];
    }>('/dashboard/analytics', { params: project_id ? { project_id } : undefined }),
  dashboardRecentLogs: (project_id?: number) =>
    http.get<never, RequirementLog[]>('/dashboard/recent-logs', { params: project_id ? { project_id } : undefined }),

  // Projects
  myProjects: () => http.get<never, ProjectItem[]>('/my/projects'),
  listProjects: (params?: { keyword?: string; status?: number }) =>
    http.get<never, { items: ProjectItem[]; total: number }>('/projects', { params }),
  createProject: (data: Partial<ProjectItem>) => http.post<never, ProjectItem>('/projects', data),
  updateProject: (id: number, data: Partial<ProjectItem>) => http.put<never, ProjectItem>(`/projects/${id}`, data),
  archiveProject: (id: number) => http.post(`/projects/${id}/archive`),
  unarchiveProject: (id: number) => http.post(`/projects/${id}/unarchive`),
  deployTestEnv: (id: number, requirement_id?: number, reason?: string) =>
    http.post<never, { triggered: boolean; agent_id: string; session_name: string; test_env_url: string }>(
      `/projects/${id}/deploy-test-env`,
      { requirement_id, reason }
    ),
  deleteProject: (id: number) => http.delete(`/projects/${id}`),
  listMembers: (pid: number) => http.get<never, ProjectMemberView[]>(`/projects/${pid}/members`),
  assignableUsers: (pid: number) =>
    http.get<never, { id: number; username: string; nickname: string }[]>(`/projects/${pid}/assignable-users`),
  addMembers: (pid: number, user_ids: number[], project_role_id: number) =>
    http.post(`/projects/${pid}/members`, { user_ids, project_role_id }),
  removeMember: (pid: number, uid: number) => http.delete(`/projects/${pid}/members/${uid}`),
  setMemberRole: (pid: number, uid: number, role_id: number) =>
    http.put(`/projects/${pid}/members/${uid}/role`, { role_id }),
  setMemberExtraPerms: (pid: number, uid: number, perms: string[]) =>
    http.put(`/projects/${pid}/members/${uid}/extra-perms`, { perms }),
  listFeatureCategories: (pid: number) => http.get<never, FeatureCategory[]>(`/projects/${pid}/feature-categories`),
  createFeatureCategory: (pid: number, data: { name: string; sort?: number; reviewer_ids?: number[] }) =>
    http.post<never, FeatureCategory>(`/projects/${pid}/feature-categories`, data),
  updateFeatureCategory: (pid: number, cid: number, data: { name?: string; reviewer_ids?: number[] }) =>
    http.put<never, FeatureCategory>(`/projects/${pid}/feature-categories/${cid}`, data),
  deleteFeatureCategory: (pid: number, cid: number) => http.delete(`/projects/${pid}/feature-categories/${cid}`),
  listFuncAreas: (pid: number) => http.get<never, FuncArea[]>(`/projects/${pid}/func-areas`),
  createFuncArea: (pid: number, data: { name: string; sort?: number }) =>
    http.post<never, FuncArea>(`/projects/${pid}/func-areas`, data),
  deleteFuncArea: (pid: number, aid: number) => http.delete(`/projects/${pid}/func-areas/${aid}`),

  // Requirements
  listRequirements: (params?: Record<string, string | number | undefined>) =>
    http.get<never, { items: RequirementItem[]; total: number; page: number; page_size: number }>('/requirements', {
      params,
    }),
  createRequirement: (data: Record<string, unknown>) => http.post<never, RequirementItem>('/requirements', data),
  requirementDetail: (id: number) => http.get<never, RequirementDetailResp>(`/requirements/${id}`),
  updateRequirement: (id: number, data: Record<string, unknown>) => http.put(`/requirements/${id}`, data),
  deleteRequirement: (id: number) => http.delete(`/requirements/${id}`),
  restoreRequirement: (id: number) => http.post(`/requirements/${id}/restore`),
  submitDraft: (id: number) => http.post(`/requirements/${id}/submit`),
  withdrawDraft: (id: number) => http.post(`/requirements/${id}/withdraw`),
  reviewPass: (id: number, note?: string) => http.post(`/requirements/${id}/review-pass`, { note }),
  reviewReject: (id: number, reason: string) => http.post(`/requirements/${id}/review-reject`, { reason }),
  reviewBack: (id: number, reason: string) => http.post(`/requirements/${id}/review-back`, { reason }),
  resubmitReq: (id: number, note?: string) => http.post(`/requirements/${id}/resubmit`, { note }),
  startDev: (id: number, developer_id?: number, note?: string) =>
    http.post(`/requirements/${id}/start-dev`, { developer_id, note }),
  rejectDev: (id: number, reason: string) => http.post(`/requirements/${id}/reject`, { reason }),
  devBack: (id: number, reason: string) => http.post(`/requirements/${id}/dev-back`, { reason }),
  updateProgress: (id: number, progress: number, note?: string, attachment_ids?: number[]) =>
    http.post(`/requirements/${id}/progress`, { progress, note, attachment_ids }),
  releaseReq: (id: number, note?: string) => http.post(`/requirements/${id}/release`, { note }),
  testConfirm: (id: number, note?: string) => http.post(`/requirements/${id}/test-confirm`, { note }),
  testBack: (id: number, reason: string) => http.post(`/requirements/${id}/test-back`, { reason }),
  doneBack: (id: number, reason?: string) => http.post(`/requirements/${id}/done-back`, { reason }),
  batchStartDev: (ids: number[]) => http.post<never, { succeeded: number; skipped?: { id: number; reason: string }[] }>('/requirements/batch-start-dev', { ids }),
  batchRelease: (ids: number[], note?: string) =>
    http.post<never, { succeeded: number; skipped?: { id: number; reason: string }[] }>('/requirements/batch-release', { ids, note }),
  splitModules: (id: number, modules: { name: string; description?: string; billing_points: number; estimated_days: number }[]) =>
    http.post(`/requirements/${id}/modules`, { modules }),
  deleteModule: (mid: number) => http.delete(`/modules/${mid}`),
  updateModuleProgress: (mid: number, progress: number, note?: string) =>
    http.post(`/modules/${mid}/progress`, { progress, note }),
  addSupplement: (id: number, content_md: string) => http.post(`/requirements/${id}/supplements`, { content_md }),
  setPrereqs: (id: number, prereq_ids: number[]) => http.put(`/requirements/${id}/prereqs`, { prereq_ids }),
  listTags: () => http.get<never, RequirementTag[]>('/requirement-tags'),
  createTag: (name: string, color: string) => http.post<never, RequirementTag>('/requirement-tags', { name, color }),
  deleteTag: (tid: number) => http.delete(`/requirement-tags/${tid}`),
  setReqTags: (id: number, tag_names: string[]) => http.put(`/requirements/${id}/tags`, { tag_names }),
  uploadAttachment: (file: File, requirement_id?: number, kind = 'requirement') => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('kind', kind);
    if (requirement_id) fd.append('requirement_id', String(requirement_id));
    return http.post<never, RequirementAttachment>('/attachments/upload', fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
  },

  // Users & Roles
  listUsers: (params?: { keyword?: string; status?: number; role_id?: number }) =>
    http.get<never, { items: UserItem[]; total: number }>('/users', { params }),
  createUser: (data: { username: string; nickname: string; password: string; role_id: number; remark?: string }) =>
    http.post('/users', data),
  updateUserRole: (id: number, role_id: number) => http.put(`/users/${id}/role`, { role_id }),
  updateUserStatus: (id: number, status: number) => http.put(`/users/${id}/status`, { status }),
  resetUserPassword: (id: number, password: string) => http.post(`/users/${id}/reset-password`, { password }),
  permissionTree: () => http.get<never, PermissionNode[]>('/roles/permission-tree'),
  roleOptions: (scope?: number) =>
    http.get<never, { id: number; name: string; scope: number }[]>('/roles/options', {
      params: scope ? { scope } : undefined,
    }),
  listRoles: (scope?: number) =>
    http.get<never, { items: RoleItem[]; total: number }>('/roles', { params: scope ? { scope } : undefined }),
  createRole: (data: { name: string; scope: number; description?: string; permissions: string[]; priority?: number }) =>
    http.post('/roles', data),
  updateRole: (id: number, data: { name?: string; description?: string; permissions?: string[] }) =>
    http.put(`/roles/${id}`, data),
  deleteRole: (id: number) => http.delete(`/roles/${id}`),

  // OpLogs & Settings
  listOpLogs: (params?: { keyword?: string; module?: string; sensitive_only?: number; sort_dir?: string; page?: number; page_size?: number }) =>
    http.get<never, { items: OpLogItem[]; total: number }>('/oplogs', { params }),
  opLogFilters: () =>
    http.get<never, { modules: string[]; sensitive_categories: { key: string; label: string }[] }>('/oplogs/filters'),
  getBrandSettings: () => http.get<never, { platform_name: string; subtitle: string }>('/system-settings/brand'),
  saveBrandSettings: (data: { platform_name: string; subtitle: string }) =>
    http.put('/admin/system-settings/brand', data),
  getOAuthSettings: () =>
    http.get<never, {
      feishu: { enabled: boolean; app_id: string; secret_set: boolean; secret_mask: string; redirect_uri: string };
      dingtalk: { enabled: boolean; app_id: string; secret_set: boolean; secret_mask: string; redirect_uri: string };
    }>('/admin/system-settings/oauth'),
  saveOAuthSettings: (data: Record<string, unknown>) => http.put('/admin/system-settings/oauth', data),
};
