// Package match is the job alerts.match (A-04, A-09, D-11): it reads the listings discovered since
// its cursor through the listings contract, skips the seeded ones, applies the alert filter, and
// notifies each match through the base's notifier in the same transaction that moves the cursor,
// with the listing's id as the dedupe key. So a listing is notified once, and a crash neither loses
// nor doubles one. Safe to run twice and beside another release: the cursor row is claimed with
// FOR UPDATE SKIP LOCKED, so a second run finds it taken and does nothing. While the delivery mode
// includes the digest, each match is also queued for alerts.digest (package digest).
package match

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// JobName is the job's name in job metrics and spans.
const JobName = "alerts.match"

// DefaultBatch is how many listings one transaction handles.
const DefaultBatch = 200

// Results of an evaluation (the metric's `result` label).
const (
	ResultMatched  = "matched"
	ResultFiltered = "filtered"
	ResultSeeded   = "seeded"
)

// Notify writes notifications in the caller's transaction (notifications.Notifier.Notify).
type Notify func(ctx context.Context, tx pgx.Tx, notes ...notifications.Notification) error

// Matcher runs the matching.
type Matcher struct {
	pool      *pgxpool.Pool
	feed      listing.Reader
	notify    Notify
	userID    string
	batch     int
	now       func() time.Time
	evaluated metric.Int64Counter
}

// New builds the matcher; notifications go to userID (the local owner, D-05).
func New(pool *pgxpool.Pool, feed listing.Reader, notify Notify, userID string, batch int, now func() time.Time) *Matcher {
	if batch <= 0 {
		batch = DefaultBatch
	}
	counter, _ := otel.Meter("github.com/KriszW/cvenhanced/alerts").Int64Counter(
		telemetry.MetricName("alerts_listings_evaluated"),
		metric.WithDescription("Newly discovered listings the alert filter looked at, by result (matched, filtered, seeded)"))
	return &Matcher{pool: pool, feed: feed, notify: notify, userID: userID, batch: batch, now: now, evaluated: counter}
}

// Start sets the cursor at the feed's current end when matching has none yet (the first start):
// listings discovered before alerts existed are not notified (D-11). Safe beside another start.
func (m *Matcher) Start(ctx context.Context) error {
	exists, err := store.CursorExists(ctx, m.pool)
	if err != nil || exists {
		return err
	}
	position := ""
	for {
		page, err := m.feed.DiscoveredAfter(ctx, position, 500)
		if err != nil {
			return fmt.Errorf("alerts: find the feed's end: %w", err)
		}
		position = page.Cursor
		if len(page.Listings) < 500 {
			break
		}
	}
	return store.InitCursor(ctx, m.pool, position, m.now())
}

// Run handles every listing discovered since the cursor, one batch per transaction.
func (m *Matcher) Run(ctx context.Context) error {
	for {
		more, err := m.round(ctx)
		if err != nil || !more || ctx.Err() != nil {
			return err
		}
	}
}

func (m *Matcher) round(ctx context.Context) (more bool, err error) {
	err = database.InTx(ctx, m.pool, func(ctx context.Context, tx pgx.Tx) error {
		position, ok, err := store.ClaimCursor(ctx, tx)
		if err != nil || !ok {
			return err
		}
		page, err := m.feed.DiscoveredAfter(ctx, position, m.batch)
		if err != nil {
			return fmt.Errorf("alerts: read the feed: %w", err)
		}
		if len(page.Listings) == 0 {
			return nil
		}
		f, _, err := store.GetFilter(ctx, tx)
		if err != nil {
			return fmt.Errorf("alerts: read the filter: %w", err)
		}
		terms, err := m.feed.SearchProfile(ctx)
		if err != nil {
			return fmt.Errorf("alerts: read the search profile: %w", err)
		}

		counts := map[string]int64{}
		var notes []notifications.Notification
		var queued []store.DigestItem
		now := m.now()
		for _, l := range page.Listings {
			if l.Seed {
				counts[ResultSeeded]++
				continue
			}
			r := filter.Match(f, terms, l)
			if !r.Matched {
				counts[ResultFiltered]++
				continue
			}
			counts[ResultMatched]++
			s := notice.New(l, r)
			if s.Title == "" {
				s.Title = l.ID.String()
			}
			notes = append(notes, notice.Notification(m.userID, s))
			if f.Delivery.Digest() {
				raw, err := json.Marshal(s)
				if err != nil {
					return err
				}
				queued = append(queued, store.DigestItem{ListingID: s.ListingID, MatchedAt: now, Snapshot: raw})
			}
		}
		if len(notes) > 0 {
			if err := m.notify(ctx, tx, notes...); err != nil {
				return err
			}
		}
		// The digest's queue fills in the same transaction: a match is in the next digest exactly
		// when it is in the inbox.
		if err := store.AddDigestItems(ctx, tx, queued); err != nil {
			return err
		}
		if err := store.SaveCursor(ctx, tx, page.Cursor, now); err != nil {
			return err
		}
		database.AfterCommit(ctx, func() {
			for result, n := range counts {
				m.evaluated.Add(ctx, n, metric.WithAttributes(attribute.String("result", result)))
			}
		})
		more = len(page.Listings) == m.batch
		return nil
	})
	return more, err
}
