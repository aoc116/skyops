package skycdn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/cdn"
)

func newTestClient(
	t *testing.T,
	server *httptest.Server,
	config cdn.Config,
) cdn.CDNProvider {
	t.Helper()

	config.AssetID = 1
	config.BaseURL = server.URL

	provider, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = provider.Close()
	})

	return provider
}

func TestListNodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/nodes" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}

			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Error("Bearer authentication missing")
			}

			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write([]byte(`{
				"code":0,
				"data":{
					"items":[
						{
							"id":"node-001",
							"name":"Los Angeles",
							"ip":"192.168.1.10",
							"status":"online",
							"online":true,
							"version":"2.0.0"
						}
					]
				}
			}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
	})

	nodes, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(nodes) != 1 {
		t.Fatalf("expected one node, got %d", len(nodes))
	}

	if nodes[0].ID != "node-001" {
		t.Fatalf("unexpected node ID: %s", nodes[0].ID)
	}
}

func TestDomainCRUD(t *testing.T) {
	var created bool
	var updated bool
	var deleted bool

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			switch {
			case r.Method == http.MethodPost &&
				r.URL.Path == "/api/v1/domains":
				created = true

				var request cdn.CreateDomainRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}

				if request.Domain != "example.com" {
					t.Error("unexpected domain")
				}

			case r.Method == http.MethodPut &&
				r.URL.Path == "/api/v1/domains/domain-001":
				updated = true

			case r.Method == http.MethodDelete &&
				r.URL.Path == "/api/v1/domains/domain-001":
				deleted = true

			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			}

			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{}}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
	})

	ctx := context.Background()

	err := provider.CreateDomain(ctx, cdn.CreateDomainRequest{
		Domain: "example.com",
		Origins: []cdn.Origin{
			{
				Address:  "origin.example.com",
				Protocol: "https",
				Port:     443,
				Weight:   100,
				Enabled:  true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	httpsEnabled := true

	err = provider.UpdateDomain(
		ctx,
		"domain-001",
		cdn.UpdateDomainRequest{
			HTTPS: &httpsEnabled,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := provider.DeleteDomain(ctx, "domain-001"); err != nil {
		t.Fatal(err)
	}

	if !created || !updated || !deleted {
		t.Fatal("not all domain operations were executed")
	}
}

func TestCachePurgeAndPreheat(t *testing.T) {
	purgeCalled := false
	preheatCalled := false

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			switch r.URL.Path {
			case "/api/v1/cache/purge":
				purgeCalled = true

			case "/api/v1/cache/preheat":
				preheatCalled = true

			default:
				t.Errorf("unexpected endpoint: %s", r.URL.Path)
			}

			_, _ = w.Write([]byte(`{
				"code":0,
				"data":{
					"accepted":1,
					"failed":0,
					"job_id":"job-001"
				}
			}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
	})

	ctx := context.Background()

	request := cdn.CacheRequest{
		Domains: []string{"example.com"},
	}

	purge, err := provider.PurgeCache(ctx, request)
	if err != nil {
		t.Fatal(err)
	}

	preheat, err := provider.PreheatCache(ctx, request)
	if err != nil {
		t.Fatal(err)
	}

	if !purgeCalled || !preheatCalled {
		t.Fatal("cache operations were not called")
	}

	if purge.JobID != "job-001" || preheat.JobID != "job-001" {
		t.Fatal("unexpected cache job ID")
	}
}

func TestProtection(t *testing.T) {
	updated := false

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`{
					"code":0,
					"data":{
						"enabled":true,
						"waf_enabled":true,
						"cc_enabled":true,
						"rate_limit":1000,
						"challenge_mode":"adaptive",
						"settings":{}
					}
				}`))
				return
			}

			if r.Method == http.MethodPut {
				updated = true
				_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
				return
			}

			t.Errorf("unexpected method: %s", r.Method)
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
	})

	ctx := context.Background()

	protection, err := provider.GetProtection(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !protection.WAFEnabled {
		t.Fatal("WAF should be enabled")
	}

	protection.CCEnabled = false

	if err := provider.UpdateProtection(ctx, *protection); err != nil {
		t.Fatal(err)
	}

	if !updated {
		t.Fatal("protection update was not called")
	}
}

func TestCustomHeaderAuthentication(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-SKYCDN-Key") != "custom-secret" {
				t.Error("custom header authentication failed")
			}

			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey:     []byte("custom-secret"),
		AuthMode:   cdn.AuthHeader,
		AuthHeader: "X-SKYCDN-Key",
	})

	_, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryKeyAuthentication(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("access_key") != "query-secret" {
				t.Error("query authentication failed")
			}

			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey:    []byte("query-secret"),
		AuthMode:  cdn.AuthQuery,
		AuthQuery: "access_key",
	})

	_, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

func TestCustomEndpointOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/management/custom/nodes" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}

			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
		Endpoints: map[string]cdn.Endpoint{
			"nodes": {
				Method: http.MethodGet,
				Path:   "/management/custom/nodes",
			},
		},
	})

	_, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

func TestCustomEndpointMethodOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("expected POST, got %s", r.Method)
			}

			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test-token"),
		Endpoints: map[string]cdn.Endpoint{
			"nodes": {
				Method: http.MethodPost,
				Path:   "/custom/nodes",
			},
		},
	})

	_, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnknownEndpointRejected(t *testing.T) {
	_, err := NewClient(cdn.Config{
		AssetID: 1,
		BaseURL: "https://cdn.example.com",
		APIKey:  []byte("test"),
		Endpoints: map[string]cdn.Endpoint{
			"unknown": {
				Method: http.MethodGet,
				Path:   "/unknown",
			},
		},
	})

	if err == nil {
		t.Fatal("unknown endpoint must be rejected")
	}
}

func TestInvalidEndpointRejected(t *testing.T) {
	_, err := NewClient(cdn.Config{
		AssetID: 1,
		BaseURL: "https://cdn.example.com",
		APIKey:  []byte("test"),
		Endpoints: map[string]cdn.Endpoint{
			"nodes": {
				Method: http.MethodGet,
				Path:   "https://evil.example.com/steal",
			},
		},
	})

	if err == nil {
		t.Fatal("absolute endpoint URL must be rejected")
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	redirectTargetCalled := false

	target := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			redirectTargetCalled = true
			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer target.Close()

	source := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusFound)
		},
	))
	defer source.Close()

	provider := newTestClient(t, source, cdn.Config{
		APIKey: []byte("test"),
	})

	_, err := provider.ListNodes(context.Background())

	if err == nil {
		t.Fatal("redirect response should be rejected")
	}

	if redirectTargetCalled {
		t.Fatal("redirect must not be followed")
	}
}

func TestValidateCacheRequest(t *testing.T) {
	tests := []struct {
		name    string
		request cdn.CacheRequest
		wantErr bool
	}{
		{
			name: "domain purge",
			request: cdn.CacheRequest{
				Domains: []string{"example.com"},
			},
		},
		{
			name: "URL purge",
			request: cdn.CacheRequest{
				URLs: []string{"https://example.com/a.css"},
			},
		},
		{
			name: "all purge",
			request: cdn.CacheRequest{
				All: true,
			},
		},
		{
			name:    "empty request",
			request: cdn.CacheRequest{},
			wantErr: true,
		},
		{
			name: "all with domain conflict",
			request: cdn.CacheRequest{
				All:     true,
				Domains: []string{"example.com"},
			},
			wantErr: true,
		},
		{
			name: "invalid URL",
			request: cdn.CacheRequest{
				URLs: []string{"file:///etc/passwd"},
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateCacheRequest(test.request)

			if test.wantErr && err == nil {
				t.Fatal("expected validation error")
			}

			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDomainValidation(t *testing.T) {
	if !validDomain("example.com") {
		t.Fatal("valid domain rejected")
	}

	if validDomain("https://example.com") {
		t.Fatal("URL should not be accepted as a domain")
	}

	if validDomain("example.com\r\nX-Test: injected") {
		t.Fatal("header injection should be rejected")
	}
}

func TestCapabilities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey: []byte("test"),
	})

	capabilities := provider.Capabilities()

	if !capabilities.ListNodes ||
		!capabilities.PurgeCache ||
		!capabilities.UpdateProtection {
		t.Fatal("expected capabilities are missing")
	}
}

func TestBearerPrefixOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(
				r.Header.Get("Authorization"),
				"Token ",
			) {
				t.Error("custom Bearer prefix was not applied")
			}

			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		},
	))
	defer server.Close()

	provider := newTestClient(t, server, cdn.Config{
		APIKey:     []byte("test-token"),
		AuthMode:   cdn.AuthBearer,
		AuthPrefix: "Token",
	})

	_, err := provider.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
}
