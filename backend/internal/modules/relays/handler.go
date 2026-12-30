package relays

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func relayUserID(c *gin.Context) int64 {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0
	}

	id, ok := value.(int64)
	if !ok {
		return 0
	}

	return id
}

func relayID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalidRelay
	}

	return id, nil
}

func relaySuccess(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"data":    data,
	})
}

func relayError(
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

func (h *Handler) List(c *gin.Context) {
	var query RelayListQuery

	if err := c.ShouldBindQuery(&query); err != nil {
		relayError(c, http.StatusBadRequest, "invalid query")
		return
	}

	result, err := h.service.List(
		c.Request.Context(),
		query,
	)

	if err != nil {
		relayError(c, http.StatusInternalServerError, "list relay nodes failed")
		return
	}

	relaySuccess(c, result)
}

func (h *Handler) Get(c *gin.Context) {
	id, err := relayID(c)
	if err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay ID")
		return
	}

	result, err := h.service.Get(
		c.Request.Context(),
		id,
	)

	if err != nil {
		if errors.Is(err, repository.ErrRelayNotFound) {
			relayError(c, http.StatusNotFound, "relay node not found")
			return
		}

		relayError(c, http.StatusInternalServerError, "get relay node failed")
		return
	}

	relaySuccess(c, result)
}

func (h *Handler) Create(c *gin.Context) {
	var request CreateRelayRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay request")
		return
	}

	userID := relayUserID(c)
	if userID <= 0 {
		relayError(c, http.StatusUnauthorized, "authentication required")
		return
	}

	result, err := h.service.Create(
		c.Request.Context(),
		userID,
		request,
	)

	if err != nil {
		relayError(c, http.StatusBadRequest, err.Error())
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"code":    0,
		"message": "relay created",
		"data":    result,
	})
}

func (h *Handler) Update(c *gin.Context) {
	id, err := relayID(c)
	if err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay ID")
		return
	}

	var request UpdateRelayRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay request")
		return
	}

	userID := relayUserID(c)
	if userID <= 0 {
		relayError(c, http.StatusUnauthorized, "authentication required")
		return
	}

	result, err := h.service.Update(
		c.Request.Context(),
		userID,
		id,
		request,
	)

	if err != nil {
		relayError(c, http.StatusBadRequest, err.Error())
		return
	}

	relaySuccess(c, result)
}

func (h *Handler) Delete(c *gin.Context) {
	id, err := relayID(c)
	if err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay ID")
		return
	}

	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		if errors.Is(err, repository.ErrRelayNotFound) {
			relayError(c, http.StatusNotFound, "relay node not found")
			return
		}

		relayError(c, http.StatusInternalServerError, "delete relay node failed")
		return
	}

	relaySuccess(c, gin.H{
		"success": true,
	})
}

func (h *Handler) Probe(c *gin.Context) {
	id, err := relayID(c)
	if err != nil {
		relayError(c, http.StatusBadRequest, "invalid relay ID")
		return
	}

	result, err := h.service.Probe(
		c.Request.Context(),
		id,
	)

	if err != nil {
		relayError(c, http.StatusBadRequest, err.Error())
		return
	}

	relaySuccess(c, result)
}
