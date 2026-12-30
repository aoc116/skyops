package panels

import (
	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
)

type InfoResponse struct {
	AssetID  int64       `json:"asset_id"`
	Provider string      `json:"provider"`
	Info     *panel.Info `json:"info"`
}

type HealthResponse struct {
	AssetID  int64         `json:"asset_id"`
	Provider string        `json:"provider"`
	Health   *panel.Health `json:"health"`
}

type SiteListResponse struct {
	Items []panel.Site `json:"items"`
	Total int          `json:"total"`
}

type CreateSiteRequest struct {
	Name       string   `json:"name" binding:"required,max=255"`
	Domains    []string `json:"domains" binding:"required,min=1,max=100"`
	RootPath   string   `json:"root_path" binding:"required,max=1024"`
	PHPVersion string   `json:"php_version" binding:"max=16"`
	Port       int      `json:"port"`
	Type       string   `json:"type" binding:"max=32"`
	Remark     string   `json:"remark" binding:"max=255"`
}

type CertificateListResponse struct {
	Items []panel.Certificate `json:"items"`
	Total int                 `json:"total"`
}

type ServiceListResponse struct {
	Items []panel.Service `json:"items"`
	Total int             `json:"total"`
}

type ContainerListResponse struct {
	Items []panel.Container `json:"items"`
	Total int               `json:"total"`
}

type CapabilitiesResponse struct {
	AssetID      int64              `json:"asset_id"`
	Provider     string             `json:"provider"`
	Capabilities panel.Capabilities `json:"capabilities"`
}

type ActionResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}
