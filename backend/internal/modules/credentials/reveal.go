package credentials

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Unlike DecryptForAsset this operation cannot rewrap or update a credential.
func (s *Service) revealSecret(item *models.Credential) ([]byte, error) {
	aad := security.EncryptionContext{CredentialID: item.ID, AssetID: assetIDValue(item.AssetID), CredentialType: item.CredentialType, KeyVersion: item.KeyVersion}
	plain, err := s.encryptor.Decrypt(item.Ciphertext, item.Nonce, aad)
	if err != nil && aad.AssetID != 0 {
		aad.AssetID = 0
		return s.encryptor.Decrypt(item.Ciphertext, item.Nonce, aad)
	}
	return plain, err
}

func (h *Handler) Reveal(guard *security.SecondaryGuard) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
		uid, ok := currentUserID(c)
		if !ok {
			response.Forbidden(c, "无法确认当前用户")
			return
		}
		id, err := parseID(c)
		if err != nil {
			response.BadRequest(c, "凭证编号无效")
			return
		}
		db := h.service.repository.DB()
		ctx := c.Request.Context()
		name := ""
		audit := func(result string) bool {
			auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			record := security.AuditRecord{UserID: &uid, Username: c.GetString(security.ContextUsername),
				Action: "credential.reveal", ResourceType: "credential", ResourceID: strconv.FormatInt(id, 10),
				RequestPath: c.Request.URL.Path, RequestMethod: http.MethodPost, SourceIP: c.ClientIP(),
				Result: result, Detail: map[string]any{"credential_id": id, "credential_name": name}}
			if repository.NewAuditRepository(db).CreateAuditLog(auditCtx, record) != nil {
				return false
			}
			c.Set("credential_reveal_audited", true)
			return true
		}
		defer func() {
			if c.GetBool("credential_reveal_audited") {
				return
			}
			if c.Writer.Status() >= 500 {
				audit("failed")
			} else {
				audit("denied")
			}
		}()
		var user models.User
		if err = db.WithContext(ctx).Select("id", "status", "secondary_password_hash").First(&user, uid).Error; err != nil || user.Status != 1 {
			response.Forbidden(c, "当前用户不可用")
			return
		}
		item, err := h.service.repository.GetByID(ctx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.NotFound(c, "凭证不存在或无权查看")
			return
		}
		if err != nil {
			response.InternalError(c, "凭证读取失败")
			return
		}
		visible, err := h.service.credentialVisible(ctx, uid, item)
		if err != nil {
			response.InternalError(c, "凭证权限检查失败")
			return
		}
		if !visible {
			response.NotFound(c, "凭证不存在或无权查看")
			return
		}
		name = item.Name
		if user.SecondaryPasswordHash == "" {
			response.BadRequest(c, "请先在右上角用户菜单中设置二级操作密码")
			return
		}
		if !toResponse(item).SecretConfigured {
			response.BadRequest(c, "该凭证未配置内容")
			return
		}
		var req struct {
			Password string `json:"secondary_password"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
		if c.ShouldBindJSON(&req) != nil || req.Password == "" {
			response.BadRequest(c, "请输入二级操作密码")
			return
		}
		finish := guard.Begin(uid)
		if finish == nil {
			response.Forbidden(c, "操作过于频繁，请稍后重试")
			return
		}
		valid := false
		defer func() { finish(valid) }()
		valid, err = security.VerifySecondaryPassword(req.Password, user.SecondaryPasswordHash)
		if err != nil || !valid {
			response.Forbidden(c, "二级操作密码错误")
			return
		}
		// Reject a concurrent rotation, disable or rebind during Argon2 verification.
		var matches int64
		if err = db.WithContext(ctx).Model(&models.User{}).Where("id = ? AND status = 1 AND secondary_password_hash = ?", uid, user.SecondaryPasswordHash).Count(&matches).Error; err != nil || matches != 1 {
			response.Forbidden(c, "密码状态已变化，请重新验证")
			return
		}
		current, err := h.service.repository.GetByID(ctx, id)
		if err != nil || !item.UpdatedAt.Equal(current.UpdatedAt) || assetIDValue(item.AssetID) != assetIDValue(current.AssetID) {
			response.Conflict(c, "凭证已变化，请刷新后重试")
			return
		}
		if allowed, e := h.service.credentialVisible(ctx, uid, current); e != nil || !allowed {
			response.NotFound(c, "凭证不存在或无权查看")
			return
		}
		plain, err := h.service.revealSecret(current)
		if err != nil {
			response.InternalError(c, "凭证解密失败，请检查密钥配置")
			return
		}
		defer zeroSecret(plain)
		if !audit("success") {
			response.ServiceUnavailable(c, "审计记录失败，暂时无法查看凭证")
			return
		}
		response.Success(c, gin.H{"id": id, "name": current.Name, "credential_type": current.CredentialType, "username": current.Username, "secret": string(plain), "revealed_at": time.Now().UTC()})
	}
}
