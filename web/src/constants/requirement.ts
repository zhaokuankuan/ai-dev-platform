export const REQ_STATUS = {
  DELETED: 0,
  DEV_PENDING: 1,
  REJECTED: 2,
  IN_DEV: 3,
  TESTING: 4,
  COMPLETED: 5,
  REVIEW_PENDING: 6,
  PENDING_RELEASE: 7,
  DRAFT: 8,
} as const;

export type SemiTagColor =
  | 'amber'
  | 'blue'
  | 'cyan'
  | 'green'
  | 'grey'
  | 'indigo'
  | 'light-blue'
  | 'light-green'
  | 'lime'
  | 'orange'
  | 'pink'
  | 'purple'
  | 'red'
  | 'teal'
  | 'violet'
  | 'yellow'
  | 'white';

export const REQ_STATUS_META: Record<number, { name: string; color: SemiTagColor }> = {
  [REQ_STATUS.DELETED]: { name: '回收站', color: 'grey' },
  [REQ_STATUS.DRAFT]: { name: '草稿', color: 'light-blue' },
  [REQ_STATUS.REVIEW_PENDING]: { name: '需求待审', color: 'grey' },
  [REQ_STATUS.DEV_PENDING]: { name: '开发待审', color: 'blue' },
  [REQ_STATUS.REJECTED]: { name: '已打回', color: 'red' },
  [REQ_STATUS.IN_DEV]: { name: '开发中', color: 'cyan' },
  [REQ_STATUS.PENDING_RELEASE]: { name: '待上线', color: 'purple' },
  [REQ_STATUS.TESTING]: { name: '待测试', color: 'orange' },
  [REQ_STATUS.COMPLETED]: { name: '已完成', color: 'green' },
};

export const REQ_CATEGORY_META: Record<number, { name: string; color: SemiTagColor; desc: string }> = {
  0: { name: '自动判断', color: 'lime', desc: '由开工的工作流会话在功能开发/Bug修复/其他之间判定' },
  1: { name: '功能开发', color: 'blue', desc: '新增或改进功能，由 AI 或研发开发并提交代码' },
  2: { name: 'Bug修复', color: 'red', desc: '定位并修复已有缺陷' },
  3: { name: '其他', color: 'grey', desc: '其他研发或支撑类事项' },
  4: { name: '自动化测试', color: 'cyan', desc: '编写并执行自动化测试并产出测试报告' },
  6: { name: '问题查询', color: 'amber', desc: '只调查检索并回答疑问，不改代码，免审直通' },
  7: { name: '智能会话', color: 'teal', desc: '与 AI 对话梳理待录入需求' },
  8: { name: '安全扫描', color: 'violet', desc: '只读扫描项目代码并输出安全报告' },
  9: { name: '开发补录', color: 'pink', desc: '补录平台外完成的开发记录与用量' },
};

export const CREATE_CATEGORIES = [1, 2, 3, 4, 6];

export const EXEC_MODE_META: Record<number, { name: string; desc: string }> = {
  0: { name: '自动判断', desc: '按开发量决定单会话或分模块并行' },
  1: { name: '单会话', desc: '单会话端到端完成，不拆分' },
  2: { name: '分模块并行', desc: '主控拆分模块与依赖，git worktree 多线并行开发' },
};

export const ACTION_LABELS: Record<string, string> = {
  submit: '提交需求',
  draft_save: '保存草稿',
  draft_submit: '提交草稿',
  draft_withdraw: '撤回为草稿',
  review_pass: '需求审核通过',
  review_reject: '需求审核打回',
  review_back: '退回需求待审',
  resubmit: '重新提交',
  start_dev: '进入开发',
  reject: '拒绝开发',
  dev_back: '退回开发待审',
  progress: '更新进度',
  dev_done: '开发完成',
  release: '发布上线',
  test_pass: '测试确认通过',
  test_back: '退回开发（返工）',
  done_back: '回退待测试',
  split: '拆分功能模块',
  supplement: '新增补充信息',
  prereq: '调整前置需求',
  change_assignee: '修改职责人',
  delete: '移入回收站',
  restore: '从回收站恢复',
  workflow_start: '启动自动化工作流',
  workflow_complete: '工作流完结',
  workflow_auto_skipped: '自动工作流跳过',
  mcp_progress: 'MCP 进度回写',
  mcp_release: 'MCP 发布上线',
  test_env_deploy: '自动启动/重启测试环境',
  test_env_deploy_skipped: '测试环境自动启动跳过',
  test_env_healthy: '测试环境健康探测通过',
  git_conflict_resolved: 'AI 自动解决冲突并合入',
  test_env_unhealthy: '测试环境健康探测异常',
  test_env_stop: '停止测试环境',
  git_commit: '代码提交/推送',
  git_branch: '切换需求隔离分支',
  test_report: '提交验收测试报告',
  workflow_queued: '进入项目串行队列',
  workflow_dequeued: '串行队列自动出队启动',
  env_deploy: '环境发布部署',
  env_rollback: '环境回滚',
  env_stop: '停止环境服务',
  qa_auto_run: 'QA 自动化回归测试',
  prd_sync: '验收反哺全景文档',
  skill_loaded: 'AI 按需加载 Skill',
  workflow_budget_blocked: '触发预算熔断暂停',
  code_review_created: '发起站内代码评审',
  code_review_approved: '代码评审通过并合入',
  code_review_changes_requested: '代码评审打回修改',
  plan_submitted: 'AI 提交实施方案',
  plan_approved: '批准实施方案进入编码',
  plan_rejected: '退回实施方案修改',
};

export function formatDwell(seconds: number): string {
  if (!seconds || seconds < 60) return '刚刚';
  const mins = Math.floor(seconds / 60);
  if (mins < 60) return `${mins} 分钟`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs} 小时`;
  const days = Math.floor(hrs / 24);
  const remHrs = hrs % 24;
  return remHrs > 0 ? `${days} 天 ${remHrs} 小时` : `${days} 天`;
}

export function formatDateTime(v?: string | null): string {
  if (!v) return '-';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return v;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
