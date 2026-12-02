package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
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

const (
	mainCVColumns  = `owner_id, document, revision, created_at, updated_at`
	photoColumns   = `id, owner_id, blob_key, content_type, size_bytes, width, height, created_at, retired_at`
	profileColumns = `owner_id, profile, created_at, updated_at`
)

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scanMainCV(row pgx.Row) (domain.MainCV, error) {
	var cv domain.MainCV
	var doc []byte
	err := row.Scan(&cv.OwnerID, &doc, &cv.Revision, &cv.CreatedAt, &cv.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.MainCV{}, ErrNotFound
	}
	if err != nil {
		return domain.MainCV{}, fmt.Errorf("read main CV: %w", err)
	}
	if cv.Document, err = decodeDocument(doc); err != nil {
		return domain.MainCV{}, err
	}
	cv.CreatedAt, cv.UpdatedAt = cv.CreatedAt.UTC(), cv.UpdatedAt.UTC()
	return cv, nil
}

// decodeDocument reads a stored document. Readers accept every schema_version written so far
// (only 1), and normalise, so a document written by an older release reads the same.
func decodeDocument(data []byte) (cvdoc.Document, error) {
	var d cvdoc.Document
	if err := json.Unmarshal(data, &d); err != nil {
		return cvdoc.Document{}, fmt.Errorf("decode CV document: %w", err)
	}
	d.Normalise()
	return d, nil
}

func scanPhoto(row pgx.Row) (domain.Photo, error) {
	var p domain.Photo
	err := row.Scan(&p.ID, &p.OwnerID, &p.BlobKey, &p.ContentType, &p.Size, &p.Width, &p.Height, &p.CreatedAt, &p.RetiredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Photo{}, ErrNotFound
	}
	if err != nil {
		return domain.Photo{}, fmt.Errorf("read photo: %w", err)
	}
	p.CreatedAt = p.CreatedAt.UTC()
	if p.RetiredAt != nil {
		t := p.RetiredAt.UTC()
		p.RetiredAt = &t
	}
	return p, nil
}

func scanProfile(row pgx.Row) (domain.Profile, error) {
	var p domain.Profile
	var data []byte
	err := row.Scan(&p.OwnerID, &data, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Profile{}, ErrNotFound
	}
	if err != nil {
		return domain.Profile{}, fmt.Errorf("read profile: %w", err)
	}
	if err := json.Unmarshal(data, &p.Profile); err != nil {
		return domain.Profile{}, fmt.Errorf("decode profile: %w", err)
	}
	domain.NormaliseProfile(&p.Profile)
	p.CreatedAt, p.UpdatedAt = p.CreatedAt.UTC(), p.UpdatedAt.UTC()
	return p, nil
}

func mainCV(ctx context.Context, q queryer, ownerID uuid.UUID, lock string) (domain.MainCV, error) {
	return scanMainCV(q.QueryRow(ctx, `SELECT `+mainCVColumns+` FROM candidate.main_cv WHERE owner_id = $1`+lock, ownerID))
}

// MainCV implements Store.
func (s *Postgres) MainCV(ctx context.Context, ownerID uuid.UUID) (domain.MainCV, error) {
	return mainCV(ctx, s.pool, ownerID, "")
}

// Photo implements Store.
func (s *Postgres) Photo(ctx context.Context, ownerID, photoID uuid.UUID) (domain.Photo, error) {
	return scanPhoto(s.pool.QueryRow(ctx, `SELECT `+photoColumns+` FROM candidate.cv_photo WHERE id = $1 AND owner_id = $2`, photoID, ownerID))
}

// ListRevisions implements Store. It reads the few fields the list shows, not the documents.
func (s *Postgres) ListRevisions(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.RevisionSummary, error) {
	const columns = `id, revision, COALESCE(document->'basics'->>'name', ''), COALESCE(document->'basics'->>'headline', ''),
		COALESCE(document->'layout'->>'template_id', ''), saved_at, replaced_at`
	var (
		rows pgx.Rows
		err  error
	)
	if before == nil {
		rows, err = s.pool.Query(ctx, `SELECT `+columns+` FROM candidate.cv_revision
			WHERE owner_id = $1 ORDER BY replaced_at DESC, id DESC LIMIT $2`, ownerID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT `+columns+` FROM candidate.cv_revision
			WHERE owner_id = $1 AND (replaced_at, id) < ($2, $3) ORDER BY replaced_at DESC, id DESC LIMIT $4`,
			ownerID, before.Time, before.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list revisions: %w", err)
	}
	defer rows.Close()
	var out []domain.RevisionSummary
	for rows.Next() {
		var r domain.RevisionSummary
		var tpl string
		if err := rows.Scan(&r.ID, &r.Revision, &r.Name, &r.Headline, &tpl, &r.SavedAt, &r.ReplacedAt); err != nil {
			return nil, fmt.Errorf("list revisions: %w", err)
		}
		r.TemplateID = cvdoc.TemplateID(tpl)
		if !r.TemplateID.Valid() {
			r.TemplateID = cvdoc.DefaultTemplate
		}
		r.SavedAt, r.ReplacedAt = r.SavedAt.UTC(), r.ReplacedAt.UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list revisions: %w", err)
	}
	return out, nil
}

// Profile implements Store.
func (s *Postgres) Profile(ctx context.Context, ownerID uuid.UUID) (domain.Profile, error) {
	return scanProfile(s.pool.QueryRow(ctx, `SELECT `+profileColumns+` FROM candidate.application_profile WHERE owner_id = $1`, ownerID))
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

func (t pgTx) MainCVForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.MainCV, error) {
	return mainCV(ctx, t.tx, ownerID, " FOR UPDATE")
}

func (t pgTx) InsertMainCV(ctx context.Context, cv domain.MainCV) error {
	doc, err := json.Marshal(cv.Document)
	if err != nil {
		return fmt.Errorf("encode CV document: %w", err)
	}
	tag, err := t.tx.Exec(ctx, `INSERT INTO candidate.main_cv (`+mainCVColumns+`) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (owner_id) DO NOTHING`, cv.OwnerID, doc, cv.Revision, cv.CreatedAt, cv.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert main CV: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

func (t pgTx) UpdateMainCV(ctx context.Context, cv domain.MainCV) error {
	doc, err := json.Marshal(cv.Document)
	if err != nil {
		return fmt.Errorf("encode CV document: %w", err)
	}
	_, err = t.tx.Exec(ctx, `UPDATE candidate.main_cv SET document = $2, revision = $3, updated_at = $4 WHERE owner_id = $1`,
		cv.OwnerID, doc, cv.Revision, cv.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update main CV: %w", err)
	}
	return nil
}

func (t pgTx) InsertRevision(ctx context.Context, r domain.Revision) error {
	doc, err := json.Marshal(r.Document)
	if err != nil {
		return fmt.Errorf("encode CV document: %w", err)
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO candidate.cv_revision (id, owner_id, revision, document, saved_at, replaced_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, r.ID, r.OwnerID, r.Revision, doc, r.SavedAt, r.ReplacedAt)
	if err != nil {
		return fmt.Errorf("insert revision: %w", err)
	}
	return nil
}

func (t pgTx) Revision(ctx context.Context, ownerID, id uuid.UUID) (domain.Revision, error) {
	var r domain.Revision
	var doc []byte
	err := t.tx.QueryRow(ctx, `SELECT id, owner_id, revision, document, saved_at, replaced_at FROM candidate.cv_revision
		WHERE id = $1 AND owner_id = $2`, id, ownerID).Scan(&r.ID, &r.OwnerID, &r.Revision, &doc, &r.SavedAt, &r.ReplacedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Revision{}, ErrNotFound
	}
	if err != nil {
		return domain.Revision{}, fmt.Errorf("read revision: %w", err)
	}
	if r.Document, err = decodeDocument(doc); err != nil {
		return domain.Revision{}, err
	}
	r.SavedAt, r.ReplacedAt = r.SavedAt.UTC(), r.ReplacedAt.UTC()
	return r, nil
}

func (t pgTx) PhotoExists(ctx context.Context, ownerID, photoID uuid.UUID) (bool, error) {
	var exists bool
	err := t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM candidate.cv_photo WHERE id = $1 AND owner_id = $2)`, photoID, ownerID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("find photo: %w", err)
	}
	return exists, nil
}

func (t pgTx) InsertPhoto(ctx context.Context, p domain.Photo) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO candidate.cv_photo (`+photoColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		p.ID, p.OwnerID, p.BlobKey, p.ContentType, p.Size, p.Width, p.Height, p.CreatedAt, p.RetiredAt)
	if err != nil {
		return fmt.Errorf("insert photo: %w", err)
	}
	return nil
}

func (t pgTx) RetirePhotos(ctx context.Context, ownerID, keep uuid.UUID, at time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE candidate.cv_photo SET retired_at = $3 WHERE owner_id = $1 AND id <> $2 AND retired_at IS NULL`,
		ownerID, keep, at)
	if err != nil {
		return fmt.Errorf("retire photos: %w", err)
	}
	return nil
}

func (t pgTx) ProfileForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.Profile, error) {
	return scanProfile(t.tx.QueryRow(ctx, `SELECT `+profileColumns+` FROM candidate.application_profile WHERE owner_id = $1 FOR UPDATE`, ownerID))
}

func (t pgTx) UpsertProfile(ctx context.Context, p domain.Profile) error {
	data, err := json.Marshal(p.Profile)
	if err != nil {
		return fmt.Errorf("encode profile: %w", err)
	}
	_, err = t.tx.Exec(ctx, `INSERT INTO candidate.application_profile (`+profileColumns+`) VALUES ($1, $2, $3, $4)
		ON CONFLICT (owner_id) DO UPDATE SET profile = EXCLUDED.profile, updated_at = EXCLUDED.updated_at`,
		p.OwnerID, data, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("save profile: %w", err)
	}
	return nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
