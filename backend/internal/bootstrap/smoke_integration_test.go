package bootstrap

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/production"
)

type smokeAPI struct {
	t      *testing.T
	client *http.Client
	base   string
	token  string
}

func (a *smokeAPI) request(method, path string, input any) json.RawMessage {
	a.t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			a.t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, body)
	if err != nil {
		a.t.Fatal(err)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		a.t.Fatal(err)
	}
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Never dump an entire response: an accidental secret echo would leak.
		_ = json.Unmarshal(data, &envelope)
		a.t.Fatalf("%s %s returned HTTP %d message=%s", method, path, resp.StatusCode, envelope.Message)
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		a.t.Fatalf("%s %s invalid response envelope", method, path)
	}
	if envelope.Code != 0 {
		a.t.Fatalf("%s %s returned API code %d", method, path, envelope.Code)
	}
	return envelope.Data
}

func objectID(t *testing.T, data json.RawMessage) int64 {
	t.Helper()
	var item struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(data, &item); err != nil || item.ID <= 0 {
		t.Fatal("response does not contain a positive integer id")
	}
	return item.ID
}

type smokeAsset struct {
	ID           int64           `json:"id"`
	GroupID      *int64          `json:"group_id"`
	LastMetrics  json.RawMessage `json:"last_metrics"`
	LinuxMetrics json.RawMessage `json:"linux_metrics"`
}

func assetList(t *testing.T, raw json.RawMessage) []smokeAsset {
	t.Helper()
	var response struct {
		Items []smokeAsset `json:"items"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Items == nil {
		t.Fatal("asset list response is not an items envelope")
	}
	return response.Items
}

func containsAsset(items []smokeAsset, id int64, group *int64) bool {
	for _, item := range items {
		if item.ID != id {
			continue
		}
		if group == nil {
			return item.GroupID == nil
		}
		return item.GroupID != nil && *group == *item.GroupID
	}
	return false
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// newSmokeSession creates an isolated schema and authenticates against the real HTTP server.
func newSmokeSession(t *testing.T) (*Server, smokeAPI, string) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Host == "" ||
		(parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	// The database must be a disposable testing DB, not production.
	// Never modify public or an externally supplied schema name.
	schema := "batch13_smoke_" + hex.EncodeToString(randomBytes(t, 12))
	adminDB, err := production.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	adminPool, err := adminDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adminPool.Close() })
	if err := adminDB.WithContext(ctx).Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create isolated schema failed: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := adminDB.WithContext(cleanupCtx).Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("cleanup temporary schema failed: %v", err)
		}
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := production.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	var activeSchema string
	if err := db.Raw("SELECT current_schema()").Scan(&activeSchema).Error; err != nil || activeSchema != schema {
		t.Fatal("isolated database search_path not active")
	}
	migrations, err := filepath.Abs("../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	if err := production.Migrate(ctx, db, migrations); err != nil {
		t.Fatalf("fresh migration failed: %v", err)
	}
	if err := production.Migrate(ctx, db, migrations); err != nil {
		t.Fatalf("second migration pass failed: %v", err)
	}
	var applied int64
	if err := db.Table("schema_migrations").Count(&applied).Error; err != nil || applied < 13 {
		t.Fatalf("expected at least thirteen applied migrations, got %d", applied)
	}
	// Keep the smoke HTTP flow free of background probes against documentation
	// TEST-NET addresses. Monitor unit/integration tests cover enabled sweeps.
	if err := db.Exec("UPDATE monitor_settings SET enabled=FALSE WHERE id=1").Error; err != nil {
		t.Fatalf("disable monitor scheduler for smoke test: %v", err)
	}

	username := "smoke-admin"
	password := "Smoke-" + hex.EncodeToString(randomBytes(t, 20))
	email := "smoke-admin@example.invalid"
	opt := production.AdminOptions{Username: username, Email: email, Password: password}
	first, err := production.EnsureAdmin(ctx, db, opt)
	if err != nil || !first.Created || first.ID <= 0 {
		t.Fatalf("administrator creation failed: %v", err)
	}
	opt.Password = ""
	second, err := production.EnsureAdmin(ctx, db, opt)
	if err != nil || second.ID != first.ID || second.Created || second.PasswordReset {
		t.Fatalf("administrator idempotency failed: %v", err)
	}
	// Exercise the actual password reset and then authenticate with the new
	// password through the application's normal HTTP handler.
	password = "Reset-" + hex.EncodeToString(randomBytes(t, 20))
	opt.Password, opt.ResetPassword = password, true
	reset, err := production.EnsureAdmin(ctx, db, opt)
	if err != nil || !reset.PasswordReset || reset.ID != first.ID {
		t.Fatalf("administrator reset failed: %v", err)
	}

	t.Setenv("MASTER_KEY", "base64:"+base64.StdEncoding.EncodeToString(randomBytes(t, 32)))
	t.Setenv("JWT_SECRET", "hex:"+hex.EncodeToString(randomBytes(t, 48)))
	t.Setenv("SSH_KNOWN_HOSTS", filepath.Join(t.TempDir(), "known_hosts"))
	t.Setenv("BOOTSTRAP_ADMIN_USERNAME", username)
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL", email)
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD", "")
	t.Setenv("DATABASE_URL", parsed.String())
	var cfg config.Config
	cfg.App.Name = "SkyOps-smoke"
	cfg.App.Environment = "production"
	cfg.Server.ReadTimeout = 15 * time.Second
	cfg.Server.IdleTimeout = 30 * time.Second

	server, err := NewServer(&cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)), "smoke", "test")
	if err != nil {
		t.Fatalf("bootstrap.NewServer: %v", err)
	}
	t.Cleanup(server.Close)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	api := smokeAPI{t: t, client: &http.Client{Timeout: 15 * time.Second}, base: httpServer.URL}

	api.request(http.MethodGet, "/api/v1/health", nil)
	var session struct {
		AccessToken string `json:"access_token"`
		Tokens      struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	login := api.request(http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": username, "password": password,
	})
	if err := json.Unmarshal(login, &session); err != nil {
		t.Fatal("login succeeded without access token")
	}
	if session.AccessToken == "" {
		session.AccessToken = session.Tokens.AccessToken
	}
	if session.AccessToken == "" {
		t.Fatal("login succeeded without access token")
	}
	api.token = session.AccessToken
	api.request(http.MethodGet, "/api/v1/auth/me", nil)

	return server, api, password
}

func TestProductionSmoke(t *testing.T) {
	server, api, password := newSmokeSession(t)
	db := server.db
	groupID := objectID(t, api.request(http.MethodPost, "/api/v1/asset-groups", map[string]any{
		"name": "SmokeGroup", "description": "temporary integration group",
		"color": "#409eff", "sort_order": 1,
	}))
	credentialPassword := "Credential-" + hex.EncodeToString(randomBytes(t, 16))
	credentialRaw := api.request(http.MethodPost, "/api/v1/credentials", map[string]any{
		"name": "Smoke SSH", "credential_type": "ssh_password",
		"username": "smoke", "secret": credentialPassword,
	})
	if bytes.Contains(credentialRaw, []byte(credentialPassword)) {
		t.Fatal("credential creation response exposed plaintext")
	}
	credentialID := objectID(t, credentialRaw)
	linuxID := objectID(t, api.request(http.MethodPost, "/api/v1/assets", map[string]any{
		"name": "Smoke Linux", "code": "smoke-linux", "type": "server",
		"provider": "ssh", "host": "192.0.2.11", "port": 22,
		"credential_id": credentialID, "group_id": nil,
		"metadata": map[string]any{"os_type": "linux", "protocol": "ssh"},
		"tags":     []string{"smoke"},
	}))
	windowsID := objectID(t, api.request(http.MethodPost, "/api/v1/assets", map[string]any{
		"name": "Smoke Windows", "code": "smoke-windows", "type": "rdp_server",
		"provider": "rdp", "host": "192.0.2.12", "port": 3389,
		"group_id": nil, "metadata": map[string]any{"os_type": "windows", "protocol": "rdp"},
		"tags": []string{"smoke"},
	}))
	api.request(http.MethodPost, "/api/v1/assets/batch-group", map[string]any{
		"asset_ids": []int64{linuxID, windowsID}, "group_id": groupID,
	})
	filtered := assetList(t, api.request(http.MethodGet,
		"/api/v1/assets?group_id="+strconv.FormatInt(groupID, 10)+"&page=1&page_size=50", nil))
	if len(filtered) != 2 || !containsAsset(filtered, linuxID, &groupID) ||
		!containsAsset(filtered, windowsID, &groupID) {
		t.Fatal("group filtering or batch move failed")
	}
	for _, asset := range filtered {
		if asset.ID != windowsID {
			continue
		}
		for _, raw := range []json.RawMessage{asset.LastMetrics, asset.LinuxMetrics} {
			if len(raw) > 0 && string(raw) != "null" {
				t.Fatal("Windows asset exposed Linux metrics")
			}
		}
	}

	objectID(t, api.request(http.MethodPost, "/api/v1/relays", map[string]any{
		"name": "Smoke Relay", "region": "local", "line_tag": "loopback",
		"address": "127.0.0.1", "port": 4822, "protocol_mode": "guacd_local",
		"weight": 10, "priority": 10, "max_connections": 10,
	}))
	policyID := objectID(t, api.request(http.MethodPost, "/api/v1/hardening/policies", map[string]any{
		"name": "Smoke Policy", "scope": "global", "enabled": true,
		"default_ssh_port": 22022, "default_rdp_port": 23389,
		"allowed_cidrs":    []string{"192.0.2.0/24"},
		"repair_ssh_login": false, "password_length": 24, "watchdog_timeout_seconds": 240,
	}))
	api.request(http.MethodPost, fmt.Sprintf("/api/v1/hardening/policies/%d/set-default", policyID), map[string]any{})
	api.request(http.MethodPost, "/api/v1/hardening/jobs/latest-batch", map[string]any{
		"asset_ids": []int64{linuxID, windowsID},
	})
	api.request(http.MethodPost, "/api/v1/assets/batch-import", map[string]any{
		"text": "smoke-import,192.0.2.40,22,server", "dry_run": true,
		"skip_duplicates": true, "auto_create_groups": false,
	})
	api.request(http.MethodDelete, fmt.Sprintf("/api/v1/asset-groups/%d", groupID), nil)
	ungrouped := assetList(t, api.request(http.MethodGet,
		"/api/v1/assets?group_id=ungrouped&page=1&page_size=50", nil))
	if len(ungrouped) != 2 || !containsAsset(ungrouped, linuxID, nil) ||
		!containsAsset(ungrouped, windowsID, nil) {
		t.Fatal("asset group deletion did not preserve both ungrouped assets")
	}

	// Batch 8 dashboard can be implemented from the asset list and group summary
	// without a separate dashboard endpoint. Exercise a dedicated endpoint if
	// present, and always validate its backing asset/group aggregation.
	for _, route := range server.engine.Routes() {
		if route.Method == http.MethodGet && (route.Path == "/api/v1/dashboard" || route.Path == "/api/v1/dashboard/overview") {
			api.request(http.MethodGet, route.Path, nil)
		}
	}
	var summary struct {
		TotalCount     int64 `json:"total_count"`
		UngroupedCount int64 `json:"ungrouped_count"`
	}
	raw := api.request(http.MethodGet, "/api/v1/asset-groups", nil)
	if err := json.Unmarshal(raw, &summary); err != nil ||
		summary.TotalCount != 2 || summary.UngroupedCount != 2 {
		t.Fatal("dashboard backing group counters inconsistent")
	}
	all := assetList(t, api.request(http.MethodGet, "/api/v1/assets?page=1&page_size=50", nil))
	if len(all) != 2 {
		t.Fatal("dashboard backing asset list inconsistent")
	}

	audit := api.request(http.MethodGet, "/api/v1/audit/logs?page=1&page_size=100", nil)
	if bytes.Contains(audit, []byte(password)) || bytes.Contains(audit, []byte(credentialPassword)) {
		t.Fatal("audit response contains plaintext secrets")
	}
	var logs struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(audit, &logs); err != nil || len(logs.Items) == 0 {
		t.Fatal("audit API returned no entries")
	}
	var assetCreates int64
	if err := db.Table("audit_logs").Where("request_method = ? AND request_path = ?", "POST", "/api/v1/assets").Count(&assetCreates).Error; err != nil || assetCreates < 2 {
		t.Fatal("audit database missing asset creation records")
	}
	for _, path := range []string{"/api/v1/assets/batch-group", "/api/v1/relays", "/api/v1/hardening/policies"} {
		var count int64
		if err := db.Table("audit_logs").Where("request_method = ? AND request_path = ?", "POST", path).Count(&count).Error; err != nil || count == 0 {
			t.Errorf("audit database missing record for %s", path)
		}
	}
}
