package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/providers/remote"
)

func TestBuildPasswordAuth(t *testing.T) {
	config := remote.ConnectionConfig{
		AuthType: "password",
		Password: []byte("TestPassword_2026!"),
	}

	methods, err := buildAuthMethods(config)
	if err != nil {
		t.Fatal(err)
	}

	if len(methods) != 1 {
		t.Fatalf("expected one authentication method, got %d", len(methods))
	}
}

func TestBuildPasswordAuthRejectEmptyPassword(t *testing.T) {
	config := remote.ConnectionConfig{
		AuthType: "password",
	}

	_, err := buildAuthMethods(config)

	if err == nil {
		t.Fatal("empty password must be rejected")
	}
}

func TestBuildPrivateKeyAuth(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}

	pemData := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})

	config := remote.ConnectionConfig{
		AuthType:   "private_key",
		PrivateKey: pemData,
	}

	methods, err := buildAuthMethods(config)
	if err != nil {
		t.Fatal(err)
	}

	if len(methods) != 1 {
		t.Fatalf("expected one authentication method, got %d", len(methods))
	}
}

func TestBuildPrivateKeyAuthRejectInvalidKey(t *testing.T) {
	config := remote.ConnectionConfig{
		AuthType:   "private_key",
		PrivateKey: []byte("invalid-private-key"),
	}

	_, err := buildAuthMethods(config)

	if err == nil {
		t.Fatal("invalid private key must be rejected")
	}
}

func TestBuildAuthRejectUnsupportedType(t *testing.T) {
	config := remote.ConnectionConfig{
		AuthType: "unknown",
	}

	_, err := buildAuthMethods(config)

	if err == nil {
		t.Fatal("unsupported authentication type must be rejected")
	}
}

func TestRemoteGatewayRegistry(t *testing.T) {
	registry := remote.NewRegistry()

	err := registry.Register(
		"ssh",
		func() remote.RemoteGateway {
			return NewClient()
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !registry.Has("ssh") {
		t.Fatal("SSH gateway should be registered")
	}

	gateway, err := registry.Get("ssh")
	if err != nil {
		t.Fatal(err)
	}

	if gateway == nil {
		t.Fatal("gateway must not be nil")
	}

	if err := gateway.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteGatewayRegistryRejectDuplicate(t *testing.T) {
	registry := remote.NewRegistry()

	factory := func() remote.RemoteGateway {
		return NewClient()
	}

	if err := registry.Register("ssh", factory); err != nil {
		t.Fatal(err)
	}

	if err := registry.Register("ssh", factory); err == nil {
		t.Fatal("duplicate registration must be rejected")
	}
}
