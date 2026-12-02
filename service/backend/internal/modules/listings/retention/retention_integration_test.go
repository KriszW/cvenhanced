//go:build integration

package retention_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/retention"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
)

var now = time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC)

type listingRow struct {
	Title, Description string
	Trimmed            bool
	LastSeen           time.Time
}

func insert(t *testing.T, db *dbtest.DB, title, description string, lastSeen time.Time) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.Must(uuid.NewV7())
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	f := store.ListingFields{Title: title, Company: "Acme", TitleKey: title, CompanyKey: "acme", WorkMode: extract.Remote,
		Description: description, PostedAt: lastSeen}
	if err := store.InsertListing(ctx, tx, id, "remoteok", f, lastSeen, false); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return id
}

func read(t *testing.T, db *dbtest.DB, id uuid.UUID) listingRow {
	t.Helper()
	var r listingRow
	if err := db.Pool.QueryRow(context.Background(), `SELECT title, description, description_trimmed, last_seen_at
		FROM listings.listing WHERE id = $1`, id).Scan(&r.Title, &r.Description, &r.Trimmed, &r.LastSeen); err != nil {
		t.Fatal(err)
	}
	return r
}

// trimmedMetric is the sum of the retention counter collected so far.
func trimmedMetric(t *testing.T, reader *sdkmetric.ManualReader) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if !strings.HasSuffix(m.Name, "_listings_descriptions_trimmed") {
				continue
			}
			var sum int64
			for _, p := range m.Data.(metricdata.Sum[int64]).DataPoints {
				sum += p.Value
			}
			return sum
		}
	}
	return 0
}

// Listings not seen for more than the configured days lose their description and are marked
// trimmed; the rows and their other fields stay, newer listings are untouched, a second run trims
// nothing more, and the counter counts what was trimmed. Batches cover a backlog larger than one.
func TestRetentionTrimsOldDescriptionsOnce(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	if err := store.EnsureSources(ctx, db.Pool, []store.SourceDefault{{Key: "remoteok", IntervalMinutes: 30}}, now); err != nil {
		t.Fatal(err)
	}
	old := insert(t, db, "Old Go job", "A long description of an old job.", now.AddDate(0, 0, -91))
	recent := insert(t, db, "Recent Go job", "Still around.", now.AddDate(0, 0, -89))
	empty := insert(t, db, "Old job without text", "", now.AddDate(0, 0, -200))
	// A backlog of more than one batch.
	if _, err := db.Owner(t).Exec(ctx, `INSERT INTO listings.listing (id, title, company, title_key, company_key,
		origin_source, work_mode, description, posted_at, discovered_at, last_seen_at)
		SELECT gen_random_uuid(), 'Bulk ' || i, 'Acme', 'bulk ' || i, 'acme', 'remoteok', 'remote', 'Text ' || i,
			$1, $1, $1 FROM generate_series(1, 1100) AS i`, now.AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	var rowsBefore int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM listings.listing`).Scan(&rowsBefore); err != nil {
		t.Fatal(err)
	}

	trimmer := retention.New(db.Pool, 90, func() time.Time { return now }, zap.NewNop())
	n, err := trimmer.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1101 {
		t.Errorf("first run trimmed %d, want 1101", n)
	}
	if got := read(t, db, old); got.Description != "" || !got.Trimmed || got.Title != "Old Go job" ||
		!got.LastSeen.Equal(now.AddDate(0, 0, -91)) {
		t.Errorf("old listing after retention: %+v, want no description, trimmed, title and last seen kept", got)
	}
	if got := read(t, db, recent); got.Description != "Still around." || got.Trimmed {
		t.Errorf("recent listing after retention: %+v, want untouched", got)
	}
	if got := read(t, db, empty); got.Trimmed {
		t.Errorf("listing without a description: %+v, want not marked trimmed", got)
	}

	n, err = trimmer.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("second run trimmed %d, want 0", n)
	}
	var rowsAfter, trimmed, withText int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE description_trimmed),
		count(*) FILTER (WHERE description <> '') FROM listings.listing`).Scan(&rowsAfter, &trimmed, &withText); err != nil {
		t.Fatal(err)
	}
	if rowsAfter != rowsBefore || trimmed != 1101 || withText != 1 {
		t.Errorf("after two runs: %d rows (want %d, none deleted), %d trimmed (want 1101), %d with text (want 1)",
			rowsAfter, rowsBefore, trimmed, withText)
	}
	if got := trimmedMetric(t, reader); got != 1101 {
		t.Errorf("trimmed counter %d, want 1101", got)
	}
}

// A trimmed listing a source shows again gets its description back and is no longer trimmed; an
// update without a description keeps it trimmed.
func TestTrimmedListingSeenAgain(t *testing.T) {
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	if err := store.EnsureSources(ctx, db.Pool, []store.SourceDefault{{Key: "remoteok", IntervalMinutes: 30}}, now); err != nil {
		t.Fatal(err)
	}
	id := insert(t, db, "Old Go job", "A long description.", now.AddDate(0, 0, -100))
	if _, err := retention.New(db.Pool, 0, func() time.Time { return now }, zap.NewNop()).Run(ctx); err != nil {
		t.Fatal(err)
	}
	update := func(description string) {
		t.Helper()
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		f, _, err := store.LockListing(ctx, tx, id)
		if err != nil {
			t.Fatal(err)
		}
		f.Description = description
		if err := store.UpdateListing(ctx, tx, id, f, now); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	update("")
	if got := read(t, db, id); !got.Trimmed || got.Description != "" {
		t.Errorf("seen again without a description: %+v, want still trimmed", got)
	}
	update("The description is back.")
	if got := read(t, db, id); got.Trimmed || got.Description != "The description is back." {
		t.Errorf("seen again with a description: %+v, want the description and not trimmed", got)
	}
}
