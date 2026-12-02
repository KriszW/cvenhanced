package oidclogin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// Session is one signed-in browser. The service stores it (SessionStore); the session row is
// the source of truth for the per-request check, so revoking it or changing its roles applies to
// the next request.
type Session struct {
	ID string
	// Subject is the provider's stable user id ("sub"); it is the app's user id.
	Subject     string
	Username    string
	DisplayName string
	// Roles are app roles, mapped from the provider's groups at login and at every refresh.
	Roles []string
	// RefreshTokenHash is the SHA-256 of the browser's refresh cookie. The cookie value itself is
	// never stored.
	RefreshTokenHash []byte
	// ProviderRefreshToken lets the server re-check the user at the provider. It is a credential:
	// never log it or return it. It is useless without the client secret (confidential client).
	ProviderRefreshToken string
	CreatedAt            time.Time
	LastRefreshedAt      time.Time
	IdleExpiresAt        time.Time
	AbsoluteExpiresAt    time.Time
	// RevokedAt is set once the session ended (logout, lost membership, provider refused).
	RevokedAt    *time.Time
	RevokeReason string
}

// Revoke reasons.
const (
	RevokedLogout           = "logout"
	RevokedNotMember        = "not_member"
	RevokedProviderRejected = "provider_rejected"
)

// Active reports whether the session can be used at now.
func (s Session) Active(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.IdleExpiresAt) && now.Before(s.AbsoluteExpiresAt)
}

// SessionStore is the service's session storage (typically a Postgres table owned by the
// service's account feature). Lookups of unknown ids or hashes return found = false, not an error.
// oidclogintest.MemoryStore implements it for tests.
type SessionStore interface {
	CreateSession(ctx context.Context, s Session) error
	SessionByID(ctx context.Context, id string) (s Session, found bool, err error)
	SessionByRefreshHash(ctx context.Context, hash []byte) (s Session, found bool, err error)
	// UpdateSession stores the result of a refresh: names, roles, provider refresh token,
	// LastRefreshedAt and IdleExpiresAt.
	UpdateSession(ctx context.Context, s Session) error
	RevokeSession(ctx context.Context, id, reason string, at time.Time) error
}

// sessionChecker implements auth.SessionChecker on top of the store.
type sessionChecker struct {
	store SessionStore
	now   func() time.Time
}

func (c sessionChecker) ActiveRoles(ctx context.Context, sessionID, userID string) ([]string, bool, error) {
	s, found, err := c.store.SessionByID(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	if !found || s.Subject != userID || !s.Active(c.now()) {
		return nil, false, nil
	}
	return s.Roles, true, nil
}

const refreshTokenBytes = 32

func newRefreshToken() (token string, hash []byte, err error) {
	buf := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(buf)
	return token, hashRefreshToken(token), nil
}

// HashRefreshToken is the hash stored for a refresh cookie value (exported for stores and tests).
func HashRefreshToken(token string) []byte { return hashRefreshToken(token) }

func hashRefreshToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func randomString(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
