package models

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	ID                         int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	Username                   string         `gorm:"size:64;uniqueIndex;not null" json:"username"`
	Email                      *string        `gorm:"size:255;uniqueIndex" json:"email,omitempty"`
	SecondaryPasswordHash      string         `gorm:"not null;default:''" json:"-"`
	SecondaryPasswordUpdatedAt *time.Time     `json:"-"`
	PasswordHash               string         `gorm:"size:255;not null" json:"-"`
	DisplayName                string         `gorm:"size:128" json:"display_name"`
	Avatar                     string         `gorm:"size:512" json:"avatar"`
	Status                     int16          `gorm:"default:1" json:"status"`
	IsSuperuser                bool           `gorm:"default:false" json:"is_superuser"`
	LastLoginAt                *time.Time     `json:"last_login_at,omitempty"`
	LastLoginIP                *string        `gorm:"type:inet" json:"last_login_ip,omitempty"`
	PasswordChangedAt          *time.Time     `json:"password_changed_at,omitempty"`
	TOTPSecretCipher           []byte         `gorm:"column:totp_secret_ciphertext" json:"-"`
	TOTPSecretNonce            []byte         `gorm:"column:totp_secret_nonce" json:"-"`
	TOTPEnabled                bool           `gorm:"column:totp_enabled;not null;default:false" json:"totp_enabled"`
	FailedLoginCount           int            `gorm:"not null;default:0" json:"-"`
	LockedUntil                *time.Time     `json:"-"`
	CreatedAt                  time.Time      `json:"created_at"`
	UpdatedAt                  time.Time      `json:"updated_at"`
	DeletedAt                  gorm.DeletedAt `gorm:"index" json:"-"`
	Roles                      []Role         `gorm:"many2many:user_roles" json:"roles,omitempty"`
}

func (User) TableName() string {
	return "users"
}
