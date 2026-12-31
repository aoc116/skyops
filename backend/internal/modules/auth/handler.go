package auth

import (
	"errors"
	"net/http"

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

func (h *Handler) Login(c *gin.Context) {
	var request LoginRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid login request")
		return
	}

	result, err := h.service.Login(
		c.Request.Context(),
		request.Username,
		request.Password,
		c.ClientIP(),
		c.Request.UserAgent(),
	)

	if err != nil {
		switch {
		case errors.Is(err, ErrRateLimited):
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "message": "too many authentication attempts", "data": nil})
		case errors.Is(err, ErrInvalidCredentials), errors.Is(err, ErrAccountDisabled):
			response.Unauthorized(c, "invalid username or password")
		default:
			response.InternalError(c, "login failed")
		}
		return
	}

	response.Success(c, result)
}

func (h *Handler) Refresh(c *gin.Context) {
	var request RefreshRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid refresh request")
		return
	}

	pair, err := h.service.Refresh(
		c.Request.Context(),
		request.RefreshToken,
		c.ClientIP(),
		c.Request.UserAgent(),
	)

	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "message": "too many authentication attempts", "data": nil})
			return
		}
		response.Unauthorized(c, "invalid or expired refresh token")
		return
	}

	response.Success(c, pair)
}

func (h *Handler) Logout(c *gin.Context) {
	var request LogoutRequest

	_ = c.ShouldBindJSON(&request)

	value, exists := c.Get(security.ContextUserID)
	if !exists {
		response.Unauthorized(c, "authentication required")
		return
	}

	userID, ok := value.(int64)
	if !ok {
		response.Unauthorized(c, "invalid user context")
		return
	}

	sessionID, _ := c.Get(security.ContextSessionID)
	sid, _ := sessionID.(string)
	if err := h.service.Logout(
		c.Request.Context(),
		userID,
		sid,
		request.RefreshToken,
	); err != nil {
		response.InternalError(c, "logout failed")
		return
	}

	response.Success(c, gin.H{
		"logged_out": true,
	})
}

func (h *Handler) Me(c *gin.Context) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		response.Unauthorized(c, "authentication required")
		return
	}

	userID, ok := value.(int64)
	if !ok {
		response.Unauthorized(c, "invalid user context")
		return
	}

	user, err := h.service.Me(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.NotFound(c, "user not found")
		} else {
			response.InternalError(c, "get user failed")
		}
		return
	}

	response.Success(c, user)
}

func (h *Handler) ChangePassword(c *gin.Context) {
	var request ChangePasswordRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid password request")
		return
	}

	value, exists := c.Get(security.ContextUserID)
	if !exists {
		response.Unauthorized(c, "authentication required")
		return
	}

	userID, ok := value.(int64)
	if !ok {
		response.Unauthorized(c, "invalid user context")
		return
	}

	err := h.service.ChangePassword(
		c.Request.Context(),
		userID,
		request.OldPassword,
		request.NewPassword,
		c.ClientIP(),
		c.Request.UserAgent(),
	)

	if err != nil {
		switch {
		case errors.Is(err, ErrPasswordMismatch):
			response.Unauthorized(c, "old password is incorrect")
		default:
			response.BadRequest(c, "password change failed")
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "password changed; all sessions revoked",
		"data": gin.H{
			"changed": true,
		},
	})
}

func (h *Handler) VerifyMFA(c *gin.Context) {
	var request MFAVerifyRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid mfa request")
		return
	}
	result, err := h.service.CompleteMFA(c.Request.Context(), request.MFAToken, request.Code, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "message": "too many authentication attempts", "data": nil})
			return
		}
		response.Unauthorized(c, "invalid username or password")
		return
	}
	response.Success(c, result)
}

func (h *Handler) EnrollMFA(c *gin.Context) {
	userID, ok := currentAuthUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	secret, uri, err := h.service.EnrollMFA(c.Request.Context(), userID)
	if err != nil {
		response.InternalError(c, "mfa enrollment failed")
		return
	}
	response.Success(c, gin.H{"secret": secret, "otpauth_url": uri})
}

func (h *Handler) ConfirmMFA(c *gin.Context) {
	userID, ok := currentAuthUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	var request MFAConfirmRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid mfa request")
		return
	}
	if err := h.service.ConfirmMFA(c.Request.Context(), userID, request.Code); err != nil {
		response.Unauthorized(c, "invalid mfa code")
		return
	}
	response.Success(c, gin.H{"enabled": true})
}

func (h *Handler) DisableMFA(c *gin.Context) {
	userID, ok := currentAuthUserID(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	var request MFADisableRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid mfa request")
		return
	}
	if err := h.service.DisableMFA(c.Request.Context(), userID, request.Password, request.Code); err != nil {
		response.Unauthorized(c, "invalid username or password")
		return
	}
	response.Success(c, gin.H{"enabled": false})
}

func currentAuthUserID(c *gin.Context) (int64, bool) {
	value, exists := c.Get(security.ContextUserID)
	if !exists {
		return 0, false
	}
	id, ok := value.(int64)
	return id, ok && id > 0
}
