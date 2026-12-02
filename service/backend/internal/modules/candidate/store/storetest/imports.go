package storetest

import (
	"context"
	"sort"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Imports returns every stored import.
func (m *Memory) Imports() []domain.Import {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.clone().imports
}

// Runs returns every stored analysis.
func (m *Memory) Runs() []domain.SuggestionRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.s.clone().runs
}

// Import implements store.Store.
func (m *Memory) Import(_ context.Context, ownerID, id uuid.UUID) (domain.Import, error) {
	s, err := m.read()
	if err != nil {
		return domain.Import{}, err
	}
	i := findImport(s, ownerID, id)
	if i < 0 {
		return domain.Import{}, store.ErrNotFound
	}
	return s.imports[i], nil
}

func findImport(s state, ownerID, id uuid.UUID) int {
	for i, imp := range s.imports {
		if imp.ID == id && imp.OwnerID == ownerID {
			return i
		}
	}
	return -1
}

// ListImports implements store.Store.
func (m *Memory) ListImports(_ context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.ImportSummary, error) {
	s, err := m.read()
	if err != nil {
		return nil, err
	}
	var rows []domain.Import
	for _, imp := range s.imports {
		if imp.OwnerID == ownerID {
			rows = append(rows, imp)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].CreatedAt.After(rows[j].CreatedAt)
		}
		return rows[i].ID.String() > rows[j].ID.String()
	})
	var out []domain.ImportSummary
	for _, imp := range rows {
		if before != nil && !imp.CreatedAt.Before(before.Time) && (!imp.CreatedAt.Equal(before.Time) || imp.ID.String() >= before.ID.String()) {
			continue
		}
		out = append(out, domain.ImportSummary{ID: imp.ID, Format: imp.Format, FileName: imp.FileName, Status: imp.Status,
			Flags: len(imp.Flags), CreatedAt: imp.CreatedAt})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// LatestSuggestionRun implements store.Store.
func (m *Memory) LatestSuggestionRun(_ context.Context, ownerID uuid.UUID) (domain.SuggestionRun, error) {
	s, err := m.read()
	if err != nil {
		return domain.SuggestionRun{}, err
	}
	var latest *domain.SuggestionRun
	for i, run := range s.runs {
		if run.OwnerID != ownerID {
			continue
		}
		if latest == nil || run.CreatedAt.After(latest.CreatedAt) ||
			(run.CreatedAt.Equal(latest.CreatedAt) && run.ID.String() > latest.ID.String()) {
			latest = &s.runs[i]
		}
	}
	if latest == nil {
		return domain.SuggestionRun{}, store.ErrNotFound
	}
	return *latest, nil
}

func (t *memTx) InsertImport(_ context.Context, imp domain.Import) error {
	var c domain.Import
	deepCopy(imp, &c)
	t.s.imports = append(t.s.imports, c)
	return nil
}

func (t *memTx) ImportForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.Import, error) {
	i := findImport(t.s, ownerID, id)
	if i < 0 {
		return domain.Import{}, store.ErrNotFound
	}
	var c domain.Import
	deepCopy(t.s.imports[i], &c)
	return c, nil
}

func (t *memTx) UpdateImport(_ context.Context, imp domain.Import) error {
	i := findImport(t.s, imp.OwnerID, imp.ID)
	if i < 0 {
		return store.ErrNotFound
	}
	var c domain.Import
	deepCopy(imp, &c)
	t.s.imports[i] = c
	return nil
}

func (t *memTx) ClaimImport(_ context.Context, now, until time.Time) (domain.Import, error) {
	best := -1
	for i, imp := range t.s.imports {
		if imp.Status != domain.ImportPending || (imp.LeaseUntil != nil && !imp.LeaseUntil.Before(now)) {
			continue
		}
		if best < 0 || imp.CreatedAt.Before(t.s.imports[best].CreatedAt) {
			best = i
		}
	}
	if best < 0 {
		return domain.Import{}, store.ErrNotFound
	}
	u := until
	t.s.imports[best].LeaseUntil = &u
	t.s.imports[best].Attempts++
	var c domain.Import
	deepCopy(t.s.imports[best], &c)
	return c, nil
}

func (t *memTx) ClaimImportFile(_ context.Context, before time.Time) (domain.Import, error) {
	best := -1
	for i, imp := range t.s.imports {
		if imp.FileDeletedAt != nil || !imp.CreatedAt.Before(before) {
			continue
		}
		if best < 0 || imp.CreatedAt.Before(t.s.imports[best].CreatedAt) {
			best = i
		}
	}
	if best < 0 {
		return domain.Import{}, store.ErrNotFound
	}
	var c domain.Import
	deepCopy(t.s.imports[best], &c)
	return c, nil
}

func findRun(s state, ownerID, id uuid.UUID) int {
	for i, run := range s.runs {
		if run.ID == id && run.OwnerID == ownerID {
			return i
		}
	}
	return -1
}

func (t *memTx) InsertSuggestionRun(_ context.Context, run domain.SuggestionRun) error {
	var c domain.SuggestionRun
	deepCopy(run, &c)
	t.s.runs = append(t.s.runs, c)
	return nil
}

func (t *memTx) SuggestionRunForUpdate(_ context.Context, ownerID, id uuid.UUID) (domain.SuggestionRun, error) {
	i := findRun(t.s, ownerID, id)
	if i < 0 {
		return domain.SuggestionRun{}, store.ErrNotFound
	}
	var c domain.SuggestionRun
	deepCopy(t.s.runs[i], &c)
	return c, nil
}

func (t *memTx) UpdateSuggestionRun(_ context.Context, run domain.SuggestionRun) error {
	i := findRun(t.s, run.OwnerID, run.ID)
	if i < 0 {
		return store.ErrNotFound
	}
	var c domain.SuggestionRun
	deepCopy(run, &c)
	t.s.runs[i] = c
	return nil
}

func (t *memTx) ClaimSuggestionRun(_ context.Context, now, until time.Time) (domain.SuggestionRun, error) {
	best := -1
	for i, run := range t.s.runs {
		if run.AIStatus != domain.AIPending || (run.LeaseUntil != nil && !run.LeaseUntil.Before(now)) {
			continue
		}
		if best < 0 || run.CreatedAt.Before(t.s.runs[best].CreatedAt) {
			best = i
		}
	}
	if best < 0 {
		return domain.SuggestionRun{}, store.ErrNotFound
	}
	u := until
	t.s.runs[best].LeaseUntil = &u
	t.s.runs[best].Attempts++
	var c domain.SuggestionRun
	deepCopy(t.s.runs[best], &c)
	return c, nil
}
