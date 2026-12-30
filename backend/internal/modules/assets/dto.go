package assets

import (
	"encoding/json"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

type CreateRequest struct {
	Name         string           `json:"name" binding:"required,max=128"`
	Code         string           `json:"code" binding:"required,max=128"`
	Type         models.AssetType `json:"type" binding:"required"`
	Host         string           `json:"host" binding:"max=255"`
	Port         *int             `json:"port"`
	Description  string           `json:"description"`
	Provider     string           `json:"provider" binding:"max=64"`
	Metadata     map[string]any   `json:"metadata"`
	Tags         []string         `json:"tags"`
	Status       *int16           `json:"status"`
	CredentialID *int64           `json:"credential_id"`
	GroupID      *int64           `json:"group_id"`
}

type UpdateRequest struct {
	Name         string           `json:"name" binding:"required,max=128"`
	Code         string           `json:"code" binding:"required,max=128"`
	Type         models.AssetType `json:"type" binding:"required"`
	Host         string           `json:"host" binding:"max=255"`
	Port         *int             `json:"port"`
	Description  string           `json:"description"`
	Provider     string           `json:"provider" binding:"max=64"`
	Metadata     map[string]any   `json:"metadata"`
	Tags         []string         `json:"tags"`
	Status       *int16           `json:"status"`
	CredentialID *int64           `json:"credential_id"`
	GroupID      json.RawMessage  `json:"group_id"`
}

type QueryRequest struct {
	Page     int
	PageSize int
	Type     string
	Group    string
	Env      string
	Tag      string
	Keyword  string
	Provider string
	Status   *int16
	GroupID  string
}

type AssetResponse struct {
	ID                   int64                    `json:"id"`
	Name                 string                   `json:"name"`
	Code                 string                   `json:"code"`
	Type                 models.AssetType         `json:"type"`
	Host                 string                   `json:"host"`
	Port                 *int                     `json:"port,omitempty"`
	Description          string                   `json:"description"`
	Provider             string                   `json:"provider"`
	Metadata             map[string]any           `json:"metadata"`
	Tags                 []string                 `json:"tags"`
	Status               models.AssetStatus       `json:"status"`
	CredentialID         *int64                   `json:"credential_id,omitempty"`
	CredentialConfigured bool                     `json:"credential_configured"`
	LastHealthStatus     models.AssetHealthStatus `json:"last_health_status"`
	LastHealthCheckAt    *time.Time               `json:"last_health_check_at,omitempty"`
	LastMetrics          json.RawMessage          `json:"last_metrics,omitempty"`
	LastMetricsAt        *time.Time               `json:"last_metrics_at,omitempty"`
	GroupID              *int64                   `json:"group_id"`
	GroupName            string                   `json:"group_name,omitempty"`
	CreatedBy            *int64                   `json:"created_by,omitempty"`
	UpdatedBy            *int64                   `json:"updated_by,omitempty"`
	CreatedAt            time.Time                `json:"created_at"`
	UpdatedAt            time.Time                `json:"updated_at"`
}

type AssetListResponse struct {
	Items      []AssetResponse `json:"items"`
	Pagination Pagination      `json:"pagination"`
}

type Pagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

type CredentialMetadataResponse struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	CredentialType string    `json:"credential_type"`
	Username       string    `json:"username"`
	Status         int16     `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	Configured     bool      `json:"configured"`
}

type BindCredentialRequest struct {
	CredentialID *int64 `json:"credential_id"`
}

type TestRequest struct {
	Mode string `json:"mode" binding:"omitempty,oneof=tcp http https"`
}

type TestResponse struct {
	AssetID            int64              `json:"asset_id"`
	Success            bool               `json:"success"`
	Online             bool               `json:"online"`
	Status             string             `json:"status"`
	Mode               string             `json:"mode"`
	Address            string             `json:"address"`
	LatencyMS          int64              `json:"latency_ms"`
	HTTPStatus         int                `json:"http_status,omitempty"`
	Message            string             `json:"message"`
	TestedAt           time.Time          `json:"tested_at"`
	LinuxMetrics       *AssetLinuxMetrics `json:"linux_metrics,omitempty"`
	MetricsError       string             `json:"metrics_error,omitempty"`
	MetricsCollectedAt *time.Time         `json:"metrics_collected_at,omitempty"`
}

type HealthResponse struct {
	AssetID     int64                    `json:"asset_id"`
	Status      models.AssetHealthStatus `json:"status"`
	LastCheckAt *time.Time               `json:"last_check_at,omitempty"`
	Healthy     bool                     `json:"healthy"`
}
