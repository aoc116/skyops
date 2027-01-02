package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      uint32 = 64 * 1024
	argonIterations  uint32 = 3
	argonParallelism uint8  = 2
	argonSaltLength  uint32 = 16
	argonKeyLength   uint32 = 32
)

var ErrInvalidPasswordHash = errors.New("invalid password hash")

func HashPassword(password string) (string, error) {
	if len(password) < 12 {
		return "", errors.New("password must contain at least 12 bytes")
	}

	if len(password) > 1024 {
		return "", errors.New("password is too long")
	}

	return hashArgonPassword(password)
}

func HashSecondaryPassword(password string) (string, error) {
	if len(password) < 6 || len(password) > 128 {
		return "", errors.New("二级操作密码长度须为 6 至 128 字节")
	}
	return hashArgonPassword(password)
}

func VerifySecondaryPassword(password, encoded string) (bool, error) {
	if len(password) < 6 || len(password) > 128 || encoded == "" {
		return false, nil
	}
	return VerifyPassword(password, encoded)
}

func hashArgonPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)

	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argonIterations,
		argonMemory,
		argonParallelism,
		argonKeyLength,
	)

	encoded := fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)

	return encoded, nil
}

func VerifyPassword(password, encoded string) (bool, error) {
	if len(password) > 1024 {
		return false, nil
	}

	parts := strings.Split(encoded, "$")

	if len(parts) != 6 ||
		parts[1] != "argon2id" ||
		parts[2] != "v=19" {
		return false, ErrInvalidPasswordHash
	}

	var memory uint64
	var iterations uint64
	var parallelism uint64

	for _, parameter := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(parameter, "=", 2)

		if len(pair) != 2 {
			return false, ErrInvalidPasswordHash
		}

		value, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return false, ErrInvalidPasswordHash
		}

		switch pair[0] {
		case "m":
			memory = value
		case "t":
			iterations = value
		case "p":
			parallelism = value
		default:
			return false, ErrInvalidPasswordHash
		}
	}

	if memory < 64*1024 ||
		memory > 1024*1024 ||
		iterations < 3 ||
		iterations > 10 ||
		parallelism < 1 ||
		parallelism > 16 {
		return false, ErrInvalidPasswordHash
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return false, ErrInvalidPasswordHash
	}

	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false, ErrInvalidPasswordHash
	}

	actual := argon2.IDKey(
		[]byte(password),
		salt,
		uint32(iterations),
		uint32(memory),
		uint8(parallelism),
		uint32(len(expected)),
	)

	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}
