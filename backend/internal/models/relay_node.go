package models

import (
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	RelayProtocolGUCADTLS = "guacd_tls"
	RelayProtocolGUCLocal = "guacd_local"

	RelayHealthUnknown   = "unknown"
	RelayHealthHealthy   = "healthy"
	RelayHealthUnhealthy = "unhealthy"

	RelayStatusDisabled = 0
	RelayStatusEnabled  = 1
)

type RelayNode struct {
	ID int64 `gorm:"primaryKey" json:"id"`

	Name string `gorm:"size:128;not null" json:"name"`

	Region string `gorm:"size:128;not null;default:''" json:"region"`

	LineTag string `gorm:"column:line_tag;size:128;not null;default:''" json:"line_tag"`

	Address string `gorm:"size:255;not null" json:"address"`

	Port int `gorm:"not null;default:4822" json:"port"`

	ProtocolMode string `gorm:"size:32;not null" json:"protocol_mode"`

	TLSServerName string `gorm:"size:255;not null;default:''" json:"tls_server_name"`

	TLSCAPEM string `gorm:"column:tls_ca_pem;type:text;not null;default:''" json:"-"`

	TLSClientCertPEM string `gorm:"column:tls_client_cert_pem;type:text;not null;default:''" json:"-"`

	TLSClientKeyPEM string `gorm:"column:tls_client_key_pem;type:text;not null;default:''" json:"-"`

	RequireMTLS bool `gorm:"column:require_mtls;not null;default:true" json:"require_mtls"`

	AllowedSourceCIDRs string `gorm:"column:allowed_source_cidrs;type:text;not null;default:''" json:"allowed_source_cidrs"`

	Status int16 `gorm:"not null;default:1" json:"status"`

	HealthStatus string `gorm:"size:32;not null;default:unknown" json:"health_status"`

	LatencyMS int64 `gorm:"not null;default:-1" json:"latency_ms"`

	Weight int `gorm:"not null;default:100" json:"weight"`

	Priority int `gorm:"not null;default:100" json:"priority"`

	LastProbeAt *time.Time `json:"last_probe_at"`

	LastError string `gorm:"size:512;not null;default:''" json:"last_error"`

	MaxConnections int `gorm:"not null;default:100" json:"max_connections"`

	ActiveConnections int `gorm:"not null;default:0" json:"active_connections"`

	Description string `gorm:"size:512;not null;default:''" json:"description"`

	CreatedBy *int64 `json:"created_by"`

	UpdatedBy *int64 `json:"updated_by"`

	CreatedAt time.Time `json:"created_at"`

	UpdatedAt time.Time `json:"updated_at"`
}

func (RelayNode) TableName() string {
	return "relay_nodes"
}

func (n *RelayNode) Normalize() {
	n.Name = strings.TrimSpace(n.Name)
	n.Region = strings.TrimSpace(n.Region)
	n.LineTag = strings.TrimSpace(n.LineTag)
	n.Address = strings.TrimSpace(n.Address)
	n.TLSServerName = strings.TrimSpace(n.TLSServerName)
	n.Description = strings.TrimSpace(n.Description)
	n.LastError = strings.TrimSpace(n.LastError)

	if n.Port == 0 {
		n.Port = 4822
	}

	if n.Weight == 0 {
		n.Weight = 100
	}

	if n.Priority == 0 {
		n.Priority = 100
	}

	if n.MaxConnections == 0 {
		n.MaxConnections = 100
	}
}

func (n RelayNode) Endpoint() string {
	return net.JoinHostPort(
		strings.Trim(n.Address, "[]"),
		strconv.Itoa(n.Port),
	)
}

func (n RelayNode) IsEnabled() bool {
	return n.Status == RelayStatusEnabled
}

func (n RelayNode) IsHealthy() bool {
	return n.IsEnabled() &&
		n.HealthStatus == RelayHealthHealthy &&
		n.LatencyMS >= 0 &&
		n.ActiveConnections < n.MaxConnections
}

func (n RelayNode) IsLocalLoopback() bool {
	if n.ProtocolMode != RelayProtocolGUCLocal {
		return false
	}

	ip := net.ParseIP(strings.Trim(n.Address, "[]"))

	return ip != nil && ip.IsLoopback()
}

func (n RelayNode) IsValidProtocol() bool {
	switch n.ProtocolMode {
	case RelayProtocolGUCADTLS:
		return true

	case RelayProtocolGUCLocal:
		return n.IsLocalLoopback()

	default:
		return false
	}
}
