package models

import (
	"encoding/json"
	"time"
)

const (
	HardeningOSLinux   = "linux"
	HardeningOSWindows = "windows"

	HardeningPending    = "pending"
	HardeningStaging    = "staging"
	HardeningVerifying  = "verifying"
	HardeningConfirmed  = "confirmed"
	HardeningRolledBack = "rolled_back"
	HardeningFailed     = "failed"

	HardeningModePort      = "port"
	HardeningModeSSHRepair = "ssh_repair"
	HardeningModePassword  = "password"
	HardeningModeFull      = "full"
	HardeningModeRDP       = "rdp"
)

type HardeningPolicy struct {
	ID          int64  `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:128;not null" json:"name"`
	Scope       string `gorm:"size:32;not null;default:global" json:"scope"`
	GroupName   string `gorm:"size:128;not null;default:''" json:"group_name"`
	Description string `gorm:"size:512;not null;default:''" json:"description"`

	Enabled bool `gorm:"not null;default:true" json:"enabled"`

	IsDefault bool `gorm:"not null;default:false" json:"is_default"`

	DefaultSSHPort int `gorm:"not null;default:2222" json:"default_ssh_port"`
	DefaultRDPPort int `gorm:"not null;default:3390" json:"default_rdp_port"`

	AllowedCIDRs json.RawMessage `gorm:"column:allowed_cidrs;type:jsonb;not null;default:'[]'" json:"allowed_cidrs"`

	RepairSSHLogin bool `gorm:"not null;default:true" json:"repair_ssh_login"`

	ChangePassword bool `gorm:"not null;default:false" json:"change_password"`

	PasswordLength int `gorm:"not null;default:24" json:"password_length"`

	PasswordRequireUpper  bool `gorm:"not null;default:true" json:"password_require_upper"`
	PasswordRequireLower  bool `gorm:"not null;default:true" json:"password_require_lower"`
	PasswordRequireDigit  bool `gorm:"not null;default:true" json:"password_require_digit"`
	PasswordRequireSymbol bool `gorm:"not null;default:true" json:"password_require_symbol"`

	WatchdogTimeoutSeconds int `gorm:"not null;default:240" json:"watchdog_timeout_seconds"`

	CreatedBy *int64 `json:"created_by"`
	UpdatedBy *int64 `json:"updated_by"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (HardeningPolicy) TableName() string {
	return "hardening_policies"
}

type HardeningStepLog struct {
	Step       string    `json:"step"`
	Status     string    `json:"status"`
	Message    string    `json:"message"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMS int64     `json:"duration_ms,omitempty"`
}

type HardeningJob struct {
	ID      int64  `gorm:"primaryKey" json:"id"`
	JobUUID string `gorm:"type:uuid;not null;uniqueIndex" json:"job_uuid"`

	AssetID int64  `gorm:"not null;index" json:"asset_id"`
	OSType  string `gorm:"size:16;not null" json:"os_type"`
	Mode    string `gorm:"size:32;not null" json:"mode"`

	Status string `gorm:"size:32;not null;default:pending;index" json:"status"`

	OriginalPort int `gorm:"not null" json:"original_port"`
	TargetPort   int `gorm:"not null" json:"target_port"`

	AllowedCIDRs json.RawMessage `gorm:"column:allowed_cidrs;type:jsonb;not null;default:'[]'" json:"allowed_cidrs"`

	PolicyID *int64 `json:"policy_id"`

	RepairSSHLogin bool `gorm:"not null;default:false" json:"repair_ssh_login"`
	ChangePassword bool `gorm:"not null;default:false" json:"change_password"`

	WatchdogTimeoutSeconds int `gorm:"not null;default:240" json:"watchdog_timeout_seconds"`

	CredentialSynced bool `gorm:"not null;default:false" json:"credential_synced"`
	AssetPortSynced  bool `gorm:"not null;default:false" json:"asset_port_synced"`

	PasswordChanged bool `gorm:"not null;default:false" json:"password_changed"`

	RollbackAvailable bool `gorm:"not null;default:false" json:"rollback_available"`

	RemoteTransactionID string `gorm:"size:128;not null;default:''" json:"remote_transaction_id"`

	RemoteScriptHash string `gorm:"size:128;not null;default:''" json:"remote_script_hash"`

	ErrorMessage string `gorm:"size:1024;not null;default:''" json:"error_message"`

	StepLogs []HardeningStepLog `gorm:"type:jsonb;serializer:json;not null" json:"step_logs"`

	OperatorID int64 `gorm:"not null" json:"operator_id"`

	StartedAt    *time.Time `json:"started_at"`
	ConfirmedAt  *time.Time `json:"confirmed_at"`
	RolledBackAt *time.Time `json:"rolled_back_at"`
	FinishedAt   *time.Time `json:"finished_at"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (HardeningJob) TableName() string {
	return "hardening_jobs"
}

func (j *HardeningJob) AppendStep(
	step string,
	status string,
	message string,
	durationMS int64,
) {
	if j.StepLogs == nil {
		j.StepLogs = make([]HardeningStepLog, 0)
	}

	j.StepLogs = append(j.StepLogs, HardeningStepLog{
		Step:       step,
		Status:     status,
		Message:    message,
		Timestamp:  time.Now().UTC(),
		DurationMS: durationMS,
	})
}

func (j *HardeningJob) CanConfirm() bool {
	return j.Status == HardeningVerifying &&
		j.RollbackAvailable
}

func (j *HardeningJob) IsFinished() bool {
	return j.Status == HardeningConfirmed ||
		j.Status == HardeningRolledBack ||
		j.Status == HardeningFailed
}
