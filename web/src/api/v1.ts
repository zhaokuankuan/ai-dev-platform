import { http, getStoredToken } from './client';

// ==================== M2: Model Access & SmartChat ====================

export interface ChannelWindowStats {
  channel_id: number;
  total_10m: number;
  err_10m: number;
  rate_429_10m: number;
  error_rate: number;
}

export interface ModelChannel {
  id: number;
  name: string;
  provider: string; // openai | anthropic | builtin_mock
  base_url: string;
  api_key_mask?: string;
  models: string[];
  proxy_url?: string;
  enabled: boolean;
  is_default: boolean;
  balance_cny: number;
  balance_alert_cny: number;
  fallback_channel_ids?: number[];
  fallback_model_map?: Record<string, string>;
  cooldown_until?: string;
  recent_error_count?: number;
  last_error_msg?: string;
  in_cooldown?: boolean;
  stats?: ChannelWindowStats;
  remark: string;
  created_at: string;
}

export interface BudgetPolicyItem {
  id: number;
  name: string;
  scope_type: 'requirement' | 'project_daily' | 'user_monthly' | 'global_daily';
  scope_id: number;
  max_tokens: number;
  max_cost_cny: number;
  warn_percent: number;
  hard_block: boolean;
  enabled: boolean;
  last_triggered_at?: string;
  created_at: string;
}

export interface SkillItem {
  id: number;
  name: string;
  description: string;
  category?: string;
  tech_stacks?: string[];
  trigger_hint?: string;
  load_mode?: 'on_demand' | 'always' | string;
  usage_count?: number;
  enabled: boolean;
  scope_all: boolean;
  targets: string[];
  latest_md: string;
  project_count?: number;
  current_version?: number;
}

export interface ProjectSkillView {
  skill_id: number;
  skill: SkillItem;
  bound: boolean;
  enabled: boolean;
  load_mode_override: string;
  effective_mode: string;
  pinned_version_id: number;
  custom_note: string;
  recommended: boolean;
  latest_md: string;
}

export interface GitCredentialItem {
  id: number;
  name: string;
  auth_type: 'pat_https' | 'ssh_key' | string;
  host_pattern: string;
  username: string;
  secret_mask: string;
  remark: string;
  created_at: string;
}

export interface CodeReviewItem {
  id: number;
  project_id: number;
  requirement_id: number;
  source_branch: string;
  target_branch: string;
  diff_summary: string;
  diff_preview: string;
  changed_files: string[];
  status: 'pending' | 'approved' | 'changes_requested' | 'merged' | string;
  reviewer_name: string;
  review_comment: string;
  pre_merge_check_output: string;
  created_by_name: string;
  reviewed_at?: string;
  created_at: string;
}

export interface EfficiencyAnalytics {
  days: number;
  total_completed: number;
  median_lead_time_hours: number;
  avg_lead_time_hours: number;
  first_pass_rate_pct: number;
  rework_rate_pct: number;
  attention_rate_pct: number;
  total_runs: number;
  attention_runs: number;
  model_roi: {
    model_name: string;
    req_count: number;
    completed_count: number;
    first_pass_pct: number;
    avg_cost_cny: number;
    total_cost_cny: number;
    total_tokens: number;
  }[];
}

export interface MaintenanceStatus {
  db_driver: string;
  db_size_bytes: number;
  term_log_count: number;
  metric_count: number;
  term_session_count: number;
  term_log_retention_days: number;
  metric_retention_days: number;
  backup_keep_days: number;
  last_run?: {
    at: string;
    deleted_logs: number;
    deleted_metrics: number;
    backup_file: string;
  };
  backups: { name: string; size_bytes: number; mod_time: string }[];
}

export interface ModelPrice {
  id: number;
  model_name: string;
  input_per_m: number;
  output_per_m: number;
  cache_read_per_m: number;
  cache_write_5m_per_m: number;
  cache_write_1h_per_m: number;
  currency: string;
  usd_to_cny: number;
  source: string;
}

export interface ToolModeDef {
  key: string;
  name: string;
  kind: string;
  desc: string;
  project_rule: string;
}

export interface SmartChatItem {
  id: number;
  title: string;
  creator_id: number;
  mode: string; // api | cli
  state: string; // idle | answering | querying | ended
  tool_mode: string;
  channel_id: number;
  model_name: string;
  effort: string;
  context_percent: number;
  archived: boolean;
  agent_id: string;
  session_name: string;
  total_tokens: number;
  total_cost_cny: number;
  project_ids?: number[];
  last_message_at: string;
  created_at: string;
}

export interface SmartChatMessage {
  id: number;
  chat_id: number;
  seq: number;
  role: number; // 1 user, 2 ai, 3 system, 4 query_result
  via: string;
  author_id: number;
  author_name: string;
  content_md: string;
  steps_json?: string;
  tool_mode?: string;
  tokens_used: number;
  cost_cny: number;
  created_at: string;
}

export interface SmartChatDraft {
  id: number;
  chat_id: number;
  no: number;
  status: number; // 1 pending, 2 entered, 3 abandoned
  project_id: number;
  title: string;
  category: number;
  exec_mode: number;
  body_md: string;
  billing_points: number;
  estimated_days: number;
  prereq_ids: number[];
  locked_fields: string[];
  entered_req_id: number;
  rev: number;
}

export interface SmartChatReqEdit {
  id: number;
  chat_id: number;
  no: number;
  requirement_id: number;
  kind: string;
  summary: string;
  payload_json: string;
  status: number; // 1 pending, 2 applied, 3 abandoned
  created_at: string;
}

export interface SmartChatShare {
  id: number;
  chat_id: number;
  token: string;
  mode: string; // invite | copy
  permanent: boolean;
  expires_at?: string;
  enabled: boolean;
  created_at: string;
}

export interface SmartChatMember {
  id: number;
  chat_id: number;
  user_id: number;
  username?: string;
  nickname?: string;
  perms: string[];
  joined_at: string;
}

// ==================== M3: Term, Workflows & MCP ====================

export interface EnrollmentCode {
  id: number;
  code: string;
  remark: string;
  max_bind: number;
  bound_count: number;
  created_by?: number;
  creator_username?: string;
  creator_nickname?: string;
  expires_at?: string;
  last_used_at?: string;
  created_at: string;
}

export interface AgentDownloadItem {
  target: string;
  os: string;
  arch: string;
  label: string;
  file_name: string;
  available: boolean;
  size_bytes: number;
  updated_at?: string;
  download_url: string;
}

export interface AgentNode {
  id: number;
  agent_id: string;
  name: string;
  owner_id?: number;
  owner_username?: string;
  owner_nickname?: string;
  is_mine?: boolean;
  hostname: string;
  os: string;
  arch: string;
  agent_version: string;
  remote_ip: string;
  group_name: string;
  online: boolean;
  enabled: boolean;
  remote_only: boolean;
  is_shared?: boolean;
  public_host?: string;
  max_concurrency: number;
  min_free_mem_gb: number;
  quota_threshold_pct: number;
  api_access_enabled: boolean;
  cpu_percent: number;
  mem_percent: number;
  mem_free_gb: number;
  disk_percent: number;
  pty_count: number;
  last_seen_at?: string;
}

export interface TermSession {
  id: number;
  agent_id: string;
  name: string;
  project_id: number;
  requirement_id: number;
  group_id: number;
  workdir: string;
  status: string;
  cli_state: string;
  cli_state_since?: string;
  note: string;
  init_script: string;
  display_name?: string;
  project_name?: string;
  requirement_title?: string;
  workflow_name?: string;
  active_run_id?: number;
  updated_at: string;
}

export interface PresetItem {
  id: number;
  project_id?: number;
  kind: string; // script | snippet
  group_name: string;
  name: string;
  trigger_word: string;
  content: string;
  version: number;
}

export interface TimedInputItem {
  id: number;
  agent_id: string;
  session_name: string;
  content: string;
  send_enter: boolean;
  execute_at: string;
  status: string;
}

export interface WorkflowItem {
  id: number;
  name: string;
  kind: string;
  description: string;
  trigger_status: number;
  repeat_trigger: boolean;
  batch_size: number;
  launch_cmd: string;
  ready_pattern: string;
  prompt_template: string;
  cli_tool?: string;
  channel_id?: number;
  model_name: string;
  effort: string;
  destroy_on_done: boolean;
  require_plan_approval?: boolean;
  enabled: boolean;
  is_default: boolean;
  version: number;
}

export interface WorkflowRevision {
  id: number;
  workflow_id: number;
  version: number;
  prompt_template: string;
  changed_by_name: string;
  note: string;
  created_at: string;
}

export interface WorkflowRunItem {
  id: number;
  workflow_id: number;
  requirement_id: number;
  project_id: number;
  agent_id: string;
  session_name: string;
  status: number;
  lane_no: number;
  segment_no: number;
  block_kind: number;
  block_reason: string;
  started_at?: string;
  ended_at?: string;
  workflow_name?: string;
  project_name?: string;
  requirement_title?: string;
  created_at: string;
}

export interface TakeoverItem {
  id: number;
  requirement_id: number;
  kind: string;
  owner_name: string;
  reason: string;
  agent_id: string;
  session_name: string;
  active: boolean;
  escalated: boolean;
  escalate_note: string;
  released_mode: string;
  started_at: string;
  ended_at?: string;
}

export interface BypassAuthReq {
  id: number;
  requirement_id: number;
  project_id: number;
  session_name: string;
  items_json: string;
  status: string;
  approved_keys_json: string;
  decision_note: string;
  created_at: string;
}

export interface MCPKeyItem {
  id: number;
  name: string;
  key_prefix: string;
  key_type: string;
  writable: boolean;
  enabled: boolean;
  rate_limit_rpm: number;
  scope_type: string;
  project_ids: number[];
  expires_at?: string;
  last_used_at?: string;
  created_at: string;
}

export interface MCPToolMeta {
  name: string;
  category: string;
  description: string;
  write_op: boolean;
  inputSchema: Record<string, unknown>;
}

// ==================== M4: Complex, Governance, IM & Metering ====================

export interface ComplexConfig {
  requirement_id: number;
  context_limit_pct: number;
  max_parallel_lanes: number;
  max_subagents: number;
  max_segments: number;
  branch_strategy: number;
  close_session_on_done: boolean;
  phase_status: string;
}

export interface ComplexModuleView {
  id: number;
  name: string;
  description: string;
  progress: number;
  billing_points: number;
  estimated_days: number;
  depends_on: number[];
  downstream_ready: boolean;
  lane_no: number;
  worktree_path?: string;
  blocked_by?: number[];
  runnable: boolean;
}

export interface ComplexHandoff {
  id: number;
  lane_no: number;
  segment_no: number;
  reason: string;
  summary: string;
  next_step: string;
  branch_name: string;
  commit_sha: string;
  context_pct: number;
  created_by_name: string;
  created_at: string;
}

export interface IMChannelItem {
  id: number;
  name: string;
  platform: string;
  mode: string;
  webhook_url: string;
  keyword: string;
  app_id: string;
  enabled: boolean;
  project_ids: number[];
  events: string[];
  default_chat_project_id: number;
  last_status: string;
  last_error: string;
  last_active_at?: string;
}

export interface PlanQuotaItem {
  id: number;
  agent_id: string;
  account_email: string;
  plan_tier: string;
  window_5h_pct: number;
  window_7d_pct: number;
  extra_usage_enabled: boolean;
  login_expired: boolean;
  updated_at: string;
}

export interface GanttItem {
  id: number;
  project_id: number;
  project_name: string;
  title: string;
  status: number;
  progress: number;
  developer_name: string;
  back_count: number;
  is_rework_waiting: boolean;
  estimated_days: number;
  start_at: string;
  end_at: string;
}

// ==================== V1 Extended API Client ====================

export const v1Api = {
  // M1 Polish
  dashboardGantt: (project_id?: number) =>
    http.get<never, { items: GanttItem[]; range_start: string; range_end: string }>('/dashboard/gantt', {
      params: project_id ? { project_id } : undefined,
    }),
  exportRequirementsCSVUrl: (params?: { project_id?: number; status?: string; keyword?: string }) => {
    const q = new URLSearchParams();
    if (params?.project_id) q.set('project_id', String(params.project_id));
    if (params?.status) q.set('statuses', params.status);
    if (params?.keyword) q.set('keyword', params.keyword);
    const tok = getStoredToken();
    if (tok) q.set('token', tok);
    return `/api/v1/requirements/export?${q.toString()}`;
  },

  // M2: Models & Prices
  listModelChannels: () => http.get<never, ModelChannel[]>('/model-channels'),
  createModelChannel: (data: Record<string, unknown>) => http.post<never, ModelChannel>('/model-channels', data),
  updateModelChannel: (id: number, data: Record<string, unknown>) => http.put<never, ModelChannel>(`/model-channels/${id}`, data),
  deleteModelChannel: (id: number) => http.delete(`/model-channels/${id}`),
  testModelChannel: (data: Record<string, unknown>) =>
    http.post<never, { ok: boolean; latency_ms: number; reply?: string; error?: string }>('/model-channels/test', data),
  listModelPrices: () => http.get<never, ModelPrice[]>('/model-prices'),
  upsertModelPrice: (data: Partial<ModelPrice>) => http.post<never, ModelPrice>('/model-prices', data),
  recalculateModelPrices: () => http.post<never, { updated_count: number }>('/model-prices/recalculate'),
  deleteModelPrice: (id: number) => http.delete(`/model-prices/${id}`),

  // M2: SmartChat
  listToolModes: () => http.get<never, ToolModeDef[]>('/smart-chats/tool-modes'),
  listSmartChats: (params?: { scope?: string; keyword?: string }) =>
    http.get<never, { items: SmartChatItem[]; total: number }>('/smart-chats', { params }),
  createSmartChat: (data: {
    title?: string;
    project_ids?: number[];
    mode?: string;
    tool_mode?: string;
    channel_id?: number;
    model_name?: string;
    effort?: string;
    agent_id?: string;
  }) => http.post<never, SmartChatItem>('/smart-chats', data),
  getSmartChat: (id: number) =>
    http.get<never, {
      chat: SmartChatItem;
      project_ids: number[];
      messages: SmartChatMessage[];
      drafts: SmartChatDraft[];
      req_edits: SmartChatReqEdit[];
      members: SmartChatMember[];
      is_owner: boolean;
      my_perms: string[];
    }>(`/smart-chats/${id}`),
  deleteSmartChat: (id: number) =>
    http.delete<never, { deleted: boolean; id: number }>(`/smart-chats/${id}`),
  sendSmartChatMessage: (id: number, content: string, tool_mode?: string) =>
    http.post<never, SmartChatMessage & { vaulted_env_keys?: string[] }>(`/smart-chats/${id}/messages`, { content, tool_mode }),
  previewSmartChat: (id: number) =>
    http.get<never, { chat: SmartChatItem; messages: SmartChatMessage[]; drafts: SmartChatDraft[] }>(`/smart-chats/${id}/preview`),
  stopSmartChat: (id: number) => http.post(`/smart-chats/${id}/stop`),
  retrySmartChat: (id: number) => http.post(`/smart-chats/${id}/retry`),
  updateSmartChatTitle: (id: number, title: string) => http.put(`/smart-chats/${id}/title`, { title }),
  updateSmartChatModel: (id: number, data: { channel_id?: number; model_name?: string; effort?: string; mode?: string; agent_id?: string; tool_mode?: string }) =>
    http.put(`/smart-chats/${id}/model`, data),
  toggleSmartChatArchive: (id: number, archived: boolean) => http.put(`/smart-chats/${id}/archive`, { archived }),
  copySmartChat: (id: number, opts?: { up_to_message_id?: number; up_to_seq?: number }) =>
    http.post<never, SmartChatItem>(`/smart-chats/${id}/copy`, opts || {}),
  endSmartChatToolMode: (id: number) => http.post(`/smart-chats/${id}/tool-mode/end`),
  createDraft: (chatId: number, data: Partial<SmartChatDraft>) => http.post<never, SmartChatDraft>(`/smart-chats/${chatId}/drafts`, data),
  extractDrafts: (chatId: number) => http.post<never, { triggered: boolean }>(`/smart-chats/${chatId}/extract-drafts`),
  updateDraft: (chatId: number, no: number, data: Partial<SmartChatDraft>) =>
    http.put<never, SmartChatDraft>(`/smart-chats/${chatId}/drafts/${no}`, data),
  abandonDraft: (chatId: number, no: number) => http.post(`/smart-chats/${chatId}/drafts/${no}/abandon`),
  restoreDraft: (chatId: number, no: number) => http.post(`/smart-chats/${chatId}/drafts/${no}/restore`),
  checkDraftDuplicates: (chatId: number, no: number) =>
    http.get<never, { duplicates: { id: number; title: string; status: number; similarity: number }[] }>(
      `/smart-chats/${chatId}/drafts/${no}/duplicates`
    ),
  enterDraft: (chatId: number, no: number, project_id?: number, opts?: { save_as_draft?: boolean; start_dev?: boolean }) =>
    http.post<never, { requirement_id: number; workflow_warning?: string }>(`/smart-chats/${chatId}/drafts/${no}/enter`, {
      project_id,
      ...opts,
    }),
  createReqEdit: (chatId: number, data: { requirement_id: number; kind: string; summary: string; content_md?: string; prereq_ids?: number[]; payload_json?: string }) =>
    http.post<never, SmartChatReqEdit>(`/smart-chats/${chatId}/req-edits`, data),
  applyReqEdit: (chatId: number, no: number) => http.post(`/smart-chats/${chatId}/req-edits/${no}/apply`),
  abandonReqEdit: (chatId: number, no: number) => http.post(`/smart-chats/${chatId}/req-edits/${no}/abandon`),
  listShares: (chatId: number) => http.get<never, SmartChatShare[]>(`/smart-chats/${chatId}/shares`),
  createShare: (chatId: number, data: { mode: string; permanent?: boolean; expire_hours?: number }) =>
    http.post<never, SmartChatShare>(`/smart-chats/${chatId}/shares`, data),
  revokeShare: (chatId: number, sid: number) => http.delete(`/smart-chats/${chatId}/shares/${sid}`),
  inspectShare: (token: string) =>
    http.get<never, { share: SmartChatShare; chat_title: string; creator_name: string; message_count: number }>(
      `/smart-chat-shares/${token}`
    ),
  joinShare: (token: string) => http.post<never, { chat_id: number }>(`/smart-chat-shares/${token}/join`),
  copyFromShare: (token: string) => http.post<never, { chat_id: number }>(`/smart-chat-shares/${token}/copy`),

  // M3: Term & Nodes
  listAccessCodes: () => http.get<never, { items: EnrollmentCode[]; server_url: string }>('/term/access-codes'),
  listAgentDownloads: () => http.get<never, { items: AgentDownloadItem[] }>('/term/agent-downloads'),
  agentDownloadUrl: (target: string) => `/api/v1/term/agent-downloads/${encodeURIComponent(target)}`,
  createAccessCode: (data: { remark?: string; max_bind?: number; expire_days?: number }) =>
    http.post<never, EnrollmentCode>('/term/access-codes', data),
  deleteAccessCode: (id: number) => http.delete(`/term/access-codes/${id}`),
  listAgents: (owner_id?: number, include_shared?: boolean) =>
    http.get<never, { items: AgentNode[] }>('/term/agents', {
      params: {
        ...(owner_id ? { owner_id } : {}),
        ...(include_shared ? { include_shared: 1 } : {}),
      },
    }),
  updateAgent: (agentId: string, data: Partial<AgentNode>) => http.put<never, AgentNode>(`/term/agents/${agentId}`, data),
  deleteAgent: (agentId: string) => http.delete(`/term/agents/${agentId}`),
  listSessions: (agent_id?: string) => http.get<never, { items: TermSession[] }>('/term/sessions', { params: agent_id ? { agent_id } : undefined }),
  createSession: (data: { agent_id: string; project_id?: number; name?: string; workdir?: string; init_script?: string; note?: string }) =>
    http.post<never, TermSession>('/term/sessions', data),
  readSessionScreen: (agentId: string, name: string, lines = 120) =>
    http.get<never, { screen: string }>(
      `/term/sessions/${encodeURIComponent(agentId)}/${encodeURIComponent(name)}/screen`,
      { params: { lines }, silent: true } as any
    ),
  restartSession: (agentId: string, name: string) => http.post(`/term/sessions/${agentId}/${name}/restart`),
  clearSession: (agentId: string, name: string) => http.post(`/term/sessions/${agentId}/${name}/clear`),
  closeSession: (agentId: string, name: string) => http.delete(`/term/sessions/${agentId}/${name}`),
  sendSessionInput: (agentId: string, name: string, text: string, send_enter = true) =>
    http.post(`/term/sessions/${agentId}/${name}/input`, { text, send_enter }),
  termPipeline: () => http.get<never, { items: TermSession[] }>('/term/pipeline'),
  listPresets: (params?: { kind?: string; project_id?: number } | string) => {
    const query =
      typeof params === 'string'
        ? { kind: params }
        : params
          ? Object.fromEntries(Object.entries(params).filter(([, v]) => v !== undefined && v !== ''))
          : undefined;
    return http.get<never, { items: PresetItem[] }>('/term/presets', { params: query });
  },
  createPreset: (data: Partial<PresetItem>) => http.post<never, PresetItem>('/term/presets', data),
  deletePreset: (id: number) => http.delete(`/term/presets/${id}`),
  sendPreset: (id: number, agent_id: string, session_name: string, send_enter = true) =>
    http.post(`/term/presets/${id}/send`, { agent_id, session_name, send_enter }),
  listTimedInputs: () => http.get<never, { items: TimedInputItem[] }>('/term/timed-inputs'),
  createTimedInput: (data: { agent_id: string; session_name: string; content: string; send_enter?: boolean; delay_seconds: number }) =>
    http.post<never, TimedInputItem>('/term/timed-inputs', data),
  cancelTimedInput: (id: number) => http.delete(`/term/timed-inputs/${id}`),
  fsList: (agentId: string, path = '.') =>
    http.get<never, { path: string; parent: string; items: { name: string; path: string; is_dir: boolean; size: number; mod_time: string }[] }>(
      `/term/agents/${agentId}/fs/list`,
      { params: { path } }
    ),
  fsRead: (agentId: string, path: string) =>
    http.get<never, { path: string; size: number; content: string }>(`/term/agents/${agentId}/fs/read`, { params: { path } }),
  fsWrite: (agentId: string, path: string, content: string) =>
    http.post(`/term/agents/${agentId}/fs/write`, { path, content }),

  // M3: Workflows, Takeover & Bypass Auth
  listWorkflows: () =>
    http.get<never, { items: WorkflowItem[]; allowed_vars: string[]; cli_presets?: Record<string, string> }>('/workflows'),
  createWorkflow: (data: Partial<WorkflowItem>) => http.post<never, WorkflowItem>('/workflows', data),
  updateWorkflow: (id: number, data: Partial<WorkflowItem> & { note?: string }) => http.put<never, WorkflowItem>(`/workflows/${id}`, data),
  deleteWorkflow: (id: number) => http.delete(`/workflows/${id}`),
  listWorkflowRevisions: (id: number) => http.get<never, { items: WorkflowRevision[] }>(`/workflows/${id}/revisions`),
  restoreWorkflowRevision: (id: number, revId: number) => http.post(`/workflows/${id}/revisions/${revId}/restore`),
  getDevControl: () => http.get<never, { mode: string; reason: string; updated_by_name: string; updated_at: string }>('/workflow/dev-control'),
  setDevControl: (mode: string, reason: string) => http.put('/workflow/dev-control', { mode, reason }),
  listWorkflowRuns: () => http.get<never, { items: WorkflowRunItem[] }>('/workflow-runs'),
  listReqWorkflowRuns: (reqId: number) => http.get<never, { items: WorkflowRunItem[] }>(`/requirements/${reqId}/workflow-runs`),
  startReqWorkflow: (reqId: number, data?: { workflow_id?: number; agent_id?: string; lane_no?: number }) =>
    http.post<never, { run: WorkflowRunItem; rendered_prompt: string }>(`/requirements/${reqId}/workflow-start`, data || {}, { timeout: 120000 }),
  resetWorkflowRun: (id: number) => http.post(`/workflow-runs/${id}/reset`, {}, { timeout: 60000 }),
  forceStartWorkflowRun: (id: number) =>
    http.post<never, { run: WorkflowRunItem; rendered_prompt: string }>(`/workflow-runs/${id}/force-start`, {}, { timeout: 120000 }),
  completeWorkflowRun: (id: number) => http.post(`/workflow-runs/${id}/complete`, {}, { timeout: 60000 }),
  listTakeovers: (reqId: number) => http.get<never, { items: TakeoverItem[] }>(`/requirements/${reqId}/takeovers`),
  startTakeover: (reqId: number, data: { kind: 'human' | 'bypass'; reason: string; agent_id?: string }) =>
    http.post<never, { takeover: TakeoverItem; bypass_mcp_key?: string }>(`/requirements/${reqId}/takeover`, data, { timeout: 60000 }),
  releaseTakeover: (reqId: number, mode: 'resume' | 'restart' | 'keep_paused') =>
    http.post(`/requirements/${reqId}/takeover/release`, { mode }),
  listBypassRequests: () => http.get<never, { items: BypassAuthReq[] }>('/bypass-auth-requests'),
  createBypassRequest: (data: { requirement_id: number; session_name?: string; items: { key: string; label: string; reason: string }[] }) =>
    http.post<never, BypassAuthReq>('/bypass-auth-requests', data),
  decideBypassRequest: (id: number, decision: string, approved_keys: string[], note: string) =>
    http.post<never, { request?: BypassAuthReq; resumed_run_id?: number }>(`/bypass-auth-requests/${id}/decide`, { decision, approved_keys, note }),

  // M3: MCP
  listMCPKeys: () => http.get<never, { items: MCPKeyItem[] }>('/my/mcp-keys'),
  createMCPKey: (data: { name: string; key_type: string; writable: boolean; rate_limit_rpm: number; project_ids?: number[] }) =>
    http.post<never, { key: MCPKeyItem; plaintext: string }>('/my/mcp-keys', data),
  updateMCPKey: (id: number, data: Partial<MCPKeyItem>) => http.put(`/my/mcp-keys/${id}`, data),
  deleteMCPKey: (id: number) => http.delete(`/my/mcp-keys/${id}`),
  revealMCPKey: (id: number) => http.post<never, { id: number; plaintext: string }>(`/my/mcp-keys/${id}/reveal`),
  listMCPTools: () => http.get<never, { protocol_version: string; tools: MCPToolMeta[] }>('/mcp/tools'),
  fetchMCPManualMarkdown: async () => {
    const res = await fetch('/api/v1/mcp/manual/view');
    return res.text();
  },

  // M4: Complex Parallel
  getComplexProgress: (reqId: number) =>
    http.get<never, {
      config: ComplexConfig;
      modules: ComplexModuleView[];
      handoffs: (ComplexHandoff & { completed?: string[]; todo?: string[] })[];
      runs?: (WorkflowRunItem & { context_pct?: number; is_closing_lane?: boolean })[];
      bypass_requests?: BypassAuthReq[];
    }>(`/requirements/${reqId}/complex-progress`),
  updateComplexConfig: (reqId: number, data: Partial<ComplexConfig>) => http.put(`/requirements/${reqId}/complex-config`, data),
  submitComplexPlan: (
    reqId: number,
    modules: { name: string; description?: string; depends_on_idx?: number[]; lane_no?: number; billing_points?: number; estimated_days?: number }[],
    agent_id?: string
  ) => http.post(`/requirements/${reqId}/complex-plan`, { modules, agent_id }),
  markComplexModuleAvailable: (reqId: number, module_id: number, downstream_ready: boolean, progress?: number) =>
    http.post(`/requirements/${reqId}/complex-module-available`, { module_id, downstream_ready, progress }),
  submitComplexHandoff: (reqId: number, data: Partial<ComplexHandoff>) => http.post(`/requirements/${reqId}/complex-handoff`, data),
  startComplexClosing: (reqId: number) => http.post(`/requirements/${reqId}/complex-start-closing`),

  // M4: Governance (Rules / Skills / Env)
  rulesOverview: () =>
    http.get<never, {
      current: { id: number; version_no: number; fingerprint: string; content: string; note: string; created_by_name: string; created_at: string };
      nodes: { agent_id: string; name: string; online: boolean; joined: boolean; sync_status: string; common_fp: string; local_content: string; loaded_verified: boolean }[];
    }>('/global-rules/overview'),
  publishRuleCenter: (content: string, note: string) => http.post('/global-rules/center', { content, note }),
  listRuleVersions: () => http.get<never, { items: { id: number; version_no: number; fingerprint: string; note: string; created_by_name: string; is_current: boolean; created_at: string; content: string }[] }>('/global-rules/versions'),
  adoptRuleVersion: (version_id: number) => http.post('/global-rules/adopt', { version_id }),
  rulesMatrix: () => http.get<never, { current_version: number; rows: { line: string; in_center: boolean; present_on: string[] }[] }>('/global-rules/matrix'),
  setNodeRuleJoin: (agentId: string, joined: boolean) => http.post(`/global-rules/nodes/${agentId}/join`, { joined }),
  promoteRuleLines: (lines: string[]) => http.post('/global-rules/promote', { lines }),
  scanRules: () => http.post<never, { pushed_nodes: number }>('/global-rules/scan'),
  listSkills: () =>
    http.get<never, { items: SkillItem[] }>('/skills'),
  listSkillCatalog: (category?: string) =>
    http.get<never, { items: SkillItem[] }>('/skills/catalog', { params: category ? { category } : undefined }),
  createSkill: (data: {
    name: string;
    description: string;
    category?: string;
    tech_stacks?: string[];
    trigger_hint?: string;
    load_mode?: string;
    skill_md: string;
    scope_all: boolean;
    targets: string[];
  }) => http.post('/skills', data),
  updateSkill: (id: number, data: Record<string, unknown>) => http.put(`/skills/${id}`, data),
  importSkillMarkdown: (data: { name?: string; raw_markdown: string }) =>
    http.post<never, { skill: SkillItem; updated: boolean }>('/skills/import', data),
  toggleSkill: (id: number) => http.post(`/skills/${id}/toggle`),
  deploySkill: (id: number) => http.post<never, { pushed_nodes: number }>(`/skills/${id}/deploy`),
  deleteSkill: (id: number) => http.delete(`/skills/${id}`),
  listProjectSkills: (projectId: number) =>
    http.get<never, { project_id: number; project_tech_stack: string; items: ProjectSkillView[] }>(`/projects/${projectId}/skills`),
  saveProjectSkills: (
    projectId: number,
    items: { skill_id: number; enabled: boolean; load_mode_override: string; pinned_version_id: number; custom_note: string }[]
  ) => http.put<never, { project_id: number; enabled_count: number }>(`/projects/${projectId}/skills`, { items }),

  // Batch 2: Private Git Credentials & Code Review Gate
  listGitCredentials: () => http.get<never, { items: GitCredentialItem[] }>('/git-credentials'),
  createGitCredential: (data: { name: string; auth_type: string; host_pattern: string; username: string; secret: string; remark?: string }) =>
    http.post<never, GitCredentialItem>('/git-credentials', data),
  updateGitCredential: (id: number, data: Record<string, unknown>) => http.put<never, GitCredentialItem>(`/git-credentials/${id}`, data),
  deleteGitCredential: (id: number) => http.delete(`/git-credentials/${id}`),
  listCodeReviews: (reqId: number) => http.get<never, { items: CodeReviewItem[] }>(`/requirements/${reqId}/code-reviews`),
  createCodeReview: (reqId: number) => http.post<never, CodeReviewItem>(`/requirements/${reqId}/code-reviews`, {}, { timeout: 60000 }),
  approveCodeReview: (reviewId: number, comment?: string, push?: boolean) =>
    http.post<never, { review: CodeReviewItem; merge_result?: Record<string, unknown> }>(
      `/code-reviews/${reviewId}/approve`,
      { comment: comment || '', push: Boolean(push) },
      { timeout: 120000 }
    ),
  requestChangesCodeReview: (reviewId: number, comment: string, triggerAI?: boolean) =>
    http.post<never, { review: CodeReviewItem; triggered_run_id?: number }>(
      `/code-reviews/${reviewId}/request-changes`,
      { comment, trigger_ai: Boolean(triggerAI) },
      { timeout: 90000 }
    ),

  // Batch 3: Plan Approval, Repo Memory Sync & Engineering Efficiency (DORA)
  approveReqPlan: (reqId: number, comment?: string, autoStart?: boolean) =>
    http.post<never, { requirement_id: number; plan_status: string; triggered_run_id?: number }>(
      `/requirements/${reqId}/plan/approve`,
      { comment: comment || '', auto_start: autoStart !== false },
      { timeout: 120000 }
    ),
  rejectReqPlan: (reqId: number, comment: string, autoReplan?: boolean) =>
    http.post<never, { requirement_id: number; plan_status: string; triggered_run_id?: number }>(
      `/requirements/${reqId}/plan/reject`,
      { comment, auto_replan: Boolean(autoReplan) },
      { timeout: 120000 }
    ),
  syncProjectMemory: (projectId: number) =>
    http.post<never, { doc_id: number; title: string; version: number; length: number }>(
      `/projects/${projectId}/memory/sync`,
      {},
      { timeout: 60000 }
    ),
  getEfficiencyAnalytics: (days = 30, projectId?: number) =>
    http.get<never, EfficiencyAnalytics>('/dashboard/efficiency', { params: { days, ...(projectId ? { project_id: projectId } : {}) } }),
  envOverview: () => http.get<never, { var_count: number; nodes: { agent_id: string; sync_status: string; drifted_vars_json: string; last_scanned_at?: string }[] }>('/node-env/overview'),
  listEnvVars: () =>
    http.get<never, { items: { id: number; project_id: number; name: string; masked_value: string; description: string; node_scope: number; updated_at: string }[] }>('/node-env/vars'),
  upsertEnvVar: (data: { project_id: number; name: string; value: string; description: string }) => http.post('/node-env/vars', data),
  deleteEnvVar: (id: number) => http.delete(`/node-env/vars/${id}`),
  revealEnvVar: (id: number) => http.post<never, { id: number; name: string; value: string }>(`/node-env/vars/${id}/reveal`),
  syncEnv: () => http.post<never, { pushed_nodes: number }>('/node-env/sync'),

  // M4: IM Channels (16 events, mention rules & personal push channels)
  listIMEventCatalog: () =>
    http.get<never, { events: { key: string; label: string; group: string }[] }>('/im-channels/events'),
  listIMChannels: () =>
    http.get<never, { items: (IMChannelItem & { mention_rules?: { from_user_name: string; to_mention: string; note?: string }[] })[]; event_catalog?: { key: string; label: string; group: string }[] }>('/im-channels'),
  createIMChannel: (data: Record<string, unknown>) => http.post<never, IMChannelItem>('/im-channels', data),
  updateIMChannel: (id: number, data: Record<string, unknown>) => http.put<never, IMChannelItem>(`/im-channels/${id}`, data),
  deleteIMChannel: (id: number) => http.delete(`/im-channels/${id}`),
  testIMChannel: (id: number) => http.post<never, { ok: boolean; message?: string; error?: string }>(`/im-channels/${id}/test`),
  simulateIMInbound: (id: number, sender_name: string, content: string) =>
    http.post<never, { chat: SmartChatItem; message: SmartChatMessage }>(`/im-channels/${id}/inbound`, { sender_name, content }),
  listMyIMChannels: () =>
    http.get<never, { items: (IMChannelItem & { mention_rules?: { from_user_name: string; to_mention: string; note?: string }[] })[]; max_channels: number; event_catalog?: { key: string; label: string; group: string }[] }>('/my/im-channels'),
  createMyIMChannel: (data: Record<string, unknown>) => http.post<never, IMChannelItem>('/my/im-channels', data),
  updateMyIMChannel: (id: number, data: Record<string, unknown>) => http.put<never, IMChannelItem>(`/my/im-channels/${id}`, data),
  deleteMyIMChannel: (id: number) => http.delete(`/my/im-channels/${id}`),
  testMyIMChannel: (id: number) => http.post<never, { ok: boolean; message?: string; error?: string }>(`/my/im-channels/${id}/test`),

  // M4: Metering & Quotas
  usageOverview: (days = 30) =>
    http.get<never, {
      total: {
        input_tokens: number;
        output_tokens: number;
        cache_read: number;
        cache_write: number;
        total_tokens: number;
        cost_cny: number;
        cache_saved_cny?: number;
        cache_hit_pct?: number;
        records: number;
      };
      by_source: {
        source: string;
        input_tokens: number;
        output_tokens: number;
        cache_read: number;
        cache_write: number;
        total_tokens: number;
        cost_cny: number;
        cache_saved_cny?: number;
        cache_hit_pct?: number;
        records: number;
      }[];
      clickhouse_enabled: boolean;
    }>('/usage/overview', { params: { days } }),
  usageSeries: (days = 14) =>
    http.get<never, { items: { date: string; api_engine: number; llm_proxy: number; cli_jsonl: number; total_tokens: number; cost_cny: number }[] }>(
      '/usage/series',
      { params: { days } }
    ),
  usageByDimension: (dim: string, days = 30) =>
    http.get<
      never,
      {
        dim: string;
        items: {
          key: string;
          label: string;
          input_tokens: number;
          output_tokens: number;
          cache_read: number;
          cache_write: number;
          total_tokens: number;
          cost_cny: number;
          records?: number;
          cache_hit_pct?: number;
        }[];
      }
    >('/usage/by-dimension', { params: { dim, days } }),
  listPlanLimits: () => http.get<never, { items: PlanQuotaItem[] }>('/usage/plan-limits'),
  upsertPlanLimit: (data: Partial<PlanQuotaItem>) => http.post<never, PlanQuotaItem>('/usage/plan-limits', data),
  getAPIPrefer: () =>
    http.get<never, {
      policy: { enabled: boolean; force_api: boolean; enter_threshold_pct: number; exit_threshold_pct: number; fallback_channel_id: number; active_now: boolean };
      max_5h_pct: number;
    }>('/usage/api-prefer'),
  saveAPIPrefer: (data: Record<string, unknown>) => http.put('/usage/api-prefer', data),

  // Batch 1: Channel Cooldown, Budget Circuit-Breaker & System Maintenance
  clearChannelCooldown: (id: number) => http.post(`/model-channels/${id}/clear-cooldown`),
  listBudgetPolicies: () => http.get<never, { items: BudgetPolicyItem[] }>('/budget-policies'),
  createBudgetPolicy: (data: Partial<BudgetPolicyItem>) => http.post<never, BudgetPolicyItem>('/budget-policies', data),
  updateBudgetPolicy: (id: number, data: Partial<BudgetPolicyItem>) => http.put<never, BudgetPolicyItem>(`/budget-policies/${id}`, data),
  deleteBudgetPolicy: (id: number) => http.delete(`/budget-policies/${id}`),
  getMaintenanceStatus: () => http.get<never, MaintenanceStatus>('/system/maintenance/status'),
  runMaintenanceNow: () => http.post<never, { ran: boolean; deleted_logs: number; deleted_metrics: number; backup_file: string; pruned_backups: number }>('/system/maintenance/run'),
};
