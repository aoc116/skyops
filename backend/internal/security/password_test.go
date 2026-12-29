package security

import "testing"

func TestHashPassword(t *testing.T) {
	password := "StrongPassword_2026!"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	if hash == password {
		t.Fatal("password must not be stored in plaintext")
	}

	ok, err := VerifyPassword(password, hash)
	if err != nil {
		t.Fatal(err)
	}

	if !ok {
		t.Fatal("password verification failed")
	}
}

func TestVerifyWrongPassword(t *testing.T) {
	hash, err := HashPassword("StrongPassword_2026!")
	if err != nil {
		t.Fatal(err)
	}

	ok, err := VerifyPassword("WrongPassword_2026!", hash)
	if err != nil {
		t.Fatal(err)
	}

	if ok {
		t.Fatal("wrong password must not be accepted")
	}
}

func TestHashPasswordRejectWeakPassword(t *testing.T) {
	_, err := HashPassword("123456")
	if err == nil {
		t.Fatal("weak password must be rejected")
	}
}

func TestVerifyPasswordRejectInvalidHash(t *testing.T) {
	_, err := VerifyPassword("StrongPassword_2026!", "invalid")
	if err == nil {
		t.Fatal("invalid hash must be rejected")
	}
}
