package bootstrap

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/production"
)

func TestSecurityHardeningSessionAndACL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "sec_harden_" + hex.EncodeToString(randBytes(t, 8))
	adminDB, err := production.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool, _ := adminDB.DB()
		_ = pool.Close()
	})
	if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE").Error })
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := production.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	migrations, _ := filepath.Abs("../../migrations")
	if err := production.Migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	_ = db.Exec("UPDATE monitor_settings SET enabled=FALSE WHERE id=1")
	password := "SecHard-" + hex.EncodeToString(randBytes(t, 12))
	if _, err := production.EnsureAdmin(ctx, db, production.AdminOptions{
		Username: "sec-admin", Email: "sec-admin@example.invalid", Password: password,
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MASTER_KEY", "base64:"+base64.StdEncoding.EncodeToString(randBytes(t, 32)))
	t.Setenv("JWT_SECRET", "hex:"+hex.EncodeToString(randBytes(t, 48)))
	t.Setenv("SSH_KNOWN_HOSTS", filepath.Join(t.TempDir(), "known_hosts"))
	var cfg config.Config
	cfg.App.Name = "sec-test"
	cfg.App.Environment = "production"
	cfg.Server.ReadTimeout = 15 * time.Second
	cfg.Server.IdleTimeout = 30 * time.Second
	server, err := NewServer(&cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)), "test", "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)

	loginBody, _ := json.Marshal(map[string]string{"username": "sec-admin", "password": password})
	resp, err := http.Post(httpServer.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var envelope struct {
		Data struct {
			Tokens struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
			} `json:"tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil || envelope.Data.Tokens.AccessToken == "" {
		t.Fatal("login failed")
	}
	token := envelope.Data.Tokens.AccessToken
	req, _ := http.NewRequest(http.MethodGet, httpServer.URL+"/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	me, err := http.DefaultClient.Do(req)
	if err != nil || me.StatusCode != 200 {
		t.Fatal("access token rejected before logout")
	}
	_ = me.Body.Close()

	logoutBody, _ := json.Marshal(map[string]string{"refresh_token": envelope.Data.Tokens.RefreshToken})
	logoutReq, _ := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v1/auth/logout", bytes.NewReader(logoutBody))
	logoutReq.Header.Set("Authorization", "Bearer "+token)
	logoutReq.Header.Set("Content-Type", "application/json")
	logoutResp, err := http.DefaultClient.Do(logoutReq)
	if err != nil || logoutResp.StatusCode != 200 {
		t.Fatal("logout failed")
	}
	_ = logoutResp.Body.Close()

	req2, _ := http.NewRequest(http.MethodGet, httpServer.URL+"/api/v1/auth/me", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	me2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer me2.Body.Close()
	if me2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked access token still accepted: %d", me2.StatusCode)
	}
}

func randBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}
