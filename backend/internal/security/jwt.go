package security

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidToken   = errors.New("invalid token")
	ErrWrongTokenType = errors.New("wrong token type")
)

type TokenType string

const (
	AccessToken  TokenType = "access"
	RefreshToken TokenType = "refresh"
)

type TokenClaims struct {
	UserID    int64     `json:"uid"`
	Username  string    `json:"username"`
	Roles     []string  `json:"roles"`
	TokenType TokenType `json:"token_type"`
	SessionID string    `json:"sid"`

	jwt.RegisteredClaims
}

const MFAToken TokenType = "mfa"

type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type JWTManager struct {
	secret          []byte
	issuer          string
	accessDuration  time.Duration
	refreshDuration time.Duration
}

func NewJWTManager(
	secret []byte,
	issuer string,
	accessDuration time.Duration,
	refreshDuration time.Duration,
) (*JWTManager, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT secret must contain at least 32 bytes")
	}

	if issuer == "" {
		return nil, errors.New("JWT issuer cannot be empty")
	}

	if accessDuration <= 0 ||
		refreshDuration <= accessDuration {
		return nil, errors.New("invalid JWT token durations")
	}

	return &JWTManager{
		secret:          append([]byte(nil), secret...),
		issuer:          issuer,
		accessDuration:  accessDuration,
		refreshDuration: refreshDuration,
	}, nil
}

func (m *JWTManager) GeneratePair(
	userID int64,
	username string,
	roles []string,
	sessionID string,
) (*TokenPair, error) {
	if userID <= 0 || username == "" || sessionID == "" {
		return nil, errors.New("invalid token subject")
	}

	now := time.Now().UTC()

	access, accessExpiry, err := m.generate(
		userID,
		username,
		roles,
		AccessToken,
		sessionID,
		m.accessDuration,
		now,
	)
	if err != nil {
		return nil, err
	}

	refresh, _, err := m.generate(
		userID,
		username,
		nil,
		RefreshToken,
		sessionID,
		m.refreshDuration,
		now,
	)
	if err != nil {
		return nil, err
	}

	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		TokenType:    "Bearer",
		ExpiresIn:    int64(m.accessDuration.Seconds()),
		ExpiresAt:    accessExpiry,
	}, nil
}

func (m *JWTManager) generate(
	userID int64,
	username string,
	roles []string,
	tokenType TokenType,
	sessionID string,
	duration time.Duration,
	now time.Time,
) (string, time.Time, error) {
	jtiBytes := make([]byte, 16)

	if _, err := rand.Read(jtiBytes); err != nil {
		return "", time.Time{}, fmt.Errorf("generate token ID: %w", err)
	}

	expires := now.Add(duration)

	claims := TokenClaims{
		UserID:    userID,
		Username:  username,
		Roles:     append([]string(nil), roles...),
		TokenType: tokenType,
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   fmt.Sprintf("%d", userID),
			ID:        hex.EncodeToString(jtiBytes),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign JWT: %w", err)
	}

	return signed, expires, nil
}

func (m *JWTManager) Parse(
	raw string,
	expectedType TokenType,
) (*TokenClaims, error) {
	if raw == "" {
		return nil, ErrInvalidToken
	}

	claims := &TokenClaims{}

	token, err := jwt.ParseWithClaims(
		raw,
		claims,
		func(token *jwt.Token) (any, error) {
			if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, ErrInvalidToken
			}

			return m.secret, nil
		},
		jwt.WithIssuer(m.issuer),
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)

	if err != nil || token == nil || !token.Valid {
		return nil, ErrInvalidToken
	}

	if claims.UserID <= 0 ||
		claims.Subject != fmt.Sprintf("%d", claims.UserID) ||
		claims.ID == "" ||
		claims.SessionID == "" {
		return nil, ErrInvalidToken
	}

	if claims.TokenType != expectedType {
		return nil, ErrWrongTokenType
	}

	return claims, nil
}

func (m *JWTManager) GenerateMFAToken(userID int64, username string) (string, error) {
	now := time.Now().UTC()
	token, _, err := m.generate(userID, username, nil, MFAToken, "mfa", 5*time.Minute, now)
	return token, err
}
