// Package retention is the job listings.retention (A-18 item 7, D-29): once a day it drops the
// description of every listing not seen for Days days and marks it description_trimmed. Rows are
// never deleted: the listing keeps every other field for dedupe and
// history, and gets its description back if a source shows it again (store.UpdateListing).
package retention

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/zap"
)

// Name is the job's name.
const Name = "listings.retention"

// DefaultDays is how long a listing keeps its description after it was last seen, unless
// configured.
const DefaultDays = 90

// batch bounds one UPDATE, so a big backlog never holds many row locks at once.
const batch = 500

// Trimmer trims the descriptions of listings not seen for Days days.
type Trimmer struct {
	db      store.DB
	days    int
	now     func() time.Time
	logger  *zap.Logger
	trimmed metric.Int64Counter
}

// New returns the trimmer; days <= 0 means DefaultDays.
func New(db store.DB, days int, now func() time.Time, logger *zap.Logger) *Trimmer {
	if days <= 0 {
		days = DefaultDays
	}
	trimmed, _ := otel.Meter("github.com/KriszW/cvenhanced/listings").Int64Counter(
		telemetry.MetricName("listings_descriptions_trimmed"),
		metric.WithDescription("Listing descriptions dropped by retention (not seen for the configured days)"))
	return &Trimmer{db: db, days: days, now: now, logger: logger, trimmed: trimmed}
}

// Run trims every listing last seen more than Days days ago that still has a description, in
// batches, and returns how many it trimmed.
func (t *Trimmer) Run(ctx context.Context) (int64, error) {
	cutoff := t.now().AddDate(0, 0, -t.days)
	var total int64
	for {
		n, err := store.TrimDescriptions(ctx, t.db, cutoff, batch)
		total += n
		if n > 0 {
			t.trimmed.Add(ctx, n)
		}
		if err != nil {
			return total, err
		}
		if n < batch {
			break
		}
	}
	t.logger.Info("listing descriptions trimmed", zap.String("job", Name), zap.Int64("trimmed", total),
		zap.Int("days", t.days), zap.Time("cutoff", cutoff))
	return total, nil
}
