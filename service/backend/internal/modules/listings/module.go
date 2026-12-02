// Package listings is the `listings` module: the job listings and their sources (D-04): the sources and their scrapers, the scrape schedule and runs, the intake pipeline, metadata extraction, dedupe, storage and the listing queries.
//
// It owns the PostgreSQL schema `listings` and its migrations (migrations/, version table
// goose_listings). It never imports another module (internal/modules/boundaries_test.go); its slices go
// in commands/<name>/ and queries/<name>/ as service/backend/README.md shows, its routes in
// routes.go, its generated API types in api/ (tag `listings`). README.md describes the pipeline,
// the adapter contract and the feed contract for the alerts module.
package listings

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/feed"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/cvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/retention"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/scrape"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/linkedin"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/registry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Name is the module's name, its PostgreSQL schema and its migration source.
const Name = "listings"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations is the module's migration source (also for integration tests: dbtest.New).
func Migrations() database.MigrationSource {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	return database.MigrationSource{Name: Name, FS: sub}
}

// Config is the module's configuration (config keys under `Listings:`); the composition root
// supplies it.
type Config struct {
	// SchedulerEnabled runs the sources on their schedule. Off in the test environment, so no
	// test stack makes live requests.
	SchedulerEnabled bool
	// Tick is how often the scheduler looks for due sources (default 1 minute).
	Tick time.Duration
	// MaxConcurrentRuns bounds the sources running at once (default 3).
	MaxConcurrentRuns int
	// Lease is how long a run may hold its source (default 30 minutes).
	Lease time.Duration
	// HomeCountry is where the user lives (alpha-2, D-10).
	HomeCountry string
	// SearchTerms seed the search profile until the user saves one (D-09).
	SearchTerms []string
	// UserAgent overrides the polite client's default user agent (empty: the default).
	UserAgent string
	// LinkedInFetch is how LinkedIn is read (linkedin.ParseFetchMode: auto, http, browser; empty:
	// auto). Anything else fails startup.
	LinkedInFetch string
	// RetentionDays is how long a listing keeps its description after it was last seen (job
	// listings.retention, D-29; 0: retention.DefaultDays).
	RetentionDays int
}

// Adapters are the source adapters the module runs (sources/registry; tests replace them with
// fx.Decorate).
type Adapters []sources.Adapter

// Feed is the contract the alerts module reads through the composition root (feed package,
// README.md).
type Feed = feed.Feed

// Module registers the module with the composition root: its migrations, routes, scheduler job,
// retention job, startup (sources and the search profile) and the feed.
var Module = fx.Module(Name,
	database.AsMigrations(Name, Migrations().FS),
	// The CV upload (D-27) may be larger than the base's default body limit.
	middlewares.AsBodyLimit(middlewares.BodyLimit{Prefix: cvsuggestions.Path, Bytes: cvsuggestions.MaxBodyBytes}),
	fx.Provide(
		newAdapters,
		newRuntime,
		func(rt *runtime) *Feed { return feed.New(rt.pool, rt.catalog.Name) },
		jobs.AsJob(newScrapeJob),
		jobs.AsJob(newRetentionJob),
		hosting.AsRoutes(routes),
	),
	fx.Invoke(start),
)

// newAdapters builds the registered adapters with the module's per-source settings.
func newAdapters(cfg Config) (Adapters, error) {
	mode, err := linkedin.ParseFetchMode(cfg.LinkedInFetch)
	if err != nil {
		return nil, fmt.Errorf("config Listings.Sources.LinkedIn.Fetch: %w", err)
	}
	return registry.With(registry.Options{LinkedIn: linkedin.Options{Fetch: mode}}), nil
}

type runtimeParams struct {
	fx.In
	Pool     *pgxpool.Pool
	Config   Config
	Logger   *zap.Logger
	Adapters Adapters
	// Browser is the browser fetcher sidecar's client (D-25), provided by the composition root
	// (browserfetch.Module); adapters reach it through Request.HTTP.Browse.
	Browser   browserfetch.Fetcher  `optional:"true"`
	Candidate contracts.Candidate   `optional:"true"`
	Tracker   contracts.JobsTracker `optional:"true"`
}

// runtime is what the module's parts share.
type runtime struct {
	pool      *pgxpool.Pool
	cfg       Config
	adapters  []sources.Adapter
	catalog   views.Catalog
	runner    *scrape.Runner
	candidate contracts.Candidate
	tracker   contracts.JobsTracker
	now       func() time.Time
	newID     func() uuid.UUID
}

func newRuntime(p runtimeParams) *runtime {
	now := func() time.Time { return time.Now().UTC() }
	newID := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	client := sources.NewClient(sources.ClientOptions{UserAgent: p.Config.UserAgent, Browser: p.Browser})
	adapters := []sources.Adapter(p.Adapters)
	return &runtime{
		pool: p.Pool, cfg: p.Config, adapters: adapters, catalog: views.NewCatalog(adapters),
		candidate: p.Candidate, tracker: p.Tracker, now: now, newID: newID,
		runner: scrape.New(p.Pool, adapters, client, scrape.Config{MaxConcurrent: p.Config.MaxConcurrentRuns,
			Lease: p.Config.Lease, HomeCountry: p.Config.HomeCountry}, p.Logger, now, newID),
	}
}

func newScrapeJob(rt *runtime) jobs.Job {
	job := jobs.Job{Name: "listings.scrape", Delay: 5 * time.Second, Run: rt.runner.Tick}
	if rt.cfg.SchedulerEnabled {
		job.Interval = rt.cfg.Tick
		if job.Interval <= 0 {
			job.Interval = time.Minute
		}
	}
	return job
}

// newRetentionJob runs listings.retention once a day, the first time a minute after startup.
func newRetentionJob(rt *runtime, logger *zap.Logger) jobs.Job {
	trimmer := retention.New(rt.pool, rt.cfg.RetentionDays, rt.now, logger)
	return jobs.Job{Name: retention.Name, Interval: 24 * time.Hour, Delay: time.Minute,
		Run: func(ctx context.Context) error { _, err := trimmer.Run(ctx); return err }}
}

// start inserts the registered sources that have no row yet and seeds the search profile, and
// stops the runs in flight at shutdown.
func start(lc fx.Lifecycle, rt *runtime) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			var defaults []store.SourceDefault
			for _, a := range rt.adapters {
				info := a.Info()
				defaults = append(defaults, store.SourceDefault{Key: info.Key,
					IntervalMinutes: int(max(info.DefaultInterval, info.MinInterval) / time.Minute)})
			}
			if err := store.EnsureSources(ctx, rt.pool, defaults, rt.now()); err != nil {
				return err
			}
			return profile.Seed(ctx, rt.pool, rt.cfg.SearchTerms, rt.now())
		},
		OnStop: rt.runner.Stop,
	})
}
