// Package digest is the job alerts.digest (A-18 item 5, D-29): once a day, at the digest time in
// the user's time zone, it takes the matches alerts.match queued since the last digest and writes
// one alerts.digest notification through the base's notifier, in the transaction that moves its
// position. The base's outbox then delivers it on Discord when the delivery mode includes the
// digest (per-type channel preferences). A day without matches sends nothing; a day missed while
// the app was down is caught up by one digest at the next run; the dedupe key (the local day) and
// the claimed position (FOR UPDATE SKIP LOCKED) make two runs at once, or a run twice, write one.
package digest

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// JobName is the job's name in job metrics and spans.
const JobName = "alerts.digest"

// Interval is how often the job looks whether a digest is due.
const Interval = time.Minute

// Results of a scheduled time (the metric's `result` label).
const (
	ResultCreated = "created"
	ResultEmpty   = "empty"
	ResultInstant = "instant"
)

// Notify writes notifications in the caller's transaction and returns their ids
// (notifications.Notifier.Notify; uuid.Nil for one its dedupe key skipped).
type Notify func(ctx context.Context, tx pgx.Tx, notes ...notifications.Notification) ([]uuid.UUID, error)

// MarkRead marks the user's notifications read in tx (notifications.Inbox.MarkRead).
type MarkRead func(ctx context.Context, tx pgx.Tx, userID string, ids ...uuid.UUID) error

// Job runs the digest.
type Job struct {
	pool     *pgxpool.Pool
	notify   Notify
	markRead MarkRead
	msgs     messages.Catalogue
	userID   string
	now      func() time.Time
	results  metric.Int64Counter
}

// New builds the job; digests go to userID (the local owner, D-05).
func New(pool *pgxpool.Pool, notify Notify, markRead MarkRead, msgs messages.Catalogue, userID string, now func() time.Time) *Job {
	counter, _ := otel.Meter("github.com/KriszW/cvenhanced/alerts").Int64Counter(
		telemetry.MetricName("alerts_digests"),
		metric.WithDescription("Scheduled digest times handled, by result (created, empty, instant)"))
	return &Job{pool: pool, notify: notify, markRead: markRead, msgs: msgs, userID: userID, now: now, results: counter}
}

// Start gives the digest its first position at the first start: nothing before it is due.
func (j *Job) Start(ctx context.Context) error {
	return store.InitDigest(ctx, j.pool, j.now())
}

// Run writes the digest when one is due.
func (j *Job) Run(ctx context.Context) error {
	return database.InTx(ctx, j.pool, func(ctx context.Context, tx pgx.Tx) error {
		state, ok, err := store.ClaimDigest(ctx, tx)
		if err != nil || !ok {
			return err
		}
		f, _, err := store.GetFilter(ctx, tx)
		if err != nil {
			return fmt.Errorf("alerts: read the filter: %w", err)
		}
		schedule, err := ScheduleOf(f.Delivery)
		if err != nil {
			return err
		}
		at, day := schedule.Latest(j.now())
		// Due once per local day: a time moved later on a day that had its digest waits for the
		// next day, and the matches since stay queued for it.
		if !at.After(state.LastUntil) || day == state.LastDay {
			return nil
		}
		items, err := store.TakeDigestItems(ctx, tx, at)
		if err != nil {
			return err
		}
		result := ResultInstant
		if f.Delivery.Digest() {
			result = ResultEmpty
			if len(items) > 0 {
				if err := j.write(ctx, tx, notice.Digest{Day: day, Since: state.LastUntil, Until: at}, items); err != nil {
					return err
				}
				result = ResultCreated
			}
		}
		if err := store.SaveDigest(ctx, tx, store.DigestState{LastUntil: at, LastDay: day}, j.now()); err != nil {
			return err
		}
		database.AfterCommit(ctx, func() {
			j.results.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
		})
		return nil
	})
}

// write notifies the digest. It is marked read at once: the inbox already holds each of its
// matches (and shows only those), so the digest must not count as unread there.
func (j *Job) write(ctx context.Context, tx pgx.Tx, d notice.Digest, items []store.DigestItem) error {
	for _, it := range items {
		var s notice.Snapshot
		if err := json.Unmarshal(it.Snapshot, &s); err != nil {
			return fmt.Errorf("alerts: digest item %s: %w", it.ListingID, err)
		}
		d.Listings = append(d.Listings, s)
	}
	title := j.msgs.Text(messages.DigestInboxTitle, "count", strconv.Itoa(len(d.Listings)))
	ids, err := j.notify(ctx, tx, notice.DigestNotification(j.userID, title, d))
	if err != nil {
		return err
	}
	if len(ids) == 1 && ids[0] != uuid.Nil {
		return j.markRead(ctx, tx, j.userID, ids[0])
	}
	return nil
}

// ScheduleOf is the schedule of a delivery setting.
func ScheduleOf(d filter.Delivery) (Schedule, error) {
	hour, minute, ok := d.Clock()
	if !ok {
		return Schedule{}, fmt.Errorf("alerts: digest time %q", d.DigestTime)
	}
	loc, err := d.Location()
	if err != nil {
		return Schedule{}, fmt.Errorf("alerts: digest time zone %q: %w", d.TimeZone, err)
	}
	return Schedule{Hour: hour, Minute: minute, Location: loc}, nil
}
