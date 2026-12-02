package storetest

import (
	"context"
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// prepsOf returns the preparations of a tailoring matching keep, newest version first.
func (m *Memory) prepsOf(ownerID, tailoringID uuid.UUID, keep func(domain.InterviewPrep) bool) []domain.InterviewPrep {
	var out []domain.InterviewPrep
	for _, p := range m.preps {
		if p.TailoringID == tailoringID && (ownerID == uuid.Nil || p.OwnerID == ownerID) && (keep == nil || keep(p)) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b domain.InterviewPrep) int { return b.Version - a.Version })
	return out
}

func readPrep(p domain.InterviewPrep) domain.InterviewPrep {
	out := copyOf(p)
	store.NormalisePrep(&out)
	return out
}

// LatestPrep implements store.Store.
func (m *Memory) LatestPrep(_ context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.prepsOf(ownerID, tailoringID, nil)
	if len(all) == 0 || ownerID == uuid.Nil {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(all[0]), nil
}

// PrepVersion implements store.Store.
func (m *Memory) PrepVersion(_ context.Context, ownerID, tailoringID uuid.UUID, version int) (domain.InterviewPrep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.prepsOf(ownerID, tailoringID, func(p domain.InterviewPrep) bool { return p.Version == version })
	if len(all) == 0 || ownerID == uuid.Nil {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(all[0]), nil
}

// LatestReadyPrep implements store.Store.
func (m *Memory) LatestReadyPrep(_ context.Context, ownerID, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.prepsOf(ownerID, tailoringID, func(p domain.InterviewPrep) bool { return p.Status == domain.StatusReady })
	if len(all) == 0 || ownerID == uuid.Nil {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(all[0]), nil
}

// ListPrepVersions implements store.Store.
func (m *Memory) ListPrepVersions(_ context.Context, ownerID, tailoringID uuid.UUID, before *paging.Cursor, limit int) ([]domain.PrepVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.prepsOf(ownerID, tailoringID, func(p domain.InterviewPrep) bool {
		if before == nil {
			return true
		}
		if c := p.CreatedAt.Compare(before.Time); c != 0 {
			return c < 0
		}
		return slices.Compare(p.ID[:], before.ID[:]) < 0
	})
	slices.SortFunc(all, func(a, b domain.InterviewPrep) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.ID[:], a.ID[:])
	})
	out := []domain.PrepVersion{}
	for _, p := range all {
		if len(out) == limit || ownerID == uuid.Nil {
			break
		}
		out = append(out, domain.VersionOf(p))
	}
	return out, nil
}

// ClaimPreps implements store.Store.
func (m *Memory) ClaimPreps(_ context.Context, now, leaseUntil time.Time, limit int) ([]domain.InterviewPrep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []domain.InterviewPrep
	for _, p := range m.preps {
		if (p.Status == domain.StatusPending && !p.NextAttemptAt.After(now)) ||
			(p.Status == domain.StatusRunning && p.LeaseUntil != nil && p.LeaseUntil.Before(now)) {
			due = append(due, p)
		}
	}
	slices.SortFunc(due, func(a, b domain.InterviewPrep) int { return a.NextAttemptAt.Compare(b.NextAttemptAt) })
	var out []domain.InterviewPrep
	for _, p := range due {
		if len(out) == limit {
			break
		}
		lease := leaseUntil
		p.Status, p.Attempts, p.LeaseUntil, p.UpdatedAt = domain.StatusRunning, p.Attempts+1, &lease, now
		m.preps[p.ID] = p
		out = append(out, readPrep(p))
	}
	return out, nil
}

// Preps returns every stored preparation (tests look at them).
func (m *Memory) Preps() []domain.InterviewPrep {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.InterviewPrep, 0, len(m.preps))
	for _, p := range m.preps {
		out = append(out, readPrep(p))
	}
	return out
}

// PutPrep stores a preparation as it is.
func (m *Memory) PutPrep(p domain.InterviewPrep) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.preps[p.ID] = copyOf(p)
}

func (t *memTx) allPreps() map[uuid.UUID]domain.InterviewPrep {
	all := map[uuid.UUID]domain.InterviewPrep{}
	for id, p := range t.m.preps {
		all[id] = p
	}
	for id, p := range t.preps {
		all[id] = p
	}
	return all
}

func (t *memTx) LatestPrepForUpdate(_ context.Context, tailoringID uuid.UUID) (domain.InterviewPrep, error) {
	var best *domain.InterviewPrep
	for _, p := range t.allPreps() {
		if p.TailoringID == tailoringID && (best == nil || p.Version > best.Version) {
			best = &p
		}
	}
	if best == nil {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(*best), nil
}

func (t *memTx) PrepForUpdate(_ context.Context, ownerID, tailoringID, id uuid.UUID) (domain.InterviewPrep, error) {
	p, ok := t.allPreps()[id]
	if !ok || (ownerID != uuid.Nil && (p.OwnerID != ownerID || p.TailoringID != tailoringID)) {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(p), nil
}

func (t *memTx) PrepWithQuestionForUpdate(_ context.Context, ownerID, tailoringID, questionID uuid.UUID) (domain.InterviewPrep, error) {
	var best *domain.InterviewPrep
	for _, p := range t.allPreps() {
		if p.OwnerID != ownerID || p.TailoringID != tailoringID || !p.Content.HasQuestion(questionID) {
			continue
		}
		if best == nil || p.Version > best.Version {
			best = &p
		}
	}
	if best == nil {
		return domain.InterviewPrep{}, store.ErrNotFound
	}
	return readPrep(*best), nil
}

func (t *memTx) InsertPrep(_ context.Context, p domain.InterviewPrep) error {
	t.preps[p.ID] = copyOf(p)
	return nil
}

func (t *memTx) UpdatePrep(_ context.Context, p domain.InterviewPrep) error {
	t.preps[p.ID] = copyOf(p)
	return nil
}
