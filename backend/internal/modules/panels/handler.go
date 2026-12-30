package panels

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Info(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Info(c.Request.Context(), userID, assetID)
	if err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) Health(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.Health(c.Request.Context(), userID, assetID)
	if err != nil && result == nil {
		writePanelError(c, err)
		return
	}

	if result == nil {
		response.ServiceUnavailable(c, "panel health unavailable")
		return
	}

	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":       503,
			"message":    "panel health check failed",
			"data":       result,
			"request_id": c.GetString("request_id"),
		})
		return
	}

	response.Success(c, result)
}

func (h *Handler) ListSites(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListSites(c.Request.Context(), userID, assetID)
	if err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) CreateSite(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	var request CreateSiteRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid site request")
		return
	}

	if err := h.service.CreateSite(
		c.Request.Context(),
		userID,
		assetID,
		request,
	); err != nil {
		writePanelError(c, err)
		return
	}

	response.Created(c, ActionResponse{
		Success: true,
		Message: "site created",
	})
}

func (h *Handler) DeleteSite(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	siteID := strings.TrimSpace(c.Param("site_id"))
	if siteID == "" {
		response.BadRequest(c, "invalid site ID")
		return
	}

	if err := h.service.DeleteSite(
		c.Request.Context(),
		userID,
		assetID,
		siteID,
	); err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "site deleted",
	})
}

func (h *Handler) ListCerts(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListCerts(
		c.Request.Context(),
		userID,
		assetID,
	)
	if err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) ListServices(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListServices(
		c.Request.Context(),
		userID,
		assetID,
	)
	if err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) RestartService(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		response.BadRequest(c, "service name is required")
		return
	}

	if err := h.service.RestartService(
		c.Request.Context(),
		userID,
		assetID,
		name,
	); err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "service restart requested",
	})
}

func (h *Handler) ListContainers(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	result, err := h.service.ListContainers(
		c.Request.Context(),
		userID,
		assetID,
	)
	if err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *Handler) ContainerAction(c *gin.Context) {
	userID, assetID, ok := requestIdentity(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}

	containerID := strings.TrimSpace(c.Param("container_id"))
	action := panel.ContainerAction(c.Param("action"))

	if containerID == "" || !action.Valid() {
		response.BadRequest(c, "invalid container operation")
		return
	}

	if err := h.service.ContainerAction(
		c.Request.Context(),
		userID,
		assetID,
		containerID,
		action,
	); err != nil {
		writePanelError(c, err)
		return
	}

	response.Success(c, ActionResponse{
		Success: true,
		Message: "container action completed",
	})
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
		writePanelError(c, err)
		return
	}

	response.Success(c, result)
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

	assetID, err := strconv.ParseInt(c.Param("asset_id"), 10, 64)
	if err != nil || assetID <= 0 {
		return 0, 0, false
	}

	return userID, assetID, true
}

func writePanelError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrPanelAccessDenied):
		response.Forbidden(c, "panel access denied")

	case errors.Is(err, ErrPanelAssetInvalid):
		response.BadRequest(c, "invalid panel asset")

	case errors.Is(err, ErrPanelCredential):
		response.BadRequest(c, "panel credential unavailable")

	case errors.Is(err, ErrPanelTarget):
		response.Forbidden(c, "panel target rejected")

	case errors.Is(err, panel.ErrUnauthorized):
		response.Unauthorized(c, "panel authentication failed")

	case errors.Is(err, panel.ErrNotSupported):
		c.JSON(http.StatusNotImplemented, gin.H{
			"code":       501,
			"message":    "panel capability is not supported",
			"data":       gin.H{},
			"request_id": c.GetString("request_id"),
		})

	case errors.Is(err, panel.ErrInvalidConfig):
		response.BadRequest(c, "invalid panel operation parameters")

	case errors.Is(err, panel.ErrAPIError),
		errors.Is(err, panel.ErrInvalidResponse):
		response.BadGateway(c, "third-party panel API error")

	default:
		response.InternalError(c, "panel operation failed")
	}
}
