// Package storetest is an in-memory store.Store for handler tests: the same rules as the Postgres
// store (owner scoping, one active answer per question key, newest-first keyset paging, search on
// folded words), one mutex for everything, and audit entries kept in a list.
package storetest

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Memory is the in-memory store.
type Memory struct {
	mu      sync.Mutex
	plans   []domain.Plan
	answers map[uuid.UUID]domain.Answer
	audits  []audit.Entry
}

// New returns an empty store.
func New() *Memory {
	return &Memory{answers: map[uuid.UUID]domain.Answer{}}
}

var _ store.Store = (*Memory)(nil)

func clone(a domain.Answer) domain.Answer {
	a.Tags = slices.Clone(a.Tags)
	if a.Tags == nil {
		a.Tags = []string{}
	}
	return a
}

func newestFirst(all []domain.Answer) {
	slices.SortFunc(all, func(a, b domain.Answer) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.ID[:], a.ID[:])
	})
}

// ActiveAnswers implements store.Store.
func (m *Memory) ActiveAnswers(_ context.Context, ownerID uuid.UUID) ([]domain.Answer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []domain.Answer{}
	for _, a := range m.answers {
		if a.OwnerID == ownerID && a.RetiredAt == nil {
			out = append(out, clone(a))
		}
	}
	newestFirst(out)
	if len(out) > store.MaxPlanningAnswers {
		out = out[:store.MaxPlanningAnswers]
	}
	return out, nil
}

// ListAnswers implements store.Store.
func (m *Memory) ListAnswers(_ context.Context, ownerID uuid.UUID, words []string, before *paging.Cursor, limit int) ([]domain.Answer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []domain.Answer
	for _, a := range m.answers {
		if a.OwnerID != ownerID || a.RetiredAt != nil {
			continue
		}
		text := store.SearchText(a)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			all = append(all, clone(a))
		}
	}
	newestFirst(all)
	out := []domain.Answer{}
	for _, a := range all {
		if before != nil {
			if c := a.CreatedAt.Compare(before.Time); c > 0 || (c == 0 && slices.Compare(a.ID[:], before.ID[:]) >= 0) {
				continue
			}
		}
		if len(out) == limit {
			break
		}
		out = append(out, a)
	}
	return out, nil
}

// InTx implements store.Store: the changes apply when fn returns nil, else none of them.
func (m *Memory) InTx(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tx := &memTx{m: m, answers: map[uuid.UUID]domain.Answer{}}
	for id, a := range m.answers {
		tx.answers[id] = clone(a)
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	m.answers = tx.answers
	m.plans = append(m.plans, tx.plans...)
	m.audits = append(m.audits, tx.audits...)
	return nil
}

// Audits returns the audit entries written so far.
func (m *Memory) Audits() []audit.Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.audits)
}

// Plans returns the stored plans.
func (m *Memory) Plans() []domain.Plan {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.plans)
}

// Answer returns a stored answer as it is (retired ones too).
func (m *Memory) Answer(id uuid.UUID) (domain.Answer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.answers[id]
	return clone(a), ok
}

// Put stores an answer as it is (tests set up states with it).
func (m *Memory) Put(a domain.Answer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers[a.ID] = clone(a)
}

type memTx struct {
	m       *Memory
	answers map[uuid.UUID]domain.Answer
	plans   []domain.Plan
	audits  []audit.Entry
}

func (t *memTx) InsertPlan(_ context.Context, p domain.Plan) error {
	t.plans = append(t.plans, p)
	return nil
}

func (t *memTx) MarkAnswersUsed(_ context.Context, ownerID uuid.UUID, ids []uuid.UUID, at time.Time) error {
	for _, id := range ids {
		if a, ok := t.answers[id]; ok && a.OwnerID == ownerID {
			used := at
			a.TimesUsed++
			a.LastUsedAt = &used
			t.answers[id] = a
		}
	}
	return nil
}

func (t *memTx) AnswerForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.Answer, error) {
	a, ok := t.answers[id]
	if !ok || a.OwnerID != ownerID {
		return domain.Answer{}, store.ErrNotFound
	}
	return clone(a), nil
}

func (t *memTx) ActiveAnswerByKeyForUpdate(_ context.Context, ownerID uuid.UUID, key string) (domain.Answer, error) {
	for _, a := range t.answers {
		if a.OwnerID == ownerID && a.RetiredAt == nil && a.QuestionKey == key {
			return clone(a), nil
		}
	}
	return domain.Answer{}, store.ErrNotFound
}

func (t *memTx) duplicate(a domain.Answer) bool {
	if a.RetiredAt != nil {
		return false
	}
	for id, other := range t.answers {
		if id != a.ID && other.OwnerID == a.OwnerID && other.RetiredAt == nil && other.QuestionKey == a.QuestionKey {
			return true
		}
	}
	return false
}

func (t *memTx) InsertAnswer(_ context.Context, a domain.Answer) error {
	if t.duplicate(a) {
		return store.ErrDuplicate
	}
	t.answers[a.ID] = clone(a)
	return nil
}

func (t *memTx) UpdateAnswer(_ context.Context, a domain.Answer) error {
	if t.duplicate(a) {
		return store.ErrDuplicate
	}
	prev := t.answers[a.ID]
	a.TimesUsed, a.LastUsedAt, a.CreatedAt = prev.TimesUsed, prev.LastUsedAt, prev.CreatedAt
	t.answers[a.ID] = clone(a)
	return nil
}

func (t *memTx) Audit(_ context.Context, entry audit.Entry) error {
	t.audits = append(t.audits, entry)
	return nil
}
