package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrAccountDisabled    = errors.New("account is disabled")
	ErrSessionInvalid     = errors.New("session is invalid or expired")
	ErrPasswordMismatch   = errors.New("old password is incorrect")
	ErrRateLimited        = errors.New("too many authentication attempts")
	ErrMFARequired        = errors.New("mfa required")
	ErrMFAInvalid         = errors.New("invalid mfa code")
)

type Service struct {
	db        *gorm.DB
	users     *repository.UserRepository
	roles     *repository.RoleRepository
	sessions  *repository.AuthSessionRepository
	audit     *repository.AuditRepository
	jwt       *security.JWTManager
	encryptor *security.AESGCM
	limiter   *security.RateLimiter
}

func NewService(
	db *gorm.DB,
	users *repository.UserRepository,
	roles *repository.RoleRepository,
	sessions *repository.AuthSessionRepository,
	audit *repository.AuditRepository,
	jwt *security.JWTManager,
	encryptor *security.AESGCM,
) *Service {
	return &Service{
		db:        db,
		users:     users,
		roles:     roles,
		sessions:  sessions,
		audit:     audit,
		jwt:       jwt,
		encryptor: encryptor,
		limiter:   security.NewRateLimiter(time.Minute, 10),
	}
}

func (s *Service) InitializeAdmin(ctx context.Context, username, password, email string) error {
	exists, err := s.users.ExistsSuperuser(ctx)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return errors.New("bootstrap administrator credentials are required when no superuser exists")
	}
	if len(username) > 64 || len(password) < 12 || len(password) > 1024 {
		return errors.New("invalid bootstrap administrator credentials")
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash administrator password: %w", err)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(7823419201)").Error; err != nil {
			return err
		}
		var current int64
		if err := tx.Model(&models.User{}).Where("is_superuser = ?", true).Count(&current).Error; err != nil {
			return err
		}
		if current > 0 {
			return nil
		}
		var role models.Role
		if err := tx.Where("code = ?", "super_admin").First(&role).Error; err != nil {
			return err
		}
		user := models.User{Username: username, PasswordHash: hash, Status: 1, IsSuperuser: true}
		if email != "" {
			user.Email = &email
		}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		return tx.Model(&user).Association("Roles").Append(&role)
	})
}

func (s *Service) Login(ctx context.Context, username, password, ip, userAgent string) (*AuthResponse, error) {
	if !s.limiter.Allow("login-ip:"+ip) || !s.limiter.Allow("login-user:"+strings.ToLower(strings.TrimSpace(username))) {
		return nil, ErrRateLimited
	}
	user, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if user.LockedUntil != nil && user.LockedUntil.After(time.Now().UTC()) {
		return nil, ErrInvalidCredentials
	}
	if user.Status != 1 {
		return nil, ErrInvalidCredentials
	}
	valid, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !valid {
		s.recordFailure(ctx, user)
		return nil, ErrInvalidCredentials
	}
	if user.TOTPEnabled {
		token, tokenErr := s.jwt.GenerateMFAToken(user.ID, user.Username)
		if tokenErr != nil {
			return nil, tokenErr
		}
		return &AuthResponse{MFARequired: true, MFAToken: token}, nil
	}
	return s.issueSession(ctx, user, ip, userAgent)
}

func (s *Service) CompleteMFA(ctx context.Context, mfaToken, code, ip, userAgent string) (*AuthResponse, error) {
	if !s.limiter.Allow("mfa-ip:" + ip) {
		return nil, ErrRateLimited
	}
	claims, err := s.jwt.Parse(mfaToken, security.MFAToken)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	user, err := s.users.GetByID(ctx, claims.UserID)
	if err != nil || user.Status != 1 || !user.TOTPEnabled {
		return nil, ErrInvalidCredentials
	}
	secret, err := s.decryptTOTP(user)
	if err != nil || !security.VerifyTOTP(secret, code, time.Now().UTC()) {
		s.recordFailure(ctx, user)
		return nil, ErrMFAInvalid
	}
	return s.issueSession(ctx, user, ip, userAgent)
}

func (s *Service) issueSession(ctx context.Context, user *models.User, ip, userAgent string) (*AuthResponse, error) {
	roles := activeRoles(user)
	sessionID := uuid.New()
	pair, err := s.jwt.GeneratePair(user.ID, user.Username, roles, sessionID.String())
	if err != nil {
		return nil, err
	}
	refreshClaims, err := s.jwt.Parse(pair.RefreshToken, security.RefreshToken)
	if err != nil {
		return nil, err
	}
	session := &models.AuthSession{
		ID:               sessionID,
		UserID:           user.ID,
		RefreshTokenHash: tokenHash(pair.RefreshToken),
		ExpiresAt:        refreshClaims.ExpiresAt.Time,
		IPAddress:        nullableIP(ip),
		UserAgent:        userAgent,
	}
	if err := s.sessions.Create(ctx, session); err != nil {
		return nil, err
	}
	_ = s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"failed_login_count": 0,
		"locked_until":       nil,
	}).Error
	if err := s.users.UpdateLastLogin(ctx, user.ID, ip); err != nil {
		_ = s.sessions.Revoke(ctx, user.ID, session.RefreshTokenHash)
		return nil, err
	}
	if err := s.writeAudit(ctx, user, "auth.login", ip, userAgent, "success"); err != nil {
		_ = s.sessions.Revoke(ctx, user.ID, session.RefreshTokenHash)
		return nil, fmt.Errorf("write login audit: %w", err)
	}
	return &AuthResponse{User: userToResponse(user), Tokens: pair}, nil
}

func (s *Service) Refresh(ctx context.Context, rawRefresh, ip, userAgent string) (*security.TokenPair, error) {
	if !s.limiter.Allow("refresh-ip:" + ip) {
		return nil, ErrRateLimited
	}
	claims, err := s.jwt.Parse(rawRefresh, security.RefreshToken)
	if err != nil {
		return nil, ErrSessionInvalid
	}
	oldHash := tokenHash(rawRefresh)
	old, err := s.sessions.GetActiveByHash(ctx, oldHash)
	if err != nil {
		return nil, ErrSessionInvalid
	}
	if old.UserID != claims.UserID || old.ID.String() != claims.SessionID {
		return nil, ErrSessionInvalid
	}
	user, err := s.users.GetByID(ctx, claims.UserID)
	if err != nil || user.Status != 1 {
		return nil, ErrSessionInvalid
	}
	pair, err := s.jwt.GeneratePair(user.ID, user.Username, activeRoles(user), old.ID.String())
	if err != nil {
		return nil, err
	}
	newClaims, err := s.jwt.Parse(pair.RefreshToken, security.RefreshToken)
	if err != nil {
		return nil, err
	}
	if err := s.db.WithContext(ctx).Model(&models.AuthSession{}).Where("id = ?", old.ID).Updates(map[string]any{
		"refresh_token_hash": tokenHash(pair.RefreshToken),
		"expires_at":         newClaims.ExpiresAt.Time,
		"last_used_at":       time.Now().UTC(),
		"ip_address":         nullableIP(ip),
		"user_agent":         userAgent,
	}).Error; err != nil {
		return nil, ErrSessionInvalid
	}
	return pair, nil
}

func (s *Service) Logout(ctx context.Context, userID int64, sessionID, rawRefresh string) error {
	if sessionID != "" {
		if id, err := uuid.Parse(sessionID); err == nil {
			_ = s.db.WithContext(ctx).Model(&models.AuthSession{}).
				Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, userID).
				Update("revoked_at", time.Now().UTC()).Error
		}
	}
	if rawRefresh != "" {
		return s.sessions.Revoke(ctx, userID, tokenHash(rawRefresh))
	}
	return nil
}

func (s *Service) ValidateAccessSession(ctx context.Context, userID int64, sessionID string) error {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return ErrSessionInvalid
	}
	session, err := s.sessions.GetActiveByID(ctx, id)
	if err != nil || session.UserID != userID {
		return ErrSessionInvalid
	}
	user, err := s.users.GetByID(ctx, userID)
	if err != nil || user.Status != 1 {
		return ErrSessionInvalid
	}
	return nil
}

func (s *Service) Me(ctx context.Context, userID int64) (*UserResponse, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.Status != 1 {
		return nil, ErrAccountDisabled
	}
	result := userToResponse(user)
	if s.roles != nil {
		if perms, permErr := s.roles.ListPermissions(ctx, userID); permErr == nil {
			result.Permissions = perms
		}
	}
	return &result, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID int64, oldPassword, newPassword, ip, userAgent string) error {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	valid, err := security.VerifyPassword(oldPassword, user.PasswordHash)
	if err != nil || !valid {
		return ErrPasswordMismatch
	}
	if oldPassword == newPassword {
		return errors.New("new password must differ from old password")
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
			"password_hash":       hash,
			"password_changed_at": time.Now().UTC(),
			"updated_at":          time.Now().UTC(),
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.AuthSession{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}
		record := models.AuditLog{
			UserID: &userID, Username: user.Username, Action: "auth.password.change",
			RequestMethod: "PUT", RequestPath: "/api/v1/auth/password",
			SourceIP: nullableIP(ip), UserAgent: userAgent, RequestData: map[string]any{},
			Result: "success", CreatedAt: time.Now().UTC(),
		}
		return tx.Create(&record).Error
	})
}

func (s *Service) EnrollMFA(ctx context.Context, userID int64) (string, string, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	cipher, nonce, err := s.encryptor.EncryptBlob([]byte(secret), totpAAD(user.ID))
	if err != nil {
		return "", "", err
	}
	if err := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
		"totp_secret_ciphertext": cipher,
		"totp_secret_nonce":      nonce,
		"totp_enabled":           false,
	}).Error; err != nil {
		return "", "", err
	}
	return secret, security.TOTPURI("SkyOps", user.Username, secret), nil
}

func (s *Service) ConfirmMFA(ctx context.Context, userID int64, code string) error {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	secret, err := s.decryptTOTP(user)
	if err != nil || !security.VerifyTOTP(secret, code, time.Now().UTC()) {
		return ErrMFAInvalid
	}
	return s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Update("totp_enabled", true).Error
}

func (s *Service) DisableMFA(ctx context.Context, userID int64, password, code string) error {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	valid, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !valid {
		return ErrPasswordMismatch
	}
	secret, err := s.decryptTOTP(user)
	if err != nil || !security.VerifyTOTP(secret, code, time.Now().UTC()) {
		return ErrMFAInvalid
	}
	return s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", userID).Updates(map[string]any{
		"totp_enabled":           false,
		"totp_secret_ciphertext": nil,
		"totp_secret_nonce":      nil,
	}).Error
}

func (s *Service) decryptTOTP(user *models.User) (string, error) {
	if s.encryptor == nil || len(user.TOTPSecretCipher) == 0 {
		return "", ErrMFAInvalid
	}
	plain, err := s.encryptor.DecryptBlob(user.TOTPSecretCipher, user.TOTPSecretNonce, totpAAD(user.ID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (s *Service) recordFailure(ctx context.Context, user *models.User) {
	failures := user.FailedLoginCount + 1
	updates := map[string]any{"failed_login_count": failures}
	if backoff := security.LoginBackoff(failures); backoff > 0 {
		until := time.Now().UTC().Add(backoff)
		updates["locked_until"] = until
	}
	_ = s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error
}

func (s *Service) writeAudit(ctx context.Context, user *models.User, action, ip, userAgent, result string) error {
	record := models.AuditLog{
		UserID: &user.ID, Username: user.Username, Action: action,
		SourceIP: nullableIP(ip), UserAgent: userAgent, RequestData: map[string]any{},
		Result: result, CreatedAt: time.Now().UTC(),
	}
	return s.audit.Create(ctx, &record)
}

func userToResponse(user *models.User) UserResponse {
	return UserResponse{
		SecondaryPasswordConfigured: user.SecondaryPasswordHash != "",
		ID:                          user.ID, Username: user.Username, Email: user.Email, DisplayName: user.DisplayName,
		Status: user.Status, IsSuperuser: user.IsSuperuser, Roles: activeRoles(user),
		TOTPEnabled: user.TOTPEnabled, CreatedAt: user.CreatedAt, LastLoginAt: user.LastLoginAt,
		Permissions: []string{},
	}
}

func activeRoles(user *models.User) []string {
	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		if role.Status == 1 {
			roles = append(roles, role.Code)
		}
	}
	return roles
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func nullableIP(value string) *string {
	if net.ParseIP(value) == nil {
		return nil
	}
	return &value
}

func totpAAD(userID int64) string {
	return fmt.Sprintf("xiagaoxiagmu:totp:%d", userID)
}
