package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

//go:embed migrations/*.sql
var platformMigrations embed.FS

// PlatformName is the migration source for platform tables (audit_log, roles). It always runs first.
const PlatformName = "platform"

// MigrationSource is one independently versioned set of goose migrations (the platform or a tool).
// Each source gets its own version table, goose_<name>.
type MigrationSource struct {
	Name string
	FS   fs.FS
	// Shared marks platform repositories other tools reference (e.g. a shared catalogue); they
	// are migrated after the platform source and before every tool.
	Shared bool
}

// AsMigrations registers a tool's migrations in the fx "migrations" group.
func AsMigrations(name string, fsys fs.FS) fx.Option {
	return asMigrations(MigrationSource{Name: name, FS: fsys})
}

// AsSharedMigrations registers a shared platform repository's migrations (see Shared).
func AsSharedMigrations(name string, fsys fs.FS) fx.Option {
	return asMigrations(MigrationSource{Name: name, FS: fsys, Shared: true})
}

func asMigrations(source MigrationSource) fx.Option {
	return fx.Provide(fx.Annotate(
		func() MigrationSource { return source },
		fx.ResultTags(`group:"migrations"`),
	))
}

// ordered puts the platform source first, then shared sources, then tools; each group by name,
// because fx value groups have no defined order.
func ordered(sources []MigrationSource) []MigrationSource {
	out := append([]MigrationSource{PlatformMigrations()}, sources...)
	slices.SortStableFunc(out[1:], func(a, b MigrationSource) int {
		if a.Shared != b.Shared {
			if a.Shared {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// PlatformMigrations returns the platform source.
func PlatformMigrations() MigrationSource {
	sub, err := fs.Sub(platformMigrations, "migrations")
	if err != nil {
		panic(err)
	}
	return MigrationSource{Name: PlatformName, FS: sub}
}

// Migrate applies all pending migrations: platform first, then shared sources, then tools.
// It must run with the owner's privileges (no SET ROLE), so it uses its own connection.
func Migrate(ctx context.Context, databaseURL string, sources []MigrationSource, logger *zap.Logger) error {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("parse database url: %w", err)
	}
	db := stdlib.OpenDB(*config.ConnConfig)
	defer db.Close()

	for _, source := range ordered(sources) {
		if err := migrateSource(ctx, db, source, logger); err != nil {
			return err
		}
	}
	return nil
}

func migrateSource(ctx context.Context, db *sql.DB, source MigrationSource, logger *zap.Logger) error {
	// Two instances can start at once during a deploy: the second waits, then finds
	// nothing to do.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("migrations %q: %w", source.Name, err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source.FS,
		goose.WithTableName("goose_"+source.Name), goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("migrations %q: %w", source.Name, err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("migrations %q: %w", source.Name, err)
	}
	for _, result := range results {
		logger.Info("migration applied",
			zap.String("source", source.Name),
			zap.Int64("version", result.Source.Version),
			zap.String("file", result.Source.Path),
			zap.Duration("duration", result.Duration))
	}
	return nil
}
