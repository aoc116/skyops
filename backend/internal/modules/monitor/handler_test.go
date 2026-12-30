package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
	"github.com/gin-gonic/gin"
)

func TestDecodeCompleteSettings(t *testing.T) {
	cfg := DefaultSettings()
	cfg.Enabled = false
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("PUT", "/api/v1/monitor/settings", bytes.NewReader(data))
	out, err := decodeSettings(r)
	if err != nil || out.Enabled || out.MaxConcurrency != 8 {
		t.Fatalf("valid settings rejected: %v", err)
	}
	for _, input := range []string{
		`{}`, `{"enabled":false}`, `{"enabled":true,"unknown":1}`, `null`,
		string(data) + `{}`,
	} {
		r := httptest.NewRequest("PUT", "/api/v1/monitor/settings", bytes.NewBufferString(input))
		if _, err := decodeSettings(r); err == nil {
			t.Fatal("incomplete or invalid settings accepted")
		}
	}
}

type permitFake struct{}

func (permitFake) HasPermission(context.Context, int64, string) (bool, error) { return true, nil }

type allowAssetFake struct{}

func (allowAssetFake) CanAccess(context.Context, int64, int64) (bool, error) {
	return true, nil
}

// Exercise real handlers and the scheduler over an HTTP router. Authentication
// context is injected only by this test middleware; production RegisterRoutes
// still uses JWTAuth plus both read/write permission checks.
func TestMonitorHTTPSettingsAndSweep(t *testing.T) {
	f := newFake(false)
	f.targets[AssetKind] = []Target{{ID: 1, Kind: AssetKind}}
	gate := make(chan struct{})
	probe := func(ctx context.Context, _ Target) (Outcome, error) {
		select {
		case <-gate:
			return Outcome{State: Online}, nil
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
	}
	s := testStart(t, f, probe, probe)
	global := func(_ context.Context, id int64) (bool, error) { return id == 1, nil }
	h := NewHandler(s, snapshotFake{Snapshot{Settings: f.settings}}, allowAssetFake{}, permitFake{}, global)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		id := int64(1)
		if c.GetHeader("X-Test-User") == "ordinary" {
			id = 2
		}
		c.Set(security.ContextUserID, id)
		// A stale admin claim on an ordinary user must not authorize mutation.
		c.Set(security.ContextRoles, []string{"super_admin"})
		c.Next()
	})
	r.GET("/api/v1/monitor/overview", h.Overview)
	r.GET("/api/v1/monitor/settings", h.GetSettings)
	r.PUT("/api/v1/monitor/settings", h.UpdateSettings)
	r.POST("/api/v1/monitor/sweep-now", h.SweepNow)
	call := func(method, path string, data []byte, ordinary bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if ordinary {
			req.Header.Set("X-Test-User", "ordinary")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := call("GET", "/api/v1/monitor/overview", nil, false); w.Code != 200 {
		t.Fatalf("overview HTTP %d", w.Code)
	}
	if w := call("GET", "/api/v1/monitor/settings", nil, false); w.Code != 200 {
		t.Fatalf("settings HTTP %d", w.Code)
	}
	cfg := DefaultSettings()
	cfg.Enabled = false
	cfg.MaxConcurrency = 2
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if w := call("PUT", "/api/v1/monitor/settings", data, true); w.Code != 403 {
		t.Fatalf("stale admin claim permitted HTTP %d", w.Code)
	}
	if w := call("PUT", "/api/v1/monitor/settings", []byte("{}"), false); w.Code != 400 {
		t.Fatalf("partial settings HTTP %d", w.Code)
	}
	if w := call("PUT", "/api/v1/monitor/settings", data, false); w.Code != 200 {
		t.Fatalf("update HTTP %d", w.Code)
	}
	saved, err := f.GetSettings(context.Background())
	if err != nil || saved.Enabled || saved.MaxConcurrency != 2 {
		t.Fatal("HTTP update did not persist")
	}
	if w := call("POST", "/api/v1/monitor/sweep-now", nil, true); w.Code != 403 {
		t.Fatalf("ordinary sweep HTTP %d", w.Code)
	}
	if w := call("POST", "/api/v1/monitor/sweep-now", nil, false); w.Code != 202 {
		t.Fatalf("sweep HTTP %d", w.Code)
	}
	if w := call("POST", "/api/v1/monitor/sweep-now", nil, false); w.Code != 409 {
		t.Fatalf("repeated sweep HTTP %d", w.Code)
	}
	close(gate)
	eventually(t, func() bool { return !s.Status().Running })
}
