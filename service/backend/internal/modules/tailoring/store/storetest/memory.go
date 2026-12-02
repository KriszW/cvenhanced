// Package storetest is an in-memory store.Store for handler tests: the same rules as the
// Postgres store (owner scoping, newest-first keyset paging, claims that skip what another run
// holds), one mutex for everything, and audit entries kept in a list.
package storetest

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Memory is the in-memory store.
type Memory struct {
	mu         sync.Mutex
	tailorings map[uuid.UUID]domain.Tailoring
	letters    map[uuid.UUID]domain.CoverLetter
	revisions  []domain.LetterRevision
	preps      map[uuid.UUID]domain.InterviewPrep
	audits     []audit.Entry
}

// New returns an empty store.
func New() *Memory {
	return &Memory{tailorings: map[uuid.UUID]domain.Tailoring{}, letters: map[uuid.UUID]domain.CoverLetter{}, preps: map[uuid.UUID]domain.InterviewPrep{}}
}

var _ store.Store = (*Memory)(nil)

// copyOf deep-copies a value through JSON (the stored rows never share memory with callers).
func copyOf[T any](v T) T {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

// Tailoring implements store.Store.
func (m *Memory) Tailoring(_ context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tailorings[id]
	if !ok || t.OwnerID != ownerID {
		return domain.Tailoring{}, store.ErrNotFound
	}
	return copyOf(t), nil
}

// CoverLetter implements store.Store.
func (m *Memory) CoverLetter(_ context.Context, ownerID, tailoringID uuid.UUID) (domain.CoverLetter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.letters[tailoringID]
	if !ok || c.OwnerID != ownerID {
		return domain.CoverLetter{}, store.ErrNotFound
	}
	return copyOf(c), nil
}

func (m *Memory) newestFirst(match func(domain.Tailoring) bool) []domain.Tailoring {
	var out []domain.Tailoring
	for _, t := range m.tailorings {
		if match(t) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.Tailoring) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.ID[:], a.ID[:])
	})
	return out
}

// LatestReady implements store.Store.
func (m *Memory) LatestReady(_ context.Context, ownerID, listingID uuid.UUID) (domain.Tailoring, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.newestFirst(func(t domain.Tailoring) bool {
		return t.OwnerID == ownerID && t.ListingID == listingID && t.Status == domain.StatusReady
	})
	if len(all) == 0 {
		return domain.Tailoring{}, store.ErrNotFound
	}
	return copyOf(all[0]), nil
}

// ListTailorings implements store.Store.
func (m *Memory) ListTailorings(_ context.Context, ownerID uuid.UUID, listingID *uuid.UUID, before *paging.Cursor, limit int) ([]domain.Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.newestFirst(func(t domain.Tailoring) bool {
		if t.OwnerID != ownerID || (listingID != nil && t.ListingID != *listingID) {
			return false
		}
		if before == nil {
			return true
		}
		if c := t.CreatedAt.Compare(before.Time); c != 0 {
			return c < 0
		}
		return slices.Compare(t.ID[:], before.ID[:]) < 0
	})
	out := []domain.Summary{}
	for _, t := range all {
		if len(out) == limit {
			break
		}
		var letter *domain.CoverLetter
		if c, ok := m.letters[t.ID]; ok {
			letter = &c
		}
		out = append(out, domain.SummaryOf(t, letter))
	}
	return out, nil
}

// ClaimTailorings implements store.Store.
func (m *Memory) ClaimTailorings(_ context.Context, now, leaseUntil time.Time, limit int) ([]domain.Tailoring, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []domain.Tailoring
	for _, t := range m.tailorings {
		if (t.Status == domain.StatusPending && !t.NextAttemptAt.After(now)) ||
			(t.Status == domain.StatusRunning && t.LeaseUntil != nil && t.LeaseUntil.Before(now)) {
			due = append(due, t)
		}
	}
	slices.SortFunc(due, func(a, b domain.Tailoring) int { return a.NextAttemptAt.Compare(b.NextAttemptAt) })
	var out []domain.Tailoring
	for _, t := range due {
		if len(out) == limit {
			break
		}
		lease := leaseUntil
		t.Status, t.Attempts, t.LeaseUntil, t.UpdatedAt = domain.StatusRunning, t.Attempts+1, &lease, now
		m.tailorings[t.ID] = t
		out = append(out, copyOf(t))
	}
	return out, nil
}

// ClaimCoverLetters implements store.Store.
func (m *Memory) ClaimCoverLetters(_ context.Context, now, leaseUntil time.Time, limit int) ([]domain.CoverLetter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.CoverLetter
	for id, c := range m.letters {
		if len(out) == limit {
			break
		}
		if (c.Status == domain.StatusPending && !c.NextAttemptAt.After(now)) ||
			(c.Status == domain.StatusRunning && c.LeaseUntil != nil && c.LeaseUntil.Before(now)) {
			lease := leaseUntil
			c.Status, c.Attempts, c.LeaseUntil, c.UpdatedAt = domain.StatusRunning, c.Attempts+1, &lease, now
			m.letters[id] = c
			out = append(out, copyOf(c))
		}
	}
	return out, nil
}

// InTx implements store.Store: the changes apply when fn returns nil, else none of them.
func (m *Memory) InTx(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tx := &memTx{m: m, tailorings: map[uuid.UUID]domain.Tailoring{}, letters: map[uuid.UUID]domain.CoverLetter{}, preps: map[uuid.UUID]domain.InterviewPrep{}}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	for id, t := range tx.tailorings {
		m.tailorings[id] = t
	}
	for id, c := range tx.letters {
		m.letters[id] = c
	}
	for id, p := range tx.preps {
		m.preps[id] = p
	}
	m.revisions = append(m.revisions, tx.revisions...)
	m.audits = append(m.audits, tx.audits...)
	return nil
}

// Audits returns the audit entries written so far.
func (m *Memory) Audits() []audit.Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.audits)
}

// LetterRevisions returns the kept letter texts.
func (m *Memory) LetterRevisions() []domain.LetterRevision {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.revisions)
}

// Put stores a tailoring as it is (tests set up states with it).
func (m *Memory) Put(t domain.Tailoring) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tailorings[t.ID] = copyOf(t)
}

// PutLetter stores a cover letter as it is.
func (m *Memory) PutLetter(c domain.CoverLetter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.letters[c.TailoringID] = copyOf(c)
}

type memTx struct {
	m          *Memory
	tailorings map[uuid.UUID]domain.Tailoring
	letters    map[uuid.UUID]domain.CoverLetter
	revisions  []domain.LetterRevision
	preps      map[uuid.UUID]domain.InterviewPrep
	audits     []audit.Entry
}

func (t *memTx) tailoring(id uuid.UUID) (domain.Tailoring, bool) {
	if v, ok := t.tailorings[id]; ok {
		return v, true
	}
	v, ok := t.m.tailorings[id]
	return v, ok
}

func (t *memTx) InsertTailoring(_ context.Context, tl domain.Tailoring) error {
	t.tailorings[tl.ID] = copyOf(tl)
	return nil
}

func (t *memTx) TailoringForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error) {
	tl, ok := t.tailoring(id)
	if !ok || (ownerID != uuid.Nil && tl.OwnerID != ownerID) {
		return domain.Tailoring{}, store.ErrNotFound
	}
	return copyOf(tl), nil
}

func (t *memTx) UpdateTailoring(_ context.Context, tl domain.Tailoring) error {
	t.tailorings[tl.ID] = copyOf(tl)
	return nil
}

func (t *memTx) CoverLetterForUpdate(_ context.Context, tailoringID uuid.UUID) (domain.CoverLetter, error) {
	if c, ok := t.letters[tailoringID]; ok {
		return copyOf(c), nil
	}
	c, ok := t.m.letters[tailoringID]
	if !ok {
		return domain.CoverLetter{}, store.ErrNotFound
	}
	return copyOf(c), nil
}

func (t *memTx) SaveCoverLetter(_ context.Context, c domain.CoverLetter) error {
	t.letters[c.TailoringID] = copyOf(c)
	return nil
}

func (t *memTx) InsertLetterRevision(_ context.Context, r domain.LetterRevision) error {
	t.revisions = append(t.revisions, copyOf(r))
	return nil
}

func (t *memTx) Audit(_ context.Context, entry audit.Entry) error {
	t.audits = append(t.audits, entry)
	return nil
}
