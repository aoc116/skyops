package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	remotegw "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	websocketWriteTimeout = 10 * time.Second
	websocketPongTimeout  = 60 * time.Second
	websocketPingInterval = 25 * time.Second
	websocketMaxMessage   = 64 * 1024
)

type Handler struct {
	service  *Service
	upgrader websocket.Upgrader
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     checkWebSocketOrigin,
		},
	}
}

func (h *Handler) Exec(c *gin.Context) {
	assetID, err := parseRemoteAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := remoteUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request ExecRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid command request")
		return
	}

	timeout := time.Duration(request.Timeout) * time.Second

	result, err := h.service.Exec(
		c.Request.Context(),
		userID,
		assetID,
		request.Command,
		timeout,
	)

	if err != nil {
		switch {
		case errors.Is(err, ErrRemoteAccessDenied):
			response.Forbidden(c, "remote access denied")

		case errors.Is(err, ErrRemoteAssetInvalid):
			response.BadRequest(c, "invalid remote asset")

		case errors.Is(err, ErrRemoteCredentialMissing):
			response.BadRequest(c, "SSH credential is not configured")

		default:
			response.InternalError(c, "remote command execution failed")
		}

		return
	}

	response.Success(c, result)
}

func (h *Handler) CreateTerminalTicket(c *gin.Context) {
	assetID, err := parseRemoteAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	userID, ok := remoteUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request TerminalTicketRequest

	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			response.BadRequest(c, "invalid terminal configuration")
			return
		}
	}

	if request.Rows == 0 {
		request.Rows = 24
	}

	if request.Cols == 0 {
		request.Cols = 80
	}

	raw, ticket, err := h.service.IssueTerminalTicket(
		c.Request.Context(),
		userID,
		assetID,
		request.Rows,
		request.Cols,
	)

	if err != nil {
		switch {
		case errors.Is(err, ErrRemoteAccessDenied):
			response.Forbidden(c, "remote access denied")

		case errors.Is(err, ErrRemoteAssetInvalid):
			response.BadRequest(c, "asset does not support SSH")

		case errors.Is(err, ErrRemoteCredentialMissing):
			response.BadRequest(c, "SSH credential is not configured")

		default:
			response.InternalError(c, "create terminal ticket failed")
		}

		return
	}

	response.Created(c, TerminalTicketResponse{
		Ticket:    raw,
		ExpiresAt: ticket.ExpiresAt,
		AssetID:   assetID,
	})
}

func (h *Handler) WebSocketTerminal(c *gin.Context) {
	conn, err := h.upgrader.Upgrade(
		c.Writer,
		c.Request,
		nil,
	)
	if err != nil {
		return
	}

	defer conn.Close()

	raw := strings.TrimSpace(c.Query("ticket"))
	if raw == "" {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, payload, readErr := conn.ReadMessage()
		if readErr != nil {
			return
		}
		var hello struct {
			Type   string `json:"type"`
			Ticket string `json:"ticket"`
		}
		if json.Unmarshal(payload, &hello) != nil || hello.Ticket == "" {
			return
		}
		raw = strings.TrimSpace(hello.Ticket)
	}

	ticket, err := h.service.Tickets().Consume(raw)
	if err != nil {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "unauthorized"),
			time.Now().Add(websocketWriteTimeout),
		)
		return
	}

	conn.SetReadLimit(websocketMaxMessage)

	terminalContext, cancel := context.WithTimeout(
		context.Background(),
		8*time.Hour,
	)
	defer cancel()

	terminal, cleanup, err := h.service.OpenTerminal(
		terminalContext,
		ticket,
	)
	if err != nil {
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(
				websocket.CloseInternalServerErr,
				"terminal connection failed",
			),
			time.Now().Add(websocketWriteTimeout),
		)
		return
	}

	defer cleanup()

	if err := conn.SetReadDeadline(
		time.Now().Add(websocketPongTimeout),
	); err != nil {
		return
	}

	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(
			time.Now().Add(websocketPongTimeout),
		)
	})

	writer := &websocketWriter{
		conn: conn,
	}

	if err := writer.writeJSON(
		TerminalConnectedMessage{
			Type:    "connected",
			AssetID: ticket.AssetID,
		},
	); err != nil {
		return
	}

	done := make(chan struct{})
	var finish sync.Once

	stop := func() {
		finish.Do(func() {
			close(done)
			cancel()
			_ = terminal.Close()
		})
	}

	defer stop()

	go h.streamTerminalOutput(
		terminal,
		writer,
		done,
	)

	go func() {
		ticker := time.NewTicker(websocketPingInterval)
		defer ticker.Stop()

		for {
			select {
			case <-done:
				return

			case <-terminalContext.Done():
				return

			case <-ticker.C:
				if err := writer.writeControl(
					websocket.PingMessage,
					[]byte("ping"),
				); err != nil {
					stop()
					return
				}
			}
		}
	}()

	for {
		select {
		case <-done:
			return

		case <-terminalContext.Done():
			return

		default:
		}

		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}

		if messageType != websocket.TextMessage {
			if messageType == websocket.CloseMessage {
				return
			}
			continue
		}

		var message TerminalInputMessage

		if err := json.Unmarshal(payload, &message); err != nil {
			_ = writer.writeJSON(
				TerminalErrorMessage{
					Type:    "error",
					Message: "invalid terminal message",
				},
			)
			continue
		}

		switch message.Type {
		case "input":
			if len(message.Data) > 32768 {
				_ = writer.writeJSON(
					TerminalErrorMessage{
						Type:    "error",
						Message: "terminal input too large",
					},
				)
				continue
			}

			if _, err := terminal.Write([]byte(message.Data)); err != nil {
				return
			}

		case "resize":
			if err := terminal.Resize(
				remotegw.TerminalSize{
					Rows: message.Rows,
					Cols: message.Cols,
				},
			); err != nil {
				_ = writer.writeJSON(
					TerminalErrorMessage{
						Type:    "error",
						Message: "terminal resize failed",
					},
				)
			}

		case "ping":
			if err := writer.writeJSON(
				TerminalOutputMessage{
					Type: "pong",
				},
			); err != nil {
				return
			}

		default:
			_ = writer.writeJSON(
				TerminalErrorMessage{
					Type:    "error",
					Message: "unsupported terminal message",
				},
			)
		}
	}
}

func (h *Handler) streamTerminalOutput(
	terminal interface {
		Read([]byte) (int, error)
	},
	writer *websocketWriter,
	done <-chan struct{},
) {
	buffer := make([]byte, 8192)

	for {
		n, err := terminal.Read(buffer)

		if n > 0 {
			message := TerminalOutputMessage{
				Type: "output",
				Data: string(buffer[:n]),
			}

			if writeErr := writer.writeJSON(message); writeErr != nil {
				return
			}
		}

		if err != nil {
			_ = writer.writeJSON(
				TerminalErrorMessage{
					Type:    "error",
					Message: "terminal stream closed",
				},
			)

			_ = writer.writeControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(
					websocket.CloseNormalClosure,
					"terminal closed",
				),
			)

			return
		}

		select {
		case <-done:
			return
		default:
		}
	}
}

type websocketWriter struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (w *websocketWriter) writeJSON(value any) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	_ = w.conn.SetWriteDeadline(
		time.Now().Add(websocketWriteTimeout),
	)

	return w.conn.WriteJSON(value)
}

func (w *websocketWriter) writeControl(
	messageType int,
	data []byte,
) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.conn.WriteControl(
		messageType,
		data,
		time.Now().Add(websocketWriteTimeout),
	)
}

func parseRemoteAssetID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(
		c.Param("asset_id"),
		10,
		64,
	)

	if err != nil || id <= 0 {
		return 0, errors.New("invalid asset ID")
	}

	return id, nil
}

func remoteUserID(c *gin.Context) (int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, false
	}

	userID, ok := value.(int64)

	return userID, ok && userID > 0
}

func checkWebSocketOrigin(request *http.Request) bool {
	origin := request.Header.Get("Origin")

	if origin == "" {
		return false
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}

	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return false
	}

	originHost := strings.ToLower(parsed.Host)
	requestHost := strings.ToLower(request.Host)

	return originHost == requestHost
}
