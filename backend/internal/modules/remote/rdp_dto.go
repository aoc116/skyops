package remote

import (
	"time"

	"github.com/google/uuid"
)

type CreateRDPTicketRequest struct {
	Mode        string `json:"mode"`
	RelayNodeID int64  `json:"relay_node_id"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
}

type RDPTicketResponse struct {
	Ticket      string    `json:"ticket"`
	AssetID     int64     `json:"asset_id"`
	RelayNodeID int64     `json:"relay_node_id"`
	RelayName   string    `json:"relay_name"`
	Region      string    `json:"region"`
	LineTag     string    `json:"line_tag"`
	LatencyMS   int64     `json:"latency_ms"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type RDPConnectionTicket struct {
	ID        uuid.UUID
	UserID    int64
	AssetID   int64
	RelayID   int64
	Width     int
	Height    int
	ExpiresAt time.Time
}

type RDPConnectionResult struct {
	AssetID     int64
	RelayNodeID int64
	StartedAt   time.Time
}
