// Package oidclogintest has test doubles for oidclogin: an in-memory SessionStore and an
// in-process fake OpenID provider. They are for tests only; a service stores sessions in its own
// database.
package oidclogintest

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
)

// MemoryStore is an in-memory oidclogin.SessionStore. Not for production: sessions vanish on
// restart and aren't shared between instances.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]oidclogin.Session
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{sessions: map[string]oidclogin.Session{}} }

func (m *MemoryStore) CreateSession(_ context.Context, s oidclogin.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = clone(s)
	return nil
}

func (m *MemoryStore) SessionByID(_ context.Context, id string) (oidclogin.Session, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return clone(s), ok, nil
}

func (m *MemoryStore) SessionByRefreshHash(_ context.Context, hash []byte) (oidclogin.Session, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if bytes.Equal(s.RefreshTokenHash, hash) {
			return clone(s), true, nil
		}
	}
	return oidclogin.Session{}, false, nil
}

func (m *MemoryStore) UpdateSession(_ context.Context, s oidclogin.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[s.ID]; ok {
		m.sessions[s.ID] = clone(s)
	}
	return nil
}

func (m *MemoryStore) RevokeSession(_ context.Context, id, reason string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok && s.RevokedAt == nil {
		s.RevokedAt, s.RevokeReason = &at, reason
		m.sessions[id] = s
	}
	return nil
}

// All returns every stored session.
func (m *MemoryStore) All() []oidclogin.Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]oidclogin.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, clone(s))
	}
	return out
}

func clone(s oidclogin.Session) oidclogin.Session {
	s.Roles = slices.Clone(s.Roles)
	s.RefreshTokenHash = slices.Clone(s.RefreshTokenHash)
	return s
}
