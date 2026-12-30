package relays

import (
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

type CreateRelayRequest struct {
	Name           string `json:"name" binding:"required,max=128"`
	Region         string `json:"region"`
	LineTag        string `json:"line_tag"`
	Address        string `json:"address" binding:"required,max=255"`
	Port           int    `json:"port"`
	ProtocolMode   string `json:"protocol_mode" binding:"required"`
	TLSServerName  string `json:"tls_server_name"`
	TLSCAPEM       string `json:"tls_ca_pem"`
	Weight         int    `json:"weight"`
	Priority       int    `json:"priority"`
	MaxConnections int    `json:"max_connections"`
	Description    string `json:"description"`
}

type UpdateRelayRequest struct {
	Name           string  `json:"name" binding:"required,max=128"`
	Region         string  `json:"region"`
	LineTag        string  `json:"line_tag"`
	Address        string  `json:"address" binding:"required,max=255"`
	Port           int     `json:"port"`
	ProtocolMode   string  `json:"protocol_mode" binding:"required"`
	TLSServerName  string  `json:"tls_server_name"`
	TLSCAPEM       *string `json:"tls_ca_pem"`
	Weight         int     `json:"weight"`
	Priority       int     `json:"priority"`
	MaxConnections int     `json:"max_connections"`
	Description    string  `json:"description"`
	Status         int16   `json:"status"`
}

type RelayListQuery struct {
	Page     int    `form:"page"`
	PageSize int    `form:"page_size"`
	Keyword  string `form:"keyword"`
	Region   string `form:"region"`
	LineTag  string `form:"line_tag"`
	Status   *int16 `form:"status"`
}

type RelayResponse struct {
	ID                int64      `json:"id"`
	Name              string     `json:"name"`
	Region            string     `json:"region"`
	LineTag           string     `json:"line_tag"`
	Address           string     `json:"address"`
	Port              int        `json:"port"`
	ProtocolMode      string     `json:"protocol_mode"`
	TLSServerName     string     `json:"tls_server_name"`
	HasCustomCA       bool       `json:"has_custom_ca"`
	Status            int16      `json:"status"`
	HealthStatus      string     `json:"health_status"`
	LatencyMS         int64      `json:"latency_ms"`
	Weight            int        `json:"weight"`
	Priority          int        `json:"priority"`
	LastProbeAt       *time.Time `json:"last_probe_at"`
	LastError         string     `json:"last_error"`
	MaxConnections    int        `json:"max_connections"`
	ActiveConnections int        `json:"active_connections"`
	Description       string     `json:"description"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type RelayListResponse struct {
	Items    []RelayResponse `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

type RelayProbeResponse struct {
	RelayID      int64     `json:"relay_id"`
	Healthy      bool      `json:"healthy"`
	LatencyMS    int64     `json:"latency_ms"`
	ProtocolMode string    `json:"protocol_mode"`
	Address      string    `json:"address"`
	CheckedAt    time.Time `json:"checked_at"`
	Message      string    `json:"message"`
}

type RelaySelectionResponse struct {
	Relay RelayResponse `json:"relay"`
	Mode  string        `json:"mode"`
}

func toRelayResponse(node *models.RelayNode) RelayResponse {
	return RelayResponse{
		ID:                node.ID,
		Name:              node.Name,
		Region:            node.Region,
		LineTag:           node.LineTag,
		Address:           node.Address,
		Port:              node.Port,
		ProtocolMode:      node.ProtocolMode,
		TLSServerName:     node.TLSServerName,
		HasCustomCA:       node.TLSCAPEM != "",
		Status:            node.Status,
		HealthStatus:      node.HealthStatus,
		LatencyMS:         node.LatencyMS,
		Weight:            node.Weight,
		Priority:          node.Priority,
		LastProbeAt:       node.LastProbeAt,
		LastError:         node.LastError,
		MaxConnections:    node.MaxConnections,
		ActiveConnections: node.ActiveConnections,
		Description:       node.Description,
		CreatedAt:         node.CreatedAt,
		UpdatedAt:         node.UpdatedAt,
	}
}
