// Package storetest has an in-memory candidate store for handler tests: the same contract as the
// Postgres store, transactions that apply only on success, and the audit records they wrote.
package storetest

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

type state struct {
	cvs       map[uuid.UUID]domain.MainCV
	revisions []domain.Revision
	photos    []domain.Photo
	profiles  map[uuid.UUID]domain.Profile
	imports   []domain.Import
	runs      []domain.SuggestionRun
	audits    []audit.Entry
}

func (s state) clone() state {
	var c state
	c.cvs = map[uuid.UUID]domain.MainCV{}
	for k, v := range s.cvs {
		var cv domain.MainCV
		deepCopy(v, &cv)
		c.cvs[k] = cv
	}
	c.profiles = map[uuid.UUID]domain.Profile{}
	for k, v := range s.profiles {
		var p domain.Profile
		deepCopy(v, &p)
		c.profiles[k] = p
	}
	c.revisions = nil
	for _, r := range s.revisions {
		var rc domain.Revision
		deepCopy(r, &rc)
		c.revisions = append(c.revisions, rc)
	}
	c.photos = slices.Clone(s.photos)
	c.imports = nil
	for _, imp := range s.imports {
		var ic domain.Import
		deepCopy(imp, &ic)
		c.imports = append(c.imports, ic)
	}
	c.runs = nil
	for _, run := range s.runs {
		var rc domain.SuggestionRun
		deepCopy(run, &rc)
		c.runs = append(c.runs, rc)
	}
	c.audits = slices.Clone(s.audits)
	return c
}

func deepCopy(from, to any) {
	data, err := json.Marshal(from)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, to); err != nil {
		panic(err)
	}
}

// Memory implements store.Store in memory. Transactions run one at a time.
type Memory struct {
	mu   sync.Mutex
	txMu sync.Mutex
	s    state
	fail error
}

var _ store.Store = (*Memory)(nil)

// New returns an empty store.
func New() *Memory {
	return &Memory{s: state{cvs: map[uuid.UUID]domain.MainCV{}, profiles: map[uuid.UUID]domain.Profile{}}}
}

// FailWith makes every later call return err (a database that is down); nil heals it.
func (m *Memory) FailWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

// Audits returns the committed audit records.
func (m *Memory) Audits() []audit.Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.s.audits)
}

// Revisions returns every stored revision.
func (m *Memory) Revisions() []domain.Revision {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.clone().revisions
}

// Photos returns every stored photo record.
func (m *Memory) Photos() []domain.Photo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.s.photos)
}

func (m *Memory) read() (state, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return state{}, m.fail
	}
	return m.s.clone(), nil
}

// MainCV implements store.Store.
func (m *Memory) MainCV(_ context.Context, ownerID uuid.UUID) (domain.MainCV, error) {
	s, err := m.read()
	if err != nil {
		return domain.MainCV{}, err
	}
	cv, ok := s.cvs[ownerID]
	if !ok {
		return domain.MainCV{}, store.ErrNotFound
	}
	return cv, nil
}

// Photo implements store.Store.
func (m *Memory) Photo(_ context.Context, ownerID, photoID uuid.UUID) (domain.Photo, error) {
	s, err := m.read()
	if err != nil {
		return domain.Photo{}, err
	}
	return findPhoto(s, ownerID, photoID)
}

func findPhoto(s state, ownerID, photoID uuid.UUID) (domain.Photo, error) {
	for _, p := range s.photos {
		if p.ID == photoID && p.OwnerID == ownerID {
			return p, nil
		}
	}
	return domain.Photo{}, store.ErrNotFound
}

// ListRevisions implements store.Store.
func (m *Memory) ListRevisions(_ context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.RevisionSummary, error) {
	s, err := m.read()
	if err != nil {
		return nil, err
	}
	var rows []domain.Revision
	for _, r := range s.revisions {
		if r.OwnerID == ownerID {
			rows = append(rows, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].ReplacedAt.Equal(rows[j].ReplacedAt) {
			return rows[i].ReplacedAt.After(rows[j].ReplacedAt)
		}
		return rows[i].ID.String() > rows[j].ID.String()
	})
	var out []domain.RevisionSummary
	for _, r := range rows {
		if before != nil && !r.ReplacedAt.Before(before.Time) && (!r.ReplacedAt.Equal(before.Time) || r.ID.String() >= before.ID.String()) {
			continue
		}
		out = append(out, domain.RevisionSummary{ID: r.ID, Revision: r.Revision, Name: r.Document.Basics.Name,
			Headline: r.Document.Basics.Headline, TemplateID: r.Document.Layout.TemplateID, SavedAt: r.SavedAt, ReplacedAt: r.ReplacedAt})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// Profile implements store.Store.
func (m *Memory) Profile(_ context.Context, ownerID uuid.UUID) (domain.Profile, error) {
	s, err := m.read()
	if err != nil {
		return domain.Profile{}, err
	}
	p, ok := s.profiles[ownerID]
	if !ok {
		return domain.Profile{}, store.ErrNotFound
	}
	return p, nil
}

// InTx implements store.Store: fn works on a copy that replaces the state only when it succeeds.
func (m *Memory) InTx(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()
	s, err := m.read()
	if err != nil {
		return err
	}
	tx := &memTx{s: s}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.s = tx.s
	return nil
}

type memTx struct{ s state }

func (t *memTx) MainCVForUpdate(_ context.Context, ownerID uuid.UUID) (domain.MainCV, error) {
	cv, ok := t.s.cvs[ownerID]
	if !ok {
		return domain.MainCV{}, store.ErrNotFound
	}
	var c domain.MainCV
	deepCopy(cv, &c)
	return c, nil
}

func (t *memTx) InsertMainCV(_ context.Context, cv domain.MainCV) error {
	if _, ok := t.s.cvs[cv.OwnerID]; ok {
		return store.ErrConflict
	}
	var c domain.MainCV
	deepCopy(cv, &c)
	t.s.cvs[cv.OwnerID] = c
	return nil
}

func (t *memTx) UpdateMainCV(_ context.Context, cv domain.MainCV) error {
	var c domain.MainCV
	deepCopy(cv, &c)
	t.s.cvs[cv.OwnerID] = c
	return nil
}

func (t *memTx) InsertRevision(_ context.Context, r domain.Revision) error {
	var c domain.Revision
	deepCopy(r, &c)
	t.s.revisions = append(t.s.revisions, c)
	return nil
}

func (t *memTx) Revision(_ context.Context, ownerID, id uuid.UUID) (domain.Revision, error) {
	for _, r := range t.s.revisions {
		if r.ID == id && r.OwnerID == ownerID {
			var c domain.Revision
			deepCopy(r, &c)
			return c, nil
		}
	}
	return domain.Revision{}, store.ErrNotFound
}

func (t *memTx) PhotoExists(_ context.Context, ownerID, photoID uuid.UUID) (bool, error) {
	_, err := findPhoto(t.s, ownerID, photoID)
	return err == nil, nil
}

func (t *memTx) InsertPhoto(_ context.Context, p domain.Photo) error {
	t.s.photos = append(t.s.photos, p)
	return nil
}

func (t *memTx) RetirePhotos(_ context.Context, ownerID, keep uuid.UUID, at time.Time) error {
	for i, p := range t.s.photos {
		if p.OwnerID == ownerID && p.ID != keep && p.RetiredAt == nil {
			at := at
			t.s.photos[i].RetiredAt = &at
		}
	}
	return nil
}

func (t *memTx) ProfileForUpdate(_ context.Context, ownerID uuid.UUID) (domain.Profile, error) {
	p, ok := t.s.profiles[ownerID]
	if !ok {
		return domain.Profile{}, store.ErrNotFound
	}
	return p, nil
}

func (t *memTx) UpsertProfile(_ context.Context, p domain.Profile) error {
	var c domain.Profile
	deepCopy(p, &c)
	if old, ok := t.s.profiles[p.OwnerID]; ok {
		c.CreatedAt = old.CreatedAt
	}
	t.s.profiles[p.OwnerID] = c
	return nil
}

func (t *memTx) Audit(_ context.Context, e audit.Entry) error {
	t.s.audits = append(t.s.audits, e)
	return nil
}
