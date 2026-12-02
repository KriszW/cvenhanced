package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is the Store on the app's pool (role app_runtime).
type Postgres struct {
	pool     *pgxpool.Pool
	audit    *audit.Writer
	notifier *notifications.Notifier
}

// NewPostgres returns the production store. notifier writes the inbox notifications of its
// commands (the shared base's notifications, wired once by the composition root).
func NewPostgres(pool *pgxpool.Pool, writer *audit.Writer, notifier *notifications.Notifier) *Postgres {
	return &Postgres{pool: pool, audit: writer, notifier: notifier}
}

var _ Store = (*Postgres)(nil)

const listingColumns = `id, owner_id, source, url, canonical_url, title, company, location, employment_type,
	workplace_type, salary_text, description_text, requirements, nice_to_have, responsibilities, benefits,
	extra_info, language, posted_at, apply_url, detection, confidence, captured_at, status, applied_at,
	notes, deadline, edited_fields, created_at, updated_at`

// summaryColumns read a listing's summary from jobs.listing (unaliased); the last one is the
// origin of the newest status change, the one that set the current status (index
// listing_status_change_listing).
const summaryColumns = `id, source, url, title, company, location, workplace_type, status, applied_at, deadline,
	created_at, updated_at,
	COALESCE((SELECT c.origin FROM jobs.listing_status_change c WHERE c.listing_id = jobs.listing.id
		ORDER BY c.recorded_at DESC, c.id DESC LIMIT 1), 'manual')`

func scanListing(row pgx.Row) (domain.Listing, error) {
	var (
		l                                                    domain.Listing
		status                                               string
		requirements, niceToHave, responsibilities, benefits []byte
		extraInfo                                            []byte
	)
	err := row.Scan(&l.ID, &l.OwnerID, &l.Source, &l.URL, &l.CanonicalURL, &l.Title, &l.Company, &l.Location,
		&l.EmploymentType, &l.WorkplaceType, &l.SalaryText, &l.DescriptionText, &requirements, &niceToHave,
		&responsibilities, &benefits, &extraInfo, &l.Language, &l.PostedAt, &l.ApplyURL, &l.Detection,
		&l.Confidence, &l.CapturedAt, &status, &l.AppliedAt, &l.Notes, &l.Deadline, &l.EditedFields,
		&l.CreatedAt, &l.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Listing{}, ErrNotFound
	}
	if err != nil {
		return domain.Listing{}, fmt.Errorf("read listing: %w", err)
	}
	l.Status = domain.Status(status)
	for _, list := range []struct {
		raw []byte
		dst *[]string
	}{{requirements, &l.Requirements}, {niceToHave, &l.NiceToHave}, {responsibilities, &l.Responsibilities}, {benefits, &l.Benefits}} {
		if err := json.Unmarshal(list.raw, list.dst); err != nil {
			return domain.Listing{}, fmt.Errorf("read listing sections: %w", err)
		}
	}
	if err := json.Unmarshal(extraInfo, &l.ExtraInfo); err != nil {
		return domain.Listing{}, fmt.Errorf("read listing extra info: %w", err)
	}
	l.CapturedAt, l.CreatedAt, l.UpdatedAt = l.CapturedAt.UTC(), l.CreatedAt.UTC(), l.UpdatedAt.UTC()
	l.PostedAt, l.AppliedAt, l.Deadline = utc(l.PostedAt), utc(l.AppliedAt), utc(l.Deadline)
	if l.EditedFields == nil {
		l.EditedFields = []string{}
	}
	return l, nil
}

func scanSummary(row pgx.Row) (domain.Summary, error) {
	var (
		s              domain.Summary
		status, origin string
	)
	err := row.Scan(&s.ID, &s.Source, &s.URL, &s.Title, &s.Company, &s.Location, &s.WorkplaceType, &status,
		&s.AppliedAt, &s.Deadline, &s.CreatedAt, &s.UpdatedAt, &origin)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Summary{}, ErrNotFound
	}
	if err != nil {
		return domain.Summary{}, fmt.Errorf("read listing: %w", err)
	}
	s.Status, s.StatusOrigin = domain.Status(status), domain.StatusOrigin(origin).OrManual()
	s.CreatedAt, s.UpdatedAt = s.CreatedAt.UTC(), s.UpdatedAt.UTC()
	s.AppliedAt, s.Deadline = utc(s.AppliedAt), utc(s.Deadline)
	return s, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// Listing implements Store.
func (s *Postgres) Listing(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	return scanListing(s.pool.QueryRow(ctx, `SELECT `+listingColumns+` FROM jobs.listing WHERE id = $1 AND owner_id = $2`, id, ownerID))
}

// History implements Store.
func (s *Postgres) History(ctx context.Context, ownerID, listingID uuid.UUID) ([]domain.StatusChange, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, listing_id, owner_id, COALESCE(from_status, ''), to_status, at, recorded_at, origin
		FROM jobs.listing_status_change WHERE listing_id = $1 AND owner_id = $2 ORDER BY recorded_at, id`, listingID, ownerID)
	if err != nil {
		return nil, fmt.Errorf("read status history: %w", err)
	}
	defer rows.Close()
	out := []domain.StatusChange{}
	for rows.Next() {
		var (
			c                domain.StatusChange
			from, to, origin string
		)
		if err := rows.Scan(&c.ID, &c.ListingID, &c.OwnerID, &from, &to, &c.At, &c.RecordedAt, &origin); err != nil {
			return nil, fmt.Errorf("read status history: %w", err)
		}
		c.From, c.To, c.Origin = domain.Status(from), domain.Status(to), domain.StatusOrigin(origin).OrManual()
		c.At, c.RecordedAt = c.At.UTC(), c.RecordedAt.UTC()
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read status history: %w", err)
	}
	return out, nil
}

// ListSummaries implements Store.
func (s *Postgres) ListSummaries(ctx context.Context, ownerID uuid.UUID, f Filter, before *paging.Cursor, limit int) ([]domain.Summary, error) {
	where := []string{"owner_id = $1"}
	args := []any{ownerID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if len(f.Statuses) > 0 {
		statuses := make([]string, 0, len(f.Statuses))
		for _, st := range f.Statuses {
			statuses = append(statuses, string(st))
		}
		where = append(where, "status = ANY("+arg(statuses)+"::text[])")
	}
	for _, word := range f.Words {
		where = append(where, "search_text LIKE "+arg(textsearch.LikePattern(word))+` ESCAPE '\'`)
	}
	if before != nil {
		where = append(where, "(created_at, id) < ("+arg(before.Time)+"::timestamptz, "+arg(before.ID)+"::uuid)")
	}
	sql := `SELECT ` + summaryColumns + ` FROM jobs.listing WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY created_at DESC, id DESC LIMIT ` + arg(limit)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list listings: %w", err)
	}
	defer rows.Close()
	out := []domain.Summary{}
	for rows.Next() {
		sum, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list listings: %w", err)
	}
	return out, nil
}

const byKeys = ` FROM jobs.listing WHERE owner_id = $1 AND id <> $4
	AND (dedupe_key = ANY($2::text[]) OR url_key = ANY($2::text[]) OR canonical_key = ANY($2::text[]))
	ORDER BY (dedupe_key IS NOT DISTINCT FROM $3) DESC, created_at, id LIMIT 1`

// FindByKeys implements Store.
func (s *Postgres) FindByKeys(ctx context.Context, ownerID uuid.UUID, keys []string, prefer string) (domain.Summary, error) {
	if len(keys) == 0 {
		return domain.Summary{}, ErrNotFound
	}
	return scanSummary(s.pool.QueryRow(ctx, `SELECT `+summaryColumns+byKeys, ownerID, keys, prefer, uuid.Nil))
}

// InTx implements Store.
func (s *Postgres) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	return database.InTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, pgTx{tx: tx, audit: s.audit, notifier: s.notifier})
	})
}

type pgTx struct {
	tx       pgx.Tx
	audit    *audit.Writer
	notifier *notifications.Notifier
}

func (t pgTx) ListingForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	return scanListing(t.tx.QueryRow(ctx, `SELECT `+listingColumns+` FROM jobs.listing WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID))
}

func (t pgTx) FindByKeysForUpdate(ctx context.Context, ownerID uuid.UUID, keys []string, prefer string, exclude uuid.UUID) (domain.Listing, error) {
	if len(keys) == 0 {
		return domain.Listing{}, ErrNotFound
	}
	return scanListing(t.tx.QueryRow(ctx, `SELECT `+listingColumns+byKeys+` FOR UPDATE`, ownerID, keys, prefer, exclude))
}

// row is a listing as its columns are written.
type row struct {
	derived                                              domain.Derived
	requirements, niceToHave, responsibilities, benefits []byte
	extraInfo                                            []byte
}

func toRow(l domain.Listing) (row, error) {
	r := row{derived: l.Derived()}
	var err error
	for _, x := range []struct {
		dst *[]byte
		v   any
	}{
		{&r.requirements, orEmpty(l.Requirements)}, {&r.niceToHave, orEmpty(l.NiceToHave)},
		{&r.responsibilities, orEmpty(l.Responsibilities)}, {&r.benefits, orEmpty(l.Benefits)},
		{&r.extraInfo, orEmptyInfo(l.ExtraInfo)},
	} {
		if *x.dst, err = json.Marshal(x.v); err != nil {
			return row{}, fmt.Errorf("write listing: %w", err)
		}
	}
	return r, nil
}

func orEmpty(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func orEmptyInfo(items []domain.ExtraInfo) []domain.ExtraInfo {
	if items == nil {
		return []domain.ExtraInfo{}
	}
	return items
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (t pgTx) InsertListing(ctx context.Context, l domain.Listing) error {
	r, err := toRow(l)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO jobs.listing (id, owner_id, source, url, canonical_url, url_key, canonical_key,
		dedupe_key, title, company, location, employment_type, workplace_type, salary_text, description_text,
		requirements, nice_to_have, responsibilities, benefits, extra_info, language, posted_at, apply_url, detection,
		confidence, captured_at, status, applied_at, notes, deadline, edited_fields, search_text, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
		$23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34)`,
		l.ID, l.OwnerID, l.Source, l.URL, l.CanonicalURL, nullable(r.derived.URLKey), nullable(r.derived.CanonicalKey),
		nullable(r.derived.DedupeKey), l.Title, l.Company, l.Location, l.EmploymentType, l.WorkplaceType, l.SalaryText,
		l.DescriptionText, r.requirements, r.niceToHave, r.responsibilities, r.benefits, r.extraInfo, l.Language,
		l.PostedAt, l.ApplyURL, l.Detection, l.Confidence, l.CapturedAt, string(l.Status), l.AppliedAt, l.Notes,
		l.Deadline, orEmpty(l.EditedFields), r.derived.SearchText, l.CreatedAt, l.UpdatedAt)
	if database.IsUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("insert listing: %w", err)
	}
	return nil
}

func (t pgTx) UpdateListing(ctx context.Context, l domain.Listing) error {
	r, err := toRow(l)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, `UPDATE jobs.listing SET source = $3, url = $4, canonical_url = $5, url_key = $6,
		canonical_key = $7, dedupe_key = $8, title = $9, company = $10, location = $11, employment_type = $12,
		workplace_type = $13, salary_text = $14, description_text = $15, requirements = $16, nice_to_have = $17,
		responsibilities = $18, benefits = $19, extra_info = $20, language = $21, posted_at = $22, apply_url = $23,
		detection = $24, confidence = $25, captured_at = $26, status = $27, applied_at = $28, notes = $29,
		deadline = $30, edited_fields = $31, search_text = $32, updated_at = $33
		WHERE id = $1 AND owner_id = $2`,
		l.ID, l.OwnerID, l.Source, l.URL, l.CanonicalURL, nullable(r.derived.URLKey), nullable(r.derived.CanonicalKey),
		nullable(r.derived.DedupeKey), l.Title, l.Company, l.Location, l.EmploymentType, l.WorkplaceType, l.SalaryText,
		l.DescriptionText, r.requirements, r.niceToHave, r.responsibilities, r.benefits, r.extraInfo, l.Language,
		l.PostedAt, l.ApplyURL, l.Detection, l.Confidence, l.CapturedAt, string(l.Status), l.AppliedAt, l.Notes,
		l.Deadline, orEmpty(l.EditedFields), r.derived.SearchText, l.UpdatedAt)
	if database.IsUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("update listing: %w", err)
	}
	return nil
}

func (t pgTx) InsertStatusChange(ctx context.Context, c domain.StatusChange) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO jobs.listing_status_change (id, listing_id, owner_id, from_status, to_status, at, recorded_at, origin)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		c.ID, c.ListingID, c.OwnerID, nullable(string(c.From)), string(c.To), c.At, c.RecordedAt, string(c.Origin.OrManual()))
	if err != nil {
		return fmt.Errorf("insert status change: %w", err)
	}
	return nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
