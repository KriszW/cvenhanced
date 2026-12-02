package store

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/KriszW/cvenhanced/service/idp/internal/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const runtimeRole = "idp_runtime"

// PostgresStore backs Store with PostgreSQL 18 using restricted role idp_runtime.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// MigrateAndOpen runs Goose migrations under the schema owner role, then opens the restricted
// idp_runtime pool for all runtime queries.
func MigrateAndOpen(ctx context.Context, databaseURL string) (*PostgresStore, func(), error) {
	migrateCfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("parse database url: %w", err)
	}
	db := stdlib.OpenDB(*migrateCfg)
	defer func() { _ = db.Close() }()

	if _, err := db.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS idp"); err != nil {
		return nil, nil, fmt.Errorf("ensure idp schema: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithTableName("idp.goose_db_version"))
	if err != nil {
		return nil, nil, fmt.Errorf("goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return nil, nil, fmt.Errorf("migrate idp schema: %w", err)
	}

	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("parse pool url: %w", err)
	}
	poolCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if _, err := conn.Exec(ctx, "SET ROLE "+runtimeRole); err != nil {
			return fmt.Errorf("switch to %s: %w", runtimeRole, err)
		}
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("open idp pool: %w", err)
	}
	return &PostgresStore{pool: pool}, pool.Close, nil
}

// NewPostgresFromPool builds a PostgresStore from an existing pool (intended for tests).
func NewPostgresFromPool(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// Ping checks connectivity to PostgreSQL under idp_runtime.
func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// EnsureSigningKey returns the active RS256 signing key or generates one atomically under an advisory lock.
func (s *PostgresStore) EnsureSigningKey(ctx context.Context, now time.Time) (SigningKey, error) {
	if key, found, err := s.latestActiveKey(ctx); err != nil || found {
		return key, err
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return SigningKey{}, fmt.Errorf("generate rs256 key: %w", err)
	}
	var kidBuf [8]byte
	if _, err := rand.Read(kidBuf[:]); err != nil {
		return SigningKey{}, err
	}
	kid := "idp-" + hex.EncodeToString(kidBuf[:])
	privBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return SigningKey{}, err
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privBytes}))
	pubJWK := PublicJWK{
		Kty: "RSA", Use: "sig", Alg: "RS256", Kid: kid,
		N: base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
		E: base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
	}
	pubJSON, err := json.Marshal(pubJWK)
	if err != nil {
		return SigningKey{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SigningKey{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize concurrent initial startups so every instance converges on the same signing key.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(70647001)"); err != nil {
		return SigningKey{}, err
	}
	var existingKid, existingPEM string
	var existingJWK []byte
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT kid, private_key_pem, public_jwk, created_at
		FROM idp.signing_keys
		WHERE active = TRUE
		ORDER BY created_at DESC
		LIMIT 1
	`).Scan(&existingKid, &existingPEM, &existingJWK, &createdAt)
	if err == nil {
		return parseStoredKey(existingKid, existingPEM, existingJWK, true, createdAt)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return SigningKey{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO idp.signing_keys (kid, private_key_pem, public_jwk, active, created_at)
		VALUES ($1, $2, $3, TRUE, $4)
	`, kid, privPEM, pubJSON, now)
	if err != nil {
		return SigningKey{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SigningKey{}, err
	}
	return SigningKey{Kid: kid, PrivateKey: priv, Public: pubJWK, Active: true, CreatedAt: now}, nil
}

func (s *PostgresStore) latestActiveKey(ctx context.Context) (SigningKey, bool, error) {
	var kid, privPEM string
	var pubRaw []byte
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT kid, private_key_pem, public_jwk, created_at
		FROM idp.signing_keys
		WHERE active = TRUE
		ORDER BY created_at DESC
		LIMIT 1
	`).Scan(&kid, &privPEM, &pubRaw, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return SigningKey{}, false, nil
	}
	if err != nil {
		return SigningKey{}, false, err
	}
	k, err := parseStoredKey(kid, privPEM, pubRaw, true, createdAt)
	if err != nil {
		return SigningKey{}, false, err
	}
	return k, true, nil
}

func parseStoredKey(kid, privPEM string, pubRaw []byte, active bool, createdAt time.Time) (SigningKey, error) {
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		return SigningKey{}, errors.New("stored signing key is not PEM")
	}
	var priv *rsa.PrivateKey
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		var ok bool
		priv, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return SigningKey{}, errors.New("stored signing key is not RSA")
		}
	} else {
		priv, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return SigningKey{}, fmt.Errorf("parse private key: %w", err)
		}
	}
	var jwk PublicJWK
	if err := json.Unmarshal(pubRaw, &jwk); err != nil {
		return SigningKey{}, fmt.Errorf("parse public jwk: %w", err)
	}
	return SigningKey{Kid: kid, PrivateKey: priv, Public: jwk, Active: active, CreatedAt: createdAt}, nil
}

// ListPublicJWKs returns active public JWKs ordered newest-first.
func (s *PostgresStore) ListPublicJWKs(ctx context.Context) ([]PublicJWK, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT public_jwk
		FROM idp.signing_keys
		WHERE active = TRUE
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []PublicJWK
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var jwk PublicJWK
		if err := json.Unmarshal(raw, &jwk); err != nil {
			return nil, err
		}
		keys = append(keys, jwk)
	}
	return keys, rows.Err()
}

// UpsertClient creates or updates a registered confidential OIDC client.
func (s *PostgresStore) UpsertClient(ctx context.Context, c Client, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO idp.clients (client_id, client_secret_hash, redirect_uris, post_logout_redirect_uris, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT (client_id) DO UPDATE SET
			client_secret_hash = EXCLUDED.client_secret_hash,
			redirect_uris = EXCLUDED.redirect_uris,
			post_logout_redirect_uris = EXCLUDED.post_logout_redirect_uris,
			updated_at = EXCLUDED.updated_at
	`, c.ClientID, c.ClientSecretHash, nonNil(c.RedirectURIs), nonNil(c.PostLogoutRedirectURIs), now)
	return err
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// ClientByID returns a registered client by ID.
func (s *PostgresStore) ClientByID(ctx context.Context, clientID string) (Client, error) {
	var c Client
	err := s.pool.QueryRow(ctx, `
		SELECT client_id, client_secret_hash, redirect_uris, post_logout_redirect_uris
		FROM idp.clients
		WHERE client_id = $1
	`, clientID).Scan(&c.ClientID, &c.ClientSecretHash, &c.RedirectURIs, &c.PostLogoutRedirectURIs)
	if errors.Is(err, pgx.ErrNoRows) {
		return Client{}, ErrNotFound
	}
	return c, err
}

// UserCount returns the count of registered IdP accounts.
func (s *PostgresStore) UserCount(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM idp.users`).Scan(&count)
	return count, err
}

// CreateInitialAdmin creates the first administrator account inside an exclusive table lock.
func (s *PostgresStore) CreateInitialAdmin(ctx context.Context, u User) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Prevent concurrent requests from racing past first-run setup.
	if _, err := tx.Exec(ctx, `LOCK TABLE idp.users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return User{}, err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM idp.users`).Scan(&count); err != nil {
		return User{}, err
	}
	if count > 0 {
		return User{}, ErrAdminExists
	}
	if err := insertUser(ctx, tx, u); err != nil {
		return User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return u, nil
}

// CreateUser inserts a new IdP user account.
func (s *PostgresStore) CreateUser(ctx context.Context, u User) (User, error) {
	if err := insertUser(ctx, s.pool, u); err != nil {
		return User{}, err
	}
	return u, nil
}

type queryExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

func insertUser(ctx context.Context, qe queryExecer, u User) error {
	_, err := qe.Exec(ctx, `
		INSERT INTO idp.users (id, username, username_norm, display_name, email, password_hash, groups, roles, is_admin, disabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, u.ID, u.Username, NormalizeUsername(u.Username), u.DisplayName, u.Email, u.PasswordHash, nonNil(u.Groups), nonNil(u.Roles), u.IsAdmin, u.Disabled, u.CreatedAt, u.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrUsernameTaken
	}
	return err
}

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.PasswordHash, &u.Groups, &u.Roles, &u.IsAdmin, &u.Disabled, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// UserByUsername retrieves a user case-insensitively by username.
func (s *PostgresStore) UserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, display_name, email, password_hash, groups, roles, is_admin, disabled, created_at, updated_at
		FROM idp.users
		WHERE username_norm = $1
	`, NormalizeUsername(username)))
}

// UserByID loads a user by UUID.
func (s *PostgresStore) UserByID(ctx context.Context, id uuid.UUID) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, display_name, email, password_hash, groups, roles, is_admin, disabled, created_at, updated_at
		FROM idp.users
		WHERE id = $1
	`, id))
}

// ListUsers returns all users ordered by creation timestamp.
func (s *PostgresStore) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, display_name, email, password_hash, groups, roles, is_admin, disabled, created_at, updated_at
		FROM idp.users
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.PasswordHash, &u.Groups, &u.Roles, &u.IsAdmin, &u.Disabled, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UpdatePassword stores a new Argon2id password hash for userID.
func (s *PostgresStore) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE idp.users
		SET password_hash = $2, updated_at = $3
		WHERE id = $1
	`, userID, passwordHash, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetUserDisabled enables or disables user login for userID.
func (s *PostgresStore) SetUserDisabled(ctx context.Context, userID uuid.UUID, disabled bool, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE idp.users
		SET disabled = $2, updated_at = $3
		WHERE id = $1
	`, userID, disabled, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateSession persists a browser SSO session row.
func (s *PostgresStore) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO idp.sessions (id, token_hash, user_id, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)
	`, sess.ID, sess.TokenHash, sess.UserID, sess.CreatedAt, sess.ExpiresAt)
	return err
}

// SessionByTokenHash returns an unrevoked, unexpired browser session paired with an enabled user.
func (s *PostgresStore) SessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (Session, User, error) {
	var sess Session
	var u User
	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.token_hash, s.user_id, s.created_at, s.expires_at, s.revoked_at,
		       u.id, u.username, u.display_name, u.email, u.password_hash, u.groups, u.roles, u.is_admin, u.disabled, u.created_at, u.updated_at
		FROM idp.sessions s
		JOIN idp.users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > $2
		  AND u.disabled = FALSE
	`, tokenHash, now).Scan(
		&sess.ID, &sess.TokenHash, &sess.UserID, &sess.CreatedAt, &sess.ExpiresAt, &sess.RevokedAt,
		&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.PasswordHash, &u.Groups, &u.Roles, &u.IsAdmin, &u.Disabled, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, User{}, ErrNotFound
	}
	return sess, u, err
}

// RevokeSessionByTokenHash revokes a single browser SSO session.
func (s *PostgresStore) RevokeSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE idp.sessions
		SET revoked_at = $2
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash, now)
	return err
}

// RevokeUserSessions revokes all active browser sessions belonging to userID.
func (s *PostgresStore) RevokeUserSessions(ctx context.Context, userID uuid.UUID, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE idp.sessions
		SET revoked_at = $2
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID, now)
	return err
}

// CreateAuthCode inserts a hashed authorization code record.
func (s *PostgresStore) CreateAuthCode(ctx context.Context, code AuthCode) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO idp.authorization_codes (code_hash, client_id, user_id, redirect_uri, scope, nonce, code_challenge, code_challenge_method, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, code.CodeHash, code.ClientID, code.UserID, code.RedirectURI, code.Scope, code.Nonce, code.CodeChallenge, code.CodeChallengeMethod, code.CreatedAt, code.ExpiresAt)
	return err
}

// ConsumeAuthCode atomically marks an authorization code used and revokes client+user refresh tokens if replayed.
func (s *PostgresStore) ConsumeAuthCode(ctx context.Context, codeHash []byte, now time.Time) (AuthCode, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AuthCode{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ac AuthCode
	err = tx.QueryRow(ctx, `
		UPDATE idp.authorization_codes
		SET used_at = $2
		WHERE code_hash = $1 AND used_at IS NULL AND expires_at > $2
		RETURNING code_hash, client_id, user_id, redirect_uri, scope, nonce, code_challenge, code_challenge_method, created_at, expires_at, used_at
	`, codeHash, now).Scan(
		&ac.CodeHash, &ac.ClientID, &ac.UserID, &ac.RedirectURI, &ac.Scope, &ac.Nonce,
		&ac.CodeChallenge, &ac.CodeChallengeMethod, &ac.CreatedAt, &ac.ExpiresAt, &ac.UsedAt,
	)
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return AuthCode{}, err
		}
		return ac, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return AuthCode{}, err
	}

	var clientID string
	var userID uuid.UUID
	var usedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT client_id, user_id, used_at
		FROM idp.authorization_codes
		WHERE code_hash = $1
	`, codeHash).Scan(&clientID, &userID, &usedAt)
	if errors.Is(err, pgx.ErrNoRows) || usedAt == nil {
		return AuthCode{}, ErrNotFound
	}
	if err != nil {
		return AuthCode{}, err
	}
	// RFC 6819: revoke refresh tokens issued to this user+client when an auth code is replayed.
	if _, err := tx.Exec(ctx, `
		UPDATE idp.refresh_tokens
		SET revoked_at = $3
		WHERE client_id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, clientID, userID, now); err != nil {
		return AuthCode{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AuthCode{}, err
	}
	return AuthCode{}, ErrCodeUsed
}

// CreateRefreshToken inserts a refresh token in idp.refresh_tokens.
func (s *PostgresStore) CreateRefreshToken(ctx context.Context, rt RefreshToken) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO idp.refresh_tokens (id, family_id, token_hash, client_id, user_id, scope, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, rt.ID, rt.FamilyID, rt.TokenHash, rt.ClientID, rt.UserID, rt.Scope, rt.CreatedAt, rt.ExpiresAt)
	return err
}

// RotateRefreshToken atomically rotates a valid refresh token and revokes its token family on replay.
func (s *PostgresStore) RotateRefreshToken(ctx context.Context, tokenHash, newHash []byte, newID uuid.UUID, newExpiry, now time.Time) (RefreshToken, User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RefreshToken{}, User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev RefreshToken
	err = tx.QueryRow(ctx, `
		UPDATE idp.refresh_tokens
		SET revoked_at = $2
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > $2
		RETURNING id, family_id, token_hash, client_id, user_id, scope, created_at, expires_at, revoked_at
	`, tokenHash, now).Scan(&prev.ID, &prev.FamilyID, &prev.TokenHash, &prev.ClientID, &prev.UserID, &prev.Scope, &prev.CreatedAt, &prev.ExpiresAt, &prev.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		var familyID uuid.UUID
		var revokedAt *time.Time
		checkErr := tx.QueryRow(ctx, `
			SELECT family_id, revoked_at FROM idp.refresh_tokens WHERE token_hash = $1
		`, tokenHash).Scan(&familyID, &revokedAt)
		if errors.Is(checkErr, pgx.ErrNoRows) || revokedAt == nil {
			return RefreshToken{}, User{}, ErrNotFound
		}
		if checkErr != nil {
			return RefreshToken{}, User{}, checkErr
		}
		if _, err := tx.Exec(ctx, `
			UPDATE idp.refresh_tokens SET revoked_at = $2 WHERE family_id = $1 AND revoked_at IS NULL
		`, familyID, now); err != nil {
			return RefreshToken{}, User{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return RefreshToken{}, User{}, err
		}
		return RefreshToken{}, User{}, ErrTokenReused
	}
	if err != nil {
		return RefreshToken{}, User{}, err
	}

	u, err := scanUser(tx.QueryRow(ctx, `
		SELECT id, username, display_name, email, password_hash, groups, roles, is_admin, disabled, created_at, updated_at
		FROM idp.users
		WHERE id = $1
	`, prev.UserID))
	if err != nil {
		return RefreshToken{}, User{}, err
	}
	if u.Disabled {
		return RefreshToken{}, User{}, ErrNotFound
	}

	next := RefreshToken{
		ID: newID, FamilyID: prev.FamilyID, TokenHash: newHash,
		ClientID: prev.ClientID, UserID: prev.UserID, Scope: prev.Scope,
		CreatedAt: now, ExpiresAt: newExpiry,
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO idp.refresh_tokens (id, family_id, token_hash, client_id, user_id, scope, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, next.ID, next.FamilyID, next.TokenHash, next.ClientID, next.UserID, next.Scope, next.CreatedAt, next.ExpiresAt)
	if err != nil {
		return RefreshToken{}, User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RefreshToken{}, User{}, err
	}
	return next, u, nil
}

// RevokeRefreshToken revokes a single refresh token by SHA-256 hash.
func (s *PostgresStore) RevokeRefreshToken(ctx context.Context, tokenHash []byte, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE idp.refresh_tokens
		SET revoked_at = $2
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash, now)
	return err
}

// RevokeUserRefreshTokens revokes all active refresh tokens for userID.
func (s *PostgresStore) RevokeUserRefreshTokens(ctx context.Context, userID uuid.UUID, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE idp.refresh_tokens
		SET revoked_at = $2
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID, now)
	return err
}
