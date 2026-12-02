package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Sessions implements oidclogin.SessionStore on PostgreSQL (table identity.session).
type Sessions struct {
	pool *pgxpool.Pool
}

var _ oidclogin.SessionStore = (*Sessions)(nil)

// NewSessions returns the PostgreSQL session store on the app's pool (role app_runtime).
func NewSessions(pool *pgxpool.Pool) *Sessions {
	return &Sessions{pool: pool}
}

const sessionColumns = `id, subject, username, display_name, roles, refresh_token_hash,
	provider_refresh_token, created_at, last_refreshed_at, idle_expires_at,
	absolute_expires_at, revoked_at, revoke_reason`

// CreateSession inserts s into identity.session.
func (st *Sessions) CreateSession(ctx context.Context, s oidclogin.Session) error {
	_, err := st.pool.Exec(ctx, `INSERT INTO identity.session (`+sessionColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		s.ID, s.Subject, s.Username, s.DisplayName, nonNilRoles(s.Roles), s.RefreshTokenHash,
		s.ProviderRefreshToken, s.CreatedAt.UTC(), s.LastRefreshedAt.UTC(), s.IdleExpiresAt.UTC(),
		s.AbsoluteExpiresAt.UTC(), utc(s.RevokedAt), textOrNull(s.RevokeReason))
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// SessionByID returns the session for id, or found=false when unknown or malformed.
func (st *Sessions) SessionByID(ctx context.Context, id string) (oidclogin.Session, bool, error) {
	if !isUUID(id) {
		return oidclogin.Session{}, false, nil
	}
	return st.one(ctx, `SELECT `+sessionColumns+` FROM identity.session WHERE id = $1`, id)
}

// SessionByRefreshHash returns the session whose refresh token hash equals hash.
func (st *Sessions) SessionByRefreshHash(ctx context.Context, hash []byte) (oidclogin.Session, bool, error) {
	if len(hash) == 0 {
		return oidclogin.Session{}, false, nil
	}
	return st.one(ctx, `SELECT `+sessionColumns+` FROM identity.session WHERE refresh_token_hash = $1`, hash)
}

// UpdateSession stores the result of a refresh for an active (unrevoked) session. ID, Subject,
// CreatedAt, AbsoluteExpiresAt and revocation fields are never modified.
func (st *Sessions) UpdateSession(ctx context.Context, s oidclogin.Session) error {
	if !isUUID(s.ID) {
		return nil
	}
	_, err := st.pool.Exec(ctx, `UPDATE identity.session SET
			username = $2,
			display_name = $3,
			roles = $4,
			provider_refresh_token = $5,
			last_refreshed_at = $6,
			idle_expires_at = $7
		WHERE id = $1 AND revoked_at IS NULL`,
		s.ID, s.Username, s.DisplayName, nonNilRoles(s.Roles), s.ProviderRefreshToken,
		s.LastRefreshedAt.UTC(), s.IdleExpiresAt.UTC())
	if err != nil {
		return fmt.Errorf("update session: %w", err)
	}
	return nil
}

// RevokeSession marks the session revoked unless it has already been revoked.
func (st *Sessions) RevokeSession(ctx context.Context, id, reason string, at time.Time) error {
	if !isUUID(id) {
		return nil
	}
	_, err := st.pool.Exec(ctx, `UPDATE identity.session SET revoked_at = $2, revoke_reason = $3
		WHERE id = $1 AND revoked_at IS NULL`, id, at.UTC(), reason)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (st *Sessions) one(ctx context.Context, sql string, arg any) (oidclogin.Session, bool, error) {
	var (
		s            oidclogin.Session
		revokeReason *string
	)
	err := st.pool.QueryRow(ctx, sql, arg).Scan(
		&s.ID, &s.Subject, &s.Username, &s.DisplayName, &s.Roles, &s.RefreshTokenHash,
		&s.ProviderRefreshToken, &s.CreatedAt, &s.LastRefreshedAt, &s.IdleExpiresAt,
		&s.AbsoluteExpiresAt, &s.RevokedAt, &revokeReason,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return oidclogin.Session{}, false, nil
	}
	if err != nil {
		return oidclogin.Session{}, false, fmt.Errorf("read session: %w", err)
	}
	if revokeReason != nil {
		s.RevokeReason = *revokeReason
	}
	if s.Roles == nil {
		s.Roles = []string{}
	}
	s.CreatedAt = s.CreatedAt.UTC()
	s.LastRefreshedAt = s.LastRefreshedAt.UTC()
	s.IdleExpiresAt = s.IdleExpiresAt.UTC()
	s.AbsoluteExpiresAt = s.AbsoluteExpiresAt.UTC()
	s.RevokedAt = utc(s.RevokedAt)
	return s, true, nil
}

func nonNilRoles(r []string) []string {
	if r == nil {
		return []string{}
	}
	return r
}

func textOrNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func isUUID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}
