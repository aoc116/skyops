package assets

import (
	"errors"
	"strconv"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) List(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil {
		response.BadRequest(c, "invalid page")
		return
	}

	pageSize, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil {
		response.BadRequest(c, "invalid page_size")
		return
	}

	var status *int16

	if raw := c.Query("status"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 16)
		if err != nil {
			response.BadRequest(c, "invalid status")
			return
		}

		parsed := int16(value)
		status = &parsed
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListForUser(
		c.Request.Context(),
		userID,
		QueryRequest{
			Page:     page,
			PageSize: pageSize,
			Type:     c.Query("type"),
			Group:    c.Query("group"),
			Env:      c.Query("env"),
			Tag:      c.Query("tag"),
			Keyword:  c.Query("keyword"),
			Provider: c.Query("provider"),
			Status:   status,
			GroupID:  c.Query("group_id"),
		},
	)

	if err != nil {
		if errors.Is(err, repository.ErrAssetGroupInvalid) {
			response.BadRequest(c, "invalid group_id")
			return
		}
		response.InternalError(c, "list assets failed")
		return
	}

	response.Success(c, result)
}

func (h *Handler) Create(c *gin.Context) {
	var request CreateRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid asset request")
		return
	}

	userID, ok := currentUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Create(
		c.Request.Context(),
		userID,
		request,
	)

	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			response.Conflict(c, "asset code already exists")
		} else {
			response.BadRequest(c, err.Error())
		}
		return
	}

	response.Created(c, result)
}

func (h *Handler) Get(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	result, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		writeAssetError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Update(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	var request UpdateRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid asset request")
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
		writeAssetError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Delete(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		writeAssetError(c, err)
		return
	}

	response.Success(c, gin.H{
		"deleted": true,
	})
}

func (h *Handler) TestConnection(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	var request TestRequest

	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			response.BadRequest(c, "invalid connection test request")
			return
		}
	}

	result, err := h.service.TestConnection(
		c.Request.Context(),
		id,
		request.Mode,
	)

	if err != nil {
		writeAssetError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Health(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	result, err := h.service.Health(c.Request.Context(), id)
	if err != nil {
		writeAssetError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) GetCredentialMetadata(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	result, err := h.service.GetCredentialMetadata(
		c.Request.Context(),
		id,
	)

	if err != nil {
		if errors.Is(err, ErrInvalidCredential) {
			response.NotFound(c, "credential not found")
		} else {
			response.InternalError(c, "get credential metadata failed")
		}
		return
	}

	response.Success(c, result)
}

func (h *Handler) BindCredential(c *gin.Context) {
	id, err := parseAssetID(c)
	if err != nil {
		response.BadRequest(c, "invalid asset ID")
		return
	}

	if !h.authorizeAsset(c, id) {
		return
	}

	var request BindCredentialRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid credential binding request")
		return
	}

	err = h.service.BindCredential(
		c.Request.Context(),
		id,
		request.CredentialID,
	)

	if err != nil {
		writeAssetError(c, err)
		return
	}

	response.Success(c, gin.H{
		"bound":         request.CredentialID != nil,
		"credential_id": request.CredentialID,
	})
}

func (h *Handler) authorizeAsset(
	c *gin.Context,
	assetID int64,
) bool {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		response.Unauthorized(c, "authentication required")
		return false
	}

	userID, ok := value.(int64)
	if !ok {
		response.Unauthorized(c, "invalid user context")
		return false
	}

	allowed, err := h.service.CanAccess(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		response.InternalError(c, "asset permission check failed")
		return false
	}

	if !allowed {
		response.Forbidden(c, "asset access denied")
		return false
	}

	return true
}

func currentUserID(c *gin.Context) (int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, false
	}

	id, ok := value.(int64)
	return id, ok && id > 0
}

func parseAssetID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid asset ID")
	}

	return id, nil
}

func writeAssetError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrAssetNotFound),
		errors.Is(err, gorm.ErrRecordNotFound):
		response.NotFound(c, "asset not found")

	case errors.Is(err, ErrAssetAccessDenied):
		response.Forbidden(c, "asset access denied")

	case errors.Is(err, ErrInvalidAsset),
		errors.Is(err, ErrInvalidCredential),
		errors.Is(err, ErrUnsafeTarget),
		errors.Is(err, ErrUnsupportedTestMode):
		response.BadRequest(c, err.Error())

	default:
		response.InternalError(c, "asset operation failed")
	}
}
