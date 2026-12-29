package onepanel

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

	sum := md5.Sum([]byte(
		"1panel" + apiKey + timestamp,
	))

	expected := hex.EncodeToString(sum[:])
	actual := Signature(apiKey, timestamp)

	if actual != expected {
		t.Fatal("1Panel signature mismatch")
	}
}

func TestSignatureChangesWithTimestamp(t *testing.T) {
	first := Signature("test-key", "1700000000")
	second := Signature("test-key", "1700000001")

	if first == second {
		t.Fatal("signature should change with timestamp")
	}
}

func TestOnePanelRequestHeaders(t *testing.T) {
	apiKey := "mock-panel-key"

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			timestamp := r.Header.Get("1Panel-Timestamp")
			token := r.Header.Get("1Panel-Token")

			if timestamp == "" {
				t.Error("1Panel-Timestamp is missing")
			}

			if token != Signature(apiKey, timestamp) {
				t.Error("invalid 1Panel token")
			}

			if r.Method != http.MethodGet {
				t.Errorf("unexpected method: %s", r.Method)
			}

			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write([]byte(`{
				"code":0,
				"message":"success",
				"data":{
					"os":"Ubuntu 24.04",
					"hostname":"server-01",
					"version":"2.0.0",
					"arch":"amd64"
				}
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

	if info.Name != "1Panel" {
		t.Fatal("unexpected panel name")
	}

	if info.OS != "Ubuntu 24.04" {
		t.Fatalf("unexpected OS: %s", info.OS)
	}
}

func TestOnePanelContainerSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v2/containers/search" {
				t.Errorf("unexpected endpoint: %s", r.URL.Path)
			}

			if r.Method != http.MethodPost {
				t.Errorf("unexpected method: %s", r.Method)
			}

			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}

			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write([]byte(`{
				"code":0,
				"message":"success",
				"data":{
					"items":[
						{
							"id":"container-001",
							"name":"web-service",
							"image":"nginx:latest",
							"status":"running"
						}
					]
				}
			}`))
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

	items, err := provider.ListContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 1 {
		t.Fatalf("expected one container, got %d", len(items))
	}

	if !items[0].Running {
		t.Fatal("container should be running")
	}
}

func TestOnePanelContainerAction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v2/containers/operate" {
				t.Errorf("unexpected endpoint: %s", r.URL.Path)
			}

			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}

			if request["operate"] != "restart" {
				t.Errorf("unexpected operation: %v", request["operate"])
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"code":0,
				"message":"success",
				"data":{}
			}`))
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

	if err := provider.ContainerAction(
		context.Background(),
		"container-001",
		panel.ContainerRestart,
	); err != nil {
		t.Fatal(err)
	}
}

func TestOnePanelRejectsInvalidAction(t *testing.T) {
	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: "http://127.0.0.1:8080",
		APIKey:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	err = provider.ContainerAction(
		context.Background(),
		"container-001",
		panel.ContainerAction("delete"),
	)

	if err != panel.ErrInvalidConfig {
		t.Fatalf("expected invalid config, got %v", err)
	}
}

func TestOnePanelRejectsInvalidURL(t *testing.T) {
	_, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: "file:///etc/passwd",
		APIKey:  "test",
	})

	if err == nil {
		t.Fatal("invalid panel URL must be rejected")
	}
}

func TestOnePanelCapabilities(t *testing.T) {
	provider, err := NewClient(panel.Config{
		AssetID: 1,
		BaseURL: "http://127.0.0.1:8080",
		APIKey:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	capabilities := provider.Capabilities()

	if !capabilities.ListContainers ||
		!capabilities.ContainerAction {
		t.Fatal("container capabilities should be enabled")
	}

	if capabilities.RestartService {
		t.Fatal("unsupported service restart must not be advertised")
	}
}
