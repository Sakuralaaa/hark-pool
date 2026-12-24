package model

import "time"

const (
	AccountRoleCommander = "commander"
	AccountRoleWorker    = "worker"

	AccountStatusPending  = "pending"
	AccountStatusHealthy  = "healthy"
	AccountStatusExpired  = "expired"
	AccountStatusError    = "error"
	AccountStatusDisabled = "disabled"

	TaskStatusQueued                = "queued"
	TaskStatusDispatched            = "dispatched"
	TaskStatusRunning               = "running"
	TaskStatusDone                  = "done"
	TaskStatusAwaitingClarification = "awaiting_clarification"
	TaskStatusFailed                = "failed"
	TaskStatusCancelled             = "cancelled"

	TaskSourceCommanderMCP = "commander_mcp"
	TaskSourceLocalAPI     = "local_api"
	TaskSourcePanel        = "panel"

	ScopeCommander    = "commander"
	ScopeLocal        = "local"
	ScopeWorkerSubmit = "worker_submit"

	// Granular composable API permissions
	PermPoolRead       = "pool:read"
	PermTasksDispatch  = "tasks:dispatch"
	PermProjectsCreate = "projects:create"
	PermFilesUpload    = "files:upload"
	PermTasksSubmit    = "tasks:submit"
)

var AllPermissions = []string{
	PermPoolRead,
	PermTasksDispatch,
	PermProjectsCreate,
	PermFilesUpload,
	PermTasksSubmit,
}

func LegacyScopeToPermissions(scope string) []string {
	switch scope {
	case ScopeCommander:
		return []string{PermPoolRead, PermTasksDispatch, PermProjectsCreate}
	case ScopeLocal:
		return []string{PermPoolRead, PermTasksDispatch, PermProjectsCreate, PermFilesUpload}
	case ScopeWorkerSubmit:
		return []string{PermTasksSubmit}
	default:
		return nil
	}
}

type RuntimeSettings struct {
	Initialized                  bool   `json:"initialized"`
	PublicBaseURL                string `json:"public_base_url"`
	AccountConcurrency           int    `json:"account_concurrency"`
	TaskTimeoutSeconds           int    `json:"task_timeout_seconds"`
	QuotaMinDailyPct             int    `json:"quota_min_daily_pct"`
	QuotaMinMonthlyPct           int    `json:"quota_min_monthly_pct"`
	KeepaliveIntervalMinutes     int    `json:"keepalive_interval_minutes"`
	SyncIntervalMinutes          int    `json:"sync_interval_minutes"`
	PollMinSeconds               int    `json:"poll_min_seconds"`
	PollMaxSeconds               int    `json:"poll_max_seconds"`
	MaxTaskRetries               int    `json:"max_task_retries"`
	ProjectRotateMsgThreshold    int    `json:"project_rotate_msg_threshold"`
	FileURLTTLMinutes            int    `json:"file_url_ttl_minutes"`
	HarkBaseURL                  string `json:"hark_base_url"`
	Timezone                     string `json:"timezone"`
}

func DefaultSettings() RuntimeSettings {
	return RuntimeSettings{
		Initialized:               false,
		PublicBaseURL:             "",
		AccountConcurrency:        1,
		TaskTimeoutSeconds:        1800,
		QuotaMinDailyPct:          5,
		QuotaMinMonthlyPct:        5,
		KeepaliveIntervalMinutes:  360,
		SyncIntervalMinutes:       10,
		PollMinSeconds:            10,
		PollMaxSeconds:            20,
		MaxTaskRetries:            2,
		ProjectRotateMsgThreshold: 80,
		FileURLTTLMinutes:         120,
		HarkBaseURL:               "https://app.hark.com",
		Timezone:                  "Asia/Shanghai",
	}
}

type Account struct {
	ID                  string   `json:"id"`
	Alias               string   `json:"alias"`
	Role                string   `json:"role"`
	Specialty           []string `json:"specialty"`
	Description         string   `json:"description"`
	Email               string   `json:"email"`
	HarkUserID          string   `json:"hark_user_id"`
	MainConversationID  string   `json:"main_conversation_id"`
	Status              string   `json:"status"`
	StatusMessage       string   `json:"status_message"`
	Enabled             bool     `json:"enabled"`
	PlanName            string   `json:"plan_name"`
	DailyUsed           int64    `json:"daily_used"`
	DailyLimit          int64    `json:"daily_limit"`
	DailyRemainingPct   int      `json:"daily_remaining_pct"`
	DailyResetsAt       string   `json:"daily_resets_at"`
	MonthlyUsed         int64    `json:"monthly_used"`
	MonthlyLimit        int64    `json:"monthly_limit"`
	MonthlyRemainingPct int      `json:"monthly_remaining_pct"`
	MonthlyResetsAt     string   `json:"monthly_resets_at"`
	LastKeepaliveAt     *int64   `json:"last_keepalive_at"`
	LastSyncAt          *int64   `json:"last_sync_at"`
	CreatedAt           int64    `json:"created_at"`
	UpdatedAt           int64    `json:"updated_at"`

	// Computed fields (not stored in accounts table)
	ProjectCount int `json:"project_count,omitempty"`
	ActiveTasks  int `json:"active_tasks,omitempty"`
	Busy         bool `json:"busy"`
}

// AccountSecrets holds encrypted credentials for internal DB read/write only.
// Never serialized to JSON.
type AccountSecrets struct {
	AccountID        string
	CookieCiphertext []byte
	CookieNonce      []byte
}

type Project struct {
	ID                 string   `json:"id"`
	AccountID          string   `json:"account_id"`
	AccountAlias       string   `json:"account_alias,omitempty"`
	HarkConversationID string   `json:"hark_conversation_id"`
	Title              string   `json:"title"`
	Kind               string   `json:"kind"` // "main" | "project"
	RoleTags           []string `json:"role_tags"`
	Archived           bool     `json:"archived"`
	BusyTaskID         string   `json:"busy_task_id,omitempty"`
	MessageCount       int      `json:"message_count"`
	TaskCount          int      `json:"task_count"`
	LastTaskAt         *int64   `json:"last_task_at"`
	LastSyncedAt       *int64   `json:"last_synced_at"`
	CreatedAt          int64    `json:"created_at"`
	UpdatedAt          int64    `json:"updated_at"`
}

func (p Project) Busy() bool {
	return p.BusyTaskID != ""
}

type Task struct {
	ID                     string   `json:"id"`
	IdempotencyKey         string   `json:"idempotency_key,omitempty"`
	Source                 string   `json:"source"`
	Title                  string   `json:"title"`
	Brief                  string   `json:"brief"`
	RequestedAccount       string   `json:"requested_account,omitempty"`
	RequestedProject       string   `json:"requested_project,omitempty"`
	RequestedRole          string   `json:"requested_role,omitempty"`
	Priority               int      `json:"priority"`
	Status                 string   `json:"status"`
	AssignedAccountID      string   `json:"assigned_account_id,omitempty"`
	AssignedAccountAlias   string   `json:"assigned_account_alias,omitempty"`
	AssignedProjectID      string   `json:"assigned_project_id,omitempty"`
	AssignedProjectTitle   string   `json:"assigned_project_title,omitempty"`
	HarkConversationID     string   `json:"hark_conversation_id,omitempty"`
	LastUserMessageID      string   `json:"last_user_message_id,omitempty"`
	LastAssistantMessageID string   `json:"last_assistant_message_id,omitempty"`
	ResultSource           string   `json:"result_source,omitempty"`
	ResultSummary          string   `json:"result_summary,omitempty"`
	ResultText             string   `json:"result_text,omitempty"`
	ClarificationQuestion  string   `json:"clarification_question,omitempty"`
	ErrorMessage           string   `json:"error_message,omitempty"`
	RetryCount             int      `json:"retry_count"`
	TimeoutSeconds         int      `json:"timeout_seconds"`
	InputFileIDs           []string `json:"input_file_ids,omitempty"`
	OutputFileIDs          []string `json:"output_file_ids,omitempty"`
	CreatedAt              int64    `json:"created_at"`
	DispatchedAt           *int64   `json:"dispatched_at,omitempty"`
	StartedAt              *int64   `json:"started_at,omitempty"`
	CompletedAt            *int64   `json:"completed_at,omitempty"`
	UpdatedAt              int64    `json:"updated_at"`
}

func (t Task) IsTerminal() bool {
	switch t.Status {
	case TaskStatusDone, TaskStatusFailed, TaskStatusCancelled:
		return true
	default:
		return false
	}
}

func (t Task) IsWaitStop() bool {
	return t.IsTerminal() || t.Status == TaskStatusAwaitingClarification
}

type TaskEvent struct {
	ID        int64  `json:"id"`
	TaskID    string `json:"task_id"`
	EventType string `json:"event_type"`
	Detail    string `json:"detail"`
	CreatedAt int64  `json:"created_at"`
}

type FileRecord struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
	AccountID    string `json:"account_id,omitempty"`
	Direction    string `json:"direction"` // "upload" | "output"
	OriginalName string `json:"original_name"`
	StoredName   string `json:"-"`
	MediaType    string `json:"media_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256,omitempty"`
	DownloadURL  string `json:"download_url,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

type APIKey struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Prefix         string   `json:"prefix"`
	KeyHash        string   `json:"-"`
	Scope          string   `json:"scope"`
	Permissions    []string `json:"permissions"`
	BoundAccountID string   `json:"bound_account_id,omitempty"`
	Revoked        bool     `json:"revoked"`
	LastUsedAt     *int64   `json:"last_used_at"`
	CreatedAt      int64    `json:"created_at"`
}

func (k APIKey) EffectivePermissions() []string {
	if len(k.Permissions) > 0 {
		return k.Permissions
	}
	return LegacyScopeToPermissions(k.Scope)
}

func (k APIKey) HasPermission(perm string) bool {
	for _, p := range k.EffectivePermissions() {
		if p == perm {
			return true
		}
	}
	return false
}

func NowUnix() int64 {
	return time.Now().Unix()
}
