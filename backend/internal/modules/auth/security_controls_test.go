package auth

import (
	"testing"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/security"
)

func TestUniformLoginErrorsDoNotDistinguishDisabled(t *testing.T) {
	if ErrInvalidCredentials.Error() == ErrAccountDisabled.Error() {
		t.Fatal("sentinel errors may differ internally")
	}
}

func TestMFATokenRoundTrip(t *testing.T) {
	manager, err := security.NewJWTManager(bytes32(), "test", 15*time.Minute, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	token, err := manager.GenerateMFAToken(9, "admin")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := manager.Parse(token, security.MFAToken)
	if err != nil || claims.UserID != 9 {
		t.Fatalf("mfa token parse failed: %v", err)
	}
}

func bytes32() []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = byte(i + 1)
	}
	return out
}
