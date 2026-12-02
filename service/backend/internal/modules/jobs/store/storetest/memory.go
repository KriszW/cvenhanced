// Package storetest has an in-memory jobs store for handler tests: the same contract as the
// Postgres store (owner scoping, the dedupe key's uniqueness, newest-first paging, one reminder per
// listing, kind and day, the inbox's dedupe keys), transactions that apply only on success, and the
// audit records and inbox notifications they wrote.
package storetest

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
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
	mu            sync.Mutex
	txMu          sync.Mutex
	listings      []domain.Listing
	history       []domain.StatusChange
	audits        []AuditRecord
	settings      map[uuid.UUID]domain.ReminderSettings
	reminders     []domain.Reminder
	notifications []Notification
	fail          error
}

// Notification is an inbox notification a transaction wrote (the shared base's Notify in
// production).
type Notification struct {
	ID uuid.UUID
	notifications.Notification
}

var _ store.Store = (*Memory)(nil)

// New returns an empty store.
func New() *Memory { return &Memory{settings: map[uuid.UUID]domain.ReminderSettings{}} }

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

// Listings returns every stored listing.
func (m *Memory) Listings() []domain.Listing {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.listings)
}

// Listing implements store.Store.
func (m *Memory) Listing(_ context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.Listing{}, m.fail
	}
	return find(m.listings, ownerID, id)
}

func find(listings []domain.Listing, ownerID, id uuid.UUID) (domain.Listing, error) {
	for _, l := range listings {
		if l.ID == id && l.OwnerID == ownerID {
			return l, nil
		}
	}
	return domain.Listing{}, store.ErrNotFound
}

// History implements store.Store.
func (m *Memory) History(_ context.Context, ownerID, listingID uuid.UUID) ([]domain.StatusChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := []domain.StatusChange{}
	for _, c := range m.history {
		if c.ListingID == listingID && c.OwnerID == ownerID {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.StatusChange) int {
		if c := a.RecordedAt.Compare(b.RecordedAt); c != 0 {
			return c
		}
		return slices.Compare(a.ID[:], b.ID[:])
	})
	return out, nil
}

// ListSummaries implements store.Store.
func (m *Memory) ListSummaries(_ context.Context, ownerID uuid.UUID, f store.Filter, before *paging.Cursor, limit int) ([]domain.Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var rows []domain.Listing
	for _, l := range m.listings {
		if l.OwnerID != ownerID || (len(f.Statuses) > 0 && !slices.Contains(f.Statuses, l.Status)) {
			continue
		}
		if !l.Derived().MatchesWords(f.Words) || (before != nil && !older(l, *before)) {
			continue
		}
		rows = append(rows, l)
	}
	slices.SortFunc(rows, func(a, b domain.Listing) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.ID[:], a.ID[:])
	})
	out := []domain.Summary{}
	for _, l := range rows {
		if len(out) == limit {
			break
		}
		out = append(out, m.summary(l))
	}
	return out, nil
}

// summary is the listing's summary with the origin of its newest status change (as the Postgres
// store reads it). The caller holds m.mu.
func (m *Memory) summary(l domain.Listing) domain.Summary {
	s := l.Summary()
	var latest *domain.StatusChange
	for i, c := range m.history {
		if c.ListingID != l.ID {
			continue
		}
		if latest == nil || c.RecordedAt.After(latest.RecordedAt) || (c.RecordedAt.Equal(latest.RecordedAt) && slices.Compare(c.ID[:], latest.ID[:]) > 0) {
			latest = &m.history[i]
		}
	}
	if latest != nil {
		s.StatusOrigin = latest.Origin.OrManual()
	}
	return s
}

func older(l domain.Listing, c paging.Cursor) bool {
	if !l.CreatedAt.Equal(c.Time) {
		return l.CreatedAt.Before(c.Time)
	}
	return slices.Compare(l.ID[:], c.ID[:]) < 0
}

func byKeys(listings []domain.Listing, ownerID uuid.UUID, keys []string, prefer string, exclude uuid.UUID) (domain.Listing, error) {
	var found []domain.Listing
	for _, l := range listings {
		if l.OwnerID == ownerID && l.ID != exclude && l.Derived().Matches(keys) {
			found = append(found, l)
		}
	}
	if len(found) == 0 {
		return domain.Listing{}, store.ErrNotFound
	}
	slices.SortFunc(found, func(a, b domain.Listing) int {
		pa, pb := a.Derived().DedupeKey == prefer, b.Derived().DedupeKey == prefer
		if pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(a.ID[:], b.ID[:])
	})
	return found[0], nil
}

// FindByKeys implements store.Store.
func (m *Memory) FindByKeys(_ context.Context, ownerID uuid.UUID, keys []string, prefer string) (domain.Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return domain.Summary{}, m.fail
	}
	l, err := byKeys(m.listings, ownerID, keys, prefer, uuid.Nil)
	if err != nil {
		return domain.Summary{}, err
	}
	return m.summary(l), nil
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
	tx := &memTx{listings: slices.Clone(m.listings), settings: maps.Clone(m.settings), reminders: slices.Clone(m.reminders),
		notifications: slices.Clone(m.notifications)}
	m.mu.Unlock()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listings = tx.listings
	m.history = append(m.history, tx.history...)
	m.audits = append(m.audits, tx.audits...)
	m.settings = tx.settings
	m.reminders = tx.reminders
	m.notifications = tx.notifications
	return nil
}

type memTx struct {
	listings      []domain.Listing
	history       []domain.StatusChange
	audits        []AuditRecord
	settings      map[uuid.UUID]domain.ReminderSettings
	reminders     []domain.Reminder
	notifications []Notification
}

func (t *memTx) ListingForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	return find(t.listings, ownerID, id)
}

func (t *memTx) FindByKeysForUpdate(_ context.Context, ownerID uuid.UUID, keys []string, prefer string, exclude uuid.UUID) (domain.Listing, error) {
	return byKeys(t.listings, ownerID, keys, prefer, exclude)
}

// taken reports whether another listing of the owner has l's dedupe key.
func (t *memTx) taken(l domain.Listing) bool {
	key := l.Derived().DedupeKey
	return key != "" && slices.ContainsFunc(t.listings, func(other domain.Listing) bool {
		return other.ID != l.ID && other.OwnerID == l.OwnerID && other.Derived().DedupeKey == key
	})
}

func (t *memTx) InsertListing(_ context.Context, l domain.Listing) error {
	if t.taken(l) {
		return store.ErrDuplicate
	}
	t.listings = append(t.listings, clone(l))
	return nil
}

func (t *memTx) UpdateListing(_ context.Context, l domain.Listing) error {
	if t.taken(l) {
		return store.ErrDuplicate
	}
	for i, other := range t.listings {
		if other.ID == l.ID && other.OwnerID == l.OwnerID {
			t.listings[i] = clone(l)
			return nil
		}
	}
	return store.ErrNotFound
}

// clone copies the lists, so a caller changing its listing later does not change the store.
func clone(l domain.Listing) domain.Listing {
	l.Requirements = cloneOrEmpty(l.Requirements)
	l.NiceToHave = cloneOrEmpty(l.NiceToHave)
	l.Responsibilities = cloneOrEmpty(l.Responsibilities)
	l.Benefits = cloneOrEmpty(l.Benefits)
	l.ExtraInfo = cloneOrEmpty(l.ExtraInfo)
	l.EditedFields = cloneOrEmpty(l.EditedFields)
	return l
}

func cloneOrEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return slices.Clone(items)
}

func (t *memTx) InsertStatusChange(_ context.Context, c domain.StatusChange) error {
	c.Origin = c.Origin.OrManual()
	t.history = append(t.history, c)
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
