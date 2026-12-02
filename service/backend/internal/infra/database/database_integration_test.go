//go:build integration

package database_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

func TestMigrationsAreIdempotentAndTracked(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()

	// A second run must be a no-op.
	if err := database.Migrate(ctx, db.OwnerURL, nil, zap.NewNop()); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	var version int64
	if err := db.Owner(t).QueryRow(ctx, "SELECT max(version_id) FROM goose_platform").Scan(&version); err != nil {
		t.Fatal(err)
	}
	// At least: the previous release's copy of this test also runs on newer migrations.
	if version < 2 {
		t.Errorf("platform version = %d, want at least 2", version)
	}
}

func migrationSource(name string, files map[string]string) database.MigrationSource {
	fsys := fstest.MapFS{}
	for file, sql := range files {
		fsys[file] = &fstest.MapFile{Data: []byte(sql)}
	}
	return database.MigrationSource{Name: name, FS: fsys}
}

// A restart during a deploy can start a second migrator.
func TestTwoMigratorsAtOnceApplyEachMigrationOnce(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	first := `-- +goose Up
SELECT 1;
-- +goose Down
SELECT 1;
`
	// The version table must exist already, or goose's retry on creating it hides the race.
	if err := database.Migrate(ctx, db.OwnerURL, []database.MigrationSource{
		migrationSource("concurrent", map[string]string{"00001_first.sql": first}),
	}, zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	source := migrationSource("concurrent", map[string]string{"00001_first.sql": first, "00002_slow.sql": `-- +goose Up
SELECT pg_sleep(0.3);
CREATE TABLE concurrent_probe (id INT);
-- +goose Down
DROP TABLE concurrent_probe;
`})

	results := make(chan error, 2)
	for range 2 {
		go func() {
			results <- database.Migrate(ctx, db.OwnerURL, []database.MigrationSource{source}, zap.NewNop())
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("migrate: %v", err)
		}
	}

	var applied int
	if err := db.Owner(t).QueryRow(ctx,
		"SELECT count(*) FROM goose_concurrent WHERE version_id = 2 AND is_applied").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Errorf("applied %d times, want 1", applied)
	}
}

// A rollback starts the previous binary on a schema one release ahead.
func TestAnOlderBinaryStartsOnANewerSchema(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	first := `-- +goose Up
CREATE TABLE rollback_probe (id INT);
-- +goose Down
DROP TABLE rollback_probe;
`
	second := `-- +goose Up
ALTER TABLE rollback_probe ADD COLUMN note TEXT;
-- +goose Down
ALTER TABLE rollback_probe DROP COLUMN note;
`
	newer := migrationSource("rollback", map[string]string{"00001_first.sql": first, "00002_second.sql": second})
	older := migrationSource("rollback", map[string]string{"00001_first.sql": first})

	if err := database.Migrate(ctx, db.OwnerURL, []database.MigrationSource{newer}, zap.NewNop()); err != nil {
		t.Fatalf("newer: %v", err)
	}
	if err := database.Migrate(ctx, db.OwnerURL, []database.MigrationSource{older}, zap.NewNop()); err != nil {
		t.Fatalf("older on the newer schema: %v", err)
	}

	var column string
	if err := db.Owner(t).QueryRow(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_name = 'rollback_probe' AND column_name = 'note'`).Scan(&column); err != nil {
		t.Fatalf("the rollback touched the schema: %v", err)
	}
}

func TestAppPoolRunsAsRestrictedRole(t *testing.T) {
	db := dbtest.New(t)

	var role string
	if err := db.Pool.QueryRow(context.Background(), "SELECT current_user").Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != database.AppRole {
		t.Errorf("current_user = %q, want %q", role, database.AppRole)
	}
}

func TestMonitorRoleSeesStatisticsButNoTables(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()

	var canLogin, monitor, auditLog bool
	err := db.Owner(t).QueryRow(ctx, `
		SELECT rolcanlogin,
		       pg_has_role('app_monitor', 'pg_monitor', 'MEMBER'),
		       has_table_privilege('app_monitor', 'audit_log', 'SELECT')
		FROM pg_roles WHERE rolname = 'app_monitor'`).Scan(&canLogin, &monitor, &auditLog)
	if err != nil {
		t.Fatal(err)
	}
	if !canLogin || !monitor {
		t.Errorf("app_monitor: login %v, pg_monitor %v; want both", canLogin, monitor)
	}
	if auditLog {
		t.Error("app_monitor can read audit_log")
	}
}

func TestInTxCommitsAndRunsAfterCommitHooks(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	createScratchTable(t, db)

	hooks := 0
	err := database.InTx(ctx, db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		database.AfterCommit(ctx, func() { hooks++ })
		_, err := tx.Exec(ctx, "INSERT INTO scratch (v) VALUES (1)")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if hooks != 1 || countScratch(t, db) != 1 {
		t.Errorf("hooks=%d rows=%d, want 1 and 1", hooks, countScratch(t, db))
	}
}

func TestInTxRollsBackOnErrorWithoutHooks(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	createScratchTable(t, db)

	hooks := 0
	boom := errors.New("boom")
	err := database.InTx(ctx, db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		database.AfterCommit(ctx, func() { hooks++ })
		if _, err := tx.Exec(ctx, "INSERT INTO scratch (v) VALUES (1)"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if hooks != 0 || countScratch(t, db) != 0 {
		t.Errorf("hooks=%d rows=%d, want 0 and 0", hooks, countScratch(t, db))
	}
}

func TestInTxRollsBackOnPanic(t *testing.T) {
	db := dbtest.New(t)
	ctx := context.Background()
	createScratchTable(t, db)

	func() {
		defer func() { _ = recover() }()
		_ = database.InTx(ctx, db.Pool, func(ctx context.Context, tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, "INSERT INTO scratch (v) VALUES (1)")
			panic("boom")
		})
	}()
	if countScratch(t, db) != 0 {
		t.Error("panic did not roll back")
	}
}

// createScratchTable creates a table as the owner; default privileges make it usable by the app role.
func createScratchTable(t *testing.T, db *dbtest.DB) {
	t.Helper()
	if _, err := db.Owner(t).Exec(context.Background(), "CREATE TABLE scratch (v INT)"); err != nil {
		t.Fatal(err)
	}
}

func countScratch(t *testing.T, db *dbtest.DB) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM scratch").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
