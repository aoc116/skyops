package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	AESKeySize   = 32
	GCMNonceSize = 12
)

var (
	ErrInvalidMasterKey  = errors.New("invalid master key")
	ErrInvalidCiphertext = errors.New("invalid ciphertext")
	ErrAuthentication    = errors.New("ciphertext authentication failed")
)

type EncryptionContext struct {
	CredentialID   int64
	AssetID        int64
	CredentialType string
	KeyVersion     int16
}

type AESGCM struct {
	key []byte
}

func NewAESGCM(masterKey []byte) (*AESGCM, error) {
	if len(masterKey) != AESKeySize {
		return nil, ErrInvalidMasterKey
	}

	key := make([]byte, AESKeySize)
	copy(key, masterKey)

	return &AESGCM{
		key: key,
	}, nil
}

func LoadMasterKey(value string) ([]byte, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return nil, ErrInvalidMasterKey
	}

	var key []byte
	var err error

	switch {
	case strings.HasPrefix(value, "hex:"):
		key, err = hex.DecodeString(strings.TrimPrefix(value, "hex:"))

	case strings.HasPrefix(value, "base64:"):
		key, err = base64.StdEncoding.DecodeString(
			strings.TrimPrefix(value, "base64:"),
		)

	default:
		return nil, fmt.Errorf("%w: MASTER_KEY must use hex: or base64: prefix", ErrInvalidMasterKey)
	}

	if err != nil {
		return nil, fmt.Errorf("%w: decode failed", ErrInvalidMasterKey)
	}

	if len(key) != AESKeySize {
		return nil, ErrInvalidMasterKey
	}

	return key, nil
}

func (a *AESGCM) EncryptBlob(plaintext []byte, aad string) ([]byte, []byte, error) {
	if a == nil {
		return nil, nil, ErrInvalidMasterKey
	}
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return nil, nil, fmt.Errorf("create AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, GCMNonceSize)
	if err != nil {
		return nil, nil, fmt.Errorf("create GCM: %w", err)
	}
	nonce := make([]byte, GCMNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}
	return gcm.Seal(nil, nonce, plaintext, []byte(aad)), nonce, nil
}

func (a *AESGCM) DecryptBlob(ciphertext, nonce []byte, aad string) ([]byte, error) {
	if a == nil {
		return nil, ErrInvalidMasterKey
	}
	if len(nonce) != GCMNonceSize || len(ciphertext) < 16 {
		return nil, ErrInvalidCiphertext
	}
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, GCMNonceSize)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return nil, ErrAuthentication
	}
	return plaintext, nil
}

func (a *AESGCM) Encrypt(
	plaintext []byte,
	context EncryptionContext,
) ([]byte, []byte, error) {
	if a == nil {
		return nil, nil, ErrInvalidMasterKey
	}

	if err := validateEncryptionContext(context); err != nil {
		return nil, nil, err
	}

	block, err := aes.NewCipher(a.key)
	if err != nil {
		return nil, nil, fmt.Errorf("create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, GCMNonceSize)
	if err != nil {
		return nil, nil, fmt.Errorf("create GCM: %w", err)
	}

	nonce := make([]byte, GCMNonceSize)

	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate nonce: %w", err)
	}

	aad, err := buildAAD(context)
	if err != nil {
		return nil, nil, err
	}

	ciphertext := gcm.Seal(nil, nonce, plaintext, aad)

	return ciphertext, nonce, nil
}

func (a *AESGCM) Decrypt(
	ciphertext []byte,
	nonce []byte,
	context EncryptionContext,
) ([]byte, error) {
	if a == nil {
		return nil, ErrInvalidMasterKey
	}

	if len(nonce) != GCMNonceSize {
		return nil, ErrInvalidCiphertext
	}

	if len(ciphertext) < 16 {
		return nil, ErrInvalidCiphertext
	}

	if err := validateEncryptionContext(context); err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(a.key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, GCMNonceSize)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	aad, err := buildAAD(context)
	if err != nil {
		return nil, err
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrAuthentication
	}

	return plaintext, nil
}

func validateEncryptionContext(context EncryptionContext) error {
	if context.CredentialID <= 0 {
		return errors.New("invalid credential ID")
	}

	if context.AssetID < 0 {
		return errors.New("invalid asset ID")
	}

	if strings.TrimSpace(context.CredentialType) == "" {
		return errors.New("credential type is required")
	}

	if context.KeyVersion <= 0 {
		return errors.New("invalid encryption key version")
	}

	return nil
}

func buildAAD(context EncryptionContext) ([]byte, error) {
	return []byte(fmt.Sprintf(
		"xiagaoxiagmu:credential:v1:%d:%d:%s:%d",
		context.CredentialID,
		context.AssetID,
		context.CredentialType,
		context.KeyVersion,
	)), nil
}
