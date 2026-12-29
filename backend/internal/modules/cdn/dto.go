package cdn

import provider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"

type HealthResponse struct {
	AssetID  int64            `json:"asset_id"`
	Provider string           `json:"provider"`
	Health   *provider.Health `json:"health"`
}

type NodeListResponse struct {
	Items []provider.Node `json:"items"`
	Total int             `json:"total"`
}

type DomainListResponse struct {
	Items []provider.Domain `json:"items"`
	Total int               `json:"total"`
}

type CreateDomainRequest struct {
	Domain      string            `json:"domain" binding:"required,max=253"`
	Origins     []provider.Origin `json:"origins" binding:"required,min=1,max=32"`
	HTTPS       bool              `json:"https"`
	NodeGroup   string            `json:"node_group" binding:"max=128"`
	CacheStatus string            `json:"cache_status" binding:"max=64"`
	Remark      string            `json:"remark" binding:"max=255"`
}

type UpdateDomainRequest struct {
	Origins     []provider.Origin `json:"origins,omitempty"`
	HTTPS       *bool             `json:"https,omitempty"`
	NodeGroup   string            `json:"node_group,omitempty"`
	CacheStatus string            `json:"cache_status,omitempty"`
	Remark      string            `json:"remark,omitempty"`
}

type CacheRequest struct {
	Domains []string `json:"domains,omitempty"`
	URLs    []string `json:"urls,omitempty"`
	All     bool     `json:"all"`
}

type CacheResponse struct {
	Result *provider.CacheResult `json:"result"`
}

type CertificateListResponse struct {
	Items []provider.Certificate `json:"items"`
	Total int                    `json:"total"`
}

type ProtectionResponse struct {
	Protection *provider.Protection `json:"protection"`
}

type UpdateProtectionRequest struct {
	Enabled       bool           `json:"enabled"`
	WAFEnabled    bool           `json:"waf_enabled"`
	CCEnabled     bool           `json:"cc_enabled"`
	RateLimit     int            `json:"rate_limit"`
	ChallengeMode string         `json:"challenge_mode"`
	Settings      map[string]any `json:"settings"`
}

type CapabilitiesResponse struct {
	AssetID      int64                 `json:"asset_id"`
	Provider     string                `json:"provider"`
	Capabilities provider.Capabilities `json:"capabilities"`
}

type ActionResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}
