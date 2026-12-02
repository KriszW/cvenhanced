// Package storetest has an in-memory inbox store for handler tests: the same contract as the
// Postgres store (owner scoping, newest first by id, the unread filter), transactions that apply
// only on success, and the audit records they wrote.
package storetest

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/google/uuid"
)

// AuditRecord is an audit entry with the actor the request carried.
type AuditRecord struct {
	audit.Entry
	ActorID string
}

type row struct {
	owner uuid.UUID
	domain.Notification
}

// Memory implements store.Store in memory. Transactions run one at a time.
type Memory struct {
	mu     sync.Mutex
	txMu   sync.Mutex
	rows   []row
	audits []AuditRecord
	clock  func() time.Time
	fail   error
}

var _ store.Store = (*Memory)(nil)

// New returns an empty inbox; clock stamps read_at (time.Now when nil).
func New(clock func() time.Time) *Memory {
	if clock == nil {
		clock = time.Now
	}
	return &Memory{clock: clock}
}

// Add puts a notification into the owner's inbox (what a producer's Notify does) and returns its id.
func (m *Memory) Add(ownerID uuid.UUID, typ, link string, data any) uuid.UUID {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := json.Marshal(data)
	if err != nil || data == nil {
		raw = []byte("{}")
	}
	id := uuid.Must(uuid.NewV7())
	m.rows = append(m.rows, row{owner: ownerID, Notification: domain.Notification{ID: id, Type: typ, Link: link, Data: raw,
		CreatedAt: m.clock().UTC()}})
	return id
}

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

// List implements store.Store.
func (m *Memory) List(_ context.Context, ownerID uuid.UUID, before uuid.UUID, unreadOnly bool, limit int) (domain.Page, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.Page{}, m.fail
	}
	var found []domain.Notification
	for _, r := range m.rows {
		if strings.HasPrefix(r.Type, "alerts.") || r.owner != ownerID || (unreadOnly && r.ReadAt != nil) || (before != uuid.Nil && slices.Compare(r.ID[:], before[:]) >= 0) {
			continue
		}
		found = append(found, r.Notification)
	}
	slices.SortFunc(found, func(a, b domain.Notification) int { return slices.Compare(b.ID[:], a.ID[:]) })
	page := domain.Page{Items: []domain.Notification{}}
	for _, n := range found {
		if len(page.Items) == limit {
			page.Next = page.Items[limit-1].ID
			break
		}
		page.Items = append(page.Items, n)
	}
	return page, nil
}

// UnreadCount implements store.Store.
func (m *Memory) UnreadCount(_ context.Context, ownerID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return 0, m.fail
	}
	var n int64
	for _, r := range m.rows {
		if !strings.HasPrefix(r.Type, "alerts.") && r.owner == ownerID && r.ReadAt == nil {
			n++
		}
	}
	return n, nil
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
	tx := &memTx{rows: slices.Clone(m.rows), now: m.clock().UTC()}
	m.mu.Unlock()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = tx.rows
	m.audits = append(m.audits, tx.audits...)
	return nil
}

type memTx struct {
	rows   []row
	audits []AuditRecord
	now    time.Time
}

func (t *memTx) markRead(i int) {
	now := t.now
	t.rows[i].ReadAt = &now
}

func (t *memTx) MarkRead(_ context.Context, ownerID, id uuid.UUID) (bool, error) {
	for i, r := range t.rows {
		if !strings.HasPrefix(r.Type, "alerts.") && r.ID == id && r.owner == ownerID && r.ReadAt == nil {
			t.markRead(i)
			return true, nil
		}
	}
	return false, nil
}

func (t *memTx) Exists(_ context.Context, ownerID, id uuid.UUID) (bool, error) {
	return slices.ContainsFunc(t.rows, func(r row) bool {
		return !strings.HasPrefix(r.Type, "alerts.") && r.ID == id && r.owner == ownerID
	}), nil
}

func (t *memTx) MarkAllRead(_ context.Context, ownerID uuid.UUID) (int64, error) {
	var n int64
	for i, r := range t.rows {
		if !strings.HasPrefix(r.Type, "alerts.") && r.owner == ownerID && r.ReadAt == nil {
			t.markRead(i)
			n++
		}
	}
	return n, nil
}

func (t *memTx) Audit(ctx context.Context, entry audit.Entry) error {
	rec := AuditRecord{Entry: entry}
	if id := auth.Current(ctx); id != nil {
		rec.ActorID = id.Id
	}
	t.audits = append(t.audits, rec)
	return nil
}
