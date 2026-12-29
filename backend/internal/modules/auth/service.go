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
	ErrAccountDisabled = errors.New("account is disabled")
	ErrSessionInvalid = errors.New("session is invalid or expired")
	ErrPasswordMismatch = errors.New("old password is incorrect")
)

type Service struct {
	db       *gorm.DB
	users    *repository.UserRepository
	roles    *repository.RoleRepository
	sessions *repository.AuthSessionRepository
	audit    *repository.AuditRepository
	jwt      *security.JWTManager
}

func NewService(
	db *gorm.DB,
	users *repository.UserRepository,
	roles *repository.RoleRepository,
	sessions *repository.AuthSessionRepository,
	audit *repository.AuditRepository,
	jwt *security.JWTManager,
) *Service {
	return &Service{
		db:       db,
		users:    users,
		roles:    roles,
		sessions: sessions,
		audit:    audit,
		jwt:      jwt,
	}
}

func (s *Service) InitializeAdmin(
	ctx context.Context,
	username string,
	password string,
	email string,
) error {
	exists, err := s.users.ExistsSuperuser(ctx)
	if err != nil {
		return err
	}

	if exists {
		return nil
	}

	username = strings.TrimSpace(username)

	if username == "" || password == "" {
		return errors.New(
			"bootstrap administrator credentials are required when no superuser exists",
		)
	}

	if len(username) > 64 || len(password) < 12 || len(password) > 1024 {
		return errors.New("invalid bootstrap administrator credentials")
	}

	hash, err := security.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash administrator password: %w", err)
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			"SELECT pg_advisory_xact_lock(7823419201)",
		).Error; err != nil {
			return err
		}

		var current int64

		if err := tx.Model(&models.User{}).
			Where("is_superuser = ?", true).
			Count(&current).Error; err != nil {
			return err
		}

		if current > 0 {
			return nil
		}

		var role models.Role

		if err := tx.Where("code = ?", "super_admin").
			First(&role).Error; err != nil {
			return err
		}

		user := models.User{
			Username:     username,
			PasswordHash: hash,
			Status:       1,
			IsSuperuser:  true,
		}

		if email != "" {
			user.Email = &email
		}

		if err := tx.Create(&user).Error; err != nil {
			return err
		}

		return tx.Model(&user).Association("Roles").Append(&role)
	})
}

func (s *Service) Login(
	ctx context.Context,
	username string,
	password string,
	ip string,
	userAgent string,
) (*AuthResponse, error) {
	user, err := s.users.GetByUsername(ctx, username)

	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if user.Status != 1 {
		return nil, ErrAccountDisabled
	}

	valid, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !valid {
		return nil, ErrInvalidCredentials
	}

	roles := make([]string, 0, len(user.Roles))

	for _, role := range user.Roles {
		if role.Status == 1 {
			roles = append(roles, role.Code)
		}
	}

	pair, err := s.jwt.GeneratePair(
		user.ID,
		user.Username,
		roles,
	)
	if err != nil {
		return nil, err
	}

	refreshClaims, err := s.jwt.Parse(
		pair.RefreshToken,
		security.RefreshToken,
	)
	if err != nil {
		return nil, err
	}

	session := &models.AuthSession{
		ID:               uuid.New(),
		UserID:           user.ID,
		RefreshTokenHash: tokenHash(pair.RefreshToken),
		ExpiresAt:        refreshClaims.ExpiresAt.Time,
		IPAddress:        nullableIP(ip),
		UserAgent:        userAgent,
	}

	if err := s.sessions.Create(ctx, session); err != nil {
		return nil, err
	}

	if err := s.users.UpdateLastLogin(ctx, user.ID, ip); err != nil {
		_ = s.sessions.Revoke(ctx, user.ID, session.RefreshTokenHash)
		return nil, err
	}

	if err := s.writeAudit(ctx, user, "auth.login", ip, userAgent, "success"); err != nil {
		_ = s.sessions.Revoke(ctx, user.ID, session.RefreshTokenHash)
		return nil, fmt.Errorf("write login audit: %w", err)
	}

	return &AuthResponse{
		User:   userToResponse(user),
		Tokens: pair,
	}, nil
}

func (s *Service) Refresh(
	ctx context.Context,
	rawRefresh string,
	ip string,
	userAgent string,
) (*security.TokenPair, error) {
	claims, err := s.jwt.Parse(rawRefresh, security.RefreshToken)
	if err != nil {
		return nil, ErrSessionInvalid
	}

	oldHash := tokenHash(rawRefresh)

	old, err := s.sessions.GetActiveByHash(ctx, oldHash)
	if err != nil {
		return nil, ErrSessionInvalid
	}

	if old.UserID != claims.UserID {
		return nil, ErrSessionInvalid
	}

	user, err := s.users.GetByID(ctx, claims.UserID)
	if err != nil || user.Status != 1 {
		return nil, ErrSessionInvalid
	}

	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		if role.Status == 1 {
			roles = append(roles, role.Code)
		}
	}

	pair, err := s.jwt.GeneratePair(user.ID, user.Username, roles)
	if err != nil {
		return nil, err
	}

	newClaims, err := s.jwt.Parse(pair.RefreshToken, security.RefreshToken)
	if err != nil {
		return nil, err
	}

	newSession := &models.AuthSession{
		ID:               uuid.New(),
		UserID:           user.ID,
		RefreshTokenHash: tokenHash(pair.RefreshToken),
		ExpiresAt:        newClaims.ExpiresAt.Time,
		IPAddress:        nullableIP(ip),
		UserAgent:        userAgent,
	}

	if err := s.sessions.Rotate(ctx, old.ID, newSession); err != nil {
		return nil, ErrSessionInvalid
	}

	return pair, nil
}

func (s *Service) Logout(
	ctx context.Context,
	userID int64,
	rawRefresh string,
) error {
	hash := tokenHash(rawRefresh)
	return s.sessions.Revoke(ctx, userID, hash)
}

func (s *Service) Me(
	ctx context.Context,
	userID int64,
) (*UserResponse, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if user.Status != 1 {
		return nil, ErrAccountDisabled
	}

	result := userToResponse(user)
	return &result, nil
}

func (s *Service) ChangePassword(
	ctx context.Context,
	userID int64,
	oldPassword string,
	newPassword string,
	ip string,
	userAgent string,
) error {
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
		if err := tx.Model(&models.User{}).
			Where("id = ?", userID).
			Updates(map[string]any{
				"password_hash":       hash,
				"password_changed_at": time.Now().UTC(),
				"updated_at":           time.Now().UTC(),
			}).Error; err != nil {
			return err
		}

		if err := tx.Model(&models.AuthSession{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}

		record := models.AuditLog{
			UserID:        &userID,
			Username:      user.Username,
			Action:        "auth.password.change",
			RequestMethod: "PUT",
			RequestPath:   "/api/v1/auth/password",
			SourceIP:      nullableIP(ip),
			UserAgent:     userAgent,
			RequestData:   map[string]any{},
			Result:        "success",
			CreatedAt:     time.Now().UTC(),
		}

		return tx.Create(&record).Error
	})
}

func (s *Service) writeAudit(
	ctx context.Context,
	user *models.User,
	action string,
	ip string,
	userAgent string,
	result string,
) error {
	record := models.AuditLog{
		UserID:      &user.ID,
		Username:    user.Username,
		Action:      action,
		SourceIP:    nullableIP(ip),
		UserAgent:   userAgent,
		RequestData: map[string]any{},
		Result:      result,
		CreatedAt:   time.Now().UTC(),
	}

	return s.audit.Create(ctx, &record)
}

func userToResponse(user *models.User) UserResponse {
	roles := make([]string, 0, len(user.Roles))

	for _, role := range user.Roles {
		if role.Status == 1 {
			roles = append(roles, role.Code)
		}
	}

	return UserResponse{
		ID:          user.ID,
		Username:    user.Username,
		Email:       user.Email,
		DisplayName: user.DisplayName,
		Status:      user.Status,
		IsSuperuser: user.IsSuperuser,
		Roles:       roles,
		CreatedAt:   user.CreatedAt,
		LastLoginAt: user.LastLoginAt,
	}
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
