package credentials

import (
	"errors"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Create(c *gin.Context) {
	var request CreateRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid credential request")
		return
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Create(c.Request.Context(), userID, request)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	response.Created(c, result)
}

func (h *Handler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	var assetID *int64

	if raw := c.Query("asset_id"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value <= 0 {
			response.BadRequest(c, "invalid asset_id")
			return
		}

		assetID = &value
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListForUser(
		c.Request.Context(),
		userID,
		page,
		pageSize,
		assetID,
	)

	if err != nil {
		response.InternalError(c, "list credentials failed")
		return
	}

	response.Success(c, result)
}

func (h *Handler) Get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		response.BadRequest(c, "invalid credential ID")
		return
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.GetForUser(c.Request.Context(), userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.NotFound(c, "credential not found")
		} else {
			response.InternalError(c, "get credential failed")
		}
		return
	}

	response.Success(c, result)
}

func (h *Handler) Update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		response.BadRequest(c, "invalid credential ID")
		return
	}

	var request UpdateRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid credential request")
		return
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Update(
		c.Request.Context(),
		userID,
		id,
		request,
	)

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.NotFound(c, "credential not found")
		} else {
			response.BadRequest(c, err.Error())
		}
		return
	}

	response.Success(c, result)
}

func (h *Handler) Delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		response.BadRequest(c, "invalid credential ID")
		return
	}

	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		response.InternalError(c, "delete credential failed")
		return
	}

	response.Success(c, gin.H{
		"deleted": true,
	})
}

func currentUserID(c *gin.Context) (int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, false
	}

	id, ok := value.(int64)
	return id, ok && id > 0
}

func parseID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid ID")
	}

	return id, nil
}
