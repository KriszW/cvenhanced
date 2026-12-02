package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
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

const ownerColumns = `id, display_name, locale, locale_saved, created_at, updated_at`

//nolint:gosec // column names, not a credential (G101 reads "token")
const tokenColumns = `id, owner_id, name, token_hash, display_prefix, created_at, last_used_at, revoked_at`

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func scanOwner(row pgx.Row) (domain.Owner, error) {
	var o domain.Owner
	var locale string
	err := row.Scan(&o.ID, &o.DisplayName, &locale, &o.LocaleSaved, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Owner{}, ErrNotFound
	}
	if err != nil {
		return domain.Owner{}, fmt.Errorf("read owner: %w", err)
	}
	o.Locale = domain.Locale(locale)
	o.CreatedAt, o.UpdatedAt = o.CreatedAt.UTC(), o.UpdatedAt.UTC()
	return o, nil
}

func scanToken(row pgx.Row) (domain.Token, error) {
	var t domain.Token
	err := row.Scan(&t.ID, &t.OwnerID, &t.Name, &t.Hash, &t.DisplayPrefix, &t.CreatedAt, &t.LastUsedAt, &t.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Token{}, ErrNotFound
	}
	if err != nil {
		return domain.Token{}, fmt.Errorf("read token: %w", err)
	}
	t.CreatedAt = t.CreatedAt.UTC()
	t.LastUsedAt, t.RevokedAt = utc(t.LastUsedAt), utc(t.RevokedAt)
	return t, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func owner(ctx context.Context, q queryer, lock string) (domain.Owner, error) {
	return scanOwner(q.QueryRow(ctx, `SELECT `+ownerColumns+` FROM identity.owner WHERE singleton`+lock))
}

// Owner implements Store.
func (s *Postgres) Owner(ctx context.Context) (domain.Owner, error) { return owner(ctx, s.pool, "") }

// TokenByHash implements Store.
func (s *Postgres) TokenByHash(ctx context.Context, hash string) (domain.Token, error) {
	return scanToken(s.pool.QueryRow(ctx, `SELECT `+tokenColumns+` FROM identity.personal_access_token WHERE token_hash = $1`, hash))
}

// TouchToken implements Store.
func (s *Postgres) TouchToken(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE identity.personal_access_token SET last_used_at = $2::timestamptz
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at <= $2::timestamptz - $3::interval)`,
		id, at, domain.LastUsedResolution)
	if err != nil {
		return fmt.Errorf("touch token: %w", err)
	}
	return nil
}

// ListTokens implements Store.
func (s *Postgres) ListTokens(ctx context.Context, ownerID uuid.UUID, before *paging.Cursor, limit int) ([]domain.Token, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if before == nil {
		rows, err = s.pool.Query(ctx, `SELECT `+tokenColumns+` FROM identity.personal_access_token
			WHERE owner_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, ownerID, limit)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT `+tokenColumns+` FROM identity.personal_access_token
			WHERE owner_id = $1 AND (created_at, id) < ($2, $3) ORDER BY created_at DESC, id DESC LIMIT $4`,
			ownerID, before.Time, before.ID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	defer rows.Close()
	var out []domain.Token
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	return out, nil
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

func (t pgTx) InsertOwnerIfMissing(ctx context.Context, o domain.Owner) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO identity.owner (id, display_name, locale, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (singleton) DO NOTHING`,
		o.ID, o.DisplayName, string(o.Locale), o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return false, fmt.Errorf("insert owner: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (t pgTx) OwnerForUpdate(ctx context.Context) (domain.Owner, error) {
	return owner(ctx, t.tx, " FOR UPDATE")
}

func (t pgTx) UpdateOwner(ctx context.Context, o domain.Owner) error {
	_, err := t.tx.Exec(ctx, `UPDATE identity.owner SET display_name = $2, locale = $3, locale_saved = $4, updated_at = $5
		WHERE id = $1`, o.ID, o.DisplayName, string(o.Locale), o.LocaleSaved, o.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update owner: %w", err)
	}
	return nil
}

func (t pgTx) InsertToken(ctx context.Context, tok domain.Token) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO identity.personal_access_token
		(id, owner_id, name, token_hash, display_prefix, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		tok.ID, tok.OwnerID, tok.Name, tok.Hash, tok.DisplayPrefix, tok.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert token: %w", err)
	}
	return nil
}

func (t pgTx) TokenForUpdate(ctx context.Context, ownerID, id uuid.UUID) (domain.Token, error) {
	return scanToken(t.tx.QueryRow(ctx, `SELECT `+tokenColumns+` FROM identity.personal_access_token
		WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID))
}

func (t pgTx) RevokeToken(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE identity.personal_access_token SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL`, id, at)
	if err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	return nil
}

func (t pgTx) Audit(ctx context.Context, entry audit.Entry) error {
	return t.audit.Record(ctx, t.tx, entry)
}
