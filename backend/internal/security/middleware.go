package security

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

const (
	ContextUserID    = "auth_user_id"
	ContextUsername  = "auth_username"
	ContextRoles     = "auth_roles"
	ContextClaims    = "auth_claims"
	ContextSessionID = "auth_session_id"
)

type SessionGuard interface {
	ValidateAccessSession(ctx context.Context, userID int64, sessionID string) error
}

type PermissionChecker interface {
	HasPermission(
		ctx context.Context,
		userID int64,
		permission string,
	) (bool, error)
}

type AuditWriter interface {
	CreateAuditLog(ctx context.Context, record AuditRecord) error
}

type AuditRecord struct {
	UserID        *int64
	Username      string
	Action        string
	ResourceType  string
	ResourceID    string
	RequestMethod string
	RequestPath   string
	SourceIP      string
	UserAgent     string
	Result        string
	DurationMS    int64
	Detail        map[string]any
}

func JWTAuth(manager *JWTManager) gin.HandlerFunc {
	return JWTAuthWithSession(manager, nil)
}

func JWTAuthWithSession(manager *JWTManager, guard SessionGuard) gin.HandlerFunc {
	return func(c *gin.Context) {
		if manager == nil {
			response.ServiceUnavailable(c, "authentication unavailable")
			c.Abort()
			return
		}

		header := c.GetHeader("Authorization")

		if !strings.HasPrefix(header, "Bearer ") {
			response.Unauthorized(c, "authentication required")
			c.Abort()
			return
		}

		raw := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))

		claims, err := manager.Parse(raw, AccessToken)
		if err != nil {
			response.Unauthorized(c, "invalid or expired token")
			c.Abort()
			return
		}

		if guard != nil {
			if err := guard.ValidateAccessSession(c.Request.Context(), claims.UserID, claims.SessionID); err != nil {
				response.Unauthorized(c, "invalid or expired token")
				c.Abort()
				return
			}
		}

		c.Set(ContextUserID, claims.UserID)
		c.Set(ContextUsername, claims.Username)
		c.Set(ContextRoles, claims.Roles)
		c.Set(ContextClaims, claims)
		c.Set(ContextSessionID, claims.SessionID)

		c.Next()
	}
}

func RequireRoles(required ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, exists := c.Get(ContextRoles)

		if !exists {
			response.Unauthorized(c, "authentication required")
			c.Abort()
			return
		}

		roles, ok := value.([]string)
		if !ok {
			response.Forbidden(c, "invalid role context")
			c.Abort()
			return
		}

		for _, role := range roles {
			if role == "super_admin" {
				c.Next()
				return
			}

			for _, expected := range required {
				if role == expected {
					c.Next()
					return
				}
			}
		}

		response.Forbidden(c, "insufficient role permissions")
		c.Abort()
	}
}

func RequirePermission(
	checker PermissionChecker,
	permission string,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := c.Get(ContextUserID)
		if !ok {
			response.Unauthorized(c, "authentication required")
			c.Abort()
			return
		}

		id, ok := userID.(int64)
		if !ok {
			response.Unauthorized(c, "invalid user context")
			c.Abort()
			return
		}

		if checker == nil {
			response.ServiceUnavailable(c, "permission service unavailable")
			c.Abort()
			return
		}

		allowed, err := checker.HasPermission(
			c.Request.Context(),
			id,
			permission,
		)

		if err != nil {
			response.InternalError(c, "permission check failed")
			c.Abort()
			return
		}

		if !allowed {
			response.Forbidden(c, "permission denied")
			c.Abort()
			return
		}

		c.Next()
	}
}

func AuditMiddleware(
	writer AuditWriter,
	logger *slog.Logger,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		reveal := c.FullPath() == "/api/v1/credentials/:id/reveal"
		if reveal {
			c.Header("Pragma", "no-cache")
			c.Header("Cache-Control", "no-store")
		}

		c.Next()

		requestPath := c.Request.URL.Path

		if c.Writer.Status() < 400 &&
			(strings.HasPrefix(requestPath, "/api/v1/remote/") ||
				strings.HasPrefix(requestPath, "/api/v1/panels/") ||
				strings.HasPrefix(requestPath, "/api/v1/cdn/")) {
			if !c.GetBool("force_http_audit") {
				return
			}
		}

		status := c.Writer.Status()
		if c.GetBool("credential_reveal_audited") {
			return
		}

		// Batch 15 writes its accepted mutations in the business transaction.
		// Successful preview/latest-batch requests are reads, not mutations.
		if status < 400 && c.GetBool("batch15_audit_handled") {
			return
		}

		method := c.Request.Method

		isMutation := method != http.MethodGet &&
			method != http.MethodHead &&
			method != http.MethodOptions

		if !isMutation && status < 400 {
			return
		}

		if writer == nil {
			if logger != nil {
				logger.Error(
					"audit writer unavailable",
					"path", c.Request.URL.Path,
				)
			}
			return
		}

		record := AuditRecord{
			Action:        "http.request",
			RequestMethod: method,
			RequestPath:   c.Request.URL.Path,
			SourceIP:      c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
			Result:        "success",
			DurationMS:    time.Since(start).Milliseconds(),
		}

		switch {
		case status >= 400 && status < 500:
			record.Result = "denied"
		case status >= 500:
			record.Result = "failed"
		}

		if value, ok := c.Get(ContextUserID); ok {
			if id, valid := value.(int64); valid {
				record.UserID = &id
			}
		}

		if value, ok := c.Get(ContextUsername); ok {
			if username, valid := value.(string); valid {
				record.Username = username
			}
		}

		switch {
		case strings.Contains(c.Request.URL.Path, "/credentials"):
			record.ResourceType = "credential"
		case strings.Contains(c.Request.URL.Path, "/auth"):
			record.ResourceType = "authentication"
		case strings.Contains(c.Request.URL.Path, "/users"):
			record.ResourceType = "user"
		case strings.Contains(c.Request.URL.Path, "/audit"):
			record.ResourceType = "audit"
		}

		// Authorization can abort before the reveal handler runs.
		if reveal {
			record.Action = "credential.reveal"
			record.ResourceID = c.Param("id")
			record.UserAgent = ""
		}
		err := writer.CreateAuditLog(
			c.Request.Context(),
			record,
		)

		if err != nil && logger != nil {
			logger.Error(
				"write audit log failed",
				"error", err,
				"request_id", c.GetString("request_id"),
			)
		}
	}
}
