package notifications

import (
	"embed"
	"io/fs"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// MigrationName is the migration source of the notification tables (version table goose_notifications).
const MigrationName = "notifications"

// Migrations returns the shared migration source (runs before features, so they may reference
// notification ids).
func Migrations() database.MigrationSource {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		panic(err)
	}
	return database.MigrationSource{Name: MigrationName, FS: sub, Shared: true}
}

// JobName is the delivery job's name in job metrics and spans.
const JobName = "notifications.deliver"

// Options are the module's settings: the notification types (code) and the delivery job tuning.
type Options struct {
	Types    []Type
	Delivery DeliveryConfig
}

// AsSender registers a Sender constructor in the fx "notification_senders" group.
func AsSender(constructor any) any {
	return fx.Annotate(constructor, fx.As(new(Sender)), fx.ResultTags(`group:"notification_senders"`))
}

type moduleParams struct {
	fx.In
	Senders []Sender `group:"notification_senders"`
	Now     func() time.Time
}

// Module opts a service in: the migrations, a *Notifier, an *Inbox, a *Dispatcher and the
// delivery job (the service also adds jobs.Module to run it). Services register channels with
// AsSender; with none, only the inbox is written.
func Module(opts Options) fx.Option {
	return fx.Options(
		database.AsSharedMigrations(MigrationName, Migrations().FS),
		fx.Provide(
			func(p moduleParams) (*Notifier, error) { return NewNotifier(opts.Types, p.Senders, p.Now) },
			NewInbox,
			func(pool *pgxpool.Pool, n *Notifier, p moduleParams, logger *zap.Logger) *Dispatcher {
				return NewDispatcher(opts.Delivery, pool, n, p.Senders, logger)
			},
			jobs.AsJob(func(d *Dispatcher) jobs.Job {
				return jobs.Job{Name: JobName, Interval: d.cfg.Interval, Delay: 5 * time.Second, Run: d.Run}
			}),
		),
	)
}

func otelMeter() metric.Meter  { return otel.Meter(instrumentationName) }
func otelTracer() trace.Tracer { return otel.Tracer(instrumentationName) }
