package cdn

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	provider "github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) Health(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Health(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil && result == nil {
		writeCDNError(c, err)
		return
	}

	if result == nil {
		response.ServiceUnavailable(c, "CDN health unavailable")
		return
	}

	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":       503,
			"message":    "CDN health check failed",
			"data":       result,
			"request_id": c.GetString("request_id"),
		})
		return
	}

	response.Success(c, result)
}

func (h *Handler) Capabilities(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Capabilities(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Nodes(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Nodes(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Domains(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Domains(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) CreateDomain(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request CreateDomainRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid CDN domain request")
		return
	}

	err := h.service.CreateDomain(
		c.Request.Context(),
		userID,
		assetID,
		request,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Created(c, ActionResponse{
		Success: true,
		Message: "CDN domain creation requested",
	})
}

func (h *Handler) UpdateDomain(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	domainID := strings.TrimSpace(c.Param("domain_id"))

	if domainID == "" || len(domainID) > 128 {
		response.BadRequest(c, "invalid CDN domain ID")
		return
	}

	var request UpdateDomainRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid CDN domain update")
		return
	}

	err := h.service.UpdateDomain(
		c.Request.Context(),
		userID,
		assetID,
		domainID,
		request,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "CDN domain updated",
	})
}

func (h *Handler) DeleteDomain(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	domainID := strings.TrimSpace(c.Param("domain_id"))

	if domainID == "" || len(domainID) > 128 {
		response.BadRequest(c, "invalid CDN domain ID")
		return
	}

	err := h.service.DeleteDomain(
		c.Request.Context(),
		userID,
		assetID,
		domainID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "CDN domain deleted",
	})
}

func (h *Handler) PurgeCache(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request CacheRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid cache purge request")
		return
	}

	result, err := h.service.PurgeCache(
		c.Request.Context(),
		userID,
		assetID,
		request,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) PreheatCache(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request CacheRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid cache preheat request")
		return
	}

	result, err := h.service.PreheatCache(
		c.Request.Context(),
		userID,
		assetID,
		request,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Certificates(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Certificates(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) GetProtection(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.GetProtection(
		c.Request.Context(),
		userID,
		assetID,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) UpdateProtection(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request UpdateProtectionRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid protection configuration")
		return
	}

	err := h.service.UpdateProtection(
		c.Request.Context(),
		userID,
		assetID,
		request,
	)

	if err != nil {
		writeCDNError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "CDN protection configuration updated",
	})
}

func requestIdentity(c *gin.Context) (int64, int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, 0, false
	}

	userID, ok := value.(int64)
	if !ok || userID <= 0 {
		return 0, 0, false
	}

	assetID, err := strconv.ParseInt(
		c.Param("asset_id"),
		10,
		64,
	)

	if err != nil || assetID <= 0 {
		return 0, 0, false
	}

	return userID, assetID, true
}

func writeCDNError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrCDNAccessDenied):
		response.Forbidden(c, "CDN asset access denied")

	case errors.Is(err, ErrCDNAssetInvalid):
		response.BadRequest(c, "invalid CDN asset")

	case errors.Is(err, ErrCDNCredential):
		response.BadRequest(c, "CDN credential unavailable")

	case errors.Is(err, ErrCDNTarget),
		errors.Is(err, provider.ErrTargetRejected):
		response.Forbidden(c, "CDN target rejected")

	case errors.Is(err, provider.ErrUnauthorized):
		response.Unauthorized(c, "CDN authentication failed")

	case errors.Is(err, provider.ErrNotSupported):
		c.JSON(http.StatusNotImplemented, gin.H{
			"code":       501,
			"message":    "CDN capability is not supported",
			"data":       gin.H{},
			"request_id": c.GetString("request_id"),
		})

	case errors.Is(err, provider.ErrInvalidConfig):
		response.BadRequest(c, "invalid CDN operation parameters")

	case errors.Is(err, provider.ErrNotFound):
		response.NotFound(c, "CDN resource not found")

	case errors.Is(err, provider.ErrAPIError),
		errors.Is(err, provider.ErrInvalidResponse):
		response.BadGateway(c, "SKYCDN API error")

	default:
		response.InternalError(c, "CDN operation failed")
	}
}
