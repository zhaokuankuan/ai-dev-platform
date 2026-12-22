package model

import "time"

const DefaultTenantID uint64 = 1

// Role scopes
const (
	RoleScopeGlobal  = 1
	RoleScopeProject = 2
)

// User statuses
const (
	UserStatusActive   = 1
	UserStatusDisabled = 2
	UserStatusPending  = 3
)

// Project statuses
const (
	ProjectStatusActive   = 1
	ProjectStatusArchived = 2
)

// Requirement statuses (9 states: 0..8)
const (
	ReqStatusDeleted        = 0 // 回收站
	ReqStatusDevPending     = 1 // 开发待审
	ReqStatusRejected       = 2 // 已打回
	ReqStatusInDev          = 3 // 开发中
	ReqStatusTesting        = 4 // 待测试
	ReqStatusCompleted      = 5 // 已完成
	ReqStatusReviewPending  = 6 // 需求待审
	ReqStatusPendingRelease = 7 // 待上线
	ReqStatusDraft          = 8 // 草稿
)

// PrereqSatisfiedStatuses returns the upstream requirement statuses considered "code ready"
// to unblock downstream requirements that depend on them.
func PrereqSatisfiedStatuses() []int {
	return []int{ReqStatusTesting, ReqStatusPendingRelease, ReqStatusCompleted, ReqStatusDeleted}
}

func IsPrereqSatisfiedStatus(status int) bool {
	return status == ReqStatusTesting || status == ReqStatusPendingRelease || status == ReqStatusCompleted || status == ReqStatusDeleted
}

// Requirement categories (0..12)
const (
	ReqCatAuto          = 0  // 自动判断
	ReqCatFeature       = 1  // 功能开发
	ReqCatBugfix        = 2  // Bug修复
	ReqCatOther         = 3  // 其他
	ReqCatAutoTest      = 4  // 自动化测试
	ReqCatQuery         = 6  // 问题查询（免审直通，不改代码）
	ReqCatSmartChat     = 7  // 智能会话
	ReqCatSecurityScan  = 8  // 安全扫描
	ReqCatDevRecord     = 9  // 开发补录
	ReqCatDocGen        = 10 // 文件生成
	ReqCatFuncAreaJudge = 11 // 功能区补判
	ReqCatSystemCall    = 12 // 系统调用
)

// Requirement execution modes
const (
	ExecModeAuto     = 0 // 自动判断
	ExecModeSingle   = 1 // 单会话
	ExecModeParallel = 2 // 分模块并行（复杂功能）
)

// Attachment kinds
const (
	AttachKindBodyImage   = "body_image"
	AttachKindRequirement = "requirement"
	AttachKindProgress    = "progress"
)

type User struct {
	ID           uint64     `gorm:"primaryKey" json:"id"`
	TenantID     uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	Username     string     `gorm:"size:64;uniqueIndex:idx_tenant_username;not null" json:"username"`
	Nickname     string     `gorm:"size:64;not null" json:"nickname"`
	PasswordHash string     `gorm:"size:255;not null" json:"-"`
	Avatar       string     `gorm:"type:text" json:"avatar"`
	Source       string     `gorm:"size:32;default:'password'" json:"source"` // password | feishu | dingtalk
	ExternalID   string     `gorm:"size:128;index" json:"external_id,omitempty"`
	RoleID       uint64     `gorm:"index;not null" json:"role_id"`
	Status       int        `gorm:"not null;default:1" json:"status"`
	Remark       string     `gorm:"size:255" json:"remark"`
	IsSeedAdmin  bool       `gorm:"not null;default:false" json:"is_seed_admin"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type Role struct {
	ID              uint64    `gorm:"primaryKey" json:"id"`
	TenantID        uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	Name            string    `gorm:"size:64;uniqueIndex:idx_tenant_role_name;not null" json:"name"`
	Code            string    `gorm:"size:64;index" json:"code"`
	Scope           int       `gorm:"not null;default:1" json:"scope"` // 1 global, 2 project
	Description     string    `gorm:"size:255" json:"description"`
	PermissionsJSON string    `gorm:"type:text;not null" json:"-"`
	Permissions     []string  `gorm:"-" json:"permissions"`
	IsBuiltin       bool      `gorm:"not null;default:false" json:"is_builtin"`
	Priority        int       `gorm:"not null;default:100" json:"priority"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Project struct {
	ID                 uint64     `gorm:"primaryKey" json:"id"`
	TenantID           uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	Name               string     `gorm:"size:128;not null" json:"name"`
	Code               string     `gorm:"size:64;index" json:"code"`
	Description        string     `gorm:"type:text" json:"description"`
	Status             int        `gorm:"not null;default:1" json:"status"` // 1 active, 2 archived
	RepoMode           string     `gorm:"size:16;default:'single'" json:"repo_mode"` // single | multi
	SourceMode         string     `gorm:"size:16;default:''" json:"source_mode"`    // remote_git | local_only
	GitURL             string     `gorm:"size:512" json:"git_url"`
	DefaultBranch      string     `gorm:"size:64;default:'main'" json:"default_branch"`
	LocalWorkdir       string     `gorm:"size:512" json:"local_workdir"`
	PreferredAgentID   string     `gorm:"size:64" json:"preferred_agent_id"`
	EnableReleaseStage bool       `gorm:"not null;default:true" json:"enable_release_stage"`
	SkipReview         bool       `gorm:"not null;default:false" json:"skip_review"`
	AutoWorkflow       bool       `gorm:"not null;default:false" json:"auto_workflow"`
	AutoStartDev       bool       `gorm:"not null;default:false" json:"auto_start_dev"`
	AutoDeployTest          bool              `gorm:"not null;default:false" json:"auto_deploy_test"`
	AutoSmokeTest           bool              `gorm:"not null;default:false" json:"auto_smoke_test"`
	AutoGenTestCases        bool              `gorm:"not null;default:false" json:"auto_gen_test_cases"`
	QAGateMode              string            `gorm:"size:24;default:'off'" json:"qa_gate_mode"` // off | observe | block
	WarnPendingTestOnCreate bool              `gorm:"not null;default:false" json:"warn_pending_test_on_create"`
	WorkflowBindingsJSON    string            `gorm:"type:text" json:"-"`
	WorkflowBindings        map[string]uint64 `gorm:"-" json:"workflow_bindings,omitempty"`
	TestStartCmd       string     `gorm:"type:text" json:"test_start_cmd"`
	TestStopCmd        string     `gorm:"type:text" json:"test_stop_cmd"`
	TestEnvURL         string     `gorm:"size:512" json:"test_env_url"`
	TestHealthURL      string     `gorm:"size:512" json:"test_health_url"`
	TestSessionName    string     `gorm:"size:128" json:"test_session_name"`
	TestWorkdir        string     `gorm:"size:512" json:"test_workdir"`
	TestAgentID        string     `gorm:"size:64" json:"test_agent_id"`
	TestStatus         string     `gorm:"size:24;default:'unknown'" json:"test_status"` // unknown | starting | healthy | unhealthy | stopped | offline
	TestStatusMsg      string     `gorm:"type:text" json:"test_status_msg"`
	TestCheckedAt      *time.Time `json:"test_checked_at"`
	GitBranchIsolate   bool       `gorm:"not null;default:false" json:"git_branch_isolate"`
	GitCredentialID    uint64     `gorm:"not null;default:0" json:"git_credential_id"`
	RequireCodeReview  bool       `gorm:"not null;default:false" json:"require_code_review"`
	PreMergeCheckCmd   string     `gorm:"type:text" json:"pre_merge_check_cmd"`
	ConcurrencyMode    string     `gorm:"size:24;default:'serial'" json:"concurrency_mode"` // serial | worktree | parallel
	MaxConcurrentRuns  int        `gorm:"not null;default:1" json:"max_concurrent_runs"`
	TechStack          string     `gorm:"size:32;default:'custom'" json:"tech_stack"`
	CodingRules        string     `gorm:"type:text" json:"coding_rules"`
	DefaultWorkflowID  uint64     `gorm:"not null;default:0" json:"default_workflow_id"`
	CreatedBy          uint64     `gorm:"index;not null" json:"created_by"`
	ArchivedAt         *time.Time `json:"archived_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ProjectRepo represents one Git repository / service module under a multi-repo project.
type ProjectRepo struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"index;not null" json:"project_id"`
	Name          string    `gorm:"size:128;not null" json:"name"`
	Code          string    `gorm:"size:64;index" json:"code"`
	GroupName     string    `gorm:"size:64;index" json:"group_name"`
	RoleTag       string    `gorm:"size:32;default:'service'" json:"role_tag"` // gateway | service | frontend | sdk | infra
	GitURL          string    `gorm:"size:512" json:"git_url"`
	GitCredentialID uint64    `gorm:"not null;default:0" json:"git_credential_id"`
	DefaultBranch   string    `gorm:"size:64;default:'main'" json:"default_branch"`
	RelativePath  string    `gorm:"size:256" json:"relative_path"`
	LocalWorkdir  string    `gorm:"size:512;not null" json:"local_workdir"`
	TechStack     string    `gorm:"size:64" json:"tech_stack"`
	BuildCmd      string    `gorm:"type:text" json:"build_cmd"`
	DeployCmd     string    `gorm:"type:text" json:"deploy_cmd"`
	RestartCmd    string    `gorm:"type:text" json:"restart_cmd"`
	CodingRules   string    `gorm:"type:text" json:"coding_rules"`
	HasClaudeMD   bool      `gorm:"not null;default:false" json:"has_claude_md"`
	HasTools      bool      `gorm:"not null;default:false" json:"has_tools"`
	Sort          int       `gorm:"not null;default:0" json:"sort"`
	Enabled       bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ProjectWorkspace binds a developer on a project to their own local Agent node & code directory
// so multiple developers can collaborate on the same project using distinct local paths + shared Git remote.
type ProjectWorkspace struct {
	ID           uint64     `gorm:"primaryKey" json:"id"`
	TenantID     uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID    uint64     `gorm:"uniqueIndex:idx_proj_ws_user;not null" json:"project_id"`
	UserID       uint64     `gorm:"uniqueIndex:idx_proj_ws_user;not null" json:"user_id"`
	AgentID      string     `gorm:"size:64;not null" json:"agent_id"`
	LocalWorkdir string     `gorm:"size:512;not null" json:"local_workdir"`
	AutoSyncGit  bool       `gorm:"not null;default:true" json:"auto_sync_git"`
	AutoPushGit  bool       `gorm:"not null;default:false" json:"auto_push_git"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	LastSyncMsg  string     `gorm:"size:512" json:"last_sync_msg"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type ProjectMember struct {
	ID             uint64    `gorm:"primaryKey" json:"id"`
	TenantID       uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID      uint64    `gorm:"uniqueIndex:idx_proj_user;not null" json:"project_id"`
	UserID         uint64    `gorm:"uniqueIndex:idx_proj_user;not null" json:"user_id"`
	ProjectRoleID  uint64    `gorm:"not null;default:0" json:"project_role_id"` // 0 => inherit global role
	ExtraPermsJSON string    `gorm:"type:text" json:"-"`
	ExtraPerms     []string  `gorm:"-" json:"extra_perms"`
	JoinedAt       time.Time `json:"joined_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type ProjectFeatureCategory struct {
	ID              uint64    `gorm:"primaryKey" json:"id"`
	TenantID        uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID       uint64    `gorm:"index;not null" json:"project_id"`
	Name            string    `gorm:"size:64;not null" json:"name"`
	Sort            int       `gorm:"not null;default:0" json:"sort"`
	ReviewerIDsJSON string    `gorm:"type:text" json:"-"`
	ReviewerIDs     []uint64  `gorm:"-" json:"reviewer_ids"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type ProjectFuncArea struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	TenantID  uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID uint64    `gorm:"index;not null" json:"project_id"`
	Name      string    `gorm:"size:64;not null" json:"name"`
	Sort      int       `gorm:"not null;default:0" json:"sort"`
	IsSystem  bool      `gorm:"not null;default:false" json:"is_system"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Requirement struct {
	ID                uint64     `gorm:"primaryKey" json:"id"`
	TenantID          uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID         uint64     `gorm:"index;not null" json:"project_id"`
	Title             string     `gorm:"size:255;not null" json:"title"`
	BodyMD            string     `gorm:"type:text" json:"body_md"`
	Category          int        `gorm:"index;not null;default:1" json:"category"`
	Status            int        `gorm:"index;not null;default:6" json:"status"`
	PrevStatus        int        `gorm:"not null;default:0" json:"prev_status"` // restore target from recycle bin
	ExecMode          int        `gorm:"not null;default:0" json:"exec_mode"`
	EpicID            uint64     `gorm:"index;not null;default:0" json:"epic_id"`
	SourceChatID      uint64     `gorm:"index;not null;default:0" json:"source_chat_id"`
	RepoIDsJSON       string     `gorm:"type:text" json:"-"`
	RepoIDs           []uint64   `gorm:"-" json:"repo_ids,omitempty"`
	FeatureCategoryID uint64     `gorm:"index;not null;default:0" json:"feature_category_id"`
	FuncAreaID        uint64     `gorm:"index;not null;default:0" json:"func_area_id"`
	BillingPoints     float64    `gorm:"not null;default:0" json:"billing_points"`
	EstimatedDays     float64    `gorm:"not null;default:0" json:"estimated_days"`
	Progress          int        `gorm:"not null;default:0" json:"progress"`
	BackCount         int        `gorm:"not null;default:0" json:"back_count"`
	AILocked          bool       `gorm:"not null;default:false" json:"ai_locked"`
	PlanStatus        string     `gorm:"size:24;default:''" json:"plan_status"` // "" | pending_approval | approved | rejected
	PlanMD            string     `gorm:"type:text" json:"plan_md"`
	PlanComment       string     `gorm:"type:text" json:"plan_comment"`
	Remark            string     `gorm:"size:500" json:"remark"`
	CreatedBy         uint64     `gorm:"index;not null" json:"created_by"`
	ReviewerID        uint64     `gorm:"index;not null;default:0" json:"reviewer_id"`
	DeveloperID       uint64     `gorm:"index;not null;default:0" json:"developer_id"`
	TesterID          uint64     `gorm:"index;not null;default:0" json:"tester_id"`
	StatusChangedAt   time.Time  `json:"status_changed_at"`
	SubmittedAt       *time.Time `json:"submitted_at"`
	DevStartedAt      *time.Time `json:"dev_started_at"`
	DevDoneAt         *time.Time `json:"dev_done_at"`
	ReleasedAt        *time.Time `json:"released_at"`
	TestedAt          *time.Time `json:"tested_at"`
	DeletedAt         *time.Time `gorm:"index" json:"deleted_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type RequirementModule struct {
	ID              uint64    `gorm:"primaryKey" json:"id"`
	TenantID        uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID   uint64    `gorm:"index;not null" json:"requirement_id"`
	Name            string    `gorm:"size:128;not null" json:"name"`
	Description     string    `gorm:"type:text" json:"description"`
	Sort            int       `gorm:"not null;default:0" json:"sort"`
	BillingPoints   float64   `gorm:"not null;default:0" json:"billing_points"`
	EstimatedDays   float64   `gorm:"not null;default:0" json:"estimated_days"`
	Progress        int       `gorm:"not null;default:0" json:"progress"`
	DependsOnJSON   string    `gorm:"type:text" json:"-"`
	DependsOn       []uint64  `gorm:"-" json:"depends_on"`
	DownstreamReady bool      `gorm:"not null;default:false" json:"downstream_ready"`
	LaneNo          int       `gorm:"not null;default:0" json:"lane_no"`
	WorktreePath    string    `gorm:"size:512" json:"worktree_path,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type RequirementPrereq struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64    `gorm:"uniqueIndex:idx_req_prereq;not null" json:"requirement_id"`
	PrereqID      uint64    `gorm:"uniqueIndex:idx_req_prereq;not null" json:"prereq_id"`
	CreatedAt     time.Time `json:"created_at"`
}

type RequirementSupplement struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64    `gorm:"index;not null" json:"requirement_id"`
	ContentMD     string    `gorm:"type:text;not null" json:"content_md"`
	CreatedBy     uint64    `gorm:"index;not null" json:"created_by"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

type RequirementLog struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64    `gorm:"index;not null" json:"requirement_id"`
	ProjectID     uint64    `gorm:"index;not null" json:"project_id"`
	Action        string    `gorm:"size:64;not null" json:"action"`
	FromStatus    int       `gorm:"not null;default:0" json:"from_status"`
	ToStatus      int       `gorm:"not null;default:0" json:"to_status"`
	Note          string    `gorm:"type:text" json:"note"`
	MetaJSON      string    `gorm:"type:text" json:"meta_json,omitempty"`
	CreatedBy     uint64    `gorm:"index;not null;default:0" json:"created_by"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time `gorm:"index" json:"created_at"`
}

type RequirementAttachment struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64    `gorm:"index;not null;default:0" json:"requirement_id"` // 0 until attached
	LogID         uint64    `gorm:"index;not null;default:0" json:"log_id"`
	Kind          string    `gorm:"size:32;not null;default:'requirement'" json:"kind"`
	FileName      string    `gorm:"size:255;not null" json:"file_name"`
	FileKey       string    `gorm:"size:128;uniqueIndex;not null" json:"file_key"`
	MimeType      string    `gorm:"size:128" json:"mime_type"`
	SizeBytes     int64     `gorm:"not null;default:0" json:"size_bytes"`
	Sha256        string    `gorm:"size:64" json:"sha256"`
	UploadedBy    uint64    `gorm:"index;not null" json:"uploaded_by"`
	CreatedAt     time.Time `json:"created_at"`
}

type RequirementTag struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	TenantID  uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	UserID    uint64    `gorm:"uniqueIndex:idx_user_tag_name;not null" json:"user_id"`
	Name      string    `gorm:"size:32;uniqueIndex:idx_user_tag_name;not null" json:"name"`
	Color     string    `gorm:"size:32;not null;default:'blue'" json:"color"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type RequirementTagLink struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	UserID        uint64    `gorm:"index;not null" json:"user_id"`
	RequirementID uint64    `gorm:"uniqueIndex:idx_req_tag_link;not null" json:"requirement_id"`
	TagID         uint64    `gorm:"uniqueIndex:idx_req_tag_link;not null" json:"tag_id"`
	CreatedAt     time.Time `json:"created_at"`
}

type OperationLog struct {
	ID                uint64    `gorm:"primaryKey" json:"id"`
	TenantID          uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	Module            string    `gorm:"size:64;index;not null" json:"module"`
	Action            string    `gorm:"size:64;index;not null" json:"action"`
	Content           string    `gorm:"type:text" json:"content"`
	SensitiveCategory string    `gorm:"size:64;index" json:"sensitive_category"`
	OperatorID        uint64    `gorm:"index;not null" json:"operator_id"`
	OperatorName      string    `gorm:"size:64" json:"operator_name"`
	ClientIP          string    `gorm:"size:64" json:"client_ip"`
	CreatedAt         time.Time `gorm:"index" json:"created_at"`
}

type SystemSetting struct {
	Key       string    `gorm:"primaryKey;size:128" json:"key"`
	TenantID  uint64    `gorm:"primaryKey;default:1" json:"tenant_id"`
	ValueJSON string    `gorm:"type:text;not null" json:"value_json"`
	UpdatedBy uint64    `gorm:"not null;default:0" json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TokenUsageRecord (M1 schema foundation + SQLite fallback for TelemetryStore; expanded in M2/M4)
type TokenUsageRecord struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"index;not null;default:0" json:"project_id"`
	RequirementID uint64    `gorm:"index;not null;default:0" json:"requirement_id"`
	Source        string    `gorm:"size:32;index;not null" json:"source"` // api_engine | llm_proxy | cli_jsonl
	AgentID       string    `gorm:"size:64;index" json:"agent_id"`
	SessionName   string    `gorm:"size:128" json:"session_name"`
	ModelName     string    `gorm:"size:128;index;not null" json:"model_name"`
	InputTokens   int64     `gorm:"not null;default:0" json:"input_tokens"`
	OutputTokens  int64     `gorm:"not null;default:0" json:"output_tokens"`
	CacheRead     int64     `gorm:"not null;default:0" json:"cache_read"`
	CacheWrite5m  int64     `gorm:"not null;default:0" json:"cache_write_5m"`
	CacheWrite1h  int64     `gorm:"not null;default:0" json:"cache_write_1h"`
	CostCNY       float64   `gorm:"not null;default:0" json:"cost_cny"`
	UserID        uint64    `gorm:"index;not null;default:0" json:"user_id"`
	EventKey      string    `gorm:"size:128;index" json:"event_key"`
	RecordedAt    time.Time `gorm:"index" json:"recorded_at"`
}

func AllModels() []any {
	return []any{
		&User{},
		&Role{},
		&Project{},
		&ProjectMember{},
		&ProjectFeatureCategory{},
		&ProjectFuncArea{},
		&Requirement{},
		&RequirementModule{},
		&RequirementPrereq{},
		&RequirementSupplement{},
		&RequirementLog{},
		&RequirementAttachment{},
		&RequirementTag{},
		&RequirementTagLink{},
		&OperationLog{},
		&SystemSetting{},
		&TokenUsageRecord{},
		// M2
		&ModelChannel{},
		&ModelPrice{},
		&BudgetPolicy{},
		&SmartChat{},
		&SmartChatProject{},
		&SmartChatMessage{},
		&SmartChatDraft{},
		&SmartChatReqEdit{},
		&SmartChatShare{},
		&SmartChatMember{},
		// M3
		&EnrollmentCode{},
		&AgentNode{},
		&TermSession{},
		&SessionGroup{},
		&PresetItem{},
		&TimedInput{},
		&Workflow{},
		&WorkflowRevision{},
		&WorkflowRun{},
		&RequirementTakeover{},
		&BypassAuthRequest{},
		&MCPKey{},
		// M4
		&ComplexConfig{},
		&ComplexHandoff{},
		&GlobalRuleVersion{},
		&AgentRuleState{},
		&Skill{},
		&SkillVersion{},
		&ProjectSkill{},
		&GitCredential{},
		&CodeReviewRequest{},
		&NodeEnvVar{},
		&AgentEnvState{},
		&IMChannel{},
		&AgentPlanQuota{},
		// M5: Delivery, Quality & Multi-Env Deploy
		&RequirementTestReport{},
		&ProjectEnvironment{},
		&DeploymentRecord{},
		// M6: QA Center & Automated Test Repository
		&TestSuite{},
		&TestCase{},
		&TestFixture{},
		&TestRun{},
		&TestRunItem{},
		// M7: Project Panorama PRD & Epic Planning
		&ProjectDoc{},
		&ProjectDocRevision{},
		&ProjectEpic{},
		&AsyncJob{},
		&UserFilterPreset{},
		&ProjectRepo{},
		&ProjectWorkspace{},
		&TermLogRecord{},
		&AgentMetricRecord{},
	}
}
