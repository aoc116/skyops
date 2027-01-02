package auth

import (
	"net/http"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

type SecondaryPasswordRequest struct {
	Login   string `json:"current_login_password"`
	Current string `json:"current_secondary_password"`
	New     string `json:"new_secondary_password"`
}

func (h *Handler) UpdateSecondaryPassword(guard *security.SecondaryGuard) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := currentAuthUserID(c)
		if !ok {
			response.Forbidden(c, "无法确认当前用户")
			return
		}
		var req SecondaryPasswordRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		if c.ShouldBindJSON(&req) != nil || req.Login == "" {
			response.BadRequest(c, "请输入当前登录密码")
			return
		}
		if len(req.New) < 6 || len(req.New) > 128 {
			response.BadRequest(c, "二级操作密码长度须为 6 至 128 字节")
			return
		}
		if req.New == req.Login {
			response.BadRequest(c, "二级操作密码不能与登录密码相同")
			return
		}
		finish := guard.Begin(id)
		if finish == nil {
			response.Forbidden(c, "操作过于频繁，请稍后重试")
			return
		}
		valid := false
		defer func() { finish(valid) }()
		ctx := c.Request.Context()
		user, err := h.service.users.GetByID(ctx, id)
		if err != nil || user.Status != 1 {
			response.Forbidden(c, "当前用户不可用")
			return
		}
		if ok, err := security.VerifyPassword(req.Login, user.PasswordHash); err != nil || !ok {
			response.Forbidden(c, "当前登录密码错误")
			return
		}
		if user.SecondaryPasswordHash != "" {
			if req.Current == "" {
				response.BadRequest(c, "请输入原二级操作密码")
				return
			}
			if ok, err := security.VerifySecondaryPassword(req.Current, user.SecondaryPasswordHash); err != nil || !ok {
				response.Forbidden(c, "原二级操作密码错误")
				return
			}
		}
		valid = true
		hash, err := security.HashSecondaryPassword(req.New)
		if err != nil {
			response.InternalError(c, "二级操作密码设置失败")
			return
		}
		// Compare both hashes to reject concurrent password changes. Do not touch
		// password_changed_at or revoke the current access/refresh sessions.
		result := h.service.db.WithContext(ctx).Model(&models.User{}).
			Where("id = ? AND status = 1 AND password_hash = ? AND secondary_password_hash = ?", id, user.PasswordHash, user.SecondaryPasswordHash).
			Updates(map[string]any{"secondary_password_hash": hash, "secondary_password_updated_at": time.Now().UTC()})
		if result.Error != nil {
			response.InternalError(c, "二级操作密码保存失败")
			return
		}
		if result.RowsAffected != 1 {
			response.Conflict(c, "密码状态已变化，请刷新后重试")
			return
		}
		response.Success(c, gin.H{"secondary_password_configured": true})
	}
}
