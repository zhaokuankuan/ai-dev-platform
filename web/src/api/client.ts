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
  timeout: 30000,
  withCredentials: true,
});

export function notifyJobStarted(job?: AsyncJob) {
  try {
    window.dispatchEvent(new CustomEvent('aidev:job-started', { detail: job }));
  } catch {
    // ignore
  }
}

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
    const respData = err?.response?.data;
    const msg = respData?.msg || respData?.message || err?.message || '网络异常，请稍后重试';
    const isPrereqBlock = status === 409 && respData?.code === 40901;
    if (status === 401) {
      setStoredToken('');
      if (!window.location.pathname.startsWith('/login')) {
        window.location.href = '/login';
      }
    } else if (!isPrereqBlock && !(err?.config as { silent?: boolean })?.silent) {
      Toast.error(msg);
    }
    const e: any = new Error(msg);
    e.status = status;
    e.code = respData?.code;
    e.data = respData?.data;
    return Promise.reject(e);
  }
);

// ==================== Types ====================

export interface BrandConfig {
  platform_name: string;
  subtitle: string;
  sider_tagline: string;
  logo: string;
  version_label: string;
  footer_text: string;
  register_enabled?: boolean;
  watermark_enabled?: boolean;
}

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
  brand?: BrandConfig;
  last_login_at?: string;
}

export interface LoginConfig {
  platform_name: string;
  subtitle: string;
  sider_tagline?: string;
  logo?: string;
  version_label?: string;
  footer_text?: string;
  password_login_enabled: boolean;
  register_enabled: boolean;
  feishu_oauth_enabled: boolean;
  dingtalk_oauth_enabled: boolean;
  version: string;
}

export interface ProjectsSummary {
  total_projects: number;
  active_projects: number;
  archived_projects: number;
  total_reqs: number;
  pending_review_reqs: number;
  dev_pending_reqs: number;
  in_dev_reqs: number;
  pending_release_reqs: number;
  testing_reqs: number;
  completed_reqs: number;
  total_test_cases: number;
  total_test_runs: number;
  passed_test_items: number;
  total_test_items: number;
  test_pass_rate: number;
  healthy_test_envs: number;
}

export interface ProjectItem {
  id: number;
  name: string;
  code: string;
  description: string;
  status: number;
  repo_mode?: 'single' | 'multi' | string;
  source_mode?: 'remote_git' | 'local_only' | string;
  repo_count?: number;
  git_url: string;
  default_branch: string;
  relative_path?: string;
  local_workdir: string;
  preferred_agent_id?: string;
  preferred_agent_name?: string;
  preferred_agent_online?: boolean;
  preferred_agent_shared?: boolean;
  preferred_agent_public_host?: string;
  my_workspace_agent_id?: string;
  my_workspace_agent_name?: string;
  my_workspace_agent_online?: boolean;
  my_workspace_dir?: string;
  my_workspace_auto_sync?: boolean;
  my_workspace_auto_push?: boolean;
  workspace_count?: number;
  enable_release_stage: boolean;
  skip_review: boolean;
  auto_workflow: boolean;
  auto_start_dev: boolean;
  auto_deploy_test?: boolean;
  auto_smoke_test?: boolean;
  auto_gen_test_cases?: boolean;
  qa_gate_mode?: 'off' | 'observe' | 'block' | string;
  warn_pending_test_on_create?: boolean;
  workflow_bindings?: Record<string, number>;
  test_start_cmd?: string;
  test_stop_cmd?: string;
  test_env_url?: string;
  test_health_url?: string;
  test_session_name?: string;
  test_workdir?: string;
  test_agent_id?: string;
  test_agent_name?: string;
  test_agent_online?: boolean;
  test_status?: string;
  test_status_msg?: string;
  test_checked_at?: string;
  git_branch_isolate?: boolean;
  git_credential_id?: number;
  require_code_review?: boolean;
  pre_merge_check_cmd?: string;
  concurrency_mode?: string;
  max_concurrent_runs?: number;
  tech_stack?: string;
  coding_rules?: string;
  default_workflow_id?: number;
  created_by: number;
  creator_name?: string;
  can_manage?: boolean;
  can_edit?: boolean;
  can_assign_member?: boolean;
  member_count?: number;
  req_count?: number;
  active_reqs?: number;
  doc_count?: number;
  epic_count?: number;
  active_epic_title?: string;
  active_epic_version?: string;
  active_epic_progress?: number;
  created_at: string;
}

export interface ProjectRepo {
  id: number;
  project_id: number;
  name: string;
  code: string;
  group_name: string;
  role_tag: 'gateway' | 'service' | 'frontend' | 'sdk' | 'infra' | string;
  git_url: string;
  default_branch: string;
  relative_path?: string;
  local_workdir: string;
  tech_stack: string;
  build_cmd?: string;
  deploy_cmd?: string;
  restart_cmd?: string;
  coding_rules?: string;
  has_claude_md: boolean;
  has_tools: boolean;
  sort: number;
  enabled: boolean;
  already_imported?: boolean;
  created_at?: string;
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

export interface ProjectWorkspaceView {
  id: number;
  project_id: number;
  user_id: number;
  username: string;
  nickname: string;
  agent_id: string;
  agent_name: string;
  agent_os: string;
  agent_online: boolean;
  local_workdir: string;
  auto_sync_git: boolean;
  auto_push_git: boolean;
  last_synced_at?: string;
  last_sync_msg?: string;
  is_mine: boolean;
  updated_at: string;
}

export interface ProjectWorkspaceAgentOpt {
  agent_id: string;
  name: string;
  hostname: string;
  os: string;
  owner_id: number;
  owner_username?: string;
  owner_nickname?: string;
  is_mine: boolean;
  online: boolean;
}

export interface ProjectWorkspacesResponse {
  project_id: number;
  project_name: string;
  repo_mode: string;
  source_mode?: 'remote_git' | 'local_only' | string;
  git_url: string;
  default_branch: string;
  default_agent_id: string;
  default_workdir: string;
  my_workspace: ProjectWorkspaceView | null;
  workspaces: ProjectWorkspaceView[];
  available_agents: ProjectWorkspaceAgentOpt[];
  repos: ProjectRepo[];
  repo_count: number;
}

export interface ProjectWorkspaceSyncResult {
  multi_repo: boolean;
  agent_id: string;
  workdir?: string;
  repo_dir?: string;
  branch?: string;
  head_commit?: string;
  cloned?: boolean;
  pulled?: boolean;
  fetched?: boolean;
  cloned_count?: number;
  synced_count?: number;
  failed_count?: number;
  message: string;
  results?: {
    repo_id: number;
    repo_name: string;
    repo_dir: string;
    branch: string;
    head_commit: string;
    cloned: boolean;
    pulled: boolean;
    message: string;
    error?: string;
  }[];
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
  epic_id?: number;
  epic_title?: string;
  epic_version_tag?: string;
  repo_ids?: number[];
  repo_names?: string[];
  source_chat_id?: number;
  feature_category_id: number;
  feature_category_name: string;
  func_area_id: number;
  func_area_name: string;
  billing_points: number;
  estimated_days: number;
  progress: number;
  back_count: number;
  ai_locked: boolean;
  plan_status?: string;
  plan_md?: string;
  plan_comment?: string;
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
  unmet_prereq_ids?: number[];
  prereq_blocked?: boolean;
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

export interface TestCheckItem {
  name: string;
  passed: boolean;
  detail?: string;
}

export interface RequirementTestReport {
  id: number;
  requirement_id: number;
  project_id: number;
  workflow_run_id: number;
  status: string; // passed | failed | partial
  summary: string;
  command: string;
  passed_count: number;
  failed_count: number;
  skipped_count: number;
  duration_ms: number;
  output_log: string;
  checks: TestCheckItem[];
  screenshots: string[];
  created_by_name: string;
  created_at: string;
}

export interface RepoGitDiffItem {
  repo_id: number;
  repo_name: string;
  group_name: string;
  role_tag: string;
  default_branch: string;
  repo_dir: string;
  branch: string;
  head_commit: string;
  clean: boolean;
  files: { status: string; path: string }[];
  diff_stat: string;
  diff: string;
  truncated: boolean;
  recent_commits: string;
  error?: string;
}

export interface GitDiffResp {
  multi_repo?: boolean;
  bound_repo_ids?: number[];
  total_repos?: number;
  dirty_count?: number;
  repos?: RepoGitDiffItem[];
  message?: string;
  repo_dir: string;
  agent_id: string;
  branch: string;
  default_branch: string;
  head_commit: string;
  clean: boolean;
  files: { status: string; path: string }[];
  diff_stat: string;
  diff: string;
  truncated: boolean;
  recent_commits: string;
}

export interface ProjectEnvironment {
  id: number;
  project_id: number;
  name: string;
  env_type: string; // test | staging | prod
  deploy_mode: string; // agent_cmd | ssh_cmd | webhook
  agent_id: string;
  session_name: string;
  deploy_cmd: string;
  stop_cmd: string;
  rollback_cmd: string;
  health_url: string;
  access_url: string;
  ssh_host: string;
  ssh_port: number;
  ssh_user: string;
  ssh_password_set?: boolean;
  webhook_url: string;
  auto_deploy_on_status: number;
  last_status: string;
  last_message: string;
  last_deployed_at?: string;
  sort: number;
}

export interface DeploymentRecord {
  id: number;
  project_id: number;
  env_id: number;
  env_name: string;
  env_type: string;
  requirement_id: number;
  epic_id?: number;
  version_tag?: string;
  release_note_md?: string;
  action: string;
  status: string;
  git_commit: string;
  output_log: string;
  triggered_by_name: string;
  started_at: string;
  ended_at?: string;
}

export interface ProjectStackTemplate {
  key: string;
  name: string;
  description: string;
  default_port?: number;
  test_start_cmd: string;
  test_stop_cmd: string;
  test_env_url: string;
  test_health_url: string;
  concurrency_mode: string;
  qa_gate_mode?: string;
  auto_deploy_test?: boolean;
  auto_smoke_test?: boolean;
  auto_gen_test_cases?: boolean;
  coding_rules: string;
}

export interface QATestSuite {
  id: number;
  project_id: number;
  name: string;
  description: string;
  is_smoke: boolean;
  sort: number;
  case_count?: number;
  created_by_name: string;
  created_at: string;
}

export interface QATestCase {
  id: number;
  project_id: number;
  suite_id: number;
  name: string;
  case_type: 'api' | 'unit' | 'e2e' | 'manual' | string;
  priority: 'P0' | 'P1' | 'P2' | string;
  description: string;
  config_json: string;
  source_req_id: number;
  source_req_title?: string;
  run_count?: number;
  pass_count?: number;
  review_status?: 'approved' | 'pending' | string;
  enabled: boolean;
  sort: number;
  last_status: string;
  last_run_at?: string;
  created_by_name: string;
  created_at: string;
}

export interface QATestFixture {
  id: number;
  project_id: number;
  name: string;
  category: 'account' | 'env' | 'dataset' | 'doc' | string;
  key_name: string;
  content: string;
  description: string;
  enabled: boolean;
  created_by_name: string;
  created_at: string;
}

export interface QATestRun {
  id: number;
  project_id: number;
  suite_id: number;
  suite_name: string;
  requirement_id: number;
  trigger_source: string;
  agent_id: string;
  base_url: string;
  status: string;
  total_count: number;
  passed_count: number;
  failed_count: number;
  new_failed_count?: number;
  existing_failed_count?: number;
  skipped_count: number;
  gate_decision?: 'passed' | 'observed' | 'blocked' | 'skipped' | string;
  duration_ms: number;
  screenshots: string[];
  summary: string;
  triggered_by_name: string;
  started_at: string;
  ended_at?: string;
}

export interface QATestRunItem {
  id: number;
  run_id: number;
  case_id: number;
  case_name: string;
  case_type: string;
  status: string;
  failure_kind?: '' | 'new' | 'existing' | string;
  duration_ms: number;
  status_code: number;
  request_info: string;
  response_snippet: string;
  assertions_json: string;
  screenshots: string[];
  output_log: string;
  error_msg: string;
  created_at: string;
}

export interface RequirementDetailResp {
  requirement: RequirementItem;
  project: ProjectItem;
  modules: RequirementModule[];
  supplements: RequirementSupplement[];
  history: RequirementLog[];
  attachments: RequirementAttachment[];
  test_reports?: RequirementTestReport[];
  prereqs: { id: number; title: string; status: number; progress: number }[];
  unmet_prereqs?: { id: number; title: string; status: number; progress: number }[];
  downstream_reqs: { id: number; title: string; status: number; progress: number }[];
  total_qa_case_count?: number;
  pending_qa_case_count?: number;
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
  unmet_prereq_ids?: number[];
  prereq_blocked?: boolean;
  downstream_count: number;
  status_changed_at: string;
  test_env_url?: string;
  test_session_name?: string;
  has_test_cmd?: boolean;
  test_status?: string;
  latest_test_status?: string;
  test_passed_count?: number;
  test_failed_count?: number;
  queued_workflow?: boolean;
  epic_id?: number;
  epic_title?: string;
  epic_version_tag?: string;
  repo_ids?: number[];
  repo_names?: string[];
  source_chat_id?: number;
  func_area_name?: string;
  dev_seconds?: number;
  total_tokens?: number;
  total_cost_cny?: number;
  context_pct?: number;
  segment_count?: number;
  active_run_count?: number;
  pending_bypass_count?: number;
}

export interface UserFilterPreset {
  id: number;
  scope: 'board' | 'list' | string;
  name: string;
  config_json: string;
  is_default: boolean;
  created_at: string;
}

export interface BaselineCommit {
  sha: string;
  short: string;
  date: string;
  author: string;
  subject: string;
}

// ==================== M7: Panorama PRD & Epic Planning ====================

export interface ProjectDoc {
  id: number;
  project_id: number;
  title: string;
  doc_type: string;
  content_md: string;
  version: number;
  pinned_to_ai: boolean;
  sort: number;
  updated_by_name: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectDocRevision {
  id: number;
  doc_id: number;
  version: number;
  title: string;
  content_md: string;
  change_note: string;
  changed_by_name: string;
  created_at: string;
}

export interface ProjectEpic {
  id: number;
  project_id: number;
  doc_id: number;
  title: string;
  version_tag: string;
  goal_md: string;
  status: string; // planning | in_progress | completed | archived
  priority: string; // P0 | P1 | P2
  target_date: string;
  sort: number;
  created_by_name: string;
  created_at: string;
  updated_at: string;
  total_reqs: number;
  completed_reqs: number;
  in_dev_reqs: number;
  testing_reqs: number;
  total_points: number;
  progress_percent: number;
  total_cost_cny: number;
  requirements?: {
    id: number;
    project_id: number;
    epic_id: number;
    title: string;
    status: number;
    category: number;
    progress: number;
    billing_points: number;
    back_count: number;
  }[];
}

export interface DecomposedReqItem {
  index: number;
  title: string;
  category: number;
  body_md: string;
  billing_points: number;
  estimated_days: number;
  depends_on_indices: number[];
}

export interface DecomposeResult {
  doc_id?: number;
  epic_id?: number;
  suggested_epic: {
    title: string;
    version_tag: string;
    goal_md: string;
    priority: string;
  };
  requirements: DecomposedReqItem[];
}

export interface SmartMergeChapterUpdate {
  doc_id: number;
  title: string;
  doc_type: string;
  current_version: number;
  reason: string;
  changes: string[];
  original_content_md: string;
  updated_content_md: string;
}

export interface SmartMergeProposal {
  project_id: number;
  overall_summary: string;
  updates: SmartMergeChapterUpdate[];
  skipped_docs: { doc_id: number; title: string; doc_type: string }[];
}

export interface AsyncJob<T = any> {
  id: number;
  tenant_id: number;
  project_id: number;
  kind: 'ai_decompose' | 'ai_bootstrap_prd' | 'prd_sync' | 'qa_ai_gen' | 'qa_run' | string;
  title: string;
  status: 'running' | 'succeeded' | 'failed';
  progress_msg: string;
  result?: T;
  error_msg?: string;
  target_path?: string;
  created_by: number;
  created_by_name: string;
  started_at: string;
  finished_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface AsyncJobAck {
  job: AsyncJob;
  async: boolean;
}

export interface TodoItem {
  id: number;
  kind: 'pending_review' | 'dev_or_rework' | 'pending_test' | 'qa_failures' | string;
  project_id: number;
  project_name: string;
  title: string;
  subtitle: string;
  status?: number;
  back_count?: number;
  target_path: string;
  updated_at: string;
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

export interface UserProjectBinding {
  project_id: number;
  project_name: string;
  project_code: string;
  project_status: number;
  project_role_id: number;
  project_role_name: string;
}

export interface UserItem {
  id: number;
  username: string;
  nickname: string;
  avatar?: string;
  source: string;
  role_id: number;
  role_name: string;
  status: number;
  remark: string;
  is_seed_admin: boolean;
  projects?: UserProjectBinding[];
  project_count?: number;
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
  updateMyAvatar: (avatar: string) => http.put('/auth/me/avatar', { avatar }),
  updateMyProfile: (data: { nickname?: string; avatar?: string }) =>
    http.put<never, { nickname: string; avatar: string }>('/auth/me/profile', data),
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
  dashboardFlowBoard: (params?: {
    project_id?: number;
    epic_id?: number;
    exclude_project_ids?: string;
    keyword?: string;
    sort_mode?: string;
    include_draft?: number;
    include_deleted?: number;
  }) =>
    http.get<never, { columns: FlowColumn[]; prereq_edges: { requirement_id: number; prereq_id: number }[] }>(
      '/dashboard/flowboard',
      { params }
    ),
  dashboardAnalytics: (project_id?: number, range = '30d', bug_ratio_warn = 0.6, query_ratio_warn = 20) =>
    http.get<never, {
      range?: string;
      range_label?: string;
      has_comparison?: boolean;
      bug_ratio_warn?: number;
      query_ratio_warn?: number;
      status_distribution: { status: number; count: number; points: number }[];
      member_stats: { user_id: number; name: string; in_dev: number; pending_release: number; testing: number; completed: number; total: number }[];
      func_area_stats: {
        func_area_id: number;
        name: string;
        total: number;
        feature_count: number;
        bug_count: number;
        query_count: number;
        bug_ratio: number;
        query_ratio: number;
        bug_alert?: boolean;
        query_alert?: boolean;
      }[];
      monthly_trend: { month: string; created: number; completed: number }[];
      token_summary?: { input_tokens: number; output_tokens: number; cache_read: number; cache_write: number; total_tokens: number; cost_cny: number };
      period_kpi?: {
        created: number;
        created_delta_pct: number;
        dev_done: number;
        dev_done_delta_pct: number;
        completed: number;
        completed_delta_pct: number;
        completed_points: number;
        points_delta_pct: number;
        lead_time_p50_hours: number;
        lead_time_p85_hours: number;
        dev_time_p50_hours: number;
      };
    }>('/dashboard/analytics', {
      params: {
        ...(project_id ? { project_id } : {}),
        range,
        bug_ratio_warn,
        query_ratio_warn,
      },
    }),
  listFilterPresets: (scope?: 'board' | 'list') =>
    http.get<never, { items: UserFilterPreset[] }>('/filter-presets', { params: scope ? { scope } : undefined }),
  saveFilterPreset: (data: { name: string; scope: 'board' | 'list'; config_json: string; is_default?: boolean }) =>
    http.post<never, UserFilterPreset>('/filter-presets', data),
  deleteFilterPreset: (id: number) => http.delete(`/filter-presets/${id}`),
  projectPendingTestSummary: (pid: number) =>
    http.get<never, {
      project_id: number;
      project_name: string;
      warn_pending_test_on_create: boolean;
      count: number;
      items: { id: number; title: string; status_changed_at: string }[];
    }>(`/projects/${pid}/pending-test-summary`, { silent: true } as any),
  projectBaseline: (pid: number, repoId?: number) =>
    http.get<never, {
      project_id: number;
      project_name: string;
      active_repo_id?: number;
      active_repo_name?: string;
      repos?: ProjectRepo[];
      source: string;
      content_md: string;
      coding_rules: string;
      commits: BaselineCommit[];
      global_versions: { id: number; version_no: number; note: string; created_by_name: string; created_at: string; content: string }[];
    }>(`/projects/${pid}/baseline`, { params: repoId ? { repo_id: repoId } : undefined }),
  projectBaselineDiff: (pid: number, from: string, to?: string, repoId?: number) =>
    http.get<never, { from: string; to: string; diff: string }>(`/projects/${pid}/baseline/diff`, {
      params: { from, ...(to ? { to } : {}), ...(repoId ? { repo_id: repoId } : {}) },
    }),
  // Multi-Repo / Microservice Modules per Project
  listProjectRepos: (pid: number, params?: { group?: string; keyword?: string }) =>
    http.get<never, {
      project_id: number;
      repo_mode: string;
      parent_dir: string;
      items: ProjectRepo[];
      total: number;
      group_counts: { name: string; count: number }[];
    }>(`/projects/${pid}/repos`, { params }),
  createProjectRepo: (pid: number, data: Partial<ProjectRepo>) =>
    http.post<never, ProjectRepo>(`/projects/${pid}/repos`, data),
  updateProjectRepo: (pid: number, rid: number, data: Partial<ProjectRepo>) =>
    http.put<never, ProjectRepo>(`/projects/${pid}/repos/${rid}`, data),
  deleteProjectRepo: (pid: number, rid: number) =>
    http.delete(`/projects/${pid}/repos/${rid}`),
  scanProjectParentRepos: (pid: number, data: { parent_dir?: string; preferred_agent_id?: string }) =>
    http.post<never, {
      parent_dir: string;
      agent_id: string;
      parent_exists?: boolean;
      parent_is_git_repo?: boolean;
      items: ProjectRepo[];
      total: number;
      valid?: boolean;
      message?: string;
    }>(
      `/projects/${pid}/repos/scan`,
      data
    ),
  scanParentDirPreCreate: (data: { parent_dir: string; preferred_agent_id?: string; project_id?: number }) =>
    http.post<never, {
      parent_dir: string;
      agent_id: string;
      parent_exists: boolean;
      parent_is_git_repo: boolean;
      items: ProjectRepo[];
      total: number;
      valid: boolean;
      message: string;
    }>('/projects/scan-parent-dir', data),
  batchImportProjectRepos: (pid: number, data: { parent_dir?: string; repos: Partial<ProjectRepo>[] }) =>
    http.post<never, { created: number; updated: number; total: number; items: ProjectRepo[] }>(
      `/projects/${pid}/repos/batch-import`,
      data
    ),
  execProjectRepoCmd: (pid: number, rid: number, data: { action: string; command?: string }) =>
    http.post<never, { exit_code: number; output_log: string; duration_ms: number; repo_name: string; command: string }>(
      `/projects/${pid}/repos/${rid}/exec`,
      data
    ),
  reqQATimeline: (reqId: number) =>
    http.get<never, {
      gate_mode: 'off' | 'observe' | 'block' | string;
      runs: QATestRun[];
      latest_items: QATestRunItem[];
      coverage: { case_type: string; total_cases: number; ran_cases: number; passed: number; failed: number }[];
      created_cases: QATestCase[];
    }>(`/requirements/${reqId}/qa-timeline`, { silent: true } as any),
  reqAttachmentsBundleUrl: (reqId: number) => `/api/v1/requirements/${reqId}/attachments/bundle`,
  dashboardRecentLogs: (project_id?: number) =>
    http.get<never, RequirementLog[]>('/dashboard/recent-logs', { params: project_id ? { project_id } : undefined }),

  // Projects
  myProjects: () => http.get<never, ProjectItem[]>('/my/projects'),
  listProjects: (params?: { keyword?: string; status?: number; project_id?: number }) =>
    http.get<never, { items: ProjectItem[]; total: number; summary?: ProjectsSummary }>('/projects', { params }),
  createProject: (data: Partial<ProjectItem>) =>
    http.post<never, ProjectItem & { auto_init_message?: string; auto_init_warning?: string; imported_repo_count?: number }>('/projects', data),
  updateProject: (id: number, data: Partial<ProjectItem>) =>
    http.put<never, ProjectItem & { auto_init_message?: string; auto_init_warning?: string; imported_repo_count?: number }>(`/projects/${id}`, data),
  archiveProject: (id: number) => http.post(`/projects/${id}/archive`),
  unarchiveProject: (id: number) => http.post(`/projects/${id}/unarchive`),
  // Per-Developer Distributed Workspace Mapping (Plan A)
  listProjectWorkspaces: (pid: number) =>
    http.get<never, ProjectWorkspacesResponse>(`/projects/${pid}/workspaces`),
  saveMyProjectWorkspace: (
    pid: number,
    data: { agent_id: string; local_workdir: string; auto_sync_git?: boolean; auto_push_git?: boolean }
  ) => http.put<never, ProjectWorkspaceView>(`/projects/${pid}/workspaces/me`, data),
  deleteMyProjectWorkspace: (pid: number) =>
    http.delete<never, { ok: boolean }>(`/projects/${pid}/workspaces/me`),
  syncMyProjectWorkspace: (
    pid: number,
    data?: { agent_id?: string; local_workdir?: string; auto_pull?: boolean; repo_ids?: number[] }
  ) => http.post<never, ProjectWorkspaceSyncResult>(`/projects/${pid}/workspaces/me/sync`, data || {}),
  deployTestEnv: (id: number, requirement_id?: number, reason?: string) =>
    http.post<never, { triggered: boolean; agent_id: string; session_name: string; test_env_url: string; test_status?: string }>(
      `/projects/${id}/deploy-test-env`,
      { requirement_id, reason }
    ),
  stopTestEnv: (id: number, requirement_id?: number) =>
    http.post<never, { stopped: boolean; session_name: string; test_status: string }>(`/projects/${id}/stop-test-env`, {
      requirement_id,
    }),
  checkTestHealth: (id: number, requirement_id?: number) =>
    http.post<never, { healthy: boolean; test_status: string; test_status_msg: string; status_code?: number; latency_ms?: number }>(
      `/projects/${id}/check-test-health`,
      { requirement_id }
    ),
  projectTemplates: () =>
    http.get<
      never,
      {
        items: ProjectStackTemplate[];
        recommended_port?: number;
        recommended_node_port?: number;
        used_ports?: number[];
        default_template_key?: string;
      }
    >('/project-templates'),
  listProjectEnvs: (pid: number) => http.get<never, { items: ProjectEnvironment[] }>(`/projects/${pid}/environments`),
  createProjectEnv: (pid: number, data: Partial<ProjectEnvironment> & { ssh_password?: string }) =>
    http.post<never, ProjectEnvironment>(`/projects/${pid}/environments`, data),
  updateProjectEnv: (pid: number, envId: number, data: Partial<ProjectEnvironment> & { ssh_password?: string }) =>
    http.put<never, ProjectEnvironment>(`/projects/${pid}/environments/${envId}`, data),
  deleteProjectEnv: (pid: number, envId: number) => http.delete(`/projects/${pid}/environments/${envId}`),
  deployProjectEnv: (pid: number, envId: number, requirement_id?: number) =>
    http.post<never, { record: DeploymentRecord; error?: string }>(`/projects/${pid}/environments/${envId}/deploy`, { requirement_id }),
  rollbackProjectEnv: (pid: number, envId: number, requirement_id?: number) =>
    http.post<never, { record: DeploymentRecord; error?: string }>(`/projects/${pid}/environments/${envId}/rollback`, { requirement_id }),
  stopProjectEnv: (pid: number, envId: number, requirement_id?: number) =>
    http.post<never, { record: DeploymentRecord; error?: string }>(`/projects/${pid}/environments/${envId}/stop`, { requirement_id }),
  listProjectDeployments: (pid: number) =>
    http.get<never, { items: DeploymentRecord[] }>(`/projects/${pid}/deployments`),
  reqGitDiff: (reqId: number, repoId?: number, silent = true) =>
    http.get<never, GitDiffResp>(`/requirements/${reqId}/git-diff`, {
      params: repoId ? { repo_id: repoId } : undefined,
      ...(silent ? ({ silent: true } as any) : {}),
    }),
  reqGitCommit: (reqId: number, data: { message?: string; push?: boolean; merge_to_default?: boolean; repo_ids?: number[] }) =>
    http.post<
      never,
      {
        multi_repo?: boolean;
        committed_count?: number;
        results?: {
          repo_id: number;
          repo_name: string;
          branch: string;
          commit_hash: string;
          merged: boolean;
          merge_to?: string;
          pushed: boolean;
          skipped: boolean;
          error?: string;
        }[];
        committed?: boolean;
        merged?: boolean;
        pushed?: boolean;
        auto_resolved?: boolean;
        resolved_files?: string[];
        cleaned_ephemeral?: string[];
        message?: string;
        branch?: string;
        commit_hash?: string;
        output?: string;
      }
    >(`/requirements/${reqId}/git-commit`, data),
  reqGitAutoMerge: (reqId: number, data?: { message?: string; push?: boolean }) =>
    http.post<
      never,
      {
        committed?: boolean;
        merged?: boolean;
        already_merged?: boolean;
        auto_resolved?: boolean;
        resolved_files?: string[];
        cleaned_ephemeral?: string[];
        branch?: string;
        commit_hash?: string;
        message?: string;
      }
    >(`/requirements/${reqId}/git-auto-merge`, data || {}),
  fixTestError: (reqId: number, note?: string) =>
    http.post<never, { requirement: RequirementItem; run?: { id: number }; workflow_error?: string }>(
      `/requirements/${reqId}/fix-test-error`,
      { note }
    ),
  listTestReports: (reqId: number) => http.get<never, { items: RequirementTestReport[] }>(`/requirements/${reqId}/test-reports`),
  createTestReport: (reqId: number, data: Partial<RequirementTestReport>) =>
    http.post<never, RequirementTestReport>(`/requirements/${reqId}/test-reports`, data),

  // M6: QA Center & Test Repository
  qaListSuites: (pid: number) => http.get<never, { items: QATestSuite[] }>(`/projects/${pid}/qa/suites`),
  qaCreateSuite: (pid: number, data: Partial<QATestSuite>) => http.post<never, QATestSuite>(`/projects/${pid}/qa/suites`, data),
  qaUpdateSuite: (pid: number, sid: number, data: Partial<QATestSuite>) =>
    http.put<never, QATestSuite>(`/projects/${pid}/qa/suites/${sid}`, data),
  qaDeleteSuite: (pid: number, sid: number) => http.delete(`/projects/${pid}/qa/suites/${sid}`),

  qaListCases: (pid: number, params?: { suite_id?: number; case_type?: string; review_status?: string; keyword?: string }) =>
    http.get<never, { items: QATestCase[] }>(`/projects/${pid}/qa/cases`, { params }),
  qaCreateCase: (pid: number, data: Partial<QATestCase>) => http.post<never, QATestCase>(`/projects/${pid}/qa/cases`, data),
  qaUpdateCase: (pid: number, cid: number, data: Partial<QATestCase>) =>
    http.put<never, QATestCase>(`/projects/${pid}/qa/cases/${cid}`, data),
  qaDeleteCase: (pid: number, cid: number) => http.delete(`/projects/${pid}/qa/cases/${cid}`),
  qaPromoteCases: (pid: number, data: { case_ids?: number[]; requirement_id?: number; add_to_smoke?: boolean }) =>
    http.post<never, { promoted: number }>(`/projects/${pid}/qa/cases/promote`, data),

  qaListFixtures: (pid: number) => http.get<never, { items: QATestFixture[] }>(`/projects/${pid}/qa/fixtures`),
  qaCreateFixture: (pid: number, data: Partial<QATestFixture>) =>
    http.post<never, QATestFixture>(`/projects/${pid}/qa/fixtures`, data),
  qaUpdateFixture: (pid: number, fid: number, data: Partial<QATestFixture>) =>
    http.put<never, QATestFixture>(`/projects/${pid}/qa/fixtures/${fid}`, data),
  qaDeleteFixture: (pid: number, fid: number) => http.delete(`/projects/${pid}/qa/fixtures/${fid}`),

  qaRunTests: (
    pid: number,
    data: { suite_id?: number; case_ids?: number[]; smoke_only?: boolean; requirement_id?: number; base_url?: string }
  ) => http.post<never, AsyncJobAck>(`/projects/${pid}/qa/run`, data),
  qaAIGenerateCases: (pid: number, data: { suite_id?: number; requirement_id?: number; extra_prompt?: string }) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/qa/ai-generate-cases`, data),
  qaListRuns: (pid: number) => http.get<never, { items: QATestRun[] }>(`/projects/${pid}/qa/runs`),
  qaGetRunDetail: (runId: number) => http.get<never, { run: QATestRun; items: QATestRunItem[] }>(`/qa/runs/${runId}`),
  qaFixWithAI: (runId: number) =>
    http.post<never, { requirement: RequirementItem; workflow_run?: { id: number }; workflow_error?: string }>(
      `/qa/runs/${runId}/fix-with-ai`
    ),
  qaCalibrateRunItem: (itemId: number) => http.post<never, AsyncJobAck>(`/qa/run-items/${itemId}/calibrate-with-ai`),

  // M7: Panorama PRD & Epic Planning
  planListDocs: (pid: number) => http.get<never, { items: ProjectDoc[] }>(`/projects/${pid}/docs`),
  planCreateDoc: (pid: number, data: Partial<ProjectDoc> & { change_note?: string }) =>
    http.post<never, ProjectDoc>(`/projects/${pid}/docs`, data),
  planUpdateDoc: (pid: number, docId: number, data: Partial<ProjectDoc> & { change_note?: string }) =>
    http.put<never, ProjectDoc>(`/projects/${pid}/docs/${docId}`, data),
  planDeleteDoc: (pid: number, docId: number) => http.delete(`/projects/${pid}/docs/${docId}`),
  planListDocRevisions: (pid: number, docId: number) =>
    http.get<never, { items: ProjectDocRevision[] }>(`/projects/${pid}/docs/${docId}/revisions`),
  planRestoreDocRevision: (pid: number, docId: number, revId: number) =>
    http.post<never, ProjectDoc>(`/projects/${pid}/docs/${docId}/revisions/${revId}/restore`),
  planInitTemplate: (pid: number) =>
    http.post<never, { docs: ProjectDoc[]; epics: ProjectEpic[] }>(`/projects/${pid}/docs/init-template`),
  planAIBootstrapPRD: (pid: number) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/docs/ai-bootstrap`),
  planSmartMergeFromChat: (pid: number, data: { chat_id?: number; content_md?: string; chat_title?: string }) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/docs/smart-merge`, data),
  planApplySmartMerge: (
    pid: number,
    data: { chat_title?: string; items: { doc_id: number; updated_content_md: string; change_note?: string }[] }
  ) =>
    http.post<never, { updated_count: number; docs: ProjectDoc[] }>(`/projects/${pid}/docs/apply-smart-merge`, data),
  planImportDoc: (pid: number, file: File, mode: 'merge' | 'overwrite' = 'merge') => {
    const fd = new FormData();
    fd.append('file', file);
    fd.append('mode', mode);
    return http.post<never, AsyncJobAck & { extracted_chars?: number }>(`/projects/${pid}/docs/import`, fd, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 60000,
    });
  },
  planSyncFromReq: (pid: number, docId: number, requirement_id: number) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/docs/${docId}/sync-from-req`, { requirement_id }),

  planListEpics: (pid: number) =>
    http.get<never, { items: ProjectEpic[]; unassigned_requirements: ProjectEpic['requirements'] }>(`/projects/${pid}/epics`),
  planCreateEpic: (pid: number, data: Partial<ProjectEpic>) =>
    http.post<never, ProjectEpic>(`/projects/${pid}/epics`, data),
  planUpdateEpic: (pid: number, epicId: number, data: Partial<ProjectEpic>) =>
    http.put<never, ProjectEpic>(`/projects/${pid}/epics/${epicId}`, data),
  planDeleteEpic: (pid: number, epicId: number) => http.delete(`/projects/${pid}/epics/${epicId}`),
  planAssignEpicReqs: (pid: number, epicId: number, requirement_ids: number[]) =>
    http.post<never, { updated: number; epic_id: number }>(`/projects/${pid}/epics/${epicId}/assign`, { requirement_ids }),
  planAIDecompose: (pid: number, data: { doc_id?: number; epic_id?: number; extra_prompt?: string }) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/epics/ai-decompose`, data),
  planGetEpicReleaseNote: (pid: number, epicId: number) =>
    http.get<never, {
      epic: ProjectEpic;
      version_tag: string;
      markdown: string;
      requirements: RequirementItem[];
      git_commits: { requirement_id: number; note: string; created_by_name: string; created_at: string }[];
      environments: ProjectEnvironment[];
      recent_deployments: DeploymentRecord[];
      stats: {
        total_reqs: number;
        completed_reqs: number;
        pending_reqs: number;
        total_points: number;
        total_days: number;
        total_cost_cny: number;
        qa_runs: number;
        qa_total: number;
        qa_passed: number;
        qa_failed: number;
        qa_pass_rate: number;
        screenshots?: string[];
      };
    }>(`/projects/${pid}/epics/${epicId}/release-note`),
  planAIPolishReleaseNote: (pid: number, epicId: number, data: { draft_md: string; audience?: string }) =>
    http.post<never, AsyncJobAck>(`/projects/${pid}/epics/${epicId}/release-note/ai-polish`, data),
  planPublishEpicRelease: (
    pid: number,
    epicId: number,
    data: {
      version_tag?: string;
      release_note_md: string;
      save_to_doc?: boolean;
      mark_epic_completed?: boolean;
      env_id?: number;
    }
  ) =>
    http.post<never, { epic: ProjectEpic; saved_doc?: ProjectDoc; deployment?: DeploymentRecord; deploy_error?: string }>(
      `/projects/${pid}/epics/${epicId}/release`,
      data
    ),
  projectCandidateOptions: () =>
    http.get<never, {
      users: { id: number; username: string; nickname: string }[];
      project_roles: { id: number; name: string; code: string }[];
      agents: {
        agent_id: string;
        name: string;
        hostname: string;
        os: string;
        online: boolean;
        is_shared?: boolean;
        public_host?: string;
      }[];
    }>('/projects/candidate-options'),
  initProjectLocalRepo: (data: {
    project_id?: number;
    local_workdir: string;
    default_branch?: string;
    project_name?: string;
    git_url?: string;
    preferred_agent_id?: string;
  }) =>
    http.post<never, {
      repo_dir: string;
      branch: string;
      head_commit: string;
      created_dir: boolean;
      initialized_git: boolean;
      created_initial_commit: boolean;
      agent_id: string;
      message: string;
    }>(data.project_id ? `/projects/${data.project_id}/init-local-repo` : '/projects/init-local-repo', data),
  myTodos: (silent = true) =>
    http.get<never, {
      total: number;
      counts: { pending_review: number; dev_or_rework: number; pending_test: number; qa_failures: number };
      items: {
        pending_review: TodoItem[];
        dev_or_rework: TodoItem[];
        pending_test: TodoItem[];
        qa_failures: TodoItem[];
      };
    }>('/me/todos', silent ? ({ silent: true } as any) : undefined),

  // Generic Background Async Jobs
  listJobs: (
    params?: { project_id?: number; kind?: string; status?: string; limit?: number; include_result?: number },
    silent = true
  ) =>
    http.get<never, { items: AsyncJob[]; running_count: number }>('/jobs', {
      params,
      ...(silent ? ({ silent: true } as any) : {}),
    }),
  getJob: <T = any>(jobId: number, silent = true) =>
    http.get<never, AsyncJob<T>>(`/jobs/${jobId}`, silent ? ({ silent: true } as any) : undefined),
  deleteJob: (jobId: number) => http.delete(`/jobs/${jobId}`),
  planBatchCommit: (
    pid: number,
    data: {
      epic_id?: number;
      create_epic?: boolean;
      epic_title?: string;
      epic_version_tag?: string;
      epic_goal_md?: string;
      epic_priority?: string;
      doc_id?: number;
      submit_immediately?: boolean;
      start_dev_immediately?: boolean;
      items: DecomposedReqItem[];
    }
  ) =>
    http.post<
      never,
      {
        epic_id: number;
        count: number;
        prereq_links: number;
        started_workflows?: number;
        workflow_warnings?: string[];
        requirements: RequirementItem[];
      }
    >(`/projects/${pid}/epics/batch-commit`, data),
  deleteProject: (id: number, force = false) =>
    http.delete<never, { ok: boolean; deleted_id?: number; deleted_requirements?: number }>(`/projects/${id}`, {
      params: force ? { force: 1 } : undefined,
    }),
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
  startDev: (id: number, developer_id?: number, note?: string, force?: boolean) =>
    http.post(`/requirements/${id}/start-dev`, { developer_id, note, force }),
  rejectDev: (id: number, reason: string) => http.post(`/requirements/${id}/reject`, { reason }),
  devBack: (id: number, reason: string) => http.post(`/requirements/${id}/dev-back`, { reason }),
  updateProgress: (id: number, progress: number, note?: string, attachment_ids?: number[]) =>
    http.post(`/requirements/${id}/progress`, { progress, note, attachment_ids }),
  releaseReq: (id: number, note?: string) => http.post(`/requirements/${id}/release`, { note }),
  testConfirm: (
    id: number,
    note?: string,
    opts?: {
      auto_commit?: boolean;
      commit_message?: string;
      auto_push?: boolean;
      merge_to_default?: boolean;
      sync_prd?: boolean;
      promote_qa_cases?: boolean;
      add_to_smoke?: boolean;
      gen_qa_cases?: boolean;
    }
  ) => http.post(`/requirements/${id}/test-confirm`, { note, ...opts }),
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
  createUser: (data: {
    username: string;
    nickname: string;
    password: string;
    role_id: number;
    remark?: string;
    project_ids?: number[];
    project_role_id?: number;
    project_bindings?: { project_id: number; project_role_id: number }[];
  }) => http.post('/users', data),
  setUserProjects: (id: number, bindings: { project_id: number; project_role_id: number }[]) =>
    http.put<never, { projects: UserProjectBinding[]; project_count: number }>(`/users/${id}/projects`, { bindings }),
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
  getBrandSettings: () => http.get<never, BrandConfig>('/system-settings/brand'),
  saveBrandSettings: (data: Partial<BrandConfig>) =>
    http.put<never, BrandConfig>('/admin/system-settings/brand', data),
  getOAuthSettings: () =>
    http.get<never, {
      feishu: { enabled: boolean; app_id: string; secret_set: boolean; secret_mask: string; redirect_uri: string };
      dingtalk: { enabled: boolean; app_id: string; secret_set: boolean; secret_mask: string; redirect_uri: string };
    }>('/admin/system-settings/oauth'),
  saveOAuthSettings: (data: Record<string, unknown>) => http.put('/admin/system-settings/oauth', data),
};
