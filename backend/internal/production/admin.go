package production

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"gorm.io/gorm"
)

var ErrPasswordRequired = errors.New("password required for a new administrator or reset")
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,64}$`)

type AdminOptions struct {
	Username      string
	Email         string
	Password      string
	ResetPassword bool
}

type AdminResult struct {
	ID            int64
	Created       bool
	PasswordReset bool
}

// EnsureAdmin never silently promotes an existing ordinary account.
// All user and role changes are committed together.
func EnsureAdmin(ctx context.Context, db *gorm.DB, opt AdminOptions) (AdminResult, error) {
	var result AdminResult
	opt.Username = strings.TrimSpace(opt.Username)
	opt.Email = strings.TrimSpace(opt.Email)
	if !usernamePattern.MatchString(opt.Username) {
		return result, errors.New("invalid administrator username")
	}
	if opt.Email != "" {
		addr, err := mail.ParseAddress(opt.Email)
		if err != nil || addr.Address != opt.Email || len(opt.Email) > 254 {
			return result, errors.New("invalid administrator email")
		}
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(581304129, 14)").Error; err != nil {
			return err
		}
		var roleID int64
		var codeExists bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_schema=current_schema() AND table_name='roles' AND column_name='code')`).Scan(&codeExists).Error; err != nil {
			return err
		}
		roleCol := "name"
		if codeExists {
			roleCol = "code"
		}
		if err := tx.Raw("SELECT id FROM roles WHERE "+roleCol+" = ? FOR SHARE", "super_admin").Scan(&roleID).Error; err != nil {
			return err
		}
		if roleID == 0 {
			return errors.New("super_admin role missing; apply all migrations first")
		}
		var user struct {
			ID          int64
			IsSuperuser bool
			Status      int
		}
		if err := tx.Raw(`SELECT id, is_superuser, status FROM users WHERE username = ? FOR UPDATE`, opt.Username).Scan(&user).Error; err != nil {
			return err
		}
		if user.ID != 0 && (!user.IsSuperuser || user.Status != 1) {
			return errors.New("refusing to elevate or reactivate an existing ordinary/disabled account")
		}
		if user.ID == 0 || opt.ResetPassword {
			if opt.Password == "" {
				return ErrPasswordRequired
			}
			if len(opt.Password) < 16 || len(opt.Password) > 256 || strings.ContainsAny(opt.Password, "\x00\r\n") {
				return errors.New("administrator password must contain 16–256 bytes and no NUL/newline")
			}
			hash, err := security.HashPassword(opt.Password)
			if err != nil {
				return errors.New("password hashing failed")
			}
			if user.ID == 0 {
				email := opt.Email
				if email == "" {
					email = opt.Username + "@localhost.invalid"
				}
				if err := tx.Raw(`INSERT INTO users
					(username, email, password_hash, is_superuser, status, created_at, updated_at)
					VALUES (?, ?, ?, TRUE, 1, now(), now()) RETURNING id`,
					opt.Username, email, hash).Scan(&user.ID).Error; err != nil {
					return errors.New("administrator insert failed; check unique email and users schema")
				}
				result.Created = true
			} else {
				if err := tx.Exec(`UPDATE users SET password_hash=?, updated_at=now() WHERE id=?`, hash, user.ID).Error; err != nil {
					return errors.New("administrator password update failed")
				}
				// Revoke existing refresh sessions when this table is present.
				var sessionsExist bool
				if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.tables
					WHERE table_schema=current_schema() AND table_name='auth_sessions')`).Scan(&sessionsExist).Error; err != nil {
					return err
				}
				if sessionsExist {
					if err := tx.Exec("DELETE FROM auth_sessions WHERE user_id=?", user.ID).Error; err != nil {
						return errors.New("revoke refresh sessions failed")
					}
				}
				result.PasswordReset = true
			}
		}
		if err := tx.Exec(`INSERT INTO user_roles (user_id, role_id)
			VALUES (?, ?) ON CONFLICT DO NOTHING`, user.ID, roleID).Error; err != nil {
			return errors.New("administrator role binding failed")
		}
		result.ID = user.ID
		return nil
	})
	if err != nil {
		return AdminResult{}, err
	}
	return result, nil
}
