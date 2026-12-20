// Package security holds the small infrastructure adapters: clock, IDs, JWTs and random secrets.
package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
)

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

type UUIDGenerator struct{}

func (UUIDGenerator) NewID() string { return uuid.NewString() }

// JWTIssuer signs and verifies HS256 user tokens.
type JWTIssuer struct {
	secret []byte
	issuer string
}

var _ port.TokenIssuer = (*JWTIssuer)(nil)

func NewJWTIssuer(secret, issuer string) *JWTIssuer {
	return &JWTIssuer{secret: []byte(secret), issuer: issuer}
}

type tokenClaims struct {
	Kind string `json:"knd"`
	jwt.RegisteredClaims
}

func (j *JWTIssuer) Issue(subject string, kind port.TokenKind, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := tokenClaims{
		Kind: string(kind),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: subject, Issuer: j.issuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), ID: uuid.NewString(),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(j.secret)
}

// Parse accepts only HS256 tokens from this issuer that carry an expiry.
func (j *JWTIssuer) Parse(raw string) (port.Claims, error) {
	var claims tokenClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return j.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(j.issuer), jwt.WithExpirationRequired())
	if err != nil {
		return port.Claims{}, err
	}
	kind := port.TokenKind(claims.Kind)
	if !knownKinds[kind] {
		return port.Claims{}, errors.New("unknown token kind")
	}
	return port.Claims{Subject: claims.Subject, Kind: kind, ExpiresAt: claims.ExpiresAt.Time}, nil
}

// knownKinds are the token kinds this issuer signs. Routes still check the kind they admit (RequireUser takes only
// user tokens; the game routes also take guest passes).
var knownKinds = map[port.TokenKind]bool{port.TokenUser: true, port.TokenGuest: true}

// Secrets creates opaque random tokens and seeds, and hashes tokens for storage.
type Secrets struct{}

var _ port.Secrets = Secrets{}

func (Secrets) Bytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("read random bytes: %w", err)
	}
	return b, nil
}

func (s Secrets) Random(nBytes int) (string, error) {
	b, err := s.Bytes(nBytes)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (Secrets) Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
