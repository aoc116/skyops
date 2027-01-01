package hardening

import (
	"encoding/json"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

type PolicyRequest struct {
	Name string `json:"name" binding:"required,max=128"`

	Scope string `json:"scope" binding:"required"`

	GroupName string `json:"group_name"`

	Description string `json:"description"`

	Enabled bool `json:"enabled"`

	DefaultSSHPort int `json:"default_ssh_port"`

	DefaultRDPPort int `json:"default_rdp_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	RepairSSHLogin bool `json:"repair_ssh_login"`

	ChangePassword bool `json:"change_password"`

	PasswordLength int `json:"password_length"`

	PasswordRequireUpper bool `json:"password_require_upper"`

	PasswordRequireLower bool `json:"password_require_lower"`

	PasswordRequireDigit bool `json:"password_require_digit"`

	PasswordRequireSymbol bool `json:"password_require_symbol"`

	WatchdogTimeoutSeconds int `json:"watchdog_timeout_seconds"`
}

type ExecuteHardeningRequest struct {
	PolicyID *int64 `json:"policy_id"`

	OSType string `json:"os_type" binding:"required"`

	Mode string `json:"mode"`

	TargetPort int `json:"target_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	RepairSSHLogin *bool `json:"repair_ssh_login"`

	ConfirmRepairSSHLogin bool `json:"confirm_repair_ssh_login"`

	ChangePassword bool `json:"change_password"`

	GeneratePassword bool `json:"generate_password"`

	Password string `json:"password"`

	PasswordLength int `json:"password_length"`

	Username string `json:"username"`

	WatchdogTimeoutSeconds int `json:"watchdog_timeout_seconds"`

	PlatformSourceIP string `json:"platform_source_ip"`

	DeliveryMode string `json:"delivery_mode"`
}

type WindowsScriptRequest struct {
	PolicyID *int64 `json:"policy_id"`

	TargetPort int `json:"target_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	Username string `json:"username"`

	ChangePassword bool `json:"change_password"`

	WatchdogTimeoutSeconds int `json:"watchdog_timeout_seconds"`

	PlatformSourceIP string `json:"platform_source_ip"`
}

type VerifyConfirmRequest struct {
	NewPassword string `json:"new_password"`

	PasswordChanged bool `json:"password_changed"`

	DeviceConfirmed bool `json:"device_confirmed"`

	ConfirmToken string `json:"confirm_token"`
}

type HardeningPolicyResponse struct {
	models.HardeningPolicy
}

type HardeningJobResponse struct {
	ID int64 `json:"id"`

	JobUUID string `json:"job_uuid"`

	AssetID int64 `json:"asset_id"`

	OSType string `json:"os_type"`

	Mode string `json:"mode"`

	Status string `json:"status"`

	OriginalPort int `json:"original_port"`

	TargetPort int `json:"target_port"`

	AllowedCIDRs []string `json:"allowed_cidrs"`

	PolicyID *int64 `json:"policy_id"`

	RepairSSHLogin bool `json:"repair_ssh_login"`

	ChangePassword bool `json:"change_password"`

	PasswordChanged bool `json:"password_changed"`

	CredentialSynced bool `json:"credential_synced"`

	AssetPortSynced bool `json:"asset_port_synced"`

	RollbackAvailable bool `json:"rollback_available"`

	WatchdogTimeoutSeconds int `json:"watchdog_timeout_seconds"`

	ErrorMessage string `json:"error_message"`

	StepLogs []models.HardeningStepLog `json:"step_logs"`

	OperatorID int64 `json:"operator_id"`

	StartedAt *time.Time `json:"started_at"`

	ConfirmedAt *time.Time `json:"confirmed_at"`

	RolledBackAt *time.Time `json:"rolled_back_at"`

	FinishedAt *time.Time `json:"finished_at"`

	CreatedAt time.Time `json:"created_at"`

	UpdatedAt time.Time `json:"updated_at"`
}

type HardeningJobListResponse struct {
	Items []HardeningJobResponse `json:"items"`

	Total int64 `json:"total"`

	Page int `json:"page"`

	PageSize int `json:"page_size"`
}

type WindowsScriptResponse struct {
	JobID int64 `json:"job_id"`

	Script string `json:"script"`

	ScriptHash string `json:"script_hash"`

	TargetPort int `json:"target_port"`

	WatchdogSeconds int `json:"watchdog_seconds"`

	ExpiresAt time.Time `json:"expires_at"`

	Instructions string `json:"instructions"`

	ConfirmTokenExpiresAt time.Time `json:"confirm_token_expires_at"`
}

func toHardeningJobResponse(
	job *models.HardeningJob,
) HardeningJobResponse {
	cidrs := make([]string, 0)

	if len(job.AllowedCIDRs) > 0 {
		var values []string

		if err := json.Unmarshal(job.AllowedCIDRs, &values); err == nil {
			cidrs = values
		}
	}

	logs := make([]models.HardeningStepLog, len(job.StepLogs))
	copy(logs, job.StepLogs)
	for i := range logs {
		if logs[i].Status == "failed" {
			logs[i].Message = historyMessage(logs[i].Message)
		}
	}

	return HardeningJobResponse{
		ID:                     job.ID,
		JobUUID:                job.JobUUID,
		AssetID:                job.AssetID,
		OSType:                 job.OSType,
		Mode:                   job.Mode,
		Status:                 job.Status,
		OriginalPort:           job.OriginalPort,
		TargetPort:             job.TargetPort,
		AllowedCIDRs:           cidrs,
		PolicyID:               job.PolicyID,
		RepairSSHLogin:         job.RepairSSHLogin,
		ChangePassword:         job.ChangePassword,
		PasswordChanged:        job.PasswordChanged,
		CredentialSynced:       job.CredentialSynced,
		AssetPortSynced:        job.AssetPortSynced,
		RollbackAvailable:      job.RollbackAvailable,
		WatchdogTimeoutSeconds: job.WatchdogTimeoutSeconds,
		ErrorMessage:           historyMessage(job.ErrorMessage),
		StepLogs:               logs,
		OperatorID:             job.OperatorID,
		StartedAt:              job.StartedAt,
		ConfirmedAt:            job.ConfirmedAt,
		RolledBackAt:           job.RolledBackAt,
		FinishedAt:             job.FinishedAt,
		CreatedAt:              job.CreatedAt,
		UpdatedAt:              job.UpdatedAt,
	}
}
