// Package alerts is the `alerts` module: the alert filter, matching new listings, the in-app inbox and the Discord delivery (D-04).
//
// It owns the PostgreSQL schema `alerts` and its migrations (migrations/, version table
// goose_alerts). It never imports another module (internal/modules/boundaries_test.go); its slices go
// in commands/<name>/ and queries/<name>/ as service/backend/README.md shows, its routes in
// routes.go, its generated API types in api/ (tag `alerts`). README.md describes the parts.
package alerts

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/digest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/discord"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/match"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
)

// Name is the module's name, its PostgreSQL schema and its migration source.
const Name = "alerts"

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

// Config is the module's configuration (config keys under `Alerts:`); the composition root
// supplies it.
type Config struct {
	// OwnerID is the user the notifications are for: the local owner (D-05).
	OwnerID string
	// SecretsDir is the mounted user secrets folder holding DISCORD_WEBHOOK_URL (D-15); empty: none.
	SecretsDir string
	// MatchInterval is how often alerts.match runs (default 30s).
	MatchInterval time.Duration
	// MessagesPerMinute paces the Discord sends (default 25).
	MessagesPerMinute int
	// Filter is the alert filter stored at the first start (not yet normalized).
	Filter filter.Filter
	// FilterKey names the filter's configuration key in a startup error.
	FilterKey string
}

// Owner supplies the resolved identity owner ID from the composition root.
type Owner struct {
	ID string
}

type ownerParams struct {
	fx.In
	Config Config
	Owner  *Owner `optional:"true"`
}

func resolveOwnerID(p ownerParams) string {
	if p.Owner != nil && p.Owner.ID != "" {
		return p.Owner.ID
	}
	return p.Config.OwnerID
}

// FeedReader is the listings module's feed and search profile as this module reads them; the
// composition root adapts the listings contract onto it.
type FeedReader = listing.Reader

// Delivery is the base outbox's tuning for this module (D-12, D-15): a batch fits in a lease at
// 25 messages a minute (20 sends, under 50 s; lease 2 min, each send at most half of it); retries
// wait 30 s doubling up to 1 hour, so a webhook file created later is used within about an hour;
// and the attempt limit is out of reach (over 100 years at one attempt an hour), so neither
// "not configured" for days nor rate limiting ever fails a delivery. Only a permanent answer
// (Discord refusing the message or the webhook) does.
var Delivery = notifications.DeliveryConfig{
	Interval: 15 * time.Second, BatchSize: 20, Lease: 2 * time.Minute,
	MaxAttempts: 1_000_000, RetryBase: 30 * time.Second, RetryMax: time.Hour,
}

// NotificationOptions are the base notifications module's options for this module's types
// (alerts.listing_matched, default channel discord; alerts.digest, Discord off until chosen).
func NotificationOptions() notifications.Options {
	return notifications.Options{Types: notice.Types(), Delivery: Delivery}
}

// Module registers the module with the composition root: its migrations, the Discord sender,
// the matching and digest jobs, its startup (the filter's seed, the Discord switches, the cursors)
// and its routes. The composition
// root adds notifications.Module(NotificationOptions()) and a FeedReader; the clock (func()
// time.Time, UTC) comes with the base's default registrations.
var Module = fx.Module(Name,
	database.AsMigrations(Name, Migrations().FS),
	fx.Provide(
		newSender,
		notifications.AsSender(func(s *discord.Sender) *discord.Sender { return s }),
		newMatcher,
		jobs.AsJob(newMatchJob),
		newDigest,
		jobs.AsJob(newDigestJob),
		hosting.AsRoutes(routes),
	),
	fx.Invoke(start),
)

func newSender(cfg Config, pool *pgxpool.Pool) *discord.Sender {
	return discord.New(discord.Config{SecretsDir: cfg.SecretsDir, MessagesPerMinute: cfg.MessagesPerMinute},
		messages.English(), func(ctx context.Context, at time.Time, result string) error {
			return store.RecordAttempt(ctx, pool, at, result)
		})
}

func newMatcher(op ownerParams, pool *pgxpool.Pool, feed FeedReader, notifier *notifications.Notifier, now func() time.Time) *match.Matcher {
	notify := func(ctx context.Context, tx pgx.Tx, notes ...notifications.Notification) error {
		_, err := notifier.Notify(ctx, tx, notes...)
		return err
	}
	return match.New(pool, feed, notify, resolveOwnerID(op), match.DefaultBatch, now)
}

func newMatchJob(cfg Config, m *match.Matcher) jobs.Job {
	interval := cfg.MatchInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return jobs.Job{Name: match.JobName, Interval: interval, Delay: 5 * time.Second, Run: m.Run}
}

func newDigest(op ownerParams, pool *pgxpool.Pool, notifier *notifications.Notifier, inbox *notifications.Inbox, now func() time.Time) *digest.Job {
	markRead := func(ctx context.Context, tx pgx.Tx, userID string, ids ...uuid.UUID) error {
		_, err := inbox.MarkRead(ctx, tx, userID, ids...)
		return err
	}
	return digest.New(pool, notifier.Notify, markRead, messages.English(), resolveOwnerID(op), now)
}

func newDigestJob(d *digest.Job) jobs.Job {
	return jobs.Job{Name: digest.JobName, Interval: digest.Interval, Delay: 10 * time.Second, Run: d.Run}
}

// Preferences sets the base's per-type Discord switches for a delivery setting in tx (D-29).
func Preferences(inbox *notifications.Inbox, userID string) func(ctx context.Context, tx pgx.Tx, d filter.Delivery) error {
	return func(ctx context.Context, tx pgx.Tx, d filter.Delivery) error {
		for _, typeName := range []string{notice.Type, notice.DigestType} {
			if err := inbox.SetPreference(ctx, tx, userID, typeName, notice.Channel, notice.Preferences(d)[typeName]); err != nil {
				return err
			}
		}
		return nil
	}
}

// start stores the configured filter at the first start (failing startup when it is not valid),
// sets the Discord switches from the stored delivery setting, and gives matching and the digest
// their first positions.
func start(lc fx.Lifecycle, op ownerParams, pool *pgxpool.Pool, m *match.Matcher, d *digest.Job, inbox *notifications.Inbox,
	now func() time.Time) {
	cfg := op.Config
	lc.Append(fx.Hook{OnStart: func(ctx context.Context) error {
		f, err := filter.Normalize(cfg.Filter)
		if err != nil {
			return fmt.Errorf("config: %s: %w", cfg.FilterKey, err)
		}
		if err := store.SeedFilter(ctx, pool, f, now()); err != nil {
			return err
		}
		prefs := Preferences(inbox, resolveOwnerID(op))
		if err := database.InTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
			stored, _, err := store.GetFilter(ctx, tx)
			if err != nil {
				return err
			}
			return prefs(ctx, tx, stored.Delivery)
		}); err != nil {
			return err
		}
		if err := d.Start(ctx); err != nil {
			return err
		}
		return m.Start(ctx)
	}})
}
