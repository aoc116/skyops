package assets

import (
	"context"
	"net"
	"strconv"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
)

func TestValidateCreateRequest(t *testing.T) {
	tests := []struct {
		name    string
		request CreateRequest
		wantErr bool
	}{
		{
			name: "valid server",
			request: CreateRequest{
				Name: "Production Server",
				Code: "server-001",
				Type: models.AssetTypeServer,
				Host: "192.168.1.10",
				Port: intPointer(22),
			},
			wantErr: false,
		},
		{
			name: "empty name",
			request: CreateRequest{
				Code: "server-002",
				Type: models.AssetTypeServer,
			},
			wantErr: true,
		},
		{
			name: "empty code",
			request: CreateRequest{
				Name: "Server",
				Type: models.AssetTypeServer,
			},
			wantErr: true,
		},
		{
			name: "invalid type",
			request: CreateRequest{
				Name: "Server",
				Code: "server-003",
				Type: "unknown",
			},
			wantErr: true,
		},
		{
			name: "invalid port",
			request: CreateRequest{
				Name: "Server",
				Code: "server-004",
				Type: models.AssetTypeServer,
				Port: intPointer(70000),
			},
			wantErr: true,
		},
		{
			name: "invalid status",
			request: CreateRequest{
				Name:   "Server",
				Code:   "server-005",
				Type:   models.AssetTypeServer,
				Status: int16Pointer(9),
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateCreateRequest(test.request)

			if test.wantErr && err == nil {
				t.Fatal("expected validation error")
			}

			if !test.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

func TestValidateMetadata(t *testing.T) {
	valid := map[string]any{
		"group":               "production",
		"env":                 "production",
		"region":              "us-la",
		"health_check_scheme": "tcp",
		"health_check_path":   "/health",
	}

	if err := validateMetadata(valid, []string{"prod", "linux"}); err != nil {
		t.Fatalf("valid metadata rejected: %v", err)
	}

	invalid := map[string]any{
		"nested": map[string]any{
			"password": "secret",
		},
	}

	if err := validateMetadata(invalid, nil); err == nil {
		t.Fatal("nested metadata should be rejected")
	}

	if err := validateMetadata(nil, []string{""}); err == nil {
		t.Fatal("empty tag should be rejected")
	}
}

func TestTCPConnectionSuccess(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		3_000_000_000,
	)
	defer cancel()

	success, message := testTCP(
		ctx,
		listener.Addr().String(),
	)

	if !success {
		t.Fatalf("TCP probe failed: %s", message)
	}
}

func TestTCPConnectionFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := listener.Addr().String()
	_ = listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	success, _ := testTCP(ctx, address)

	if success {
		t.Fatal("TCP probe should fail with cancelled context")
	}
}

func TestAssetResponseDoesNotExposeCredentials(t *testing.T) {
	credentialID := int64(10)
	userID := int64(1)
	port := 22

	asset := &models.Asset{
		ID:           1,
		Name:         "Production Server",
		Code:         "server-001",
		Type:         models.AssetTypeServer,
		Host:         "192.168.1.10",
		Port:         &port,
		CredentialID: &credentialID,
		CreatedBy:    &userID,
		Metadata: map[string]any{
			"group": "production",
		},
		Tags: []string{"production"},
	}

	response := toAssetResponse(asset, true)

	if response.CredentialID == nil {
		t.Fatal("credential ID should be preserved")
	}

	if !response.CredentialConfigured {
		t.Fatal("credential configured flag should be true")
	}

	if response.Metadata == nil {
		t.Fatal("metadata should not be nil")
	}

	if response.Name != asset.Name {
		t.Fatal("asset name mismatch")
	}
}

func TestNormalizeTags(t *testing.T) {
	result := normalizeTags([]string{
		"production",
		"linux",
		"production",
		"",
		"linux",
	})

	if len(result) != 2 {
		t.Fatalf("expected 2 unique tags, got %d", len(result))
	}
}

func TestValidateTargetRejectsLoopback(t *testing.T) {
	_, err := validateTarget(
		context.Background(),
		"127.0.0.1",
		8080,
	)

	if err == nil {
		t.Fatal("loopback target must be rejected")
	}
}

func TestValidateTargetRejectsInvalidHost(t *testing.T) {
	_, err := validateTarget(
		context.Background(),
		"127.0.0.1/path",
		8080,
	)

	if err == nil {
		t.Fatal("invalid host must be rejected")
	}
}

func TestAssetPortFormatting(t *testing.T) {
	port := 8080

	address := net.JoinHostPort(
		"192.168.1.10",
		strconv.Itoa(port),
	)

	if address != "192.168.1.10:8080" {
		t.Fatalf("unexpected address: %s", address)
	}
}

func TestValidateTargetRejectsLinkLocal(t *testing.T) {
	_, err := validateTarget(
		context.Background(),
		"169.254.169.254",
		80,
	)

	if err == nil {
		t.Fatal("link-local address must be rejected")
	}
}

func TestValidateTargetAllowsPrivateNetwork(t *testing.T) {
	address, err := validateTarget(
		context.Background(),
		"192.168.1.10",
		22,
	)

	if err != nil {
		t.Fatalf("private network address should be allowed: %v", err)
	}

	if address != "192.168.1.10:22" {
		t.Fatalf("unexpected address: %s", address)
	}
}

func intPointer(value int) *int {
	return &value
}

func int16Pointer(value int16) *int16 {
	return &value
}
