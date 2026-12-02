// Package store defines persistence interfaces and models for users, clients, signing keys,
// sessions, authorization codes, and refresh tokens in the idp schema.
package store

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Domain sentinel errors returned by Store implementations.
var (
	ErrNotFound      = errors.New("not found")
	ErrAdminExists   = errors.New("initial administrator already exists")
	ErrUsernameTaken = errors.New("username already exists")
	ErrCodeUsed      = errors.New("authorization code already used")
	ErrTokenReused   = errors.New("refresh token replay detected")
)

// User represents an account managed by the built-in IdP.
type User struct {
	ID           uuid.UUID
	Username     string
	DisplayName  string
	Email        string
	PasswordHash string
	Groups       []string
	Roles        []string
	IsAdmin      bool
	Disabled     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// PublicJWK holds the public RSA key parameters exposed at /.well-known / jwks.json.
type PublicJWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// SigningKey pairs an active RS256 private key with its published JWK metadata.
type SigningKey struct {
	Kid        string
	PrivateKey *rsa.PrivateKey
	Public     PublicJWK
	Active     bool
	CreatedAt  time.Time
}

// Client describes a configured confidential OIDC client.
type Client struct {
	ClientID               string
	ClientSecretHash       []byte
	RedirectURIs           []string
	PostLogoutRedirectURIs []string
}

// Session represents an authenticated browser SSO session at the IdP.
type Session struct {
	ID        uuid.UUID
	TokenHash []byte
	UserID    uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

// AuthCode represents a short-lived single-use OAuth2/OIDC authorization code.
type AuthCode struct {
	CodeHash            []byte
	ClientID            string
	UserID              uuid.UUID
	RedirectURI         string
	Scope               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	CreatedAt           time.Time
	ExpiresAt           time.Time
	UsedAt              *time.Time
}

// RefreshToken represents an opaque refresh token bound to a token family.
type RefreshToken struct {
	ID        uuid.UUID
	FamilyID  uuid.UUID
	TokenHash []byte
	ClientID  string
	UserID    uuid.UUID
	Scope     string
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

// Store abstracts all persistence operations for the IdP service.
type Store interface {
	Ping(ctx context.Context) error

	EnsureSigningKey(ctx context.Context, now time.Time) (SigningKey, error)
	ListPublicJWKs(ctx context.Context) ([]PublicJWK, error)

	UpsertClient(ctx context.Context, c Client, now time.Time) error
	ClientByID(ctx context.Context, clientID string) (Client, error)

	UserCount(ctx context.Context) (int, error)
	CreateInitialAdmin(ctx context.Context, u User) (User, error)
	CreateUser(ctx context.Context, u User) (User, error)
	UserByUsername(ctx context.Context, username string) (User, error)
	UserByID(ctx context.Context, id uuid.UUID) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string, now time.Time) error
	SetUserDisabled(ctx context.Context, userID uuid.UUID, disabled bool, now time.Time) error

	CreateSession(ctx context.Context, s Session) error
	SessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (Session, User, error)
	RevokeSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) error
	RevokeUserSessions(ctx context.Context, userID uuid.UUID, now time.Time) error

	CreateAuthCode(ctx context.Context, code AuthCode) error
	ConsumeAuthCode(ctx context.Context, codeHash []byte, now time.Time) (AuthCode, error)

	CreateRefreshToken(ctx context.Context, rt RefreshToken) error
	RotateRefreshToken(ctx context.Context, tokenHash, newHash []byte, newID uuid.UUID, newExpiry, now time.Time) (RefreshToken, User, error)
	RevokeRefreshToken(ctx context.Context, tokenHash []byte, now time.Time) error
	RevokeUserRefreshTokens(ctx context.Context, userID uuid.UUID, now time.Time) error
}

// NormalizeUsername canonicalizes usernames for case-insensitive lookup and uniqueness.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// HashToken returns the SHA-256 digest of a raw opaque token or secret.
func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}
