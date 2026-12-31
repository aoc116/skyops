package models

import (
	"time"

	"gorm.io/gorm"
)

type Credential struct {
	ID                  int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                string         `gorm:"size:128;not null" json:"name"`
	CredentialType      string         `gorm:"size:32;not null" json:"credential_type"`
	Username            string         `gorm:"size:128" json:"username"`
	Ciphertext          []byte         `gorm:"type:bytea;not null" json:"-"`
	Nonce               []byte         `gorm:"type:bytea;not null" json:"-"`
	KeyVersion          int16          `gorm:"not null;default:1" json:"-"`
	EncryptionAlgorithm string         `gorm:"size:32;not null" json:"-"`
	AssetID             *int64         `json:"asset_id,omitempty"`
	CreatedBy           *int64         `json:"created_by,omitempty"`
	UpdatedBy           *int64         `json:"updated_by,omitempty"`
	Status              int16          `gorm:"default:1" json:"status"`
	LastUsedAt          *time.Time     `json:"last_used_at,omitempty"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	DeletedAt           gorm.DeletedAt `gorm:"index" json:"-"`
}

func (Credential) TableName() string {
	return "credentials"
}
