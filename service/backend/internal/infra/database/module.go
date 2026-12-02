package database

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/health"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

type poolParams struct {
	fx.In
	Lifecycle fx.Lifecycle
	Manifest  *configuration.Manifest
	Logger    *zap.Logger
	Sources   []MigrationSource `group:"migrations"`
}

// Status tracks whether startup migrations finished, for the readiness probe.
type Status struct{ migrated atomic.Bool }

// Module provides the migrated connection pool and its readiness checks.
var Module = fx.Options(
	fx.Provide(
		func() *Status { return &Status{} },
		newMigratedPool,
		health.AsCheck(databaseCheck),
		health.AsCheck(migrationsCheck),
	),
)

// newMigratedPool runs migrations (as the owner) before opening the app pool, so the app never
// serves requests against an outdated schema.
func newMigratedPool(p poolParams, status *Status) (*pgxpool.Pool, error) {
	url := p.Manifest.Data.ConnectionString
	ctx := context.Background()

	if err := Migrate(ctx, url, p.Sources, p.Logger); err != nil {
		return nil, err
	}
	status.migrated.Store(true)

	pool, err := NewPool(ctx, url)
	if err != nil {
		return nil, err
	}
	p.Lifecycle.Append(fx.Hook{OnStop: func(context.Context) error {
		pool.Close()
		return nil
	}})
	return pool, nil
}

func databaseCheck(pool *pgxpool.Pool) health.Check {
	return health.Check{Name: "database", Run: pool.Ping}
}

func migrationsCheck(status *Status) health.Check {
	return health.Check{Name: "migrations", Run: func(context.Context) error {
		if !status.migrated.Load() {
			return errors.New("migrations not applied")
		}
		return nil
	}}
}
