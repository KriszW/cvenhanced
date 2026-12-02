package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const importColumns = `id, owner_id, format, file_name, file_size, blob_key, status, error_code, text_stats, draft, flags,
	created_at, completed_at, applied_at, applied_mode, applied_revision, discarded_at, file_deleted_at, lease_until, attempts`

func scanImport(row pgx.Row) (domain.Import, error) {
	var imp domain.Import
	var format, status string
	var stats, draft, flags []byte
	err := row.Scan(&imp.ID, &imp.OwnerID, &format, &imp.FileName, &imp.FileSize, &imp.BlobKey, &status, &imp.Error,
		&stats, &draft, &flags, &imp.CreatedAt, &imp.CompletedAt, &imp.AppliedAt, &imp.AppliedMode, &imp.AppliedRevision,
		&imp.DiscardedAt, &imp.FileDeletedAt, &imp.LeaseUntil, &imp.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Import{}, ErrNotFound
	}
	if err != nil {
		return domain.Import{}, fmt.Errorf("read import: %w", err)
	}
	imp.Format, imp.Status = domain.ImportFormat(format), domain.ImportStatus(status)
	if stats != nil {
		imp.TextStats = &domain.TextStats{}
		if err := json.Unmarshal(stats, imp.TextStats); err != nil {
			return domain.Import{}, fmt.Errorf("decode import text stats: %w", err)
		}
	}
	if draft != nil {
		doc, err := decodeDocument(draft)
		if err != nil {
			return domain.Import{}, err
		}
		imp.Draft = &doc
	}
	if err := json.Unmarshal(flags, &imp.Flags); err != nil {
		return domain.Import{}, fmt.Errorf("decode import flags: %w", err)
	}
	if imp.Flags == nil {
		imp.Flags = []domain.Flag{}
	}
	imp.CreatedAt = imp.CreatedAt.UTC()
	for _, t := range []**time.Time{&imp.CompletedAt, &imp.AppliedAt, &imp.DiscardedAt, &imp.FileDeletedAt, &imp.LeaseUntil} {
		*t = utcPtr(*t)
	}
	return imp, nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// importValues are the stored columns of imp, in importColumns order.
func importValues(imp domain.Import) ([]any, error) {
	var stats, draft []byte
	var err error
	if imp.TextStats != nil {
		if stats, err = json.Marshal(imp.TextStats); err != nil {
			return nil, fmt.Errorf("encode import text stats: %w", err)
		}
	}
	if imp.Draft != nil {
		if draft, err = json.Marshal(imp.Draft); err != nil {
			return nil, fmt.Errorf("encode import draft: %w", err)
		}
	}
	flags := imp.Flags
	if flags == nil {
		flags = []domain.Flag{}
	}
	flagData, err := json.Marshal(flags)
	if err != nil {
		return nil, fmt.Errorf("encode import flags: %w", err)
	}
	return []any{imp.ID, imp.OwnerID, string(imp.Format), imp.FileName, imp.FileSize, imp.BlobKey, string(imp.Status), imp.Error,
		stats, draft, flagData, imp.CreatedAt, imp.CompletedAt, imp.AppliedAt, imp.AppliedMode, imp.AppliedRevision,
		imp.DiscardedAt, imp.FileDeletedAt, imp.LeaseUntil, imp.Attempts}, nil
}

// Import implements Store.
func (s *Postgres) Import(ctx context.Context, ownerID, id uuid.UUID) (domain.Import, error) {
	return scanImport(s.pool.QueryRow(ctx, `SELECT `+importColumns+` FROM candidate.cv_import WHERE id = $1 AND owner_id = $2`, id, ownerID))
}

// ListImports implements Store. It reads the few fields the list shows, not the drafts.
func (s *Postgres) ListImports(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.ImportSummary, error) {
	const columns = `id, format, file_name, status, jsonb_array_length(flags), created_at`
	var (
		rows pgx.Rows
		err  error
	)
	if before == nil {
		rows, err = s.pool.Query(ctx, `SELECT `+columns+` FROM candidate.cv_import
			WHERE owner_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, ownerID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT `+columns+` FROM candidate.cv_import
			WHERE owner_id = $1 AND (created_at, id) < ($2, $3) ORDER BY created_at DESC, id DESC LIMIT $4`,
			ownerID, before.Time, before.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list imports: %w", err)
	}
	defer rows.Close()
	var out []domain.ImportSummary
	for rows.Next() {
		var sum domain.ImportSummary
		var format, status string
		if err := rows.Scan(&sum.ID, &format, &sum.FileName, &status, &sum.Flags, &sum.CreatedAt); err != nil {
			return nil, fmt.Errorf("list imports: %w", err)
		}
		sum.Format, sum.Status, sum.CreatedAt = domain.ImportFormat(format), domain.ImportStatus(status), sum.CreatedAt.UTC()
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list imports: %w", err)
	}
	return out, nil
}

func (t pgTx) InsertImport(ctx context.Context, imp domain.Import) error {
	values, err := importValues(imp)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO candidate.cv_import (`+importColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`, values...)
	if err != nil {
		return fmt.Errorf("insert import: %w", err)
	}
	return nil
}

func (t pgTx) ImportForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Import, error) {
	return scanImport(t.tx.QueryRow(ctx, `SELECT `+importColumns+` FROM candidate.cv_import WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID))
}

func (t pgTx) UpdateImport(ctx context.Context, imp domain.Import) error {
	values, err := importValues(imp)
	if err != nil {
		return err
	}
	// The mutable columns: status (index 6 of importColumns) to attempts, without created_at.
	mutable := append([]any{imp.ID, imp.OwnerID}, values[6:11]...)
	mutable = append(mutable, values[12:]...)
	_, err = t.tx.Exec(ctx, `UPDATE candidate.cv_import SET status = $3, error_code = $4, text_stats = $5, draft = $6, flags = $7,
		completed_at = $8, applied_at = $9, applied_mode = $10, applied_revision = $11, discarded_at = $12,
		file_deleted_at = $13, lease_until = $14, attempts = $15
		WHERE id = $1 AND owner_id = $2`, mutable...)
	if err != nil {
		return fmt.Errorf("update import: %w", err)
	}
	return nil
}

func (t pgTx) ClaimImport(ctx context.Context, now, until time.Time) (domain.Import, error) {
	return scanImport(t.tx.QueryRow(ctx, `UPDATE candidate.cv_import SET lease_until = $2, attempts = attempts + 1
		WHERE id = (SELECT id FROM candidate.cv_import
			WHERE status = 'pending' AND (lease_until IS NULL OR lease_until < $1)
			ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING `+importColumns, now, until))
}

func (t pgTx) ClaimImportFile(ctx context.Context, before time.Time) (domain.Import, error) {
	return scanImport(t.tx.QueryRow(ctx, `SELECT `+importColumns+` FROM candidate.cv_import
		WHERE file_deleted_at IS NULL AND created_at < $1
		ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED`, before))
}

const runColumns = `id, owner_id, status, ai_status, ai_error, locale, cv_revision, document, items, dropped,
	created_at, completed_at, lease_until, attempts`

func scanRun(row pgx.Row) (domain.SuggestionRun, error) {
	var run domain.SuggestionRun
	var doc, items, dropped []byte
	err := row.Scan(&run.ID, &run.OwnerID, &run.Status, &run.AIStatus, &run.AIError, &run.Locale, &run.CVRevision,
		&doc, &items, &dropped, &run.CreatedAt, &run.CompletedAt, &run.LeaseUntil, &run.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SuggestionRun{}, ErrNotFound
	}
	if err != nil {
		return domain.SuggestionRun{}, fmt.Errorf("read suggestion run: %w", err)
	}
	if doc != nil {
		d, err := decodeDocument(doc)
		if err != nil {
			return domain.SuggestionRun{}, err
		}
		run.Document = &d
	}
	if err := json.Unmarshal(items, &run.Items); err != nil {
		return domain.SuggestionRun{}, fmt.Errorf("decode suggestions: %w", err)
	}
	if run.Items == nil {
		run.Items = []domain.Suggestion{}
	}
	if err := json.Unmarshal(dropped, &run.Dropped); err != nil {
		return domain.SuggestionRun{}, fmt.Errorf("decode dropped suggestions: %w", err)
	}
	run.CreatedAt = run.CreatedAt.UTC()
	run.CompletedAt, run.LeaseUntil = utcPtr(run.CompletedAt), utcPtr(run.LeaseUntil)
	return run, nil
}

func runValues(run domain.SuggestionRun) ([]any, error) {
	var doc []byte
	var err error
	if run.Document != nil {
		if doc, err = json.Marshal(run.Document); err != nil {
			return nil, fmt.Errorf("encode CV document: %w", err)
		}
	}
	items := run.Items
	if items == nil {
		items = []domain.Suggestion{}
	}
	itemData, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("encode suggestions: %w", err)
	}
	dropped, err := json.Marshal(run.Dropped)
	if err != nil {
		return nil, fmt.Errorf("encode dropped suggestions: %w", err)
	}
	return []any{run.ID, run.OwnerID, run.Status, run.AIStatus, run.AIError, run.Locale, run.CVRevision, doc, itemData, dropped,
		run.CreatedAt, run.CompletedAt, run.LeaseUntil, run.Attempts}, nil
}

// LatestSuggestionRun implements Store.
func (s *Postgres) LatestSuggestionRun(ctx context.Context, ownerID uuid.UUID) (domain.SuggestionRun, error) {
	return scanRun(s.pool.QueryRow(ctx, `SELECT `+runColumns+` FROM candidate.cv_suggestion_run
		WHERE owner_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, ownerID))
}

func (t pgTx) InsertSuggestionRun(ctx context.Context, run domain.SuggestionRun) error {
	values, err := runValues(run)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO candidate.cv_suggestion_run (`+runColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, values...)
	if err != nil {
		return fmt.Errorf("insert suggestion run: %w", err)
	}
	return nil
}

func (t pgTx) SuggestionRunForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.SuggestionRun, error) {
	return scanRun(t.tx.QueryRow(ctx, `SELECT `+runColumns+` FROM candidate.cv_suggestion_run WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID))
}

func (t pgTx) UpdateSuggestionRun(ctx context.Context, run domain.SuggestionRun) error {
	values, err := runValues(run)
	if err != nil {
		return err
	}
	// The mutable columns: status (index 2 of runColumns) to dropped, then completed_at to attempts.
	mutable := append([]any{run.ID, run.OwnerID}, values[2:10]...)
	mutable = append(mutable, values[11:]...)
	_, err = t.tx.Exec(ctx, `UPDATE candidate.cv_suggestion_run SET status = $3, ai_status = $4, ai_error = $5, locale = $6,
		cv_revision = $7, document = $8, items = $9, dropped = $10, completed_at = $11, lease_until = $12, attempts = $13
		WHERE id = $1 AND owner_id = $2`, mutable...)
	if err != nil {
		return fmt.Errorf("update suggestion run: %w", err)
	}
	return nil
}

func (t pgTx) ClaimSuggestionRun(ctx context.Context, now, until time.Time) (domain.SuggestionRun, error) {
	return scanRun(t.tx.QueryRow(ctx, `UPDATE candidate.cv_suggestion_run SET lease_until = $2, attempts = attempts + 1
		WHERE id = (SELECT id FROM candidate.cv_suggestion_run
			WHERE ai_status = 'pending' AND (lease_until IS NULL OR lease_until < $1)
			ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING `+runColumns, now, until))
}
