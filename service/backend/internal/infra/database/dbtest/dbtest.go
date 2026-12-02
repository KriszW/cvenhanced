//go:build integration

// Package dbtest gives integration tests a freshly migrated, throwaway Postgres database.
// Run with: go test -tags integration ./...  (needs a Postgres where the user may create databases)
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// EnvURL points at a server where the user may create databases. The default is the local dev
// database, whose credentials are fixed and not secret.
const EnvURL = "TEST_DATABASE_URL"

const defaultURL = "postgres://app:app@localhost:5432/app?sslmode=disable" //nolint:gosec // throwaway local test database default

type DB struct {
	// OwnerURL connects as the owner (as migrations do); Pool runs as the restricted app role.
	OwnerURL string
	Pool     *pgxpool.Pool
}

// New creates database test_<random>, applies the platform migrations plus sources, and drops
// the database when the test ends.
func New(t *testing.T, sources ...database.MigrationSource) *DB {
	t.Helper()
	ctx := context.Background()

	adminURL := os.Getenv(EnvURL)
	if adminURL == "" {
		adminURL = defaultURL
	}

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to test Postgres (%s); is it running?: %v", redact(adminURL), err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })

	name := "test_" + randomSuffix(t)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}

	ownerURL := withDatabase(t, adminURL, name)
	if err := database.Migrate(ctx, ownerURL, sources, zap.NewNop()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := database.NewPool(ctx, ownerURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	})
	return &DB{OwnerURL: ownerURL, Pool: pool}
}

// Owner opens a connection with the owner's privileges (no SET ROLE).
func (db *DB) Owner(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), db.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func withDatabase(t *testing.T, rawURL, name string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse %s: %v", EnvURL, err)
	}
	u.Path = "/" + name
	return u.String()
}

func redact(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "<invalid url>"
	}
	return u.Redacted()
}

func randomSuffix(t *testing.T) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}
