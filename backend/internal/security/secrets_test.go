package security

import (
	"encoding/hex"
	"testing"
)

func TestLoadMasterKeyStrictRequiresPrefix(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 3)
	}
	if _, err := LoadMasterKeyStrict(string(raw)); err == nil {
		t.Fatal("raw master key must be rejected")
	}
	got, err := LoadMasterKeyStrict("hex:" + hex.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 32 {
		t.Fatalf("unexpected length %d", len(got))
	}
}

func TestLoadJWTSecretRequiresEntropy(t *testing.T) {
	if _, err := LoadJWTSecret("hex:" + hex.EncodeToString(bytesRepeat(0x11, 32))); err == nil {
		t.Fatal("low entropy jwt secret must be rejected")
	}
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = byte(i * 7)
	}
	if _, err := LoadJWTSecret("hex:" + hex.EncodeToString(secret)); err != nil {
		t.Fatal(err)
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}
