package security

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	ErrWeakSecret = errors.New("secret must use hex: or base64: encoding of high-entropy bytes")
)

func LoadJWTSecret(value string) ([]byte, error) {
	decoded, err := decodePrefixedSecret(value, 32)
	if err != nil {
		return nil, fmt.Errorf("JWT_SECRET: %w", err)
	}
	return decoded, nil
}

func LoadMasterKeyStrict(value string) ([]byte, error) {
	decoded, err := decodePrefixedSecret(value, AESKeySize)
	if err != nil {
		return nil, fmt.Errorf("MASTER_KEY: %w", err)
	}
	if len(decoded) != AESKeySize {
		return nil, ErrInvalidMasterKey
	}
	return decoded, nil
}

func decodePrefixedSecret(value string, minBytes int) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, ErrWeakSecret
	}

	var (
		decoded []byte
		err     error
	)
	switch {
	case strings.HasPrefix(value, "hex:"):
		decoded, err = hex.DecodeString(strings.TrimPrefix(value, "hex:"))
	case strings.HasPrefix(value, "base64:"):
		decoded, err = base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "base64:"))
	default:
		return nil, fmt.Errorf("%w; generate with: openssl rand -hex 32  then prefix hex:", ErrWeakSecret)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: decode failed", ErrWeakSecret)
	}
	if len(decoded) < minBytes {
		return nil, fmt.Errorf("%w: need at least %d decoded bytes", ErrWeakSecret, minBytes)
	}
	if isLowEntropy(decoded) {
		return nil, fmt.Errorf("%w: decoded secret has insufficient entropy", ErrWeakSecret)
	}
	return decoded, nil
}

func isLowEntropy(value []byte) bool {
	if len(value) == 0 {
		return true
	}
	unique := map[byte]struct{}{}
	printable := 0
	for _, b := range value {
		unique[b] = struct{}{}
		if b >= 32 && b < 127 {
			printable++
		}
	}
	if len(unique) < 8 {
		return true
	}
	if printable == len(value) {
		letters := 0
		for _, r := range string(value) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				letters++
			}
		}
		if letters == len(value) && len(unique) < 12 {
			return true
		}
	}
	return false
}
