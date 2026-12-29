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
		case errors.Is(err, ErrAccountDisabled):
			response.Forbidden(c, "account disabled")
		case errors.Is(err, ErrInvalidCredentials):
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
		response.Unauthorized(c, "invalid or expired refresh token")
		return
	}

	response.Success(c, pair)
}

func (h *Handler) Logout(c *gin.Context) {
	var request LogoutRequest

	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid logout request")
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

	if err := h.service.Logout(
		c.Request.Context(),
		userID,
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
