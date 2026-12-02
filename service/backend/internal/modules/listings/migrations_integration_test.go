//go:build integration

package listings_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
)

// The module's migrations create its schema with its own version table, and the restricted app
// role may use the schema but not create in it.
func TestMigrationsCreateTheSchema(t *testing.T) {
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	owner := db.Owner(t)

	var version int64
	if err := owner.QueryRow(ctx, "SELECT max(version_id) FROM goose_listings").Scan(&version); err != nil {
		t.Fatalf("version table goose_listings: %v", err)
	}
	if version < 1 {
		t.Errorf("goose_listings at version %d, want at least 1", version)
	}

	var usage, create bool
	if err := owner.QueryRow(ctx,
		"SELECT has_schema_privilege('app_runtime', 'listings', 'USAGE'), has_schema_privilege('app_runtime', 'listings', 'CREATE')",
	).Scan(&usage, &create); err != nil {
		t.Fatal(err)
	}
	if !usage || create {
		t.Errorf("app_runtime on schema listings: USAGE %v (want true), CREATE %v (want false)", usage, create)
	}

	var role string
	if err := db.Pool.QueryRow(ctx, "SELECT current_user").Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "app_runtime" {
		t.Errorf("the pool runs as %q, want app_runtime", role)
	}
}

// The data fix 00003 clears the run requests of switched-off sources, leaves the others, and is
// safe to run again.
func TestDisabledSourcesDropTheirRunRequests(t *testing.T) {
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	owner := db.Owner(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	if _, err := owner.Exec(ctx, `INSERT INTO listings.source (key, enabled, interval_minutes, next_run_at, run_requested_at,
		created_at, updated_at) VALUES ('off', false, 30, $1, $1, $1, $1), ('on', true, 30, $1, $1, $1, $1)`, now); err != nil {
		t.Fatal(err)
	}
	fix, err := os.ReadFile("migrations/00003_drop_run_requests_of_disabled_sources.sql")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := owner.Exec(ctx, string(fix)); err != nil {
			t.Fatal(err)
		}
	}
	var off, on bool
	if err := owner.QueryRow(ctx, `SELECT
		(SELECT run_requested_at IS NOT NULL FROM listings.source WHERE key = 'off'),
		(SELECT run_requested_at IS NOT NULL FROM listings.source WHERE key = 'on')`).Scan(&off, &on); err != nil {
		t.Fatal(err)
	}
	if off || !on {
		t.Errorf("requested: switched off %v (want false), switched on %v (want true)", off, on)
	}
}
