package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	remoteprovider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type RDPHandler struct {
	service *RDPService
}

func NewRDPHandler(service *RDPService) *RDPHandler {
	return &RDPHandler{service: service}
}

func (h *RDPHandler) CreateTicket(c *gin.Context) {
	userValue, exists := c.Get(security.ContextUserID)

	if !exists {
		rdpHTTPError(c, http.StatusUnauthorized, "authentication required")
		return
	}

	userID, ok := userValue.(int64)

	if !ok || userID <= 0 {
		rdpHTTPError(c, http.StatusUnauthorized, "invalid user context")
		return
	}

	assetID, err := parsePositiveID(c.Param("asset_id"))

	if err != nil {
		rdpHTTPError(c, http.StatusBadRequest, "invalid asset ID")
		return
	}

	var request CreateRDPTicketRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		rdpHTTPError(c, http.StatusBadRequest, "invalid RDP ticket request")
		return
	}

	result, err := h.service.IssueTicket(
		c.Request.Context(),
		userID,
		assetID,
		request,
	)

	if err != nil {
		rdpHTTPError(c, http.StatusBadRequest, err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    result,
	})
}

func parsePositiveID(raw string) (int64, error) {
	return parsePositiveInt64(raw)
}

func parsePositiveInt64(raw string) (int64, error) {
	var id int64

	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0, errors.New("invalid ID")
		}

		id = id*10 + int64(ch-'0')

		if id > 1<<62 {
			return 0, errors.New("ID overflow")
		}
	}

	if id <= 0 {
		return 0, errors.New("invalid ID")
	}

	return id, nil
}

func rdpHTTPError(
	c *gin.Context,
	status int,
	message string,
) {
	c.JSON(status, gin.H{
		"code":    status,
		"message": message,
		"data":    nil,
	})
}

type rdpResizeMessage struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

var rdpUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     checkWebSocketOrigin,
}

func (h *RDPHandler) WebSocketRDP(c *gin.Context) {
	ws, err := rdpUpgrader.Upgrade(
		c.Writer,
		c.Request,
		nil,
	)

	if err != nil {
		return
	}

	defer ws.Close()

	rawTicket := strings.TrimSpace(c.Query("ticket"))
	if rawTicket == "" {
		_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, payload, readErr := ws.ReadMessage()
		if readErr != nil {
			return
		}
		var hello struct {
			Type   string `json:"type"`
			Ticket string `json:"ticket"`
		}
		if json.Unmarshal(payload, &hello) != nil {
			rawTicket = strings.TrimSpace(string(payload))
		} else {
			rawTicket = strings.TrimSpace(hello.Ticket)
		}
	}

	if rawTicket == "" || len(rawTicket) > 128 {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "unauthorized"), time.Now().Add(time.Second))
		return
	}

	ticket, err := h.service.ConsumeTicket(rawTicket)

	if err != nil {
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "unauthorized"), time.Now().Add(time.Second))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Hour)
	defer cancel()

	ws.SetReadLimit(16 << 20)
	_ = ws.SetReadDeadline(time.Now().Add(60 * time.Second))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	stream, _, err := h.service.OpenSession(
		ctx,
		ticket,
	)

	if err != nil {
		_ = ws.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(
				websocket.ClosePolicyViolation,
				"RDP connection failed",
			),
			time.Now().Add(time.Second),
		)
		return
	}

	var closeOnce sync.Once

	closeSession := func() {
		closeOnce.Do(func() {
			cancel()
			_ = stream.Close()
			_ = ws.Close()
		})
	}

	defer closeSession()

	_ = ws.WriteControl(
		websocket.PingMessage,
		[]byte("ready"),
		time.Now().Add(time.Second),
	)

	frameChannel := make(chan *remoteprovider.RDPFrame, 16)
	errorChannel := make(chan error, 1)

	go func() {
		for {
			frame, readErr := stream.ReadFrame(ctx)

			if readErr != nil {
				select {
				case errorChannel <- readErr:
				default:
				}
				return
			}

			select {
			case frameChannel <- frame:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		for {
			messageType, data, readErr := ws.ReadMessage()

			if readErr != nil {
				closeSession()
				return
			}

			switch messageType {
			case websocket.BinaryMessage:
				if len(data) == 0 {
					continue
				}

				if err := stream.WriteInput(ctx, data); err != nil {
					select {
					case errorChannel <- err:
					default:
					}
					closeSession()
					return
				}

			case websocket.TextMessage:
				var resize rdpResizeMessage

				if err := json.Unmarshal(data, &resize); err != nil {
					closeSession()
					return
				}

				if resize.Type != "resize" {
					closeSession()
					return
				}

				if resize.Width < 320 ||
					resize.Width > 8192 ||
					resize.Height < 200 ||
					resize.Height > 8192 {
					closeSession()
					return
				}

				if err := stream.Resize(
					ctx,
					resize.Width,
					resize.Height,
				); err != nil {
					closeSession()
					return
				}

			default:
				closeSession()
				return
			}
		}
	}()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case err := <-errorChannel:
			_ = err
			closeSession()
			return

		case frame := <-frameChannel:
			if frame == nil || len(frame.Data) == 0 {
				continue
			}

			_ = ws.SetWriteDeadline(
				time.Now().Add(15 * time.Second),
			)

			if err := ws.WriteMessage(
				websocket.BinaryMessage,
				frame.Data,
			); err != nil {
				closeSession()
				return
			}

		case <-heartbeat.C:
			if err := ws.WriteControl(
				websocket.PingMessage,
				[]byte("ping"),
				time.Now().Add(5*time.Second),
			); err != nil {
				closeSession()
				return
			}
		}
	}
}
