package security

import (
	"bytes"
	"testing"
	"time"
)

func newTestJWTManager(t *testing.T) *JWTManager {
	t.Helper()

	manager, err := NewJWTManager(
		bytes.Repeat([]byte{0x55}, 32),
		"xiagaoxiagmu-test",
		15*time.Minute,
		7*24*time.Hour,
	)

	if err != nil {
		t.Fatal(err)
	}

	return manager
}

func TestJWTGenerateAndParse(t *testing.T) {
	manager := newTestJWTManager(t)

	pair, err := manager.GeneratePair(
		1,
		"admin",
		[]string{"super_admin"},
		"11111111-1111-1111-1111-111111111111",
	)
	if err != nil {
		t.Fatal(err)
	}

	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("tokens must not be empty")
	}

	claims, err := manager.Parse(
		pair.AccessToken,
		AccessToken,
	)
	if err != nil {
		t.Fatal(err)
	}

	if claims.UserID != 1 {
		t.Fatal("unexpected user ID")
	}

	if claims.Username != "admin" {
		t.Fatal("unexpected username")
	}
}

func TestJWTRejectWrongTokenType(t *testing.T) {
	manager := newTestJWTManager(t)

	pair, err := manager.GeneratePair(1, "admin", nil, "11111111-1111-1111-1111-111111111111")
	if err != nil {
		t.Fatal(err)
	}

	_, err = manager.Parse(pair.RefreshToken, AccessToken)
	if err == nil {
		t.Fatal("refresh token must not be accepted as access token")
	}
}

func TestJWTRejectInvalidToken(t *testing.T) {
	manager := newTestJWTManager(t)

	_, err := manager.Parse("invalid-token", AccessToken)
	if err == nil {
		t.Fatal("invalid token must be rejected")
	}
}

func TestJWTRejectExpiredToken(t *testing.T) {
	manager, err := NewJWTManager(
		bytes.Repeat([]byte{0x66}, 32),
		"xiagaoxiagmu-test",
		1*time.Millisecond,
		1*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	pair, err := manager.GeneratePair(1, "admin", nil, "11111111-1111-1111-1111-111111111111")
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(10 * time.Millisecond)

	_, err = manager.Parse(pair.AccessToken, AccessToken)
	if err == nil {
		t.Fatal("expired token must be rejected")
	}
}
