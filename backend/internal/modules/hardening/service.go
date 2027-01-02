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
	ErrHardeningAccessDenied      = notice("无权访问该资产，请联系管理员检查资产权限")
	ErrHardeningAssetInvalid      = notice("加固目标资产无效或不存在")
	ErrHardeningRunnerUnavailable = notice("加固执行器或依赖服务未配置，请联系管理员检查加固服务配置")
	ErrHardeningVerification      = notice("新端口验证失败，请检查端口监听、防火墙白名单和登录凭证")
	ErrHardeningCredential        = notice("登录凭证读取或更新失败，请检查绑定的凭证及密钥配置")
	ErrHardeningSyncPending       = notice("设备已确认，但数据库同步尚未完成，请检查数据库并核对资产端口和凭证，勿重复执行加固")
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

// HardeningPasswordOverrideExecutor is optional. Never retry a remote command
// after an ambiguous transport failure, only after rejected authentication.
type HardeningPasswordOverrideExecutor interface {
	ExecuteWithPasswordOverride(ctx context.Context, assetID int64, port int, command string, stdin, passwordOverride []byte) (string, error)
}

func rejectedSSH(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "permission denied (") || msg == "authentication failed" || msg == "ssh authentication failed"
}

func hasLinuxMarker(output, marker string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == marker {
			return true
		}
	}
	return false
}

func (s *Service) rollbackLinux(ctx context.Context, id int64, job *models.HardeningJob, fallback []byte) error {
	cmd := buildLinuxControlCommand(job.ID, "rollback")
	out, err := s.executor.Execute(ctx, id, job.OriginalPort, cmd, nil)
	if e, ok := s.executor.(HardeningPasswordOverrideExecutor); ok && len(fallback) > 0 && rejectedSSH(err) {
		out, err = e.ExecuteWithPasswordOverride(ctx, id, job.OriginalPort, cmd, nil, fallback)
	}
	if err == nil && !hasLinuxMarker(out, "ROLLED_BACK") {
		return notice("设备未返回回滚成功标记，请检查看门狗状态")
	}
	return err
}

func linuxConfirmationInput(password string, alreadyVerified bool) ([]byte, error) {
	if password == "" {
		return nil, nil
	}
	if err := ValidatePassword(password, 16, false, false, false, false); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(struct {
		Change   bool   `json:"change_password"`
		Password string `json:"new_password"`
		Verified bool   `json:"password_already_verified,omitempty"`
	}{true, password, alreadyVerified})
	if err != nil {
		return nil, err
	}
	defer wipeSecret(plain)
	buf := make([]byte, base64.StdEncoding.EncodedLen(len(plain))+1)
	base64.StdEncoding.Encode(buf, plain)
	buf[len(buf)-1] = '\n'
	return buf, nil
}

// A confirmed device can require a second attempt to verify or sync. Never
// re-run the manager once it has removed the watchdog state.
func (s *Service) confirmLinux(ctx context.Context, asset *HardeningAsset, job *models.HardeningJob, password string, change, retry bool) error {
	if s.executor == nil {
		return ErrHardeningRunnerUnavailable
	}
	var secret, input []byte
	var err error
	if change {
		if password == "" {
			return ErrInvalidPassword
		}
		input, err = linuxConfirmationInput(password, false)
		if err != nil {
			return err
		}
		defer wipeSecret(input)
		secret = []byte(password)
		defer wipeSecret(secret)
	}
	if job.RollbackAvailable {
		var override HardeningPasswordOverrideExecutor
		if retry {
			err = s.executor.VerifySSHWithExistingCredential(ctx, asset, job.TargetPort)
			if rejectedSSH(err) && change {
				override, _ = s.executor.(HardeningPasswordOverrideExecutor)
				if override == nil {
					return ErrHardeningRunnerUnavailable
				}
				err = s.executor.VerifySSH(ctx, asset, job.TargetPort, secret)
			}
			if err != nil {
				return explain(errors.Join(ErrHardeningVerification, err), ErrHardeningVerification.Error())
			}
		}
		command := buildLinuxControlCommand(job.ID, "confirm")
		var output string
		if override != nil {
			// PAM password history can reject an attempt to set the same password twice.
			verifiedInput, encodeErr := linuxConfirmationInput(password, true)
			if encodeErr != nil {
				return encodeErr
			}
			defer wipeSecret(verifiedInput)
			output, err = override.ExecuteWithPasswordOverride(ctx, asset.ID, job.TargetPort, command, verifiedInput, secret)
		} else {
			output, err = s.executor.Execute(ctx, asset.ID, job.TargetPort, command, input)
		}
		if err != nil || !hasLinuxMarker(output, "CONFIRMED") {
			return explain(errors.Join(ErrHardeningVerification, err), "Linux 加固确认失败，请核对 SSH 端口和看门狗状态")
		}
		job.RollbackAvailable = false
		job.PasswordChanged = change && hasLinuxMarker(output, "PASSWORD_CHANGED=YES")
		if change && !job.PasswordChanged && override == nil {
			return explain(ErrHardeningVerification, "设备已确认，但未返回密码修改成功标记，请核对登录密码后重试验证确认")
		}
	}
	if change {
		if err = s.executor.VerifySSH(ctx, asset, job.TargetPort, secret); err != nil {
			return explain(errors.Join(ErrHardeningVerification, err), "设备已确认，新密码登录验证失败，凭证尚未同步，请通过控制台核对密码并重试验证确认")
		}
		job.PasswordChanged = true
	} else if retry {
		if err = s.executor.VerifySSHWithExistingCredential(ctx, asset, job.TargetPort); err != nil {
			return ErrHardeningVerification
		}
	}
	return nil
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
		return notice("策略名称不能为空")
	}

	if request.Scope != "global" && request.Scope != "group" {
		return notice("策略作用范围无效，请选择全局或分组")
	}

	if request.Scope == "group" &&
		strings.TrimSpace(request.GroupName) == "" {
		return notice("分组策略必须填写分组名")
	}

	if err := ValidateSSHPort(request.DefaultSSHPort); err != nil {
		return err
	}

	if err := ValidateRDPPort(request.DefaultRDPPort); err != nil {
		return err
	}

	if request.PasswordLength < 16 ||
		request.PasswordLength > 128 {
		return explain(ErrInvalidPassword, "策略密码长度必须在 16–128 之间")
	}

	if request.WatchdogTimeoutSeconds < 60 ||
		request.WatchdogTimeoutSeconds > 900 {
		return notice(watchdogMessage)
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

	if s.assets == nil {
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
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningAssetInvalid
	}
	if err != nil {
		return nil, err
	}

	if err := checkTarget(asset, assetID, true); err != nil {
		return nil, err
	}

	if request.OSType != asset.OSType {
		return nil, notice("所选系统类型与资产不匹配，请核对资产的操作系统")
	}

	if s.executor == nil || s.credentials == nil || s.repo == nil {
		return nil, ErrHardeningRunnerUnavailable
	}
	if s.committer == nil {
		return nil, errCommitter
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
			return nil, notice("修复 SSH 登录配置前，请勾选确认修复登录配置")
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
			return nil, explain(err, "策略白名单格式错误，请编辑策略并重新保存 IP 或 CIDR 网段")
		}
	}

	sourceIP, err := s.executor.GetPlatformSourceIP(ctx, asset)
	if err != nil {
		return nil, explain(err, "无法获取平台连接来源 IP，请检查 SSH 连接、登录凭证及服务器地址")
	}

	if request.PlatformSourceIP != "" &&
		request.PlatformSourceIP != sourceIP {
		return nil, notice("填写的平台来源 IP 与实际连接不符，请核对出口地址和白名单")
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
		err = notice("暂不支持该系统，请选择 Linux 或 Windows 服务器")
	}

	if err != nil {
		if job.OSType == models.HardeningOSLinux && job.Status == models.HardeningVerifying {
			job.ErrorMessage = sanitizeHardeningError(err)
			job.AppendStep("linux.confirm", "failed", job.ErrorMessage, 0)
			_ = s.repo.UpdateJob(ctx, job)
		} else if job.Status != models.HardeningRolledBack {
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
		return notice("加固策略不可用，请检查策略是否存在并已启用")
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
		return explain(err, "Linux 双端口部署失败，请检查 SSH 配置、执行权限和端口占用")
	}

	if !hasLinuxMarker(output, "STAGING_READY") {
		return notice("Linux 未返回双端口部署成功标记，请核对 SSH 监听和看门狗状态")
	}

	job.AppendStep("linux.stage", "success", "双端口配置已部署，设备端看门狗已启动", 0)
	job.Status = models.HardeningVerifying
	if err := s.repo.UpdateJob(ctx, job); err != nil {
		return err
	}

	if verifyErr := s.executor.VerifySSHWithExistingCredential(ctx, asset, job.TargetPort); verifyErr != nil {
		var fallback []byte
		if changePassword {
			fallback = []byte(password)
			defer wipeSecret(fallback)
		}
		if rollbackErr := s.rollbackLinux(ctx, asset.ID, job, fallback); rollbackErr != nil {
			return explain(errors.Join(ErrHardeningVerification, rollbackErr), "新 SSH 端口验证失败，回滚命令也未成功，请立即通过控制台检查端口、看门狗和登录密码")
		}
		job.Status = models.HardeningRolledBack
		job.RollbackAvailable = false
		job.PasswordChanged = false
		job.CredentialSynced = false
		job.RolledBackAt = timePointer(time.Now().UTC())
		job.FinishedAt = job.RolledBackAt
		job.ErrorMessage = "新 SSH 端口验证失败，已执行回滚，请检查白名单和原端口连接"
		job.AppendStep("linux.verify", "failed", "新端口独立 SSH 验证失败，已请求设备端回滚", 0)
		saveErr := s.repo.UpdateJob(ctx, job)
		return explain(errors.Join(ErrHardeningVerification, verifyErr, saveErr), job.ErrorMessage)
	}
	if err := s.confirmLinux(ctx, asset, job, password, changePassword, false); err != nil {
		return err
	}

	if err := s.commitConfirmed(ctx, asset, job, password, changePassword); err != nil {
		job.Status = models.HardeningVerifying
		job.ErrorMessage = "设备已确认，数据库同步失败，可重试验证确认"
		job.AppendStep("linux.sync", "failed", job.ErrorMessage, 0)
		_ = s.repo.UpdateJob(ctx, job)
		return explain(errors.Join(ErrHardeningSyncPending, err), ErrHardeningSyncPending.Error())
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
		return notice("手动加固 Windows 时，请选择生成一次性 PowerShell 脚本")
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
		return explain(err, "Windows 加固部署失败，请检查 OpenSSH 连接、账号权限和 PowerShell 执行结果")
	}

	if !hasLinuxMarker(output, "STAGING_READY") {
		return notice("Windows 未返回部署成功标记，请检查 RDP 端口及回滚计划任务")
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
		return errCommitter
	}

	var secret []byte
	if updatePassword {
		secret = []byte(password)
		defer wipeSecret(secret)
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
	if operatorID <= 0 || assetID <= 0 {
		return nil, ErrHardeningAssetInvalid
	}
	if s.assets == nil {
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
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrHardeningAssetInvalid
	}
	if err != nil {
		return nil, err
	}
	if err := checkTarget(asset, assetID, false); err != nil {
		return nil, err
	}
	if asset.OSType != models.HardeningOSWindows {
		return nil, notice("该资产不是 Windows 服务器，请核对系统类型")
	}

	if s.repo == nil {
		return nil, ErrHardeningRunnerUnavailable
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
		return nil, notice("目标端口不能与原端口相同，请更换端口")
	}

	cidrs := request.AllowedCIDRs
	if len(cidrs) == 0 {
		if err := json.Unmarshal(policy.AllowedCIDRs, &cidrs); err != nil {
			return nil, explain(err, "策略白名单格式错误，请编辑策略并重新保存 IP 或 CIDR 网段")
		}
	}

	sourceIP := request.PlatformSourceIP
	if sourceIP == "" {
		return nil, notice("请填写平台连接目标服务器时使用的来源 IP")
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

	if s.repo == nil || s.assets == nil {
		return nil, ErrHardeningRunnerUnavailable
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

	if err := checkConfirmation(job, request.ConfirmToken); err != nil {
		return nil, err
	}
	asset, err := s.assets.GetHardeningAsset(ctx, job.AssetID)
	if err != nil {
		return nil, err
	}

	if err := checkTarget(asset, job.AssetID, false); err != nil {
		return nil, err
	}
	if s.committer == nil {
		return nil, errCommitter
	}
	if job.OSType == models.HardeningOSWindows && job.Mode == "rdp_manual" {
		if s.executor == nil {
			return nil, ErrHardeningRunnerUnavailable
		}
		updatePassword := request.PasswordChanged || job.PasswordChanged
		password := request.NewPassword
		confirmErr := ConfirmBatch15Manual(
			ctx,
			s.repo.DB(),
			job.ID,
			request.ConfirmToken,
			func(verifyCtx context.Context) error {
				if err := s.executor.VerifyRDP(verifyCtx, asset.Host, job.TargetPort, 8*time.Second); err != nil {
					return explain(errors.Join(ErrHardeningVerification, err), "新 RDP 端口验证失败，请核对监听端口及防火墙白名单后重试确认")
				}
				return nil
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
				commitErr := s.committer.CommitConfirmedHardeningTx(
					finalizeCtx,
					tx,
					asset.ID,
					asset.CredentialID,
					job.TargetPort,
					[]byte(password),
					updatePassword && password != "",
					job.ID,
				)
				if commitErr != nil {
					return explain(errors.Join(ErrHardeningSyncPending, commitErr), ErrHardeningSyncPending.Error())
				}
				return nil
			},
		)
		if confirmErr != nil {
			if errors.Is(confirmErr, batch15.ErrReceiptInvalid) {
				return nil, explain(confirmErr, receiptMessage)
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

	if job.OSType == models.HardeningOSLinux {
		if job.ChangePassword && job.RollbackAvailable {
			policy, policyErr := s.resolvePolicy(ctx, job.PolicyID, asset.GroupName)
			if policyErr != nil {
				return nil, policyErr
			}
			if err := ValidatePassword(request.NewPassword, policy.PasswordLength, policy.PasswordRequireUpper, policy.PasswordRequireLower, policy.PasswordRequireDigit, policy.PasswordRequireSymbol); err != nil {
				return nil, err
			}
		} else if request.PasswordChanged && !job.ChangePassword && !job.PasswordChanged {
			return nil, notice("该任务未请求修改密码，请核对加固任务")
		}
		if err := s.confirmLinux(ctx, asset, job, request.NewPassword, job.ChangePassword || job.PasswordChanged || request.PasswordChanged, true); err != nil {
			job.ErrorMessage = sanitizeHardeningError(err)
			job.AppendStep("verification.retry", "failed", job.ErrorMessage, 0)
			_ = s.repo.UpdateJob(ctx, job)
			return nil, err
		}
	} else if job.RollbackAvailable {
		if s.executor == nil {
			return nil, ErrHardeningRunnerUnavailable
		}
		if err = s.executor.VerifyRDP(ctx, asset.Host, job.TargetPort, 8*time.Second); err != nil {
			job.AppendStep("verification.retry", "failed", "新端口验证失败，保留设备端回滚任务", 0)
			_ = s.repo.UpdateJob(ctx, job)
			return nil, explain(errors.Join(ErrHardeningVerification, err), ErrHardeningVerification.Error())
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
					return nil, explain(err, "Windows 加固确认失败，请核对 OpenSSH 连接和回滚计划任务")
				}
			default:
				return nil, notice("Windows 执行方式无效，请选择 OpenSSH 自动执行或手动脚本")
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
		return nil, explain(errors.Join(ErrHardeningSyncPending, err), ErrHardeningSyncPending.Error())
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

	if s.repo == nil || s.assets == nil {
		return nil, ErrHardeningRunnerUnavailable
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

	if s.executor == nil && (job.OSType == models.HardeningOSLinux || job.Mode != "rdp_manual") {
		return nil, ErrHardeningRunnerUnavailable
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
			return nil, explain(err, "Linux 回滚失败，请通过控制台检查原 SSH 端口、配置与看门狗状态")
		}
	} else {
		if job.Mode == "rdp_manual" {
			return nil, notice("请先在 Windows 设备上执行手动回滚并核对原端口及防火墙规则")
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
			return nil, explain(err, "Windows 回滚失败，请在设备上检查 RDP 端口、防火墙规则和回滚计划任务")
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

func checkConfirmation(job *models.HardeningJob, token string) error {
	manual := job.OSType == models.HardeningOSWindows && job.Mode == "rdp_manual"
	if job.Status != models.HardeningVerifying {
		if manual && job.Status == models.HardeningConfirmed {
			return explain(repository.ErrHardeningStateConflict, "该 Windows 任务已确认，回执已使用，无需重复提交")
		}
		return repository.ErrHardeningStateConflict
	}
	if manual && strings.TrimSpace(token) == "" {
		return explain(batch15.ErrReceiptInvalid, "请粘贴在 Windows 设备上执行确认命令后返回的回执码")
	}
	return nil
}
