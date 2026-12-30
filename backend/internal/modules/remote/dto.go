package remote

import (
	"time"

	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
)

type ExecRequest struct {
	Command string `json:"command" binding:"required,max=32768"`
	Timeout int    `json:"timeout,omitempty"`
}

type ExecResponse struct {
	AssetID  int64         `json:"asset_id"`
	ExitCode int           `json:"exit_code"`
	Stdout   string        `json:"stdout"`
	Stderr   string        `json:"stderr"`
	Duration time.Duration `json:"duration"`
}

type TerminalTicketRequest struct {
	Rows int `json:"rows,omitempty"`
	Cols int `json:"cols,omitempty"`
}

type TerminalTicketResponse struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
	AssetID   int64     `json:"asset_id"`
}

type TerminalInputMessage struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Rows int    `json:"rows,omitempty"`
	Cols int    `json:"cols,omitempty"`
}

type TerminalOutputMessage struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
}

type TerminalResizeMessage struct {
	Type string                `json:"type"`
	Size remotegw.TerminalSize `json:"size"`
}

type TerminalConnectedMessage struct {
	Type    string `json:"type"`
	AssetID int64  `json:"asset_id"`
}

type TerminalErrorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}
