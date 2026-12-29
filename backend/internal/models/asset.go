package models

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AssetStatus int16

const (
	AssetStatusDisabled AssetStatus = 0
	AssetStatusEnabled  AssetStatus = 1
	AssetStatusLocked   AssetStatus = 2
)

type AssetHealthStatus string

const (
	AssetHealthUnknown   AssetHealthStatus = "unknown"
	AssetHealthChecking  AssetHealthStatus = "checking"
	AssetHealthHealthy   AssetHealthStatus = "healthy"
	AssetHealthUnhealthy AssetHealthStatus = "unhealthy"
)

type AssetType string

const (
	AssetTypeServer    AssetType = "server"
	AssetTypePanel     AssetType = "panel"
	AssetTypeCDNMaster AssetType = "cdn_master"
	AssetTypeCDNNode   AssetType = "cdn_node"
	AssetTypeCloud     AssetType = "cloud"
	AssetTypeRDPServer AssetType = "rdp_server"
)

func (t AssetType) Valid() bool {
	switch t {
	case AssetTypeServer,
		AssetTypePanel,
		AssetTypeCDNMaster,
		AssetTypeCDNNode,
		AssetTypeCloud,
		AssetTypeRDPServer:
		return true
	default:
		return false
	}
}

func (s AssetHealthStatus) Valid() bool {
	switch s {
	case AssetHealthUnknown,
		AssetHealthChecking,
		AssetHealthHealthy,
		AssetHealthUnhealthy:
		return true
	default:
		return false
	}
}

type Asset struct {
	ID                int64             `gorm:"primaryKey;autoIncrement" json:"id"`
	Name              string            `gorm:"size:128;not null" json:"name"`
	Code              string            `gorm:"size:128;uniqueIndex;not null" json:"code"`
	Type              AssetType         `gorm:"column:type;size:32;not null" json:"type"`
	Host              string            `gorm:"size:255" json:"host"`
	Port              *int              `json:"port,omitempty"`
	Description       string            `json:"description"`
	Provider          string            `gorm:"size:64" json:"provider"`
	CredentialID      *int64            `json:"credential_id,omitempty"`
	Metadata          map[string]any    `gorm:"type:jsonb;serializer:json" json:"metadata"`
	Tags              []string          `gorm:"type:jsonb;serializer:json" json:"tags"`
	Status            AssetStatus       `gorm:"default:1" json:"status"`
	LastHealthStatus  AssetHealthStatus `gorm:"size:32" json:"last_health_status"`
	LastHealthCheckAt *time.Time        `json:"last_health_check_at,omitempty"`
	LastMetrics       json.RawMessage   `gorm:"type:jsonb" json:"last_metrics,omitempty"`
	LastMetricsAt     *time.Time        `gorm:"column:last_metrics_at" json:"last_metrics_at,omitempty"`
	GroupID           *int64            `gorm:"column:group_id;index" json:"group_id"`
	GroupName         string            `gorm:"->;column:group_name" json:"group_name,omitempty"`
	CreatedBy         *int64            `json:"created_by,omitempty"`
	UpdatedBy         *int64            `json:"updated_by,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	DeletedAt         gorm.DeletedAt    `gorm:"index" json:"-"`
}

func (Asset) TableName() string {
	return "assets"
}

func (a *Asset) BeforeCreate(tx *gorm.DB) error {
	if a.Metadata == nil {
		a.Metadata = make(map[string]any)
	}

	if a.Tags == nil {
		a.Tags = []string{}
	}

	if a.LastHealthStatus == "" {
		a.LastHealthStatus = AssetHealthUnknown
	}

	return nil
}

func (a *Asset) Normalize() {
	if a.Metadata == nil {
		a.Metadata = make(map[string]any)
	}

	if a.Tags == nil {
		a.Tags = []string{}
	}
}

func (a *Asset) MetadataString(key string) string {
	if a.Metadata == nil {
		return ""
	}

	value, exists := a.Metadata[key]
	if !exists {
		return ""
	}

	result, ok := value.(string)
	if !ok {
		return ""
	}

	return result
}

func (a *Asset) IsLinuxSSHAsset() bool {
	if a == nil {
		return false
	}

	osName := strings.ToLower(strings.TrimSpace(a.MetadataString("os")))
	if osName == "" {
		osName = strings.ToLower(strings.TrimSpace(a.MetadataString("os_type")))
	}
	if osName == "windows" {
		return false
	}

	switch strings.ToLower(strings.TrimSpace(string(a.Type))) {
	case "server", "cloud", "linux", "linux_ssh", "ssh", "linux_server":
		return true
	default:
		return false
	}
}

func (a *Asset) MetadataJSON() json.RawMessage {
	if a.Metadata == nil {
		return json.RawMessage(`{}`)
	}

	data, err := json.Marshal(a.Metadata)
	if err != nil {
		return json.RawMessage(`{}`)
	}

	return data
}
