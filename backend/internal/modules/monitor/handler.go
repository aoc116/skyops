package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/response"
	"github.com/gin-gonic/gin"
)

type AssetAuthorizer interface {
	CanAccess(context.Context, int64, int64) (bool, error)
}

type GlobalAssetAccess func(context.Context, int64) (bool, error)

type Handler struct {
	engine       *Scheduler
	snapshots    SnapshotStore
	access       AssetAuthorizer
	permissions  security.PermissionChecker
	globalAccess GlobalAssetAccess
}

func NewHandler(s *Scheduler, store SnapshotStore, access AssetAuthorizer, permissions security.PermissionChecker, global GlobalAssetAccess) *Handler {
	return &Handler{engine: s, snapshots: store, access: access, permissions: permissions, globalAccess: global}
}

func errorJSON(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"code": status, "message": message, "data": nil})
}

func currentUser(c *gin.Context) (int64, bool) {
	v, ok := c.Get(security.ContextUserID)
	id, valid := v.(int64)
	return id, ok && valid && id > 0
}

func isAdmin(c *gin.Context) bool {
	v, _ := c.Get(security.ContextRoles)
	roles, _ := v.([]string)
	for _, role := range roles {
		if role == "super_admin" {
			return true
		}
	}
	return false
}

func (h *Handler) canManage(c *gin.Context, userID int64, global bool) bool {
	if !global || !isAdmin(c) || h.permissions == nil {
		return false
	}
	for _, permission := range []string{"assets.write", "relay.write"} {
		ok, err := h.permissions.HasPermission(c.Request.Context(), userID, permission)
		if err != nil || !ok {
			return false
		}
	}
	return true
}

func (h *Handler) Overview(c *gin.Context) {
	userID, ok := currentUser(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return
	}
	if h.access == nil {
		response.ServiceUnavailable(c, "asset authorization unavailable")
		return
	}
	// The active superuser flag is checked against the DB, not just the JWT.
	// For other users the actual asset-level CanAccess remains authoritative.
	global := false
	if h.globalAccess != nil {
		var err error
		global, err = h.globalAccess(c.Request.Context(), userID)
		if err != nil {
			response.InternalError(c, "monitor authorization unavailable")
			return
		}
	}
	var scope AssetAccess
	if !global {
		scope = func(ctx context.Context, assetID int64) (bool, error) {
			return h.access.CanAccess(ctx, userID, assetID)
		}
	}
	out, err := BuildOverview(c.Request.Context(), h.snapshots, scope, time.Now())
	if err != nil {
		response.InternalError(c, "monitor overview unavailable")
		return
	}
	out.Runtime = h.engine.Status()
	out.CanManage = h.canManage(c, userID, global)
	if !out.CanManage {
		out.Runtime.Done = 0
		out.Runtime.Total = 0
		out.Runtime.Failed = 0
	}
	response.Success(c, out)
}

func (h *Handler) GetSettings(c *gin.Context) {
	cfg, err := h.engine.Settings(c.Request.Context())
	if err != nil {
		response.InternalError(c, "monitor settings unavailable")
		return
	}
	response.Success(c, cfg)
}

// Pointers distinguish a deliberately disabled switch from an omitted field.
// Full replacement semantics make invalid/partial updates fail closed.
type settingsBody struct {
	Enabled       *bool    `json:"enabled"`
	AssetInterval *int     `json:"asset_probe_interval_sec"`
	RelayInterval *int     `json:"relay_probe_interval_sec"`
	Concurrency   *int     `json:"max_concurrency"`
	CPU           *float64 `json:"cpu_alert_threshold"`
	Mem           *float64 `json:"mem_alert_threshold"`
	Disk          *float64 `json:"disk_alert_threshold"`
	Load          *float64 `json:"load_alert_multiplier"`
	RelayRTT      *int     `json:"relay_latency_alert_ms"`
}

func decodeSettings(r *http.Request) (SettingsInput, error) {
	var b settingsBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return SettingsInput{}, ErrInvalidSettings
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return SettingsInput{}, ErrInvalidSettings
	}
	if b.Enabled == nil || b.AssetInterval == nil || b.RelayInterval == nil ||
		b.Concurrency == nil || b.CPU == nil || b.Mem == nil || b.Disk == nil || b.Load == nil || b.RelayRTT == nil {
		return SettingsInput{}, ErrInvalidSettings
	}
	s := SettingsInput{Enabled: *b.Enabled, AssetProbeIntervalSec: *b.AssetInterval, RelayProbeIntervalSec: *b.RelayInterval,
		MaxConcurrency: *b.Concurrency, CPUAlertThreshold: *b.CPU, MemAlertThreshold: *b.Mem, DiskAlertThreshold: *b.Disk,
		LoadAlertMultiplier: *b.Load, RelayLatencyAlertMS: *b.RelayRTT}
	return s, s.Validate()
}

func (h *Handler) authorizeMutation(c *gin.Context) bool {
	userID, ok := currentUser(c)
	if !ok {
		response.Unauthorized(c, "authentication required")
		return false
	}
	if h.globalAccess == nil {
		response.Forbidden(c, "super administrator required")
		return false
	}
	global, err := h.globalAccess(c.Request.Context(), userID)
	if err != nil {
		response.InternalError(c, "monitor authorization unavailable")
		return false
	}
	if !h.canManage(c, userID, global) {
		response.Forbidden(c, "super administrator required")
		return false
	}
	return true
}

func (h *Handler) UpdateSettings(c *gin.Context) {
	if !h.authorizeMutation(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	cfg, err := decodeSettings(c.Request)
	if err != nil {
		errorJSON(c, http.StatusBadRequest, "invalid or incomplete monitor settings")
		return
	}
	saved, err := h.engine.Update(c.Request.Context(), cfg)
	switch {
	case errors.Is(err, ErrInvalidSettings):
		errorJSON(c, http.StatusBadRequest, "invalid monitor settings")
	case errors.Is(err, ErrNotRunning):
		response.ServiceUnavailable(c, "monitor scheduler unavailable")
	case err != nil:
		response.InternalError(c, "monitor settings update failed")
	default:
		response.Success(c, saved)
	}
}

func (h *Handler) SweepNow(c *gin.Context) {
	if !h.authorizeMutation(c) {
		return
	}
	status, err := h.engine.Trigger()
	switch {
	case errors.Is(err, ErrBusy):
		errorJSON(c, http.StatusConflict, "巡检正在进行，请稍后重试")
	case err != nil:
		response.ServiceUnavailable(c, "monitor scheduler unavailable")
	default:
		c.JSON(http.StatusAccepted, gin.H{"code": 0, "message": "success", "data": status})
	}
}

// RegisterRoutes reuses the existing permission names rather than inserting
// duplicate RBAC records. Both read permissions are required for the combined
// resource overview. Global settings and manual sweeps are super-admin only.
func RegisterRoutes(e *gin.Engine, jwt *security.JWTManager, guard security.SessionGuard, permissions security.PermissionChecker, h *Handler) {
	api := e.Group("/api/v1/monitor")
	api.Use(security.JWTAuthWithSession(jwt, guard), security.RequirePermission(permissions, "assets.read"),
		security.RequirePermission(permissions, "relay.read"))
	api.GET("/overview", h.Overview)
	api.GET("/settings", h.GetSettings)
	write := api.Group("")
	write.Use(security.RequireRoles("super_admin"),
		security.RequirePermission(permissions, "assets.write"),
		security.RequirePermission(permissions, "relay.write"))
	write.PUT("/settings", h.UpdateSettings)
	write.POST("/sweep-now", h.SweepNow)
}
