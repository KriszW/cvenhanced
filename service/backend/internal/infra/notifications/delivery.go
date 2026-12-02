package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	notificationsstore "github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// Delivery is one notification to send through one channel. The sender resolves the address
// (e-mail, device token) from UserID itself, so no address is stored here.
type Delivery struct {
	// ID is stable across retries: use it as the idempotency key where the channel has one.
	ID             int64
	NotificationID uuid.UUID
	Channel        string
	UserID         string
	Type           string
	Title          string
	Body           string
	Link           string
	Data           json.RawMessage
	// Attempt is 1 for the first try.
	Attempt int
}

// Sender delivers through one external channel. Send may run more than once for one Delivery
// (a crash after sending, a lease that ran out), so it should be idempotent where the channel
// allows. Errors must not contain the message content: only the error's code is stored (see
// Error), and the message is logged.
type Sender interface {
	Channel() string
	Send(ctx context.Context, d Delivery) error
}

// Error is a sender error with a short code that is stored on the outbox row (e.g.
// "mailbox_full", "rate_limited"). Permanent errors are not retried.
type Error struct {
	Code      string
	Permanent bool
	Err       error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

// Permanent marks err as not worth retrying (e.g. the address doesn't exist).
func Permanent(code string, err error) error { return &Error{Code: code, Permanent: true, Err: err} }

// Temporary gives err a code and leaves it retryable.
func Temporary(code string, err error) error { return &Error{Code: code, Err: err} }

var validCode = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

// errorCode is what is stored for err: the sender's code, or a generic one. Never message text.
func errorCode(err error) (code string, permanent bool) {
	var e *Error
	if errors.As(err, &e) {
		if validCode.MatchString(e.Code) {
			return e.Code, e.Permanent
		}
		return "invalid_code", e.Permanent
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", false
	}
	return "error", false
}

// DeliveryConfig tunes the delivery job.
type DeliveryConfig struct {
	// Interval between runs (default 15s); BatchSize deliveries claimed per round (default 50).
	Interval  time.Duration
	BatchSize int
	// Lease is how long a claimed delivery is reserved for one run; Send gets at most half of it
	// (default 2m).
	Lease time.Duration
	// MaxAttempts before a delivery fails for good (default 8); retries wait RetryBase × 2^(n-1),
	// at most RetryMax (defaults 30s and 1h).
	MaxAttempts int
	RetryBase   time.Duration
	RetryMax    time.Duration
}

func (c DeliveryConfig) withDefaults() DeliveryConfig {
	if c.Interval <= 0 {
		c.Interval = 15 * time.Second
	}
	if c.BatchSize <= 0 {
		c.BatchSize = 50
	}
	if c.Lease <= 0 {
		c.Lease = 2 * time.Minute
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 8
	}
	if c.RetryBase <= 0 {
		c.RetryBase = 30 * time.Second
	}
	if c.RetryMax <= 0 {
		c.RetryMax = time.Hour
	}
	return c
}

// Dispatcher works off the outbox. Several runs (also of two app versions side by side) may run
// at once: rows are claimed with SKIP LOCKED under a lease and re-checked under lock before the
// result is written.
type Dispatcher struct {
	cfg      DeliveryConfig
	pool     *pgxpool.Pool
	notifier *Notifier
	senders  map[string]Sender
	logger   *zap.Logger

	results  metric.Int64Counter
	duration metric.Float64Histogram
	due      metric.Int64Gauge
}

func NewDispatcher(cfg DeliveryConfig, pool *pgxpool.Pool, notifier *Notifier, senders []Sender, logger *zap.Logger) *Dispatcher {
	d := &Dispatcher{cfg: cfg.withDefaults(), pool: pool, notifier: notifier, senders: map[string]Sender{}, logger: logger}
	for _, s := range senders {
		d.senders[s.Channel()] = s
	}
	meter := otelMeter()
	d.results, _ = meter.Int64Counter(telemetry.MetricName("notifications_deliveries"),
		metric.WithDescription("Delivery attempts, by channel and result (sent, retry, failed, cancelled)"))
	d.duration, _ = meter.Float64Histogram(telemetry.MetricName("notifications_delivery_duration"), metric.WithUnit("s"),
		metric.WithDescription("Sender duration, by channel and result"))
	d.due, _ = meter.Int64Gauge(telemetry.MetricName("notifications_outbox_due"),
		metric.WithDescription("Pending deliveries that are due, after the last run"))
	return d
}

// Run delivers due rows until none are left (one job run).
func (d *Dispatcher) Run(ctx context.Context) error {
	for {
		claimed, err := d.claim(ctx)
		if err != nil {
			return err
		}
		for _, c := range claimed {
			d.deliver(ctx, c)
		}
		if len(claimed) < d.cfg.BatchSize || ctx.Err() != nil {
			break
		}
	}
	count, err := notificationsstore.New(d.pool).CountDue(ctx, timestamp(d.notifier.now()))
	if err != nil {
		return fmt.Errorf("notifications: count due: %w", err)
	}
	d.due.Record(ctx, count)
	return nil
}

type claimed struct {
	Delivery
	attempts int32
}

// claim reserves due rows for one lease and cancels those whose channel the user switched off
// since they were queued (re-checked under the row lock).
func (d *Dispatcher) claim(ctx context.Context) ([]claimed, error) {
	var out []claimed
	err := database.InTx(ctx, d.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := notificationsstore.New(tx)
		now := d.notifier.now()
		rows, err := q.ClaimDue(ctx, notificationsstore.ClaimDueParams{
			Now: timestamp(now), LeaseUntil: timestamp(now.Add(d.cfg.Lease)), MaxItems: int32(max(0, min(d.cfg.BatchSize, 10000))),
		})
		if err != nil {
			return fmt.Errorf("notifications: claim: %w", err)
		}
		for _, row := range rows {
			t, known := d.notifier.types[row.Type]
			prefs, err := q.TypePreferences(ctx, notificationsstore.TypePreferencesParams{UserID: row.UserID, Type: row.Type})
			if err != nil {
				return err
			}
			if known && !channelEnabled(t, row.Channel, prefs) {
				if err := q.FinishDelivery(ctx, notificationsstore.FinishDeliveryParams{Status: "cancelled", Now: timestamp(now),
					LastError: text("switched_off"), ID: row.ID}); err != nil {
					return err
				}
				d.count(ctx, row.Channel, "cancelled", 0)
				continue
			}
			out = append(out, claimed{attempts: row.Attempts, Delivery: Delivery{
				ID: row.ID, NotificationID: uuid.UUID(row.NotificationID.Bytes), Channel: row.Channel, UserID: row.UserID,
				Type: row.Type, Title: row.Title, Body: row.Body, Link: row.Link.String, Data: json.RawMessage(row.Data),
				Attempt: int(row.Attempts),
			}})
		}
		return nil
	})
	return out, err
}

func (d *Dispatcher) deliver(ctx context.Context, c claimed) {
	ctx, span := otelTracer().Start(ctx, "notifications deliver "+c.Channel, trace.WithAttributes(
		attribute.Int64("notifications.delivery_id", c.ID), attribute.String("notifications.type", c.Type),
		attribute.Int("notifications.attempt", c.Attempt)))
	defer span.End()

	start := time.Now()
	sender, ok := d.senders[c.Channel]
	var err error
	if !ok {
		err = Temporary("no_sender", nil) // e.g. queued by a newer release; retried until one exists
	} else {
		sendCtx, cancel := context.WithTimeout(ctx, d.cfg.Lease/2)
		err = safeSend(sendCtx, sender, c.Delivery)
		cancel()
	}

	result := "sent"
	var code string
	if err != nil {
		var permanent bool
		code, permanent = errorCode(err)
		result = "retry"
		if permanent || c.Attempt >= d.cfg.MaxAttempts {
			result = "failed"
		}
		span.SetStatus(codes.Error, code)
	}
	if werr := d.finish(ctx, c, result, code); werr != nil {
		logging.FromContext(ctx, d.logger).Error("notification delivery: record result", zap.Int64("delivery_id", c.ID), zap.Error(werr))
		return
	}
	d.count(ctx, c.Channel, result, time.Since(start))
	if err != nil {
		logging.FromContext(ctx, d.logger).Warn("notification delivery failed", zap.Int64("delivery_id", c.ID),
			zap.String("channel", c.Channel), zap.String("type", c.Type), zap.Int("attempt", c.Attempt),
			zap.String("result", result), zap.String("code", code), zap.Error(err))
	}
}

// finish writes the result if the row is still this run's: still pending and not re-claimed by
// another run after the lease ran out.
func (d *Dispatcher) finish(ctx context.Context, c claimed, result, code string) error {
	return database.InTx(context.WithoutCancel(ctx), d.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := notificationsstore.New(tx)
		current, err := q.LockDelivery(ctx, c.ID)
		if err != nil {
			return err
		}
		if current.Status != "pending" || current.Attempts != c.attempts {
			return fmt.Errorf("delivery %d was taken over by another run", c.ID)
		}
		now := d.notifier.now()
		switch result {
		case "sent":
			return q.FinishDelivery(ctx, notificationsstore.FinishDeliveryParams{Status: "sent", Now: timestamp(now), ID: c.ID})
		case "failed":
			return q.FinishDelivery(ctx, notificationsstore.FinishDeliveryParams{Status: "failed", Now: timestamp(now), LastError: text(code), ID: c.ID})
		default:
			return q.RetryDelivery(ctx, notificationsstore.RetryDeliveryParams{
				NextAttemptAt: timestamp(now.Add(d.backoff(c.Attempt))), LastError: text(code), ID: c.ID})
		}
	})
}

func (d *Dispatcher) backoff(attempt int) time.Duration {
	wait := d.cfg.RetryBase
	for i := 1; i < attempt && wait < d.cfg.RetryMax; i++ {
		wait *= 2
	}
	return min(wait, d.cfg.RetryMax)
}

func (d *Dispatcher) count(ctx context.Context, channel, result string, took time.Duration) {
	attrs := metric.WithAttributes(attribute.String("channel", channel), attribute.String("result", result))
	d.results.Add(ctx, 1, attrs)
	if took > 0 {
		d.duration.Record(ctx, took.Seconds(), attrs)
	}
}

func safeSend(ctx context.Context, s Sender, d Delivery) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = Temporary("panic", fmt.Errorf("sender panicked"))
		}
	}()
	return s.Send(ctx, d)
}
