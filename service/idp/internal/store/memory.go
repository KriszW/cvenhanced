package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MemoryStore implements Store cleanly in memory for fast unit tests.
type MemoryStore struct {
	mu           sync.Mutex
	keys         []SigningKey
	clients      map[string]Client
	users        map[uuid.UUID]User
	usersByNorm  map[string]uuid.UUID
	sessions     map[string]Session
	authCodes    map[string]AuthCode
	refreshByHex map[string]RefreshToken
}

// NewMemoryStore initializes an empty thread-safe MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		clients:      map[string]Client{},
		users:        map[uuid.UUID]User{},
		usersByNorm:  map[string]uuid.UUID{},
		sessions:     map[string]Session{},
		authCodes:    map[string]AuthCode{},
		refreshByHex: map[string]RefreshToken{},
	}
}

// Ping satisfies Store health checks for MemoryStore.
func (m *MemoryStore) Ping(context.Context) error { return nil }

// EnsureSigningKey returns the active signing key or creates one on first call.
func (m *MemoryStore) EnsureSigningKey(_ context.Context, now time.Time) (SigningKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range m.keys {
		if k.Active {
			return k, nil
		}
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return SigningKey{}, err
	}
	var kidBuf [8]byte
	if _, err := rand.Read(kidBuf[:]); err != nil {
		return SigningKey{}, err
	}
	kid := "idp-" + hex.EncodeToString(kidBuf[:])
	k := SigningKey{
		Kid:        kid,
		PrivateKey: priv,
		Public: PublicJWK{
			Kty: "RSA", Use: "sig", Alg: "RS256", Kid: kid,
			N: base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
			E: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
		},
		Active:    true,
		CreatedAt: now,
	}
	m.keys = append([]SigningKey{k}, m.keys...)
	return k, nil
}

// ListPublicJWKs returns active public RSA keys.
func (m *MemoryStore) ListPublicJWKs(context.Context) ([]PublicJWK, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PublicJWK, 0, len(m.keys))
	for _, k := range m.keys {
		if k.Active {
			out = append(out, k.Public)
		}
	}
	return out, nil
}

// UpsertClient stores or updates an OIDC client definition.
func (m *MemoryStore) UpsertClient(_ context.Context, c Client, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c.ClientSecretHash = slices.Clone(c.ClientSecretHash)
	c.RedirectURIs = slices.Clone(c.RedirectURIs)
	c.PostLogoutRedirectURIs = slices.Clone(c.PostLogoutRedirectURIs)
	m.clients[c.ClientID] = c
	return nil
}

// ClientByID retrieves a registered client by ID.
func (m *MemoryStore) ClientByID(_ context.Context, clientID string) (Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.clients[clientID]
	if !ok {
		return Client{}, ErrNotFound
	}
	return c, nil
}

// UserCount returns the total number of registered users.
func (m *MemoryStore) UserCount(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.users), nil
}

// CreateInitialAdmin creates the first administrator user if none exist yet.
func (m *MemoryStore) CreateInitialAdmin(_ context.Context, u User) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.users) > 0 {
		return User{}, ErrAdminExists
	}
	norm := NormalizeUsername(u.Username)
	u.Groups = slices.Clone(u.Groups)
	u.Roles = slices.Clone(u.Roles)
	m.users[u.ID] = u
	m.usersByNorm[norm] = u.ID
	return u, nil
}

// CreateUser creates a new user when username_norm is unused.
func (m *MemoryStore) CreateUser(_ context.Context, u User) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	norm := NormalizeUsername(u.Username)
	if _, exists := m.usersByNorm[norm]; exists {
		return User{}, ErrUsernameTaken
	}
	u.Groups = slices.Clone(u.Groups)
	u.Roles = slices.Clone(u.Roles)
	m.users[u.ID] = u
	m.usersByNorm[norm] = u.ID
	return u, nil
}

// UserByUsername finds a user case-insensitively by username.
func (m *MemoryStore) UserByUsername(_ context.Context, username string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByNorm[NormalizeUsername(username)]
	if !ok {
		return User{}, ErrNotFound
	}
	return m.users[id], nil
}

// UserByID looks up a user by UUID.
func (m *MemoryStore) UserByID(_ context.Context, id uuid.UUID) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

// ListUsers returns all users sorted by creation time.
func (m *MemoryStore) ListUsers(context.Context) ([]User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b User) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// UpdatePassword stores a new password hash for userID.
func (m *MemoryStore) UpdatePassword(_ context.Context, userID uuid.UUID, passwordHash string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return ErrNotFound
	}
	u.PasswordHash = passwordHash
	u.UpdatedAt = now
	m.users[userID] = u
	return nil
}

// SetUserDisabled enables or disables user login.
func (m *MemoryStore) SetUserDisabled(_ context.Context, userID uuid.UUID, disabled bool, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return ErrNotFound
	}
	u.Disabled = disabled
	u.UpdatedAt = now
	m.users[userID] = u
	return nil
}

// CreateSession persists a browser SSO session.
func (m *MemoryStore) CreateSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.TokenHash = slices.Clone(s.TokenHash)
	m.sessions[hex.EncodeToString(s.TokenHash)] = s
	return nil
}

// SessionByTokenHash returns an active session and its active user.
func (m *MemoryStore) SessionByTokenHash(_ context.Context, tokenHash []byte, now time.Time) (Session, User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[hex.EncodeToString(tokenHash)]
	if !ok || s.RevokedAt != nil || !s.ExpiresAt.After(now) {
		return Session{}, User{}, ErrNotFound
	}
	u, ok := m.users[s.UserID]
	if !ok || u.Disabled {
		return Session{}, User{}, ErrNotFound
	}
	return s, u, nil
}

// RevokeSessionByTokenHash revokes a single browser SSO session.
func (m *MemoryStore) RevokeSessionByTokenHash(_ context.Context, tokenHash []byte, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hex.EncodeToString(tokenHash)
	if s, ok := m.sessions[key]; ok && s.RevokedAt == nil {
		s.RevokedAt = &now
		m.sessions[key] = s
	}
	return nil
}

// RevokeUserSessions revokes all active browser sessions belonging to userID.
func (m *MemoryStore) RevokeUserSessions(_ context.Context, userID uuid.UUID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, s := range m.sessions {
		if s.UserID == userID && s.RevokedAt == nil {
			s.RevokedAt = &now
			m.sessions[k] = s
		}
	}
	return nil
}

// CreateAuthCode stores a hashed authorization code grant.
func (m *MemoryStore) CreateAuthCode(_ context.Context, code AuthCode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	code.CodeHash = slices.Clone(code.CodeHash)
	m.authCodes[hex.EncodeToString(code.CodeHash)] = code
	return nil
}

// ConsumeAuthCode consumes a single-use authorization code and revokes refresh tokens on replay.
func (m *MemoryStore) ConsumeAuthCode(_ context.Context, codeHash []byte, now time.Time) (AuthCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hex.EncodeToString(codeHash)
	ac, ok := m.authCodes[key]
	if !ok {
		return AuthCode{}, ErrNotFound
	}
	if ac.UsedAt != nil {
		for rk, rt := range m.refreshByHex {
			if rt.UserID == ac.UserID && rt.ClientID == ac.ClientID && rt.RevokedAt == nil {
				rt.RevokedAt = &now
				m.refreshByHex[rk] = rt
			}
		}
		return AuthCode{}, ErrCodeUsed
	}
	if !ac.ExpiresAt.After(now) {
		return AuthCode{}, ErrNotFound
	}
	ac.UsedAt = &now
	m.authCodes[key] = ac
	return ac, nil
}

// CreateRefreshToken inserts a refresh token record.
func (m *MemoryStore) CreateRefreshToken(_ context.Context, rt RefreshToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt.TokenHash = slices.Clone(rt.TokenHash)
	m.refreshByHex[hex.EncodeToString(rt.TokenHash)] = rt
	return nil
}

// RotateRefreshToken atomically rotates an active refresh token and revokes the family on reuse.
func (m *MemoryStore) RotateRefreshToken(_ context.Context, tokenHash, newHash []byte, newID uuid.UUID, newExpiry, now time.Time) (RefreshToken, User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hex.EncodeToString(tokenHash)
	rt, ok := m.refreshByHex[key]
	if !ok {
		return RefreshToken{}, User{}, ErrNotFound
	}
	if rt.RevokedAt != nil {
		for fk, ft := range m.refreshByHex {
			if ft.FamilyID == rt.FamilyID && ft.RevokedAt == nil {
				ft.RevokedAt = &now
				m.refreshByHex[fk] = ft
			}
		}
		return RefreshToken{}, User{}, ErrTokenReused
	}
	if !rt.ExpiresAt.After(now) || bytes.Equal(tokenHash, newHash) {
		return RefreshToken{}, User{}, ErrNotFound
	}
	u, ok := m.users[rt.UserID]
	if !ok || u.Disabled {
		return RefreshToken{}, User{}, ErrNotFound
	}
	rt.RevokedAt = &now
	m.refreshByHex[key] = rt
	next := RefreshToken{
		ID: newID, FamilyID: rt.FamilyID, TokenHash: slices.Clone(newHash),
		ClientID: rt.ClientID, UserID: rt.UserID, Scope: rt.Scope,
		CreatedAt: now, ExpiresAt: newExpiry,
	}
	m.refreshByHex[hex.EncodeToString(next.TokenHash)] = next
	return next, u, nil
}

// RevokeRefreshToken revokes one refresh token by SHA-256 hash.
func (m *MemoryStore) RevokeRefreshToken(_ context.Context, tokenHash []byte, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hex.EncodeToString(tokenHash)
	if rt, ok := m.refreshByHex[key]; ok && rt.RevokedAt == nil {
		rt.RevokedAt = &now
		m.refreshByHex[key] = rt
	}
	return nil
}

// RevokeUserRefreshTokens revokes all active refresh tokens for userID.
func (m *MemoryStore) RevokeUserRefreshTokens(_ context.Context, userID uuid.UUID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, rt := range m.refreshByHex {
		if rt.UserID == userID && rt.RevokedAt == nil {
			rt.RevokedAt = &now
			m.refreshByHex[k] = rt
		}
	}
	return nil
}
