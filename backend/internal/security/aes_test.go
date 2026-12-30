package security

import (
	"bytes"
	"testing"
)

func testEncryptionContext() EncryptionContext {
	return EncryptionContext{
		CredentialID: 1001,
		AssetID:      2001,
		CredentialType: "ssh_password",
		KeyVersion:   1,
	}
}

func TestAESGCMEncryptDecrypt(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, AESKeySize)

	aesGCM, err := NewAESGCM(key)
	if err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("example-secret-password")

	ciphertext, nonce, err := aesGCM.Encrypt(
		plaintext,
		testEncryptionContext(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(nonce) != GCMNonceSize {
		t.Fatalf("unexpected nonce length: %d", len(nonce))
	}

	if bytes.Equal(ciphertext, plaintext) {
		t.Fatal("ciphertext must differ from plaintext")
	}

	decrypted, err := aesGCM.Decrypt(
		ciphertext,
		nonce,
		testEncryptionContext(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted, plaintext) {
		t.Fatal("decrypted plaintext does not match")
	}
}

func TestAESGCMRejectAADTampering(t *testing.T) {
	key := bytes.Repeat([]byte{0x22}, AESKeySize)

	aesGCM, err := NewAESGCM(key)
	if err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("secret-value")

	context := testEncryptionContext()

	ciphertext, nonce, err := aesGCM.Encrypt(plaintext, context)
	if err != nil {
		t.Fatal(err)
	}

	context.AssetID++

	_, err = aesGCM.Decrypt(ciphertext, nonce, context)
	if err == nil {
		t.Fatal("expected authentication failure after AAD tampering")
	}
}

func TestAESGCMRejectCiphertextTampering(t *testing.T) {
	key := bytes.Repeat([]byte{0x33}, AESKeySize)

	aesGCM, err := NewAESGCM(key)
	if err != nil {
		t.Fatal(err)
	}

	ciphertext, nonce, err := aesGCM.Encrypt(
		[]byte("secret-value"),
		testEncryptionContext(),
	)
	if err != nil {
		t.Fatal(err)
	}

	ciphertext[0] ^= 0x01

	_, err = aesGCM.Decrypt(
		ciphertext,
		nonce,
		testEncryptionContext(),
	)
	if err == nil {
		t.Fatal("expected authentication failure after ciphertext tampering")
	}
}

func TestLoadMasterKey(t *testing.T) {
	raw := bytes.Repeat([]byte{0x44}, AESKeySize)

	key, err := LoadMasterKey(string(raw))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(key, raw) {
		t.Fatal("raw key mismatch")
	}
}
