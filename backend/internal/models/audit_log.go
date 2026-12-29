package models

import (
	"time"
)

type AuditLog struct {
	ID            int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID        *int64         `json:"user_id,omitempty"`
	Username      string         `gorm:"size:64" json:"username"`
	Action        string         `gorm:"size:128;not null" json:"action"`
	ResourceType  string         `gorm:"size:64" json:"resource_type"`
	ResourceID    string         `gorm:"size:128" json:"resource_id"`
	AssetID       *int64         `json:"asset_id,omitempty"`
	RequestMethod string         `gorm:"size:16" json:"request_method"`
	RequestPath   string         `json:"request_path"`
	SourceIP      *string        `gorm:"type:inet" json:"source_ip,omitempty"`
	UserAgent     string         `json:"user_agent"`
	RequestData   map[string]any `gorm:"type:jsonb;serializer:json" json:"request_data"`
	Result        string         `gorm:"size:32;not null" json:"result"`
	ErrorMessage  string         `json:"error_message"`
	DurationMS    *int64         `json:"duration_ms,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

func (AuditLog) TableName() string {
	return "audit_logs"
}
