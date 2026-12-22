package model

import "time"

// ==================== M2: Model Access & SmartChat ====================

type ModelChannel struct {
	ID                     uint64            `gorm:"primaryKey" json:"id"`
	TenantID               uint64            `gorm:"index;not null;default:1" json:"tenant_id"`
	Name                   string            `gorm:"size:128;not null" json:"name"`
	Provider               string            `gorm:"size:32;not null" json:"provider"` // openai | anthropic | builtin_mock
	BaseURL                string            `gorm:"size:512" json:"base_url"`
	APIKey                 string            `gorm:"size:512" json:"-"`
	ModelsJSON             string            `gorm:"type:text" json:"-"`
	Models                 []string          `gorm:"-" json:"models"`
	ProxyURL               string            `gorm:"size:256" json:"proxy_url"`
	Enabled                bool              `gorm:"not null;default:true" json:"enabled"`
	IsDefault              bool              `gorm:"not null;default:false" json:"is_default"`
	BalanceCNY             float64           `gorm:"not null;default:0" json:"balance_cny"`
	BalanceAlertCNY        float64           `gorm:"not null;default:0" json:"balance_alert_cny"`
	FallbackChannelIDsJSON string            `gorm:"type:text" json:"-"`
	FallbackChannelIDs     []uint64          `gorm:"-" json:"fallback_channel_ids"`
	FallbackModelMapJSON   string            `gorm:"type:text" json:"-"`
	FallbackModelMap       map[string]string `gorm:"-" json:"fallback_model_map"`
	CooldownUntil          *time.Time        `json:"cooldown_until"`
	RecentErrorCount       int               `gorm:"not null;default:0" json:"recent_error_count"`
	LastErrorMsg           string            `gorm:"size:500" json:"last_error_msg"`
	Remark                 string            `gorm:"size:255" json:"remark"`
	CreatedBy              uint64            `gorm:"not null;default:0" json:"created_by"`
	CreatedAt              time.Time         `json:"created_at"`
	UpdatedAt              time.Time         `json:"updated_at"`
}

// BudgetPolicy defines soft warning & hard circuit-breaker limits for LLM token/cost consumption.
type BudgetPolicy struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	TenantID        uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	Name            string     `gorm:"size:128;not null" json:"name"`
	ScopeType       string     `gorm:"size:32;index;not null" json:"scope_type"` // requirement | project_daily | user_monthly | global_daily
	ScopeID         uint64     `gorm:"index;not null;default:0" json:"scope_id"` // 0 = apply to all entities in this scope
	MaxTokens       int64      `gorm:"not null;default:0" json:"max_tokens"`     // 0 = unlimited
	MaxCostCNY      float64    `gorm:"not null;default:0" json:"max_cost_cny"`   // 0 = unlimited
	WarnPercent     int        `gorm:"not null;default:80" json:"warn_percent"`
	HardBlock       bool       `gorm:"not null;default:true" json:"hard_block"`
	Enabled         bool       `gorm:"not null;default:true" json:"enabled"`
	LastTriggeredAt *time.Time `json:"last_triggered_at"`
	CreatedBy       uint64     `gorm:"not null;default:0" json:"created_by"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type ModelPrice struct {
	ID               uint64    `gorm:"primaryKey" json:"id"`
	TenantID         uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ModelName        string    `gorm:"size:128;uniqueIndex:idx_tenant_model_price;not null" json:"model_name"`
	InputPerM        float64   `gorm:"not null;default:0" json:"input_per_m"`
	OutputPerM       float64   `gorm:"not null;default:0" json:"output_per_m"`
	CacheReadPerM    float64   `gorm:"not null;default:0" json:"cache_read_per_m"`
	CacheWrite5mPerM float64   `gorm:"not null;default:0" json:"cache_write_5m_per_m"`
	CacheWrite1hPerM float64   `gorm:"not null;default:0" json:"cache_write_1h_per_m"` // usually 2x input
	Currency         string    `gorm:"size:8;default:'USD'" json:"currency"`           // USD | CNY
	USDToCNY         float64   `gorm:"not null;default:7.25" json:"usd_to_cny"`
	Source           string    `gorm:"size:32;default:'builtin'" json:"source"`
	UpdatedAt        time.Time `json:"updated_at"`
}

const (
	SmartChatStateAnswering = "answering"
	SmartChatStateQuerying  = "querying"
	SmartChatStateIdle      = "idle"
	SmartChatStateEnded     = "ended"

	SmartChatMsgUser        = 1
	SmartChatMsgAI          = 2
	SmartChatMsgSystem      = 3
	SmartChatMsgQueryResult = 4

	DraftStatusPending   = 1
	DraftStatusEntered   = 2
	DraftStatusAbandoned = 3

	ReqEditPending   = 1
	ReqEditApplied   = 2
	ReqEditAbandoned = 3
	ReqEditExpired   = 4
)

type SmartChat struct {
	ID             uint64     `gorm:"primaryKey" json:"id"`
	TenantID       uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	Title          string     `gorm:"size:255;not null" json:"title"`
	CreatorID      uint64     `gorm:"index;not null" json:"creator_id"`
	Mode           string     `gorm:"size:16;not null;default:'api'" json:"mode"` // api | cli
	State          string     `gorm:"size:24;not null;default:'idle'" json:"state"`
	ToolMode       string     `gorm:"size:32" json:"tool_mode"`
	ChannelID      uint64     `gorm:"not null;default:0" json:"channel_id"`
	ModelName      string     `gorm:"size:128" json:"model_name"`
	Effort         string     `gorm:"size:16;default:'medium'" json:"effort"`
	ContextPercent int        `gorm:"not null;default:0" json:"context_percent"`
	ReloadCount    int        `gorm:"not null;default:0" json:"reload_count"`
	ReloadLimit    int        `gorm:"not null;default:5" json:"reload_limit"`
	Archived       bool       `gorm:"index;not null;default:false" json:"archived"`
	ArchivedAt     *time.Time `json:"archived_at"`
	AgentID        string     `gorm:"size:64" json:"agent_id"`
	SessionName    string     `gorm:"size:128" json:"session_name"`
	TotalTokens    int64      `gorm:"not null;default:0" json:"total_tokens"`
	TotalCostCNY   float64    `gorm:"not null;default:0" json:"total_cost_cny"`
	LastMessageAt  time.Time  `gorm:"index" json:"last_message_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type SmartChatProject struct {
	ID        uint64 `gorm:"primaryKey" json:"id"`
	TenantID  uint64 `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID    uint64 `gorm:"uniqueIndex:idx_sc_proj;not null" json:"chat_id"`
	ProjectID uint64 `gorm:"uniqueIndex:idx_sc_proj;not null" json:"project_id"`
}

type SmartChatMessage struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID      uint64    `gorm:"index;not null" json:"chat_id"`
	Seq         int       `gorm:"not null" json:"seq"`
	Role        int       `gorm:"not null" json:"role"` // 1 user, 2 ai, 3 system, 4 query_result
	Via         string    `gorm:"size:24;default:'web'" json:"via"`
	AuthorID    uint64    `gorm:"not null;default:0" json:"author_id"`
	AuthorName  string    `gorm:"size:64" json:"author_name"`
	ContentMD   string    `gorm:"type:text" json:"content_md"`
	StepsJSON   string    `gorm:"type:text" json:"steps_json"`
	ToolMode    string    `gorm:"size:32" json:"tool_mode"`
	SourceReqID uint64    `gorm:"not null;default:0" json:"source_req_id"`
	TokensUsed  int64     `gorm:"not null;default:0" json:"tokens_used"`
	CostCNY     float64   `gorm:"not null;default:0" json:"cost_cny"`
	Fetched     bool      `gorm:"not null;default:false" json:"fetched"`
	CreatedAt   time.Time `json:"created_at"`
}

type SmartChatDraft struct {
	ID               uint64    `gorm:"primaryKey" json:"id"`
	TenantID         uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID           uint64    `gorm:"index;not null" json:"chat_id"`
	DraftNo          int       `gorm:"not null" json:"no"`
	Status           int       `gorm:"not null;default:1" json:"status"`
	ProjectID        uint64    `gorm:"not null;default:0" json:"project_id"`
	Title            string    `gorm:"size:255" json:"title"`
	Category         int       `gorm:"not null;default:1" json:"category"`
	ExecMode         int       `gorm:"not null;default:0" json:"exec_mode"`
	BodyMD           string    `gorm:"type:text" json:"body_md"`
	BillingPoints    float64   `gorm:"not null;default:2" json:"billing_points"`
	EstimatedDays    float64   `gorm:"not null;default:1" json:"estimated_days"`
	PrereqIDsJSON    string    `gorm:"type:text" json:"-"`
	PrereqIDs        []uint64  `gorm:"-" json:"prereq_ids"`
	LockedFieldsJSON string    `gorm:"type:text" json:"-"`
	LockedFields     []string  `gorm:"-" json:"locked_fields"`
	EnteredReqID     uint64    `gorm:"not null;default:0" json:"entered_req_id"`
	Rev              int       `gorm:"not null;default:1" json:"rev"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type SmartChatReqEdit struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID        uint64    `gorm:"index;not null" json:"chat_id"`
	EditNo        int       `gorm:"not null" json:"no"`
	RequirementID uint64    `gorm:"not null" json:"requirement_id"`
	Kind          string    `gorm:"size:32;not null" json:"kind"` // supplement | prereqs
	Summary       string    `gorm:"size:255" json:"summary"`
	PayloadJSON   string    `gorm:"type:text" json:"payload_json"`
	Status        int       `gorm:"not null;default:1" json:"status"`
	AppliedBy     uint64    `gorm:"not null;default:0" json:"applied_by"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type SmartChatShare struct {
	ID        uint64     `gorm:"primaryKey" json:"id"`
	TenantID  uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID    uint64     `gorm:"index;not null" json:"chat_id"`
	Token     string     `gorm:"size:64;uniqueIndex;not null" json:"token"`
	Mode      string     `gorm:"size:16;not null" json:"mode"` // invite | copy
	Permanent bool       `gorm:"not null;default:false" json:"permanent"`
	ExpiresAt *time.Time `json:"expires_at"`
	Enabled   bool       `gorm:"not null;default:true" json:"enabled"`
	CreatedBy uint64     `gorm:"not null" json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
}

type SmartChatMember struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	TenantID  uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ChatID    uint64    `gorm:"uniqueIndex:idx_sc_mem;not null" json:"chat_id"`
	UserID    uint64    `gorm:"uniqueIndex:idx_sc_mem;not null" json:"user_id"`
	PermsJSON string    `gorm:"type:text" json:"-"`
	Perms     []string  `gorm:"-" json:"perms"`
	JoinedAt  time.Time `json:"joined_at"`
}

// ==================== M3: Agent, WebTerm, Workflows & MCP ====================

type EnrollmentCode struct {
	ID         uint64     `gorm:"primaryKey" json:"id"`
	TenantID   uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	Code       string     `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Remark     string     `gorm:"size:128" json:"remark"`
	MaxBind    int        `gorm:"not null;default:0" json:"max_bind"` // 0 unlimited
	BoundCount int        `gorm:"not null;default:0" json:"bound_count"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedBy  uint64     `gorm:"not null" json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
}

type AgentNode struct {
	ID                uint64     `gorm:"primaryKey" json:"id"`
	TenantID          uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID           string     `gorm:"size:64;uniqueIndex;not null" json:"agent_id"`
	Name              string     `gorm:"size:128;not null" json:"name"`
	OwnerID           uint64     `gorm:"index;not null" json:"owner_id"`
	TokenHash         string     `gorm:"size:128;not null" json:"-"`
	Hostname          string     `gorm:"size:128" json:"hostname"`
	OS                string     `gorm:"size:32" json:"os"`
	Arch              string     `gorm:"size:32" json:"arch"`
	AgentVersion      string     `gorm:"size:32" json:"agent_version"`
	RemoteIP          string     `gorm:"size:64" json:"remote_ip"`
	GroupName         string     `gorm:"size:64" json:"group_name"`
	Online            bool       `gorm:"not null;default:false" json:"online"`
	Enabled           bool       `gorm:"not null;default:true" json:"enabled"`
	RemoteOnly        bool       `gorm:"not null;default:false" json:"remote_only"`
	IsShared          bool       `gorm:"not null;default:false" json:"is_shared"`
	PublicHost        string     `gorm:"size:128" json:"public_host"`
	MaxConcurrency    int        `gorm:"not null;default:3" json:"max_concurrency"`
	MinFreeMemGB      float64    `gorm:"not null;default:2" json:"min_free_mem_gb"`
	QuotaThresholdPct int        `gorm:"not null;default:90" json:"quota_threshold_pct"`
	APIAccessEnabled  bool       `gorm:"not null;default:false" json:"api_access_enabled"`
	CPUPercent        float64    `gorm:"not null;default:0" json:"cpu_percent"`
	MemPercent        float64    `gorm:"not null;default:0" json:"mem_percent"`
	MemFreeGB         float64    `gorm:"not null;default:0" json:"mem_free_gb"`
	DiskPercent       float64    `gorm:"not null;default:0" json:"disk_percent"`
	PTYCount          int        `gorm:"not null;default:0" json:"pty_count"`
	LastSeenAt        *time.Time `json:"last_seen_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type TermSession struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID       string     `gorm:"uniqueIndex:idx_agent_sess;size:64;not null" json:"agent_id"`
	Name          string     `gorm:"uniqueIndex:idx_agent_sess;size:64;not null" json:"name"`
	OwnerID       uint64     `gorm:"index;not null" json:"owner_id"`
	ProjectID     uint64     `gorm:"not null;default:0" json:"project_id"`
	RequirementID uint64     `gorm:"not null;default:0" json:"requirement_id"`
	GroupID       uint64     `gorm:"not null;default:0" json:"group_id"`
	Workdir       string     `gorm:"size:512" json:"workdir"`
	Status        string     `gorm:"size:24;default:'active'" json:"status"` // active | closed
	CLIState      string     `gorm:"size:24;default:'idle'" json:"cli_state"` // working | waiting | asking | idle | done | error
	CLIStateSince *time.Time `json:"cli_state_since"`
	Note             string     `gorm:"size:255" json:"note"`
	InitScript       string     `gorm:"type:text" json:"init_script"`
	DisplayName      string     `gorm:"-" json:"display_name,omitempty"`
	ProjectName      string     `gorm:"-" json:"project_name,omitempty"`
	RequirementTitle string     `gorm:"-" json:"requirement_title,omitempty"`
	WorkflowName     string     `gorm:"-" json:"workflow_name,omitempty"`
	ActiveRunID      uint64     `gorm:"-" json:"active_run_id,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type SessionGroup struct {
	ID               uint64    `gorm:"primaryKey" json:"id"`
	TenantID         uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	OwnerID          uint64    `gorm:"index;not null" json:"owner_id"`
	Name             string    `gorm:"size:64;not null" json:"name"`
	ProjectID        uint64    `gorm:"not null;default:0" json:"project_id"`
	TileLayout       string    `gorm:"size:32" json:"tile_layout"`
	NotifyChannelID  uint64    `gorm:"not null;default:0" json:"notify_channel_id"`
	NotifyStatesJSON string    `gorm:"type:text" json:"-"`
	CreatedAt        time.Time `json:"created_at"`
}

type PresetItem struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	OwnerID     uint64    `gorm:"index;not null" json:"owner_id"`
	ProjectID   uint64    `gorm:"index;not null;default:0" json:"project_id"` // 0 = 全部项目通用
	Kind        string    `gorm:"size:16;not null" json:"kind"`               // script | snippet
	GroupName   string    `gorm:"size:64;default:'默认'" json:"group_name"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	TriggerWord string    `gorm:"size:64" json:"trigger_word"`
	Content     string    `gorm:"type:text" json:"content"`
	Version     int       `gorm:"not null;default:1" json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type TimedInput struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID     string    `gorm:"size:64;not null" json:"agent_id"`
	SessionName string    `gorm:"size:64;not null" json:"session_name"`
	Content     string    `gorm:"type:text;not null" json:"content"`
	SendEnter   bool      `gorm:"not null;default:true" json:"send_enter"`
	ExecuteAt   time.Time `gorm:"index;not null" json:"execute_at"`
	Status      string    `gorm:"size:16;default:'pending'" json:"status"` // pending | sent | cancelled | failed
	CreatedBy   uint64    `gorm:"not null" json:"created_by"`
	MCPKeyID    uint64    `gorm:"not null;default:0" json:"mcp_key_id"`
	CreatedAt   time.Time `json:"created_at"`
}

const (
	WfRunPending   = 1
	WfRunStarting  = 2
	WfRunRunning   = 3
	WfRunAttention = 4
	WfRunCompleted = 5
	WfRunFailed    = 6
	WfRunReset     = 7
)

type Workflow struct {
	ID             uint64    `gorm:"primaryKey" json:"id"`
	TenantID       uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	Name           string    `gorm:"size:128;not null" json:"name"`
	Kind           string    `gorm:"size:32;not null" json:"kind"` // general | auto_test | complex | query | security_scan | doc_gen | func_area_judge | system_call
	Description    string    `gorm:"size:500" json:"description"`
	TriggerStatus  int       `gorm:"not null;default:3" json:"trigger_status"`
	RepeatTrigger  bool      `gorm:"not null;default:false" json:"repeat_trigger"`
	BatchSize      int       `gorm:"not null;default:1" json:"batch_size"`
	LaunchCmd      string    `gorm:"type:text" json:"launch_cmd"`
	ReadyPattern   string    `gorm:"size:128" json:"ready_pattern"`
	PromptTemplate string    `gorm:"type:text" json:"prompt_template"`
	CLITool        string    `gorm:"size:32;default:'codex'" json:"cli_tool"`     // agy | codex | claude | custom
	ChannelID      uint64    `gorm:"not null;default:0" json:"channel_id"`        // 0 = local CLI config; >0 = inject ModelChannel base_url/api_key
	ModelName      string    `gorm:"size:64;default:'opus'" json:"model_name"`
	Effort         string    `gorm:"size:16;default:'high'" json:"effort"`
	DestroyOnDone       bool      `gorm:"not null;default:true" json:"destroy_on_done"`
	RequirePlanApproval bool      `gorm:"not null;default:false" json:"require_plan_approval"`
	Enabled             bool      `gorm:"not null;default:true" json:"enabled"`
	IsDefault      bool      `gorm:"not null;default:false" json:"is_default"`
	Version        int       `gorm:"not null;default:1" json:"version"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type WorkflowRevision struct {
	ID             uint64    `gorm:"primaryKey" json:"id"`
	TenantID       uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	WorkflowID     uint64    `gorm:"index;not null" json:"workflow_id"`
	Version        int       `gorm:"not null" json:"version"`
	PromptTemplate string    `gorm:"type:text" json:"prompt_template"`
	ChangedByName  string    `gorm:"size:64" json:"changed_by_name"`
	Note           string    `gorm:"size:255" json:"note"`
	CreatedAt      time.Time `json:"created_at"`
}

type WorkflowRun struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	WorkflowID    uint64     `gorm:"index;not null" json:"workflow_id"`
	RequirementID uint64     `gorm:"index;not null" json:"requirement_id"`
	ProjectID     uint64     `gorm:"index;not null" json:"project_id"`
	AgentID       string     `gorm:"size:64" json:"agent_id"`
	SessionName   string     `gorm:"size:128" json:"session_name"`
	Status        int        `gorm:"index;not null;default:1" json:"status"`
	TempMCPKeyID  uint64     `gorm:"not null;default:0" json:"temp_mcp_key_id"`
	LaneNo           int        `gorm:"not null;default:1" json:"lane_no"`
	SegmentNo        int        `gorm:"not null;default:1" json:"segment_no"`
	RepoIDsJSON      string     `gorm:"type:text" json:"-"`
	ContextPct       int        `gorm:"not null;default:0" json:"context_pct"`
	IsClosingLane    bool       `gorm:"not null;default:false" json:"is_closing_lane"`
	BlockKind        int        `gorm:"not null;default:0" json:"block_kind"` // 0 none, 1 auth, 2 env, 3 defect
	BlockReason   string     `gorm:"type:text" json:"block_reason"`
	ErrorMsg      string     `gorm:"type:text" json:"error_msg"`
	ResumeAfter   *time.Time `json:"resume_after"`
	StartedAt        *time.Time `json:"started_at"`
	EndedAt          *time.Time `json:"ended_at"`
	WorkflowName     string     `gorm:"-" json:"workflow_name,omitempty"`
	ProjectName      string     `gorm:"-" json:"project_name,omitempty"`
	RequirementTitle string     `gorm:"-" json:"requirement_title,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type RequirementTakeover struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64     `gorm:"index;not null" json:"requirement_id"`
	Kind          string     `gorm:"size:16;not null" json:"kind"` // human | bypass
	OwnerID       uint64     `gorm:"not null" json:"owner_id"`
	OwnerName     string     `gorm:"size:64" json:"owner_name"`
	Reason        string     `gorm:"size:500" json:"reason"`
	AgentID       string     `gorm:"size:64" json:"agent_id"`
	SessionName   string     `gorm:"size:128" json:"session_name"`
	Active        bool       `gorm:"index;not null;default:true" json:"active"`
	Escalated     bool       `gorm:"not null;default:false" json:"escalated"`
	EscalateNote  string     `gorm:"type:text" json:"escalate_note"`
	ReleasedMode  string     `gorm:"size:24" json:"released_mode"` // resume | restart | keep_paused
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
}

type BypassAuthRequest struct {
	ID               uint64     `gorm:"primaryKey" json:"id"`
	TenantID         uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID    uint64     `gorm:"index;not null" json:"requirement_id"`
	ProjectID        uint64     `gorm:"index;not null" json:"project_id"`
	TakeoverID       uint64     `gorm:"not null" json:"takeover_id"`
	SessionName      string     `gorm:"size:128" json:"session_name"`
	ItemsJSON        string     `gorm:"type:text" json:"items_json"`
	Status           string     `gorm:"size:24;default:'pending'" json:"status"` // pending | approved | partial | rejected
	ApprovedKeysJSON string     `gorm:"type:text" json:"approved_keys_json"`
	DecisionNote     string     `gorm:"size:500" json:"decision_note"`
	DecidedBy        uint64     `gorm:"not null;default:0" json:"decided_by"`
	DecidedAt        *time.Time `json:"decided_at"`
	CreatedAt        time.Time  `json:"created_at"`
}

type MCPKey struct {
	ID                uint64     `gorm:"primaryKey" json:"id"`
	TenantID          uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	UserID            uint64     `gorm:"index;not null" json:"user_id"`
	Name              string     `gorm:"size:128;not null" json:"name"`
	KeyPrefix         string     `gorm:"size:32;not null" json:"key_prefix"`
	KeyPlaintext      string     `gorm:"size:128;not null" json:"-"`
	KeyHash           string     `gorm:"size:128;uniqueIndex;not null" json:"-"`
	KeyType           string     `gorm:"size:24;not null;default:'normal'" json:"key_type"` // normal | admin | node | workflow_temp | bypass_temp | smartchat_temp
	Writable          bool       `gorm:"not null;default:false" json:"writable"`
	Enabled           bool       `gorm:"not null;default:true" json:"enabled"`
	RateLimitRPM      int        `gorm:"not null;default:6000" json:"rate_limit_rpm"`
	ScopeType         string     `gorm:"size:16;default:'all'" json:"scope_type"` // all | agents | groups | paths
	ScopeJSON         string     `gorm:"type:text" json:"scope_json"`
	ProjectIDsJSON    string     `gorm:"type:text" json:"-"`
	ProjectIDs        []uint64   `gorm:"-" json:"project_ids"`
	BoundReqID        uint64     `gorm:"not null;default:0" json:"bound_req_id"`
	BoundChatID       uint64     `gorm:"not null;default:0" json:"bound_chat_id"`
	BoundAgentID      string     `gorm:"size:64" json:"bound_agent_id"`
	AllowWorkflowEdit bool       `gorm:"not null;default:false" json:"allow_workflow_edit"`
	AllowSkillEdit    bool       `gorm:"not null;default:false" json:"allow_skill_edit"`
	ExpiresAt         *time.Time `json:"expires_at"`
	LastUsedAt        *time.Time `json:"last_used_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

// ==================== M4: Complex Parallel, Node Governance, IM & Metering ====================

type ComplexConfig struct {
	ID                 uint64    `gorm:"primaryKey" json:"id"`
	TenantID           uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID      uint64    `gorm:"uniqueIndex;not null" json:"requirement_id"`
	ContextLimitPct    int       `gorm:"not null;default:80" json:"context_limit_pct"`
	MaxParallelLanes   int       `gorm:"not null;default:3" json:"max_parallel_lanes"`
	MaxSubagents       int       `gorm:"not null;default:5" json:"max_subagents"`
	MaxSegments        int       `gorm:"not null;default:10" json:"max_segments"`
	BranchStrategy     int       `gorm:"not null;default:0" json:"branch_strategy"` // 0 req branch, 1 main merge
	CloseSessionOnDone bool      `gorm:"not null;default:true" json:"close_session_on_done"`
	PhaseStatus        string    `gorm:"size:24;default:'none'" json:"phase_status"` // none | running | wrapping | landing | halted | done
	UpdatedAt          time.Time `json:"updated_at"`
}

type ComplexHandoff struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID uint64     `gorm:"index;not null" json:"requirement_id"`
	LaneNo        int        `gorm:"not null;default:1" json:"lane_no"`
	SegmentNo     int        `gorm:"not null;default:1" json:"segment_no"`
	Reason        string     `gorm:"size:64" json:"reason"` // context_limit | quota_limit | manual | timed
	Summary       string     `gorm:"type:text" json:"summary"`
	CompletedJSON string     `gorm:"type:text" json:"completed_json"`
	TodoJSON      string     `gorm:"type:text" json:"todo_json"`
	NextStep      string     `gorm:"type:text" json:"next_step"`
	BranchName    string     `gorm:"size:128" json:"branch_name"`
	CommitSHA     string     `gorm:"size:64" json:"commit_sha"`
	ContextPct    int        `gorm:"not null;default:0" json:"context_pct"`
	ResumeAfter   *time.Time `json:"resume_after"`
	CreatedByName string     `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
}

type GlobalRuleVersion struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	VersionNo     int       `gorm:"not null" json:"version_no"`
	Fingerprint   string    `gorm:"size:64;not null" json:"fingerprint"`
	Content       string    `gorm:"type:text;not null" json:"content"`
	Source        int       `gorm:"not null;default:1" json:"source"` // 1 web, 2 node_capture, 3 promote
	SourceAgentID string    `gorm:"size:64" json:"source_agent_id"`
	Note          string    `gorm:"size:255" json:"note"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	IsCurrent     bool      `gorm:"index;not null;default:false" json:"is_current"`
	CreatedAt     time.Time `json:"created_at"`
}

type AgentRuleState struct {
	ID             uint64     `gorm:"primaryKey" json:"id"`
	TenantID       uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID        string     `gorm:"uniqueIndex;size:64;not null" json:"agent_id"`
	Joined         bool       `gorm:"not null;default:false" json:"joined"`
	SyncStatus     string     `gorm:"size:24;default:'unjoined'" json:"sync_status"` // synced | pending | unjoined | error
	CommonFP       string     `gorm:"size:64" json:"common_fp"`
	LocalContent   string     `gorm:"type:text" json:"local_content"`
	CommonContent  string     `gorm:"type:text" json:"common_content"`
	LoadedVerified bool       `gorm:"not null;default:false" json:"loaded_verified"`
	LastScannedAt  *time.Time `json:"last_scanned_at"`
}

type Skill struct {
	ID               uint64    `gorm:"primaryKey" json:"id"`
	TenantID         uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	Name             string    `gorm:"uniqueIndex:idx_tenant_skill;size:64;not null" json:"name"`
	Description      string    `gorm:"size:500" json:"description"`
	Category         string    `gorm:"size:32;default:'general'" json:"category"` // backend | frontend | testing | devops | security | general
	TechStacksJSON   string    `gorm:"type:text" json:"-"`
	TechStacks       []string  `gorm:"-" json:"tech_stacks"`
	TriggerHint      string    `gorm:"size:255" json:"trigger_hint"`
	LoadMode         string    `gorm:"size:16;default:'on_demand'" json:"load_mode"` // on_demand | always
	UsageCount       int64     `gorm:"not null;default:0" json:"usage_count"`
	Enabled          bool      `gorm:"not null;default:true" json:"enabled"`
	Deleted          bool      `gorm:"not null;default:false" json:"deleted"`
	CurrentVersionID uint64    `gorm:"not null;default:0" json:"current_version_id"`
	ScopeAll         bool      `gorm:"not null;default:true" json:"scope_all"`
	ScopeAgentIDs    []string  `gorm:"-" json:"scope_agent_ids"`
	ScopeAgentJSON   string    `gorm:"type:text" json:"-"`
	Targets          []string  `gorm:"-" json:"targets"` // claude | codex
	TargetsJSON      string    `gorm:"type:text" json:"-"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// ProjectSkill binds a global Skill to a specific project with optional load-mode override, version pin, and project note.
type ProjectSkill struct {
	ID               uint64    `gorm:"primaryKey" json:"id"`
	TenantID         uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID        uint64    `gorm:"uniqueIndex:idx_proj_skill;not null" json:"project_id"`
	SkillID          uint64    `gorm:"uniqueIndex:idx_proj_skill;not null" json:"skill_id"`
	Enabled          bool      `gorm:"not null;default:true" json:"enabled"`
	LoadModeOverride string    `gorm:"size:16;default:''" json:"load_mode_override"` // "" (inherit) | on_demand | always
	PinnedVersionID  uint64    `gorm:"not null;default:0" json:"pinned_version_id"`  // 0 = always follow latest
	CustomNote       string    `gorm:"type:text" json:"custom_note"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// GitCredential stores AES-256-GCM encrypted PAT / SSH deploy keys for private Git repositories.
type GitCredential struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	AuthType    string    `gorm:"size:24;not null;default:'pat_https'" json:"auth_type"` // pat_https | ssh_key
	HostPattern string    `gorm:"size:128" json:"host_pattern"`
	Username    string    `gorm:"size:128" json:"username"`
	SecretEnc   string    `gorm:"type:text;not null" json:"-"`
	SecretMask  string    `gorm:"-" json:"secret_mask"`
	Remark      string    `gorm:"size:255" json:"remark"`
	CreatedBy   uint64    `gorm:"not null;default:0" json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// CodeReviewRequest represents an in-platform lightweight PR/Merge approval gate for a requirement branch.
type CodeReviewRequest struct {
	ID                  uint64     `gorm:"primaryKey" json:"id"`
	TenantID            uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID           uint64     `gorm:"index;not null" json:"project_id"`
	RequirementID       uint64     `gorm:"index;not null" json:"requirement_id"`
	SourceBranch        string     `gorm:"size:128;not null" json:"source_branch"`
	TargetBranch        string     `gorm:"size:128;not null" json:"target_branch"`
	DiffSummary         string     `gorm:"type:text" json:"diff_summary"`
	DiffPreview         string     `gorm:"type:text" json:"diff_preview"`
	ChangedFilesJSON    string     `gorm:"type:text" json:"-"`
	ChangedFiles        []string   `gorm:"-" json:"changed_files"`
	Status              string     `gorm:"size:24;not null;default:'pending'" json:"status"` // pending | approved | changes_requested | merged
	ReviewerID          uint64     `gorm:"not null;default:0" json:"reviewer_id"`
	ReviewerName        string     `gorm:"size:64" json:"reviewer_name"`
	ReviewComment       string     `gorm:"type:text" json:"review_comment"`
	PreMergeCheckOutput string     `gorm:"type:text" json:"pre_merge_check_output"`
	CreatedBy           uint64     `gorm:"not null;default:0" json:"created_by"`
	CreatedByName       string     `gorm:"size:64" json:"created_by_name"`
	ReviewedAt          *time.Time `json:"reviewed_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type SkillVersion struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	SkillID       uint64    `gorm:"index;not null" json:"skill_id"`
	VersionNo     int       `gorm:"not null" json:"version_no"`
	Fingerprint   string    `gorm:"size:64" json:"fingerprint"`
	SkillMD       string    `gorm:"type:text;not null" json:"skill_md"`
	FilesJSON     string    `gorm:"type:text" json:"files_json"` // map[path]content
	Source        string    `gorm:"size:32;default:'web'" json:"source"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

type NodeEnvVar struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"uniqueIndex:idx_env_proj_name;not null;default:0" json:"project_id"` // 0 = global.env
	Name          string    `gorm:"uniqueIndex:idx_env_proj_name;size:128;not null" json:"name"`
	Value         string    `gorm:"type:text" json:"-"`
	Description   string    `gorm:"size:500" json:"description"`
	NodeScope     int       `gorm:"not null;default:0" json:"node_scope"` // 0 all, 1 selected
	NodeIDsJSON   string    `gorm:"type:text" json:"-"`
	NodeIDs       []string  `gorm:"-" json:"node_ids"`
	OverridesJSON string    `gorm:"type:text" json:"-"` // map[agent_id]value
	UpdatedBy     uint64    `gorm:"not null;default:0" json:"updated_by"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type AgentEnvState struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	TenantID        uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID         string     `gorm:"uniqueIndex;size:64;not null" json:"agent_id"`
	SyncStatus      string     `gorm:"size:24;default:'pending'" json:"sync_status"` // synced | pending | drifted | error
	DriftedVarsJSON string     `gorm:"type:text" json:"drifted_vars_json"`
	LastScannedAt   *time.Time `json:"last_scanned_at"`
}

type IMMentionRule struct {
	FromUserName string `json:"from_user_name"`
	ToMention    string `json:"to_mention"`
	Note         string `json:"note,omitempty"`
}

type IMChannel struct {
	ID                   uint64          `gorm:"primaryKey" json:"id"`
	TenantID             uint64          `gorm:"index;not null;default:1" json:"tenant_id"`
	OwnerUserID          uint64          `gorm:"index;not null;default:0" json:"owner_user_id"` // 0 = global/project channel, >0 = personal channel
	Name                 string          `gorm:"size:128;not null" json:"name"`
	Platform             string          `gorm:"size:24;not null" json:"platform"` // feishu | dingtalk
	Mode                 string          `gorm:"size:24;not null;default:'webhook'" json:"mode"` // webhook | bot_ws
	WebhookURL           string          `gorm:"size:512" json:"webhook_url"`
	WebhookSecret        string          `gorm:"size:256" json:"-"`
	Keyword              string          `gorm:"size:64" json:"keyword"`
	AppID                string          `gorm:"size:128" json:"app_id"`
	AppSecret            string          `gorm:"size:256" json:"-"`
	Enabled              bool            `gorm:"not null;default:true" json:"enabled"`
	ProjectIDsJSON       string          `gorm:"type:text" json:"-"`
	ProjectIDs           []uint64        `gorm:"-" json:"project_ids"`
	EventsJSON           string          `gorm:"type:text" json:"-"`
	Events               []string        `gorm:"-" json:"events"`
	MentionRulesJSON     string          `gorm:"type:text" json:"-"`
	MentionRules         []IMMentionRule `gorm:"-" json:"mention_rules"`
	DefaultChatProjectID uint64          `gorm:"not null;default:0" json:"default_chat_project_id"`
	LastStatus           string          `gorm:"size:32;default:'idle'" json:"last_status"`
	LastError            string          `gorm:"size:500" json:"last_error"`
	LastActiveAt         *time.Time      `json:"last_active_at"`
	CreatedBy            uint64          `gorm:"not null;default:0" json:"created_by"`
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

type AgentPlanQuota struct {
	ID                uint64     `gorm:"primaryKey" json:"id"`
	TenantID          uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID           string     `gorm:"uniqueIndex:idx_agent_acct;size:64;not null" json:"agent_id"`
	AccountEmail      string     `gorm:"uniqueIndex:idx_agent_acct;size:128;not null" json:"account_email"`
	PlanTier          string     `gorm:"size:32;default:'Max'" json:"plan_tier"`
	Window5hPct       float64    `gorm:"not null;default:0" json:"window_5h_pct"`
	Window5hResetAt   *time.Time `json:"window_5h_reset_at"`
	Window7dPct       float64    `gorm:"not null;default:0" json:"window_7d_pct"`
	Window7dResetAt   *time.Time `json:"window_7d_reset_at"`
	ExtraUsageEnabled bool       `gorm:"not null;default:false" json:"extra_usage_enabled"`
	LoginExpired      bool       `gorm:"not null;default:false" json:"login_expired"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type TermLogRecord struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID     string    `gorm:"index;size:64;not null" json:"agent_id"`
	SessionName string    `gorm:"index;size:64;not null" json:"session_name"`
	Direction   string    `gorm:"size:8;not null" json:"direction"` // in | out
	Content     string    `gorm:"type:text" json:"content"`
	RecordedAt  time.Time `gorm:"index" json:"recorded_at"`
}

type AgentMetricRecord struct {
	ID          uint64    `gorm:"primaryKey" json:"id"`
	TenantID    uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	AgentID     string    `gorm:"index;size:64;not null" json:"agent_id"`
	CPUPercent  float64   `json:"cpu_percent"`
	MemPercent  float64   `json:"mem_percent"`
	DiskPercent float64   `json:"disk_percent"`
	PTYCount    int       `json:"pty_count"`
	RTTMs       int64     `json:"rtt_ms"`
	RecordedAt  time.Time `gorm:"index" json:"recorded_at"`
}

// ==================== M5: Test Reports & Multi-Environment Delivery ====================

type TestCheckItem struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

type RequirementTestReport struct {
	ID              uint64          `gorm:"primaryKey" json:"id"`
	TenantID        uint64          `gorm:"index;not null;default:1" json:"tenant_id"`
	RequirementID   uint64          `gorm:"index;not null" json:"requirement_id"`
	ProjectID       uint64          `gorm:"index;not null" json:"project_id"`
	WorkflowRunID   uint64          `gorm:"not null;default:0" json:"workflow_run_id"`
	Status          string          `gorm:"size:24;not null;default:'passed'" json:"status"` // passed | failed | partial
	Summary         string          `gorm:"size:500" json:"summary"`
	Command         string          `gorm:"size:500" json:"command"`
	PassedCount     int             `gorm:"not null;default:0" json:"passed_count"`
	FailedCount     int             `gorm:"not null;default:0" json:"failed_count"`
	SkippedCount    int             `gorm:"not null;default:0" json:"skipped_count"`
	DurationMs      int64           `gorm:"not null;default:0" json:"duration_ms"`
	OutputLog       string          `gorm:"type:text" json:"output_log"`
	ChecksJSON      string          `gorm:"type:text" json:"-"`
	Checks          []TestCheckItem `gorm:"-" json:"checks"`
	ScreenshotsJSON string          `gorm:"type:text" json:"-"`
	Screenshots     []string        `gorm:"-" json:"screenshots"`
	CreatedByName   string          `gorm:"size:64" json:"created_by_name"`
	CreatedAt       time.Time       `gorm:"index" json:"created_at"`
}

type ProjectEnvironment struct {
	ID                 uint64     `gorm:"primaryKey" json:"id"`
	TenantID           uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID          uint64     `gorm:"index;not null" json:"project_id"`
	Name               string     `gorm:"size:64;not null" json:"name"`
	EnvType            string     `gorm:"size:24;not null;default:'test'" json:"env_type"`       // test | staging | prod
	DeployMode         string     `gorm:"size:24;not null;default:'agent_cmd'" json:"deploy_mode"` // agent_cmd | ssh_cmd | webhook
	AgentID            string     `gorm:"size:64" json:"agent_id"`
	SessionName        string     `gorm:"size:128" json:"session_name"`
	DeployCmd          string     `gorm:"type:text" json:"deploy_cmd"`
	StopCmd            string     `gorm:"type:text" json:"stop_cmd"`
	RollbackCmd        string     `gorm:"type:text" json:"rollback_cmd"`
	HealthURL          string     `gorm:"size:512" json:"health_url"`
	AccessURL          string     `gorm:"size:512" json:"access_url"`
	SSHHost            string     `gorm:"size:255" json:"ssh_host"`
	SSHPort            int        `gorm:"not null;default:22" json:"ssh_port"`
	SSHUser            string     `gorm:"size:64" json:"ssh_user"`
	SSHPassword        string     `gorm:"size:255" json:"-"`
	SSHPasswordSet     bool       `gorm:"-" json:"ssh_password_set"`
	WebhookURL         string     `gorm:"size:512" json:"webhook_url"`
	AutoDeployOnStatus int        `gorm:"not null;default:0" json:"auto_deploy_on_status"` // 0 off, 4 testing, 5 completed
	LastStatus         string     `gorm:"size:24;default:'unknown'" json:"last_status"`    // unknown | deploying | healthy | failed | stopped
	LastMessage        string     `gorm:"type:text" json:"last_message"`
	LastDeployedAt     *time.Time `json:"last_deployed_at"`
	Sort               int        `gorm:"not null;default:10" json:"sort"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type DeploymentRecord struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	TenantID        uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID       uint64     `gorm:"index;not null" json:"project_id"`
	EnvID           uint64     `gorm:"index;not null" json:"env_id"`
	EnvName         string     `gorm:"size:64" json:"env_name"`
	EnvType         string     `gorm:"size:24" json:"env_type"`
	RequirementID   uint64     `gorm:"index;not null;default:0" json:"requirement_id"`
	EpicID          uint64     `gorm:"index;not null;default:0" json:"epic_id"`
	VersionTag      string     `gorm:"size:64" json:"version_tag"`
	ReleaseNoteMD   string     `gorm:"type:text" json:"release_note_md"`
	Action          string     `gorm:"size:24;not null;default:'deploy'" json:"action"` // deploy | rollback | stop
	Status          string     `gorm:"size:24;not null;default:'running'" json:"status"` // running | success | failed
	GitCommit       string     `gorm:"size:64" json:"git_commit"`
	OutputLog       string     `gorm:"type:text" json:"output_log"`
	TriggeredByName string     `gorm:"size:64" json:"triggered_by_name"`
	StartedAt       time.Time  `gorm:"index" json:"started_at"`
	EndedAt         *time.Time `json:"ended_at"`
}

// ==================== M6: QA Center & Automated Test Repository ====================

type TestSuite struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"index;not null" json:"project_id"`
	Name          string    `gorm:"size:128;not null" json:"name"`
	Description   string    `gorm:"size:500" json:"description"`
	IsSmoke       bool      `gorm:"not null;default:false" json:"is_smoke"`
	Sort          int       `gorm:"not null;default:10" json:"sort"`
	CaseCount     int64     `gorm:"-" json:"case_count"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type TestCase struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64     `gorm:"index;not null" json:"project_id"`
	SuiteID       uint64     `gorm:"index;not null;default:0" json:"suite_id"`
	Name          string     `gorm:"size:200;not null" json:"name"`
	CaseType      string     `gorm:"size:24;not null;default:'api'" json:"case_type"` // api | unit | e2e | manual
	Priority      string     `gorm:"size:8;not null;default:'P1'" json:"priority"`    // P0 | P1 | P2
	Description   string     `gorm:"type:text" json:"description"`
	ConfigJSON    string     `gorm:"type:text" json:"config_json"`
	SourceReqID   uint64     `gorm:"index;not null;default:0" json:"source_req_id"`
	ReviewStatus  string     `gorm:"size:24;not null;default:'approved'" json:"review_status"` // approved | pending
	Enabled       bool       `gorm:"not null;default:true" json:"enabled"`
	Sort          int        `gorm:"not null;default:10" json:"sort"`
	LastStatus    string     `gorm:"size:24;default:'untested'" json:"last_status"` // untested | passed | failed | skipped
	LastRunAt     *time.Time `json:"last_run_at"`
	CreatedByName string     `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type TestFixture struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"index;not null" json:"project_id"`
	Name          string    `gorm:"size:128;not null" json:"name"`
	Category      string    `gorm:"size:24;not null;default:'env'" json:"category"` // account | env | dataset | doc
	KeyName       string    `gorm:"size:64" json:"key_name"`
	Content       string    `gorm:"type:text" json:"content"`
	Description   string    `gorm:"size:500" json:"description"`
	Enabled       bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedByName string    `gorm:"size:64" json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type TestRun struct {
	ID              uint64     `gorm:"primaryKey" json:"id"`
	TenantID        uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID       uint64     `gorm:"index;not null" json:"project_id"`
	SuiteID         uint64     `gorm:"not null;default:0" json:"suite_id"`
	SuiteName       string     `gorm:"size:128" json:"suite_name"`
	RequirementID   uint64     `gorm:"index;not null;default:0" json:"requirement_id"`
	TriggerSource   string     `gorm:"size:24;default:'manual'" json:"trigger_source"` // manual | auto_gate | ai
	AgentID         string     `gorm:"size:64" json:"agent_id"`
	BaseURL         string     `gorm:"size:512" json:"base_url"`
	Status          string     `gorm:"size:24;not null;default:'running'" json:"status"` // running | passed | failed
	TotalCount          int        `gorm:"not null;default:0" json:"total_count"`
	PassedCount         int        `gorm:"not null;default:0" json:"passed_count"`
	FailedCount         int        `gorm:"not null;default:0" json:"failed_count"`
	NewFailedCount      int        `gorm:"not null;default:0" json:"new_failed_count"`
	ExistingFailedCount int        `gorm:"not null;default:0" json:"existing_failed_count"`
	SkippedCount        int        `gorm:"not null;default:0" json:"skipped_count"`
	GateDecision        string     `gorm:"size:24;default:''" json:"gate_decision"` // passed | observed | blocked | skipped
	DurationMs      int64      `gorm:"not null;default:0" json:"duration_ms"`
	ScreenshotsJSON string     `gorm:"type:text" json:"-"`
	Screenshots     []string   `gorm:"-" json:"screenshots"`
	Summary         string     `gorm:"size:500" json:"summary"`
	TriggeredByName string     `gorm:"size:64" json:"triggered_by_name"`
	StartedAt       time.Time  `gorm:"index" json:"started_at"`
	EndedAt         *time.Time `json:"ended_at"`
}

type TestRunItem struct {
	ID              uint64    `gorm:"primaryKey" json:"id"`
	TenantID        uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	RunID           uint64    `gorm:"index;not null" json:"run_id"`
	CaseID          uint64    `gorm:"not null;default:0" json:"case_id"`
	CaseName        string    `gorm:"size:200" json:"case_name"`
	CaseType        string    `gorm:"size:24" json:"case_type"`
	Status          string    `gorm:"size:24" json:"status"`
	FailureKind     string    `gorm:"size:24;default:''" json:"failure_kind"` // "" | new | existing
	DurationMs      int64     `gorm:"not null;default:0" json:"duration_ms"`
	StatusCode      int       `gorm:"not null;default:0" json:"status_code"`
	RequestInfo     string    `gorm:"size:512" json:"request_info"`
	ResponseSnippet string    `gorm:"type:text" json:"response_snippet"`
	AssertionsJSON  string    `gorm:"type:text" json:"assertions_json"`
	ScreenshotsJSON string    `gorm:"type:text" json:"-"`
	Screenshots     []string  `gorm:"-" json:"screenshots"`
	OutputLog       string    `gorm:"type:text" json:"output_log"`
	ErrorMsg        string    `gorm:"type:text" json:"error_msg"`
	CreatedAt       time.Time `json:"created_at"`
}

// ==================== M7: Project Panorama PRD & Epic Planning ====================

type ProjectDoc struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64    `gorm:"index;not null" json:"project_id"`
	Title         string    `gorm:"size:200;not null" json:"title"`
	DocType       string    `gorm:"size:32;not null;default:'prd'" json:"doc_type"` // overview | business_flow | modules | architecture | roadmap | prd
	ContentMD     string    `gorm:"type:text" json:"content_md"`
	Version       int       `gorm:"not null;default:1" json:"version"`
	PinnedToAI    bool      `gorm:"not null;default:true" json:"pinned_to_ai"`
	Sort          int       `gorm:"not null;default:10" json:"sort"`
	UpdatedByName string    `gorm:"size:64" json:"updated_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ProjectDocRevision struct {
	ID            uint64    `gorm:"primaryKey" json:"id"`
	TenantID      uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	DocID         uint64    `gorm:"index;not null" json:"doc_id"`
	Version       int       `gorm:"not null" json:"version"`
	Title         string    `gorm:"size:200" json:"title"`
	ContentMD     string    `gorm:"type:text" json:"content_md"`
	ChangeNote    string    `gorm:"size:500" json:"change_note"`
	ChangedByName string    `gorm:"size:64" json:"changed_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

type ProjectEpic struct {
	ID             uint64     `gorm:"primaryKey" json:"id"`
	TenantID       uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID      uint64     `gorm:"index;not null" json:"project_id"`
	DocID          uint64     `gorm:"not null;default:0" json:"doc_id"`
	Title          string     `gorm:"size:200;not null" json:"title"`
	VersionTag     string     `gorm:"size:64" json:"version_tag"`
	GoalMD         string     `gorm:"type:text" json:"goal_md"`
	Status         string     `gorm:"size:24;not null;default:'planning'" json:"status"` // planning | in_progress | completed | archived
	Priority       string     `gorm:"size:8;not null;default:'P1'" json:"priority"`      // P0 | P1 | P2
	TargetDate     string     `gorm:"size:32" json:"target_date"`
	Sort           int        `gorm:"not null;default:10" json:"sort"`
	CreatedByName  string     `gorm:"size:64" json:"created_by_name"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	// Aggregated runtime stats
	TotalReqs       int     `gorm:"-" json:"total_reqs"`
	CompletedReqs   int     `gorm:"-" json:"completed_reqs"`
	InDevReqs       int     `gorm:"-" json:"in_dev_reqs"`
	TestingReqs     int     `gorm:"-" json:"testing_reqs"`
	TotalPoints     float64 `gorm:"-" json:"total_points"`
	ProgressPercent int     `gorm:"-" json:"progress_percent"`
	TotalCostCNY    float64 `gorm:"-" json:"total_cost_cny"`
}

// AsyncJob tracks long-running background AI & QA operations so HTTP requests return immediately
// and users never lose results on page refresh, navigation, or network hiccups.
type AsyncJob struct {
	ID            uint64     `gorm:"primaryKey" json:"id"`
	TenantID      uint64     `gorm:"index;not null;default:1" json:"tenant_id"`
	ProjectID     uint64     `gorm:"index;not null;default:0" json:"project_id"`
	Kind          string     `gorm:"size:64;index;not null" json:"kind"` // ai_decompose | ai_bootstrap_prd | prd_sync | qa_ai_gen | qa_run
	Title         string     `gorm:"size:256;not null" json:"title"`
	Status        string     `gorm:"size:24;index;not null;default:'running'" json:"status"` // running | succeeded | failed
	ProgressMsg   string     `gorm:"size:512" json:"progress_msg"`
	ResultJSON    string     `gorm:"type:text" json:"-"`
	Result        any        `gorm:"-" json:"result,omitempty"`
	ErrorMsg      string     `gorm:"type:text" json:"error_msg"`
	TargetPath    string     `gorm:"size:256" json:"target_path"`
	CreatedBy     uint64     `json:"created_by"`
	CreatedByName string     `gorm:"size:64" json:"created_by_name"`
	StartedAt     time.Time  `gorm:"index" json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// UserFilterPreset persists per-user saved filter presets on Kanban/List views.
type UserFilterPreset struct {
	ID         uint64    `gorm:"primaryKey" json:"id"`
	TenantID   uint64    `gorm:"index;not null;default:1" json:"tenant_id"`
	UserID     uint64    `gorm:"index;not null" json:"user_id"`
	Scope      string    `gorm:"size:24;index;not null;default:'board'" json:"scope"` // board | list
	Name       string    `gorm:"size:64;not null" json:"name"`
	ConfigJSON string    `gorm:"type:text;not null" json:"config_json"`
	IsDefault  bool      `gorm:"not null;default:false" json:"is_default"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
