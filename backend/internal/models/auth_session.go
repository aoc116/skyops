package models

import (
	"time"

	"github.com/google/uuid"
)

type AuthSession struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID           int64      `gorm:"not null;index" json:"user_id"`
	RefreshTokenHash string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	ExpiresAt         time.Time  `gorm:"not null;index" json:"expires_at"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	ReplacedBy        *uuid.UUID `gorm:"type:uuid" json:"replaced_by,omitempty"`
	IPAddress         *string    `gorm:"type:inet" json:"ip_address,omitempty"`
	UserAgent         string     `json:"user_agent"`
	CreatedAt         time.Time  `json:"created_at"`
	LastUsedAt        *time.Time `json:"last_used_at,omitempty"`
}

func (AuthSession) TableName() string {
	return "auth_sessions"
}
