// Package storetest has an in-memory identity store for handler tests: the same contract as the
// Postgres store, transactions that apply only on success, and the audit records they wrote.
package storetest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// AuditRecord is an audit entry with the actor the request carried.
type AuditRecord struct {
	audit.Entry
	ActorID string
}

// Memory implements store.Store in memory. Transactions run one at a time.
type Memory struct {
	mu      sync.Mutex
	txMu    sync.Mutex
	owner   *domain.Owner
	tokens  []domain.Token
	audits  []AuditRecord
	touches int
	fail    error
}

var _ store.Store = (*Memory)(nil)

// New returns an empty store.
func New() *Memory { return &Memory{} }

// FailWith makes every later call return err (a database that is down); nil heals it.
func (m *Memory) FailWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

// Audits returns the committed audit records.
func (m *Memory) Audits() []AuditRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.audits)
}

// Tokens returns every stored token.
func (m *Memory) Tokens() []domain.Token {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.tokens)
}

// Touches counts the writes of last_used_at.
func (m *Memory) Touches() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.touches
}

// Owner implements store.Store.
func (m *Memory) Owner(context.Context) (domain.Owner, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.Owner{}, m.fail
	}
	if m.owner == nil {
		return domain.Owner{}, store.ErrNotFound
	}
	return *m.owner, nil
}

// TokenByHash implements store.Store.
func (m *Memory) TokenByHash(_ context.Context, hash string) (domain.Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.Token{}, m.fail
	}
	for _, t := range m.tokens {
		if t.Hash == hash {
			return t, nil
		}
	}
	return domain.Token{}, store.ErrNotFound
}

// TouchToken implements store.Store.
func (m *Memory) TouchToken(_ context.Context, id uuid.UUID, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	for i, t := range m.tokens {
		if t.ID == id && t.NeedsTouch(at) {
			m.tokens[i].LastUsedAt = &at
			m.touches++
		}
	}
	return nil
}

// ListTokens implements store.Store.
func (m *Memory) ListTokens(_ context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var out []domain.Token
	for _, t := range m.tokens {
		if t.OwnerID == ownerID && (before == nil || older(t, *before)) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.Token) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.ID[:], a.ID[:])
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func older(t domain.Token, c paging.Cursor) bool {
	if !t.CreatedAt.Equal(c.Time) {
		return t.CreatedAt.Before(c.Time)
	}
	return slices.Compare(t.ID[:], c.ID[:]) < 0
}

// InTx implements store.Store: fn works on a copy that replaces the state only when it succeeds.
func (m *Memory) InTx(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()
	m.mu.Lock()
	if m.fail != nil {
		m.mu.Unlock()
		return m.fail
	}
	tx := &memTx{tokens: slices.Clone(m.tokens)}
	if m.owner != nil {
		o := *m.owner
		tx.owner = &o
	}
	m.mu.Unlock()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.owner, m.tokens = tx.owner, tx.tokens
	m.audits = append(m.audits, tx.audits...)
	return nil
}

type memTx struct {
	owner  *domain.Owner
	tokens []domain.Token
	audits []AuditRecord
}

func (t *memTx) InsertOwnerIfMissing(_ context.Context, o domain.Owner) (bool, error) {
	if t.owner != nil {
		return false, nil
	}
	t.owner = &o
	return true, nil
}

func (t *memTx) OwnerForUpdate(context.Context) (domain.Owner, error) {
	if t.owner == nil {
		return domain.Owner{}, store.ErrNotFound
	}
	return *t.owner, nil
}

func (t *memTx) UpdateOwner(_ context.Context, o domain.Owner) error {
	if t.owner == nil || t.owner.ID != o.ID {
		return store.ErrNotFound
	}
	t.owner.DisplayName, t.owner.Locale, t.owner.LocaleSaved, t.owner.UpdatedAt = o.DisplayName, o.Locale, o.LocaleSaved, o.UpdatedAt
	return nil
}

func (t *memTx) InsertToken(_ context.Context, tok domain.Token) error {
	t.tokens = append(t.tokens, tok)
	return nil
}

func (t *memTx) TokenForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.Token, error) {
	for _, tok := range t.tokens {
		if tok.ID == id && tok.OwnerID == ownerID {
			return tok, nil
		}
	}
	return domain.Token{}, store.ErrNotFound
}

func (t *memTx) RevokeToken(_ context.Context, id uuid.UUID, at time.Time) error {
	for i, tok := range t.tokens {
		if tok.ID == id && tok.RevokedAt == nil {
			t.tokens[i].RevokedAt = &at
		}
	}
	return nil
}

func (t *memTx) Audit(ctx context.Context, entry audit.Entry) error {
	rec := AuditRecord{Entry: entry}
	if id := auth.Current(ctx); id != nil {
		rec.ActorID = id.Id
	}
	t.audits = append(t.audits, rec)
	return nil
}
