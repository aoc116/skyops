package batch15

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const AuditHandledContext = "batch15_audit_handled"

type Handler struct {
	db          *gorm.DB
	audit       AuditWriter
	importer    *ImportService
	allowed     AllowedAssets
	permissions security.PermissionChecker
}

func NewHandler(db *gorm.DB, audit AuditWriter, creator AssetCreator, allowed AllowedAssets, permissions security.PermissionChecker) *Handler {
	return &Handler{db: db, audit: audit, importer: NewImportService(db, creator, audit), allowed: allowed, permissions: permissions}
}

func actor(c *gin.Context) (security.AuditRecord, bool) {
	value, ok := c.Get(security.ContextUserID)
	id, valid := value.(int64)
	if !ok || !valid || id <= 0 {
		return security.AuditRecord{}, false
	}
	username, _ := c.Get(security.ContextUsername)
	name, _ := username.(string)
	return security.AuditRecord{UserID: &id, Username: name, RequestMethod: c.Request.Method,
		RequestPath: c.Request.URL.Path, SourceIP: c.ClientIP(), UserAgent: c.Request.UserAgent()}, true
}

func strictDecode(c *gin.Context, dest any, limit int64) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return ErrInvalid
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrInvalid
	}
	return nil
}

func errorResponse(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数无效或超过批量限制", "data": nil})
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "资源不存在", "data": nil})
	case errors.Is(err, ErrForbidden):
		response.Forbidden(c, "没有访问或关联凭证的权限")
	case errors.Is(err, ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"code": 409, "message": "资源正在变更，请刷新后重试", "data": nil})
	default:
		response.InternalError(c, "操作失败，请稍后重试")
	}
}

func (h *Handler) SetDefault(c *gin.Context) {
	base, ok := actor(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		errorResponse(c, ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	result, err := SetDefaultPolicy(ctx, h.db, id, base, h.audit)
	if err != nil {
		errorResponse(c, err)
		return
	}
	c.Set(AuditHandledContext, true)
	response.Success(c, result)
}

func (h *Handler) LatestBatch(c *gin.Context) {
	base, ok := actor(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	var req struct {
		AssetIDs []int64 `json:"asset_ids"`
	}
	if err := strictDecode(c, &req, 32768); err != nil {
		errorResponse(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	result, err := LatestJobs(ctx, h.db, *base.UserID, req.AssetIDs, h.allowed)
	if err != nil {
		errorResponse(c, err)
		return
	}
	// This is a batched read (POST only to avoid URL length limits).
	c.Set(AuditHandledContext, true)
	response.Success(c, result)
}

func (h *Handler) BatchImport(c *gin.Context) {
	base, ok := actor(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	var req struct {
		Text             string `json:"text"`
		DryRun           *bool  `json:"dry_run"`
		SkipDuplicates   *bool  `json:"skip_duplicates"`
		AutoCreateGroups bool   `json:"auto_create_groups"`
	}
	if err := strictDecode(c, &req, 2*MaxImportBytes); err != nil || req.DryRun == nil {
		errorResponse(c, ErrInvalid)
		return
	}
	// Importing an asset without a credential needs only assets.write.
	// Existing credentials may be resolved/bound only with credentials.use.
	canUse := false
	if h.permissions != nil {
		allowed, err := h.permissions.HasPermission(c.Request.Context(), *base.UserID, "credentials.use")
		if err == nil {
			canUse = allowed
		}
	}
	skip := true
	if req.SkipDuplicates != nil {
		skip = *req.SkipDuplicates
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	result, err := h.importer.Run(ctx, base, ImportRequest{Text: req.Text, DryRun: *req.DryRun, SkipDuplicates: skip,
		AutoCreateGroups: req.AutoCreateGroups}, canUse)
	if err != nil {
		errorResponse(c, err)
		return
	}
	c.Set(AuditHandledContext, true)
	response.Success(c, result)
}

func RegisterRoutes(e *gin.Engine, jwt *security.JWTManager, guard security.SessionGuard, permissions security.PermissionChecker, h *Handler) {
	api := e.Group("/api/v1")
	api.Use(security.JWTAuthWithSession(jwt, guard))
	api.POST("/hardening/policies/:id/set-default", security.RequirePermission(permissions, "hardening.policy.write"), h.SetDefault)
	api.POST("/hardening/jobs/latest-batch", security.RequirePermission(permissions, "hardening.read"),
		security.RequirePermission(permissions, "assets.read"), h.LatestBatch)
	api.POST("/assets/batch-import", security.RequirePermission(permissions, "assets.write"), h.BatchImport)
}
