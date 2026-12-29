package bt

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/panel"
)

func TestSignature(t *testing.T) {
	apiKey := "test-api-key"
	timestamp := "1700000000"

	inner := md5.Sum([]byte(apiKey))
	expected := md5.Sum([]byte(
		timestamp + hex.EncodeToString(inner[:]),
	))

	actual := Signature(apiKey, timestamp)

	if actual != hex.EncodeToString(expected[:]) {
		t.Fatal("BT signature mismatch")
	}
}

func TestSignatureChangesWithTimestamp(t *testing.T) {
	first := Signature("test-key", "1700000000")
	second := Signature("test-key", "1700000001")

	if first == second {
		t.Fatal("signature should change with timestamp")
	}
}

func TestBTRequestSignatureAndForm(t *testing.T) {
	apiKey := "mock-secret"

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("unexpected method: %s", r.Method)
			}

			if err := r.ParseForm(); err != nil {
				t.Error(err)
				return
			}

			timestamp := r.Form.Get("request_time")

			if timestamp == "" {
				t.Error("request_time missing")
			}

			if r.Form.Get("request_token") != Signature(apiKey, timestamp) {
				t.Error("invalid request_token")
			}

			if r.Form.Get("action") != "GetSystemTotal" {
				t.Error("unexpected action")
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"version":"11.7.0",
				"system":"Debian"
			}`))
		},
	))
	defer server.Close()

	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: server.URL,
		APIKey:  apiKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	info, err := provider.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if info.Version != "11.7.0" {
		t.Fatalf("unexpected version: %s", info.Version)
	}
}

func TestBTCreateSitePayload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
				return
			}

			var domains map[string]any

			if err := json.Unmarshal(
				[]byte(r.Form.Get("webname")),
				&domains,
			); err != nil {
				t.Error(err)
			}

			if r.Form.Get("action") != "AddSite" {
				t.Error("unexpected action")
			}

			if r.Form.Get("version") != "00" {
				t.Error("static site must use version 00")
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"siteStatus":true,"siteId":100}`))
		},
	))
	defer server.Close()

	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: server.URL,
		APIKey:  "test-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	err = provider.CreateSite(context.Background(), panel.CreateSiteRequest{
		Name:     "example.com",
		Domains:  []string{"example.com", "www.example.com"},
		RootPath: "/www/wwwroot/example.com",
		Port:     80,
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestParseDomains(t *testing.T) {
	result := parseDomains("a.com\nb.com,c.com;d.com")

	if len(result) != 4 {
		t.Fatalf("expected 4 domains, got %d", len(result))
	}
}

func TestBTContainerUnsupported(t *testing.T) {
	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: "http://127.0.0.1:8888",
		APIKey:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	if provider.Capabilities().ListContainers {
		t.Fatal("BT container capability should be disabled")
	}

	_, err = provider.ListContainers(context.Background())
	if err != panel.ErrNotSupported {
		t.Fatalf("expected ErrNotSupported, got %v", err)
	}
}

func TestBTRejectsInvalidURL(t *testing.T) {
	_, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: "file:///etc/passwd",
		APIKey:  "test",
	})

	if err == nil {
		t.Fatal("invalid panel URL must be rejected")
	}
}

func TestBTDeleteSiteForm(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
				return
			}

			if r.Form.Get("action") == "getData" {
				_, _ = w.Write([]byte(`{
					"data":[
						{
							"id":10,
							"name":"example.com",
							"domain":"example.com"
						}
					]
				}`))
				return
			}

			if r.Form.Get("action") != "DeleteSite" {
				t.Error("unexpected delete action")
			}

			if r.Form.Get("id") != "10" {
				t.Error("unexpected site ID")
			}

			_, _ = w.Write([]byte(`{"status":true}`))
		},
	))
	defer server.Close()

	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: server.URL,
		APIKey:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	if err := provider.DeleteSite(context.Background(), "10"); err != nil {
		t.Fatal(err)
	}
}
