package hardening

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/modules/batch15"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrHardeningAccessDenied      = errors.New("hardening asset access denied")
	ErrHardeningAssetInvalid      = errors.New("invalid hardening asset")
	ErrHardeningRunnerUnavailable = errors.New("hardening remote executor unavailable")
	ErrHardeningVerification      = errors.New("new connection verification failed")
	ErrHardeningCredential        = errors.New("credential update failed")
	ErrHardeningSyncPending       = errors.New("device confirmed but database synchronization is pending")
)

type HardeningAsset struct {
	ID int64

	Name string

	Type string

	OSType string

	Host string

	Port int

	CredentialID int64

	GroupName string

	Username string

	SSHPort int
}

type HardeningAssetStore interface {
	CanAccess(
		ctx context.Context,
		userID int64,
		assetID int64,
	) (bool, error)

	GetHardeningAsset(
		ctx context.Context,
		assetID int64,
	) (*HardeningAsset, error)

	UpdateHardeningPort(
		ctx context.Context,
		assetID int64,
		port int,
	) error
}

type HardeningCredentialStore interface {
	DecryptForAsset(
		ctx context.Context,
		credentialID int64,
		assetID int64,
	) ([]byte, error)

	UpdatePasswordForAsset(
		ctx context.Context,
		credentialID int64,
		assetID int64,
		password []byte,
	) error
}

type HardeningRemoteExecutor interface {
	Execute(
		ctx context.Context,
		assetID int64,
		port int,
		command string,
		stdin []byte,
	) (string, error)

	VerifySSH(
		ctx context.Context,
		asset *HardeningAsset,
		port int,
		password []byte,
	) error

	VerifySSHWithExistingCredential(
		ctx context.Context,
		asset *HardeningAsset,
		port int,
	) error

	VerifyRDP(
		ctx context.Context,
		host string,
		port int,
		timeout time.Duration,
	) error

	GetPlatformSourceIP(
		ctx context.Context,
		asset *HardeningAsset,
	) (string, error)
}

type HardeningAudit interface {
	RecordHardeningAudit(
		ctx context.Context,
		userID int64,
		assetID int64,
		action string,
		result string,
		details map[string]any,
	) error
}

type HardeningCommitter interface {
	CommitConfirmedHardening(
		ctx context.Context,
		assetID int64,
		credentialID int64,
		targetPort int,
		newPassword []byte,
		updatePassword bool,
		jobID int64,
	) error
	CommitConfirmedHardeningTx(
		ctx context.Context,
		tx *gorm.DB,
		assetID int64,
		credentialID int64,
		targetPort int,
		newPassword []byte,
		updatePassword bool,
		jobID int64,
	) error
}

type Service struct {
	repo *repository.HardeningRepository

	assets HardeningAssetStore

	credentials HardeningCredentialStore

	executor HardeningRemoteExecutor

	audit HardeningAudit

	committer HardeningCommitter
}

func NewService(
	repo *repository.HardeningRepository,
	assets HardeningAssetStore,
	credentials HardeningCredentialStore,
	executor HardeningRemoteExecutor,
	audit HardeningAudit,
	committer HardeningCommitter,
) *Service {
	return &Service{
		repo:        repo,
		assets:      assets,
		credentials: credentials,
		executor:    executor,
		audit:       audit,
		committer:   committer,
	}
}

func validatePolicy(request PolicyRequest) error {
	if strings.TrimSpace(request.Name) == "" {
		return errors.New("policy name is required")
	}

	if request.Scope != "global" && request.Scope != "group" {
		return errors.New("invalid policy scope")
	}

	if request.Scope == "group" &&
		strings.TrimSpace(request.GroupName) == "" {
		return errors.New("group policy requires group_name")
	}

	if err := ValidateSSHPort(request.DefaultSSHPort); err != nil {
		return err
	}

	if err := ValidateRDPPort(request.DefaultRDPPort); err != nil {
		return err
	}

	if request.PasswordLength < 16 ||
		request.PasswordLength > 128 {
		return ErrInvalidPassword
	}

	if request.WatchdogTimeoutSeconds < 60 ||
		request.WatchdogTimeoutSeconds > 900 {
		return errors.New("watchdog timeout must be between 60 and 900 seconds")
	}

	for _, value := range request.AllowedCIDRs {
		if strings.TrimSpace(value) == "" {
			return ErrInvalidCIDR
		}

		if _, err := netip.ParsePrefix(value); err != nil {
			if net.ParseIP(value) == nil {
				return ErrInvalidCIDR
			}
		}
	}

	return nil
}

func (s *Service) ListPolicies(
	ctx context.Context,
) ([]models.HardeningPolicy, error) {
	return s.repo.ListPolicies(ctx)
}

func (s *Service) GetPolicy(
	ctx context.Context,
	id int64,
) (*models.HardeningPolicy, error) {
	return s.repo.GetPolicy(ctx, id)
}

func (s *Service) CreatePolicy(
	ctx context.Context,
	operatorID int64,
	request PolicyRequest,
) (*models.HardeningPolicy, error) {
	if err := validatePolicy(request); err != nil {
		return nil, err
	}

	cidrs, err := json.Marshal(request.AllowedCIDRs)
	if err != nil {
		return nil, err
	}

	policy := &models.HardeningPolicy{
		Name:                   request.Name,
		Scope:                  request.Scope,
		GroupName:              request.GroupName,
		Description:            request.Description,
		Enabled:                request.Enabled,
		DefaultSSHPort:         request.DefaultSSHPort,
		DefaultRDPPort:         request.DefaultRDPPort,
		AllowedCIDRs:           cidrs,
		RepairSSHLogin:         request.RepairSSHLogin,
		ChangePassword:         request.ChangePassword,
		PasswordLength:         request.PasswordLength,
		PasswordRequireUpper:   request.PasswordRequireUpper,
		PasswordRequireLower:   request.PasswordRequireLower,
		PasswordRequireDigit:   request.PasswordRequireDigit,
		PasswordRequireSymbol:  request.PasswordRequireSymbol,
		WatchdogTimeoutSeconds: request.WatchdogTimeoutSeconds,
		CreatedBy:              &operatorID,
		UpdatedBy:              &operatorID,
	}

	if err := s.repo.CreatePolicy(ctx, policy); err != nil {
		return nil, err
	}

	s.writeAudit(ctx, operatorID, 0, "hardening.policy.create", "success", map[string]any{
		"policy_id": policy.ID,
		"scope":     policy.Scope,
	})

	return policy, nil
}

func (s *Service) UpdatePolicy(
	ctx context.Context,
	operatorID int64,
	id int64,
	request PolicyRequest,
) (*models.HardeningPolicy, error) {
	if err := validatePolicy(request); err != nil {
		return nil, err
	}

	policy, err := s.repo.GetPolicy(ctx, id)
	if err != nil {
		return nil, err
	}

	cidrs, err := json.Marshal(request.AllowedCIDRs)
	if err != nil {
		return nil, err
	}

	policy.Name = request.Name
	policy.Scope = request.Scope
	policy.GroupName = request.GroupName
	policy.Description = request.Description
	policy.Enabled = request.Enabled
	policy.DefaultSSHPort = request.DefaultSSHPort
	policy.DefaultRDPPort = request.DefaultRDPPort
	policy.AllowedCIDRs = cidrs
	policy.RepairSSHLogin = request.RepairSSHLogin
	policy.ChangePassword = request.ChangePassword
	policy.PasswordLength = request.PasswordLength
	policy.PasswordRequireUpper = request.PasswordRequireUpper
	policy.PasswordRequireLower = request.PasswordRequireLower
	policy.PasswordRequireDigit = request.PasswordRequireDigit
	policy.PasswordRequireSymbol = request.PasswordRequireSymbol
	policy.WatchdogTimeoutSeconds = request.WatchdogTimeoutSeconds
	policy.UpdatedBy = &operatorID

	if err := s.repo.UpdatePolicy(ctx, policy); err != nil {
		return nil, err
	}

	s.writeAudit(ctx, operatorID, 0, "hardening.policy.update", "success", map[string]any{
		"policy_id": id,
	})

	return policy, nil
}

func (s *Service) DeletePolicy(
	ctx context.Context,
	operatorID int64,
	id int64,
) error {
	if err := s.repo.DeletePolicy(ctx, id); err != nil {
		return err
	}

	s.writeAudit(ctx, operatorID, 0, "hardening.policy.delete", "success", map[string]any{
		"policy_id": id,
	})

	return nil
}

func (s *Service) resolvePolicy(
	ctx context.Context,
	request *int64,
	groupName string,
) (*models.HardeningPolicy, error) {
	if request != nil && *request > 0 {
		return s.repo.GetPolicy(ctx, *request)
	}

	if groupName != "" {
		policy, err := s.repo.FindPolicy(ctx, "group", groupName)
		if err == nil {
			return policy, nil
		}

		if !errors.Is(err, repository.ErrHardeningPolicyNotFound) {
			return nil, err
		}
	}

	return s.repo.FindPolicy(ctx, "global", "")
}

func (s *Service) createJob(
	ctx context.Context,
	operatorID int64,
	asset *HardeningAsset,
	mode string,
	originalPort int,
	targetPort int,
	cidrs []string,
	policyID *int64,
	repairLogin bool,
	changePassword bool,
	watchdog int,
) (*models.HardeningJob, error) {
	encodedCIDRs, err := json.Marshal(cidrs)
	if err != nil {
		return nil, err
	}

	if mode == "" {
		mode = models.HardeningModeFull
	}

	job := &models.HardeningJob{
		JobUUID:                uuid.NewString(),
		AssetID:                asset.ID,
		OSType:                 asset.OSType,
		Mode:                   mode,
		Status:                 models.HardeningPending,
		OriginalPort:           originalPort,
		TargetPort:             targetPort,
		AllowedCIDRs:           encodedCIDRs,
		PolicyID:               policyID,
		RepairSSHLogin:         repairLogin,
		ChangePassword:         changePassword,
		WatchdogTimeoutSeconds: watchdog,
		OperatorID:             operatorID,
		StepLogs:               []models.HardeningStepLog{},
	}

	job.AppendStep("job.created", "success", "加固任务已创建", 0)

	if err := s.repo.CreateJob(ctx, job); err != nil {
		return nil, err
	}

	return job, nil
}

func (s *Service) Execute(
	ctx context.Context,
	operatorID int64,
	assetID int64,
	request ExecuteHardeningRequest,
) (*HardeningJobResponse, error) {
	if operatorID <= 0 || assetID <= 0 {
		return nil, ErrHardeningAssetInvalid
	}

	if s.assets == nil || s.credentials == nil || s.executor == nil {
		return nil, ErrHardeningRunnerUnavailable
	}

	allowed, err := s.assets.CanAccess(ctx, operatorID, assetID)
	if err != nil {
		return nil, err
	}

	if !allowed {
		return nil, ErrHardeningAccessDenied
	}

	asset, err := s.assets.GetHardeningAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}

	if asset == nil ||
		asset.ID != assetID ||
		asset.CredentialID <= 0 ||
		asset.Host == "" {
		return nil, ErrHardeningAssetInvalid
	}

	if request.OSType != asset.OSType {
		return nil, errors.New("requested OS type does not match asset")
	}

	policy, err := s.resolvePolicy(ctx, request.PolicyID, asset.GroupName)
	if err != nil {
		return nil, err
	}

	targetPort := request.TargetPort
	allowedCIDRs := request.AllowedCIDRs

	repairLogin := false
	if request.RepairSSHLogin != nil && *request.RepairSSHLogin {
		if !request.ConfirmRepairSSHLogin {
			return nil, errors.New("repair_ssh_login requires confirm_repair_ssh_login")
		}
		repairLogin = true
	}

	watchdog := request.WatchdogTimeoutSeconds
	if watchdog == 0 {
		watchdog = policy.WatchdogTimeoutSeconds
	}

	if targetPort == 0 {
		if request.OSType == models.HardeningOSLinux {
			targetPort = policy.DefaultSSHPort
		} else {
			targetPort = policy.DefaultRDPPort
		}
	}

	if len(allowedCIDRs) == 0 {
		if err := json.Unmarshal(policy.AllowedCIDRs, &allowedCIDRs); err != nil {
			return nil, err
		}
	}

	sourceIP, err := s.executor.GetPlatformSourceIP(ctx, asset)
	if err != nil {
		return nil, fmt.Errorf("determine platform SSH source IP: %w", err)
	}

	if request.PlatformSourceIP != "" &&
		request.PlatformSourceIP != sourceIP {
		return nil, errors.New("platform source IP does not match actual connection")
	}

	password := request.Password
	passwordLength := request.PasswordLength
	if passwordLength == 0 {
		passwordLength = policy.PasswordLength
	}

	if request.ChangePassword && request.GeneratePassword {
		password, err = GenerateStrongPassword(
			passwordLength,
			policy.PasswordRequireUpper,
			policy.PasswordRequireLower,
			policy.PasswordRequireDigit,
			policy.PasswordRequireSymbol,
		)
		if err != nil {
			return nil, err
		}
	}

	if request.ChangePassword && !request.GeneratePassword {
		if err := ValidatePassword(
			password,
			policy.PasswordLength,
			policy.PasswordRequireUpper,
			policy.PasswordRequireLower,
			policy.PasswordRequireDigit,
			policy.PasswordRequireSymbol,
		); err != nil {
			return nil, err
		}
	}

	if request.OSType == models.HardeningOSLinux {
		if err := ValidateSSHPort(targetPort); err != nil {
			return nil, err
		}
	} else if err := ValidateRDPPort(targetPort); err != nil {
		return nil, err
	}

	mode := request.Mode
	if request.OSType == models.HardeningOSWindows && mode == "" {
		mode = "rdp_ssh"
	}

	job, err := s.createJob(
		ctx,
		operatorID,
		asset,
		mode,
		asset.Port,
		targetPort,
		allowedCIDRs,
		request.PolicyID,
		repairLogin,
		request.ChangePassword,
		watchdog,
	)
	if err != nil {
		return nil, err
	}

	switch request.OSType {
	case models.HardeningOSLinux:
		err = s.executeLinux(
			ctx,
			asset,
			job,
			allowedCIDRs,
			sourceIP,
			repairLogin,
			request.ChangePassword,
			password,
			policy,
		)
	case models.HardeningOSWindows:
		err = s.executeWindows(
			ctx,
			asset,
			job,
			allowedCIDRs,
			sourceIP,
			request,
			password,
		)
	default:
		err = errors.New("unsupported hardening OS")
	}

	if err != nil {
		if job.Status != models.HardeningRolledBack {
			job.Status = models.HardeningFailed
			job.ErrorMessage = sanitizeHardeningError(err)
			job.RollbackAvailable = false
			job.FinishedAt = timePointer(time.Now().UTC())
			job.AppendStep("execution.failed", "failed", job.ErrorMessage, 0)
			_ = s.repo.UpdateJob(ctx, job)
		}

		s.writeAudit(ctx, operatorID, assetID, "hardening.execute", "failed", map[string]any{"job_id": job.ID})
		return nil, err
	}

	current, err := s.repo.GetJob(ctx, job.ID)
	if err != nil {
		return nil, err
	}

	response := toHardeningJobResponse(current)

	s.writeAudit(ctx, operatorID, assetID, "hardening.execute", "success", map[string]any{"job_id": job.ID})

	return &response, nil
}

func (s *Service) executeLinux(
	ctx context.Context,
	asset *HardeningAsset,
	job *models.HardeningJob,
	cidrs []string,
	sourceIP string,
	repairLogin bool,
	changePassword bool,
	password string,
	policy *models.HardeningPolicy,
) error {
	if policy == nil {
		return errors.New("hardening policy unavailable")
	}

	originalCredential, err := s.credentials.DecryptForAsset(ctx, asset.CredentialID, asset.ID)
	if err != nil {
		return ErrHardeningCredential
	}
	defer wipeSecret(originalCredential)

	job.Status = models.HardeningStaging
	job.StartedAt = timePointer(time.Now().UTC())
	job.RollbackAvailable = true
	job.AppendStep("linux.precheck", "success", "准备检查 SSH 配置和远程连接", 0)

	plan, err := BuildLinuxSSHPlan(LinuxSSHOptions{
		JobID:            job.ID,
		OriginalPort:     job.OriginalPort,
		TargetPort:       job.TargetPort,
		AllowedCIDRs:     cidrs,
		RepairSSHLogin:   repairLogin,
		ChangePassword:   changePassword,
		Password:         password,
		PasswordLength:   policy.PasswordLength,
		RequireUpper:     policy.PasswordRequireUpper,
		RequireLower:     policy.PasswordRequireLower,
		RequireDigit:     policy.PasswordRequireDigit,
		RequireSymbol:    policy.PasswordRequireSymbol,
		WatchdogSeconds:  job.WatchdogTimeoutSeconds,
		PlatformSourceIP: sourceIP,
		RunFirewall:      true,
	})
	if err != nil {
		return err
	}

	job.RemoteScriptHash = plan.ScriptHash
	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return err
	}

	output, err := s.executor.Execute(ctx, asset.ID, job.OriginalPort, plan.Command, plan.Payload)
	if err != nil {
		return fmt.Errorf("Linux staging failed: %w", err)
	}

	if !strings.Contains(output, "STAGING_READY") {
		return errors.New("Linux staging did not return STAGING_READY")
	}

	job.AppendStep("linux.stage", "success", "双端口配置已部署，设备端看门狗已启动", 0)
	job.Status = models.HardeningVerifying
	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return err
	}

	var verifyErr error
	if changePassword {
		verifyErr = s.executor.VerifySSH(ctx, asset, job.TargetPort, []byte(password))
	} else {
		verifyErr = s.executor.VerifySSHWithExistingCredential(ctx, asset, job.TargetPort)
	}

	if verifyErr != nil {
		_, rollbackErr := s.executor.Execute(
			ctx,
			asset.ID,
			job.OriginalPort,
			buildLinuxControlCommand(job.ID, "rollback"),
			nil,
		)
		if rollbackErr != nil {
			return fmt.Errorf("new SSH port verification failed and rollback command failed: %w", rollbackErr)
		}

		job.Status = models.HardeningRolledBack
		job.RollbackAvailable = false
		job.RolledBackAt = timePointer(time.Now().UTC())
		job.FinishedAt = timePointer(time.Now().UTC())

		if changePassword {
			job.PasswordChanged = true
			job.ErrorMessage = "新端口验证失败，SSH 配置已回滚；注意：密码修改不随配置回滚"
			if syncErr := s.credentials.UpdatePasswordForAsset(
				ctx,
				asset.CredentialID,
				asset.ID,
				[]byte(password),
			); syncErr != nil {
				job.CredentialSynced = false
				job.ErrorMessage += "；新密码同步失败，请重试凭证同步"
			} else {
				job.CredentialSynced = true
			}
		}

		job.AppendStep("linux.verify", "failed", "新端口独立 SSH 验证失败，已请求设备端回滚", 0)
		_ = s.repo.UpdateJob(ctx, job)
		return fmt.Errorf("%w: %v", ErrHardeningVerification, verifyErr)
	}

	_, err = s.executor.Execute(
		ctx,
		asset.ID,
		job.TargetPort,
		buildLinuxControlCommand(job.ID, "confirm"),
		nil,
	)
	if err != nil {
		return fmt.Errorf("Linux confirm failed: %w", err)
	}

	job.PasswordChanged = changePassword
	job.RollbackAvailable = false

	if err := s.commitConfirmed(ctx, asset, job, password, changePassword); err != nil {
		job.Status = models.HardeningVerifying
		job.ErrorMessage = "设备已确认，数据库同步失败，可重试验证确认"
		job.AppendStep("linux.sync", "failed", job.ErrorMessage, 0)
		_ = s.repo.UpdateJob(ctx, job)
		return fmt.Errorf("%w: %v", ErrHardeningSyncPending, err)
	}

	return nil
}

func (s *Service) executeWindows(
	ctx context.Context,
	asset *HardeningAsset,
	job *models.HardeningJob,
	cidrs []string,
	sourceIP string,
	request ExecuteHardeningRequest,
	password string,
) error {
	if request.DeliveryMode != "ssh" {
		return errors.New("Windows manual mode must use windows-script endpoint")
	}

	username := request.Username
	if username == "" {
		username = asset.Username
	}
	if username == "" {
		username = "Administrator"
	}

	plan, err := BuildWindowsRDPPlan(WindowsRDPOptions{
		JobID:            job.ID,
		OriginalPort:     job.OriginalPort,
		TargetPort:       job.TargetPort,
		AllowedCIDRs:     cidrs,
		Username:         username,
		ChangePassword:   request.ChangePassword,
		Password:         password,
		WatchdogSeconds:  job.WatchdogTimeoutSeconds,
		PlatformSourceIP: sourceIP,
	})
	if err != nil {
		return err
	}

	job.Mode = "rdp_ssh"
	job.RemoteScriptHash = plan.ScriptHash
	job.Status = models.HardeningStaging
	job.StartedAt = timePointer(time.Now().UTC())
	job.RollbackAvailable = true
	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return err
	}

	output, err := s.executor.Execute(ctx, asset.ID, windowsSSHPort(asset), buildPowerShellCommand(plan.Script), plan.Payload)
	if err != nil {
		return err
	}

	if !strings.Contains(output, "STAGING_READY") {
		return errors.New("Windows staging did not complete")
	}

	job.Status = models.HardeningVerifying
	job.AppendStep("windows.stage", "success", "Windows RDP 双阶段配置已部署，看门狗已启动", 0)
	return s.repo.UpdateJob(ctx, job)
}

func (s *Service) commitConfirmed(
	ctx context.Context,
	asset *HardeningAsset,
	job *models.HardeningJob,
	password string,
	updatePassword bool,
) error {
	if s.committer == nil {
		return errors.New("hardening committer unavailable")
	}

	var secret []byte
	if updatePassword {
		secret = []byte(password)
	}

	return s.committer.CommitConfirmedHardening(
		ctx,
		asset.ID,
		asset.CredentialID,
		job.TargetPort,
		secret,
		updatePassword,
		job.ID,
	)
}

func (s *Service) ListAssetJobs(
	ctx context.Context,
	userID int64,
	assetID int64,
	page int,
	pageSize int,
) (*HardeningJobListResponse, error) {
	allowed, err := s.assets.CanAccess(ctx, userID, assetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrHardeningAccessDenied
	}

	jobs, total, err := s.repo.ListJobsByAsset(ctx, assetID, page, pageSize)
	if err != nil {
		return nil, err
	}

	items := make([]HardeningJobResponse, 0, len(jobs))
	for i := range jobs {
		items = append(items, toHardeningJobResponse(&jobs[i]))
	}

	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}

	return &HardeningJobListResponse{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (s *Service) GenerateWindowsScript(
	ctx context.Context,
	operatorID int64,
	assetID int64,
	request WindowsScriptRequest,
) (*WindowsScriptResponse, error) {
	allowed, err := s.assets.CanAccess(ctx, operatorID, assetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrHardeningAccessDenied
	}

	asset, err := s.assets.GetHardeningAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if asset.OSType != models.HardeningOSWindows {
		return nil, errors.New("asset is not a Windows server")
	}

	policy, err := s.resolvePolicy(ctx, request.PolicyID, asset.GroupName)
	if err != nil {
		return nil, err
	}

	targetPort := request.TargetPort
	if targetPort == 0 {
		targetPort = policy.DefaultRDPPort
	}
	if err := ValidateRDPPort(targetPort); err != nil {
		return nil, err
	}

	originalPort := asset.Port
	if originalPort <= 0 {
		originalPort = 3389
	}
	if targetPort == originalPort {
		return nil, errors.New("target port must differ from original port")
	}

	cidrs := request.AllowedCIDRs
	if len(cidrs) == 0 {
		if err := json.Unmarshal(policy.AllowedCIDRs, &cidrs); err != nil {
			return nil, err
		}
	}

	sourceIP := request.PlatformSourceIP
	if sourceIP == "" {
		return nil, errors.New("platform source IP is required")
	}

	normalizedCIDRs, err := ValidateWindowsCIDRs(cidrs, sourceIP)
	if err != nil {
		return nil, err
	}

	username := request.Username
	if username == "" {
		username = "Administrator"
	}

	watchdog := request.WatchdogTimeoutSeconds
	if watchdog == 0 {
		watchdog = policy.WatchdogTimeoutSeconds
	}

	job, err := s.createJob(
		ctx,
		operatorID,
		asset,
		"rdp_manual",
		originalPort,
		targetPort,
		normalizedCIDRs,
		request.PolicyID,
		false,
		request.ChangePassword,
		watchdog,
	)
	if err != nil {
		return nil, err
	}

	plan, err := BuildWindowsRDPPlan(WindowsRDPOptions{
		JobID:            job.ID,
		OriginalPort:     originalPort,
		TargetPort:       targetPort,
		AllowedCIDRs:     normalizedCIDRs,
		Username:         username,
		ChangePassword:   false,
		WatchdogSeconds:  watchdog,
		PlatformSourceIP: sourceIP,
	})
	if err != nil {
		return nil, err
	}

	job.RemoteScriptHash = plan.ScriptHash
	job.Status = models.HardeningVerifying
	job.RollbackAvailable = true
	job.StartedAt = timePointer(time.Now().UTC())
	job.AppendStep("windows.script.generated", "success", "Windows 一次性加固脚本已生成，等待管理员执行", 0)
	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return nil, err
	}

	script := "$EmbeddedPayload = '" + string(plan.Payload) + "'\n" + string(plan.Script)

	var issued Batch15ManualScript
	if err := s.repo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var issueErr error
		issued, issueErr = IssueBatch15ManualScript(ctx, tx, job.ID, script)
		return issueErr
	}); err != nil {
		return nil, err
	}
	script = issued.Script
	sum := sha256Sum([]byte(script))

	response := &WindowsScriptResponse{
		JobID:                 job.ID,
		Script:                script,
		ScriptHash:            fmt.Sprintf("%x", sum),
		TargetPort:            targetPort,
		WatchdogSeconds:       watchdog,
		ExpiresAt:             time.Now().UTC().Add(time.Duration(watchdog) * time.Second),
		Instructions:          "请保持现有 RDP 会话，执行脚本后通过新端口验证，再执行设备端确认。密码修改不会随端口回滚。",
		ConfirmTokenExpiresAt: issued.ConfirmTokenExpiresAt,
	}

	s.writeAudit(ctx, operatorID, assetID, "hardening.windows.script", "success", map[string]any{
		"job_id":      job.ID,
		"target_port": targetPort,
	})

	return response, nil
}

func (s *Service) VerifyAndConfirm(
	ctx context.Context,
	operatorID int64,
	jobID int64,
	request VerifyConfirmRequest,
) (*HardeningJobResponse, error) {
	if operatorID <= 0 || jobID <= 0 {
		return nil, repository.ErrHardeningJobNotFound
	}

	job, err := s.repo.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}

	allowed, err := s.assets.CanAccess(ctx, operatorID, job.AssetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrHardeningAccessDenied
	}

	if job.Status != models.HardeningVerifying {
		return nil, repository.ErrHardeningStateConflict
	}

	asset, err := s.assets.GetHardeningAsset(ctx, job.AssetID)
	if err != nil {
		return nil, err
	}

	if job.OSType == models.HardeningOSWindows && job.Mode == "rdp_manual" {
		updatePassword := request.PasswordChanged || job.PasswordChanged
		password := request.NewPassword
		confirmErr := ConfirmBatch15Manual(
			ctx,
			s.repo.DB(),
			job.ID,
			request.ConfirmToken,
			func(verifyCtx context.Context) error {
				return s.executor.VerifyRDP(verifyCtx, asset.Host, job.TargetPort, 8*time.Second)
			},
			func(finalizeCtx context.Context, tx *gorm.DB) error {
				current, loadErr := s.repo.GetJob(finalizeCtx, job.ID)
				if loadErr != nil {
					return loadErr
				}
				if current.AssetID != job.AssetID || current.TargetPort != job.TargetPort ||
					current.Mode != "rdp_manual" || current.Status != models.HardeningVerifying {
					return repository.ErrHardeningStateConflict
				}
				allowed, accessErr := s.assets.CanAccess(finalizeCtx, operatorID, current.AssetID)
				if accessErr != nil {
					return accessErr
				}
				if !allowed {
					return ErrHardeningAccessDenied
				}
				return s.committer.CommitConfirmedHardeningTx(
					finalizeCtx,
					tx,
					asset.ID,
					asset.CredentialID,
					job.TargetPort,
					[]byte(password),
					updatePassword && password != "",
					job.ID,
				)
			},
		)
		if confirmErr != nil {
			if errors.Is(confirmErr, batch15.ErrReceiptInvalid) {
				return nil, errors.New("invalid, expired or already used confirmation receipt")
			}
			return nil, confirmErr
		}
		current, loadErr := s.repo.GetJob(ctx, job.ID)
		if loadErr != nil {
			return nil, loadErr
		}
		response := toHardeningJobResponse(current)
		s.writeAudit(ctx, operatorID, job.AssetID, "hardening.verify_confirm", "success", map[string]any{
			"job_id":      job.ID,
			"target_port": job.TargetPort,
		})
		return &response, nil
	}

	deviceAlreadyConfirmed := !job.RollbackAvailable

	if !deviceAlreadyConfirmed {
		if job.OSType == models.HardeningOSLinux {
			if request.PasswordChanged {
				if err := ValidatePassword(request.NewPassword, 16, true, true, true, true); err != nil {
					return nil, err
				}
				err = s.executor.VerifySSH(ctx, asset, job.TargetPort, []byte(request.NewPassword))
			} else {
				err = s.executor.VerifySSHWithExistingCredential(ctx, asset, job.TargetPort)
			}
		} else {
			err = s.executor.VerifyRDP(ctx, asset.Host, job.TargetPort, 8*time.Second)
		}

		if err != nil {
			job.AppendStep("verification.retry", "failed", "新端口验证失败，保留设备端回滚任务", 0)
			_ = s.repo.UpdateJob(ctx, job)
			return nil, fmt.Errorf("%w: %v", ErrHardeningVerification, err)
		}

		if job.OSType == models.HardeningOSLinux {
			_, err = s.executor.Execute(
				ctx,
				asset.ID,
				job.TargetPort,
				buildLinuxControlCommand(job.ID, "confirm"),
				nil,
			)
			if err != nil {
				return nil, fmt.Errorf("Linux confirmation failed: %w", err)
			}
		}

		if job.OSType == models.HardeningOSWindows {
			switch job.Mode {
			case "rdp_ssh":
				controlScript, buildErr := BuildWindowsControlScript(job.ID, "Confirm")
				if buildErr != nil {
					return nil, buildErr
				}
				_, err = s.executor.Execute(
					ctx,
					job.AssetID,
					windowsSSHPort(asset),
					"powershell.exe -NoProfile -NonInteractive -Command -",
					[]byte(controlScript),
				)
				if err != nil {
					return nil, fmt.Errorf("Windows device confirmation failed: %w", err)
				}
			default:
				return nil, errors.New("unsupported Windows delivery mode")
			}
		}

		job.RollbackAvailable = false
	}

	updatePassword := request.PasswordChanged || job.PasswordChanged
	password := request.NewPassword

	if err := s.commitConfirmed(ctx, asset, job, password, updatePassword && password != ""); err != nil {
		job.ErrorMessage = "设备已确认，数据库同步失败，可重试验证确认"
		job.AppendStep("verification.sync", "failed", job.ErrorMessage, 0)
		_ = s.repo.UpdateJob(ctx, job)
		return nil, fmt.Errorf("%w: %v", ErrHardeningSyncPending, err)
	}

	current, err := s.repo.GetJob(ctx, job.ID)
	if err != nil {
		return nil, err
	}

	response := toHardeningJobResponse(current)
	s.writeAudit(ctx, operatorID, job.AssetID, "hardening.verify_confirm", "success", map[string]any{
		"job_id":      job.ID,
		"target_port": job.TargetPort,
	})
	return &response, nil
}

func (s *Service) Rollback(
	ctx context.Context,
	operatorID int64,
	jobID int64,
) (*HardeningJobResponse, error) {
	if operatorID <= 0 || jobID <= 0 {
		return nil, repository.ErrHardeningJobNotFound
	}

	job, err := s.repo.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}

	allowed, err := s.assets.CanAccess(ctx, operatorID, job.AssetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrHardeningAccessDenied
	}

	if job.Status == models.HardeningConfirmed ||
		job.Status == models.HardeningRolledBack ||
		job.Status == models.HardeningFailed {
		return nil, repository.ErrHardeningStateConflict
	}

	if job.OSType == models.HardeningOSLinux {
		port := job.OriginalPort
		_, err = s.executor.Execute(
			ctx,
			job.AssetID,
			port,
			buildLinuxControlCommand(job.ID, "rollback"),
			nil,
		)
		if err != nil {
			_, err = s.executor.Execute(
				ctx,
				job.AssetID,
				job.TargetPort,
				buildLinuxControlCommand(job.ID, "rollback"),
				nil,
			)
		}
		if err != nil {
			return nil, fmt.Errorf("Linux rollback failed: %w", err)
		}
	} else {
		if job.Mode == "rdp_manual" {
			return nil, errors.New("manual Windows rollback must be executed on the Windows device before updating the platform job")
		}

		controlScript, buildErr := BuildWindowsControlScript(job.ID, "Rollback")
		if buildErr != nil {
			return nil, buildErr
		}

		asset, assetErr := s.assets.GetHardeningAsset(ctx, job.AssetID)
		if assetErr != nil {
			return nil, assetErr
		}

		_, err = s.executor.Execute(
			ctx,
			job.AssetID,
			windowsSSHPort(asset),
			"powershell.exe -NoProfile -NonInteractive -Command -",
			[]byte(controlScript),
		)
		if err != nil {
			return nil, fmt.Errorf("Windows rollback failed: %w", err)
		}
	}

	job.Status = models.HardeningRolledBack
	job.RollbackAvailable = false
	job.RolledBackAt = timePointer(time.Now().UTC())
	job.FinishedAt = timePointer(time.Now().UTC())
	message := "设备端已执行回滚"
	if job.PasswordChanged {
		message = "设备端已执行回滚；注意：密码修改不随配置回滚"
	}
	job.AppendStep("rollback.completed", "success", message, 0)

	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return nil, err
	}

	s.writeAudit(ctx, operatorID, job.AssetID, "hardening.rollback", "success", map[string]any{
		"job_id": job.ID,
	})

	result := toHardeningJobResponse(job)
	return &result, nil
}

func buildPowerShellCommand(script []byte) string {
	run := "[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" +
		base64.StdEncoding.EncodeToString(script) +
		"')) | Invoke-Expression"

	encoded := utf16.Encode([]rune(run))
	raw := make([]byte, len(encoded)*2)
	for i, value := range encoded {
		raw[i*2] = byte(value)
		raw[i*2+1] = byte(value >> 8)
	}

	return "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " +
		base64.StdEncoding.EncodeToString(raw)
}

func buildLinuxControlCommand(jobID int64, action string) string {
	if jobID <= 0 || (action != "confirm" && action != "rollback") {
		return ""
	}

	return fmt.Sprintf(
		"bash /var/lib/xiagaoxiagmu-hardening/%d/manager.sh --%s %d",
		jobID,
		action,
		jobID,
	)
}

func windowsSSHPort(asset *HardeningAsset) int {
	if asset != nil && asset.SSHPort > 0 {
		return asset.SSHPort
	}
	return 22
}

func wipeSecret(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func timePointer(value time.Time) *time.Time {
	return &value
}

func sanitizeHardeningError(err error) string {
	if err == nil {
		return ""
	}

	value := err.Error()
	if len(value) > 900 {
		value = value[:900]
	}

	for _, forbidden := range []string{"password=", "NEW_PASSWORD=", "secret=", "token="} {
		index := strings.Index(strings.ToLower(value), strings.ToLower(forbidden))
		if index >= 0 {
			value = value[:index] + "[REDACTED]"
		}
	}

	return value
}

func (s *Service) writeAudit(
	ctx context.Context,
	userID int64,
	assetID int64,
	action string,
	result string,
	details map[string]any,
) {
	if s.audit == nil {
		return
	}

	_ = s.audit.RecordHardeningAudit(ctx, userID, assetID, action, result, details)
}
