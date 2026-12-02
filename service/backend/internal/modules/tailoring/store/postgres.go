package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is the Store on the app's pool (role app_runtime).
type Postgres struct {
	pool  *pgxpool.Pool
	audit *audit.Writer
}

// NewPostgres returns the production store.
func NewPostgres(pool *pgxpool.Pool, writer *audit.Writer) *Postgres {
	return &Postgres{pool: pool, audit: writer}
}

var _ Store = (*Postgres)(nil)

const tailoringColumns = `id, owner_id, listing_id, listing_title, listing_company, status, language, template_id,
	target_pages, page_count, include_cover_letter, source_cv_revision, source_document, document, revision, match,
	change_log, honesty_report, error_code, attempts, next_attempt_at, lease_until, created_at, updated_at, completed_at`

const letterColumns = `tailoring_id, owner_id, status, tone, length, language, revision, content, honesty_report,
	error_code, attempts, next_attempt_at, lease_until, created_at, updated_at`

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scanTailoring(row pgx.Row) (domain.Tailoring, error) {
	var t domain.Tailoring
	var status, template string
	var targetPages, pageCount, sourceRevision *int
	var source, document, match, changes, honesty []byte
	var errorCode *string
	err := row.Scan(&t.ID, &t.OwnerID, &t.ListingID, &t.ListingTitle, &t.ListingCompany, &status, &t.Language, &template,
		&targetPages, &pageCount, &t.IncludeCoverLetter, &sourceRevision, &source, &document, &t.Revision, &match, &changes, &honesty,
		&errorCode, &t.Attempts, &t.NextAttemptAt, &t.LeaseUntil, &t.CreatedAt, &t.UpdatedAt, &t.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Tailoring{}, ErrNotFound
	}
	if err != nil {
		return domain.Tailoring{}, fmt.Errorf("read tailoring: %w", err)
	}
	t.Status, t.TemplateID = domain.Status(status), cvdoc.TemplateID(template)
	if targetPages != nil {
		t.TargetPages = *targetPages
	}
	if pageCount != nil {
		t.PageCount = *pageCount
	}
	if sourceRevision != nil {
		t.SourceRevision = *sourceRevision
	}
	if errorCode != nil {
		t.ErrorCode = *errorCode
	}
	if t.Source, err = decodeDocument(source); err != nil {
		return domain.Tailoring{}, err
	}
	if t.Document, err = decodeDocument(document); err != nil {
		return domain.Tailoring{}, err
	}
	if err := decodeOptional(match, &t.Match); err != nil {
		return domain.Tailoring{}, err
	}
	if err := decodeOptional(honesty, &t.Honesty); err != nil {
		return domain.Tailoring{}, err
	}
	if err := json.Unmarshal(changes, &t.ChangeLog); err != nil {
		return domain.Tailoring{}, fmt.Errorf("decode change log: %w", err)
	}
	if t.ChangeLog == nil {
		t.ChangeLog = []domain.Change{}
	}
	normaliseHonesty(t.Honesty)
	utc(&t.NextAttemptAt, &t.CreatedAt, &t.UpdatedAt)
	t.LeaseUntil, t.CompletedAt = utcPtr(t.LeaseUntil), utcPtr(t.CompletedAt)
	return t, nil
}

func scanLetter(row pgx.Row) (domain.CoverLetter, error) {
	var c domain.CoverLetter
	var status, tone, length string
	var content, honesty []byte
	var errorCode *string
	err := row.Scan(&c.TailoringID, &c.OwnerID, &status, &tone, &length, &c.Language, &c.Revision, &content, &honesty,
		&errorCode, &c.Attempts, &c.NextAttemptAt, &c.LeaseUntil, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.CoverLetter{}, ErrNotFound
	}
	if err != nil {
		return domain.CoverLetter{}, fmt.Errorf("read cover letter: %w", err)
	}
	c.Status, c.Tone, c.Length = domain.Status(status), domain.Tone(tone), domain.Length(length)
	if errorCode != nil {
		c.ErrorCode = *errorCode
	}
	if err := decodeOptional(content, &c.Content); err != nil {
		return domain.CoverLetter{}, err
	}
	if err := decodeOptional(honesty, &c.Honesty); err != nil {
		return domain.CoverLetter{}, err
	}
	if c.Content != nil && c.Content.Paragraphs == nil {
		c.Content.Paragraphs = []string{}
	}
	normaliseHonesty(c.Honesty)
	utc(&c.NextAttemptAt, &c.CreatedAt, &c.UpdatedAt)
	c.LeaseUntil = utcPtr(c.LeaseUntil)
	return c, nil
}

// decodeDocument reads a stored document (nil when none). Readers accept every schema_version
// written so far (only 1), and normalise, so a document written by an older release reads the same.
func decodeDocument(data []byte) (*cvdoc.Document, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var d cvdoc.Document
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("decode CV document: %w", err)
	}
	d.Normalise()
	return &d, nil
}

func decodeOptional[T any](data []byte, into **T) error {
	if len(data) == 0 {
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("decode %T: %w", v, err)
	}
	*into = &v
	return nil
}

func normaliseHonesty(h *domain.HonestyReport) {
	if h == nil {
		return
	}
	if h.RejectedChanges == nil {
		h.RejectedChanges = []domain.Finding{}
	}
	if h.UserUnverified == nil {
		h.UserUnverified = []domain.Finding{}
	}
}

func encodeOptional(v any, isNil bool) ([]byte, error) {
	if isNil {
		return nil, nil
	}
	return json.Marshal(v)
}

func utc(ts ...*time.Time) {
	for _, t := range ts {
		*t = t.UTC()
	}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func nullString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullInt(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// tailoringArgs are the values of tailoringColumns, in order.
func tailoringArgs(t domain.Tailoring) ([]any, error) {
	source, err := encodeOptional(t.Source, t.Source == nil)
	if err != nil {
		return nil, err
	}
	document, err := encodeOptional(t.Document, t.Document == nil)
	if err != nil {
		return nil, err
	}
	match, err := encodeOptional(t.Match, t.Match == nil)
	if err != nil {
		return nil, err
	}
	honesty, err := encodeOptional(t.Honesty, t.Honesty == nil)
	if err != nil {
		return nil, err
	}
	changes := t.ChangeLog
	if changes == nil {
		changes = []domain.Change{}
	}
	changeLog, err := json.Marshal(changes)
	if err != nil {
		return nil, err
	}
	return []any{t.ID, t.OwnerID, t.ListingID, t.ListingTitle, t.ListingCompany, string(t.Status), t.Language, string(t.TemplateID),
		nullInt(t.TargetPages), nullInt(t.PageCount), t.IncludeCoverLetter, nullInt(t.SourceRevision), source, document, t.Revision,
		match, changeLog, honesty, nullString(t.ErrorCode), t.Attempts, t.NextAttemptAt, t.LeaseUntil, t.CreatedAt, t.UpdatedAt, t.CompletedAt}, nil
}

func letterArgs(c domain.CoverLetter) ([]any, error) {
	content, err := encodeOptional(c.Content, c.Content == nil)
	if err != nil {
		return nil, err
	}
	honesty, err := encodeOptional(c.Honesty, c.Honesty == nil)
	if err != nil {
		return nil, err
	}
	return []any{c.TailoringID, c.OwnerID, string(c.Status), string(c.Tone), string(c.Length), c.Language, c.Revision, content, honesty,
		nullString(c.ErrorCode), c.Attempts, c.NextAttemptAt, c.LeaseUntil, c.CreatedAt, c.UpdatedAt}, nil
}

// Tailoring implements Store.
func (s *Postgres) Tailoring(ctx context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error) {
	return scanTailoring(s.pool.QueryRow(ctx, `SELECT `+tailoringColumns+` FROM tailoring.tailoring WHERE id = $1 AND owner_id = $2`, id, ownerID))
}

// CoverLetter implements Store.
func (s *Postgres) CoverLetter(ctx context.Context, ownerID, tailoringID uuid.UUID) (domain.CoverLetter, error) {
	return scanLetter(s.pool.QueryRow(ctx, `SELECT `+letterColumns+` FROM tailoring.cover_letter WHERE tailoring_id = $1 AND owner_id = $2`,
		tailoringID, ownerID))
}

// LatestReady implements Store.
func (s *Postgres) LatestReady(ctx context.Context, ownerID, listingID uuid.UUID) (domain.Tailoring, error) {
	return scanTailoring(s.pool.QueryRow(ctx, `SELECT `+tailoringColumns+` FROM tailoring.tailoring
		WHERE owner_id = $1 AND listing_id = $2 AND status = 'ready' ORDER BY created_at DESC, id DESC LIMIT 1`, ownerID, listingID))
}

// ListTailorings implements Store. It reads what the list shows, not the documents.
func (s *Postgres) ListTailorings(ctx context.Context, ownerID uuid.UUID, listingID *uuid.UUID, before *paging.Cursor, limit int) ([]domain.Summary, error) {
	sql := `SELECT t.id, t.listing_id, t.listing_title, t.listing_company, t.status, t.language, t.template_id, t.target_pages,
		(t.match->>'score')::int, COALESCE(jsonb_array_length(t.honesty_report->'rejected_changes'), 0), t.error_code, c.status,
		t.created_at, t.updated_at
		FROM tailoring.tailoring t LEFT JOIN tailoring.cover_letter c ON c.tailoring_id = t.id
		WHERE t.owner_id = $1`
	args := []any{ownerID}
	if listingID != nil {
		args = append(args, *listingID)
		sql += fmt.Sprintf(` AND t.listing_id = $%d`, len(args))
	}
	if before != nil {
		args = append(args, before.Time, before.ID)
		sql += fmt.Sprintf(` AND (t.created_at, t.id) < ($%d, $%d)`, len(args)-1, len(args))
	}
	args = append(args, limit)
	sql += fmt.Sprintf(` ORDER BY t.created_at DESC, t.id DESC LIMIT $%d`, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list tailorings: %w", err)
	}
	defer rows.Close()
	var out []domain.Summary
	for rows.Next() {
		var sm domain.Summary
		var status, template string
		var targetPages *int
		var errorCode, letterStatus *string
		if err := rows.Scan(&sm.ID, &sm.ListingID, &sm.ListingTitle, &sm.ListingCompany, &status, &sm.Language, &template, &targetPages,
			&sm.Score, &sm.RevertedChanges, &errorCode, &letterStatus, &sm.CreatedAt, &sm.UpdatedAt); err != nil {
			return nil, fmt.Errorf("list tailorings: %w", err)
		}
		sm.Status, sm.TemplateID = domain.Status(status), cvdoc.TemplateID(template)
		if targetPages != nil {
			sm.TargetPages = *targetPages
		}
		if errorCode != nil {
			sm.ErrorCode = *errorCode
		}
		if letterStatus != nil {
			ls := domain.Status(*letterStatus)
			sm.CoverLetterStatus = &ls
		}
		utc(&sm.CreatedAt, &sm.UpdatedAt)
		out = append(out, sm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tailorings: %w", err)
	}
	return out, nil
}

// ClaimTailorings implements Store.
func (s *Postgres) ClaimTailorings(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.Tailoring, error) {
	var out []domain.Tailoring
	err := database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
				SELECT id FROM tailoring.tailoring
				WHERE (status = 'pending' AND next_attempt_at <= $1) OR (status = 'running' AND lease_until < $1)
				ORDER BY next_attempt_at, id LIMIT $3 FOR UPDATE SKIP LOCKED)
			UPDATE tailoring.tailoring t SET status = 'running', attempts = t.attempts + 1, lease_until = $2, updated_at = $1
			FROM due WHERE t.id = due.id
			RETURNING `+prefixed("t.", tailoringColumns), now, leaseUntil, limit)
		if err != nil {
			return fmt.Errorf("claim tailorings: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			t, err := scanTailoring(rows)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// ClaimCoverLetters implements Store.
func (s *Postgres) ClaimCoverLetters(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.CoverLetter, error) {
	var out []domain.CoverLetter
	err := database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
				SELECT tailoring_id FROM tailoring.cover_letter
				WHERE (status = 'pending' AND next_attempt_at <= $1) OR (status = 'running' AND lease_until < $1)
				ORDER BY next_attempt_at, tailoring_id LIMIT $3 FOR UPDATE SKIP LOCKED)
			UPDATE tailoring.cover_letter c SET status = 'running', attempts = c.attempts + 1, lease_until = $2, updated_at = $1
			FROM due WHERE c.tailoring_id = due.tailoring_id
			RETURNING `+prefixed("c.", letterColumns), now, leaseUntil, limit)
		if err != nil {
			return fmt.Errorf("claim cover letters: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanLetter(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// prefixed qualifies a column list with a table alias.
func prefixed(alias, columns string) string {
	out := ""
	for i, part := range splitColumns(columns) {
		if i > 0 {
			out += ", "
		}
		out += alias + part
	}
	return out
}

func splitColumns(columns string) []string {
	var out []string
	cur := ""
	for _, r := range columns {
		switch r {
		case ',':
			out = append(out, cur)
			cur = ""
		case ' ', '\t', '\n':
		default:
			cur += string(r)
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// InTx implements Store.
func (s *Postgres) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	return database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, pgTx{tx: tx, audit: s.audit})
	})
}

type pgTx struct {
	tx    pgx.Tx
	audit *audit.Writer
}

func (t pgTx) InsertTailoring(ctx context.Context, tl domain.Tailoring) error {
	args, err := tailoringArgs(tl)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO tailoring.tailoring (`+tailoringColumns+`) VALUES
		($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)`, args...)
	if err != nil {
		return fmt.Errorf("insert tailoring: %w", err)
	}
	return nil
}

func (t pgTx) TailoringForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Tailoring, error) {
	var q queryer = t.tx
	if ownerID == uuid.Nil {
		return scanTailoring(q.QueryRow(ctx, `SELECT `+tailoringColumns+` FROM tailoring.tailoring WHERE id = $1 FOR UPDATE`, id))
	}
	return scanTailoring(q.QueryRow(ctx, `SELECT `+tailoringColumns+` FROM tailoring.tailoring WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID))
}

func (t pgTx) UpdateTailoring(ctx context.Context, tl domain.Tailoring) error {
	args, err := tailoringArgs(tl)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `UPDATE tailoring.tailoring SET listing_title = $4, listing_company = $5, status = $6, language = $7,
		template_id = $8, target_pages = $9, page_count = $10, include_cover_letter = $11, source_cv_revision = $12,
		source_document = $13, document = $14, revision = $15, match = $16, change_log = $17, honesty_report = $18,
		error_code = $19, attempts = $20, next_attempt_at = $21, lease_until = $22, updated_at = $24, completed_at = $25
		WHERE id = $1 AND owner_id = $2 AND listing_id = $3 AND created_at = $23`, args...)
	if err != nil {
		return fmt.Errorf("update tailoring: %w", err)
	}
	return nil
}

func (t pgTx) CoverLetterForUpdate(ctx context.Context, tailoringID uuid.UUID) (domain.CoverLetter, error) {
	return scanLetter(t.tx.QueryRow(ctx, `SELECT `+letterColumns+` FROM tailoring.cover_letter WHERE tailoring_id = $1 FOR UPDATE`, tailoringID))
}

func (t pgTx) SaveCoverLetter(ctx context.Context, c domain.CoverLetter) error {
	args, err := letterArgs(c)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO tailoring.cover_letter (`+letterColumns+`) VALUES
		($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (tailoring_id) DO UPDATE SET status = EXCLUDED.status, tone = EXCLUDED.tone, length = EXCLUDED.length,
		language = EXCLUDED.language, revision = EXCLUDED.revision, content = EXCLUDED.content, honesty_report = EXCLUDED.honesty_report,
		error_code = EXCLUDED.error_code, attempts = EXCLUDED.attempts, next_attempt_at = EXCLUDED.next_attempt_at,
		lease_until = EXCLUDED.lease_until, updated_at = EXCLUDED.updated_at`, args...)
	if err != nil {
		return fmt.Errorf("save cover letter: %w", err)
	}
	return nil
}

func (t pgTx) InsertLetterRevision(ctx context.Context, r domain.LetterRevision) error {
	content, err := json.Marshal(r.Content)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO tailoring.cover_letter_revision (id, tailoring_id, owner_id, revision, content, saved_at, replaced_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, r.ID, r.TailoringID, r.OwnerID, r.Revision, content, r.SavedAt, r.ReplacedAt)
	if err != nil {
		return fmt.Errorf("insert cover letter revision: %w", err)
	}
	return nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
