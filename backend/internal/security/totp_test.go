package security

import (
	"testing"
	"time"
)

func TestTOTPRoundTrip(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	code := hotp(secret, now.Unix()/totpPeriod)
	if !VerifyTOTP(secret, code, now) {
		t.Fatal("expected totp to verify")
	}
	if VerifyTOTP(secret, "000000", now) {
		t.Fatal("wrong code must fail")
	}
}
