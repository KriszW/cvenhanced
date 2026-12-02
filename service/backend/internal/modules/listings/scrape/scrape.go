// Package scrape is the listings scheduler (D-13): a tick job claims every enabled source that is
// due (its interval, never shorter than the adapter's minimum) or has a manual run requested,
// with a lease (FOR UPDATE SKIP LOCKED), and runs each claimed source in its own goroutine,
// bounded, so one slow source never delays the others and two runs (or two instances) never
// scrape one source at once. A run fetches through the adapter, then writes everything (the
// intake, the run's record, the source's next run, the feed clock) in one transaction.
package scrape

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// Config is the scheduler's part of the module's configuration.
type Config struct {
	// MaxConcurrent is how many sources may run at once.
	MaxConcurrent int
	// Lease is how long a claimed source stays claimed; a run is cut off a minute before it.
	Lease time.Duration
	// HomeCountry is passed to adapters (alpha-2).
	HomeCountry string
	// MaxBackoff caps the wait after blocked runs.
	MaxBackoff time.Duration
}

// Runner runs the sources.
type Runner struct {
	pool     *pgxpool.Pool
	adapters map[string]sources.Adapter
	keys     []string
	client   *sources.Client
	cfg      Config
	now      func() time.Time
	newID    func() uuid.UUID
	logger   *zap.Logger
	metrics  *metrics

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	slots  chan struct{}
}

// New builds the runner over the registered adapters.
func New(pool *pgxpool.Pool, adapters []sources.Adapter, client *sources.Client, cfg Config, logger *zap.Logger,
	now func() time.Time, newID func() uuid.UUID) *Runner {
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 3
	}
	if cfg.Lease < 2*time.Minute {
		cfg.Lease = 30 * time.Minute
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 24 * time.Hour
	}
	r := &Runner{pool: pool, adapters: map[string]sources.Adapter{}, client: client, cfg: cfg, now: now, newID: newID,
		logger: logger.Named("listings.scrape"), metrics: newMetrics(), slots: make(chan struct{}, cfg.MaxConcurrent)}
	for _, a := range adapters {
		r.adapters[a.Info().Key] = a
		r.keys = append(r.keys, a.Info().Key)
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	return r
}

// Stop cancels the runs in flight and waits for them (they record what they can).
func (r *Runner) Stop(ctx context.Context) error {
	r.cancel()
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return nil
}

// Wait blocks until no run is in flight (tests).
func (r *Runner) Wait() { r.wg.Wait() }

// Tick claims the due sources it has room for and starts them. It returns once they started.
func (r *Runner) Tick(ctx context.Context) error {
	free := cap(r.slots) - len(r.slots)
	if free <= 0 {
		return nil
	}
	now := r.now()
	claims, err := store.ClaimDue(ctx, r.pool, r.keys, now, now.Add(r.cfg.Lease), free, r.newID)
	if err != nil {
		return err
	}
	for _, c := range claims {
		r.slots <- struct{}{}
		r.wg.Add(1)
		go func() {
			defer func() { <-r.slots; r.wg.Done() }()
			r.run(r.ctx, c)
		}()
	}
	return nil
}

// RunNow claims and runs every due source and waits for them (tests and tools).
func (r *Runner) RunNow(ctx context.Context) error {
	if err := r.Tick(ctx); err != nil {
		return err
	}
	r.Wait()
	return nil
}

func (r *Runner) run(ctx context.Context, c store.Claim) {
	adapter := r.adapters[c.Key]
	info := adapter.Info()
	ctx, span := otel.Tracer("github.com/KriszW/cvenhanced/listings/scrape").Start(ctx, "scrape "+c.Key,
		trace.WithNewRoot(), trace.WithAttributes(attribute.String("cvenhanced.source", c.Key),
			attribute.String("cvenhanced.trigger", c.Trigger), attribute.String("cvenhanced.run_id", c.RunID.String())))
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Lease-time.Minute)
	defer cancel()

	log := r.logger.With(zap.String("source", c.Key), zap.String("run_id", c.RunID.String()), zap.String("trigger", c.Trigger))
	if sc := span.SpanContext(); sc.HasTraceID() {
		log = log.With(zap.String("trace_id", sc.TraceID().String()), zap.String("span_id", sc.SpanID().String()))
	}

	succeeded, err := store.HasSucceeded(ctx, r.pool, c.Key)
	var terms []store.Term
	if err == nil {
		terms, _, err = store.SearchTerms(ctx, r.pool)
	}
	var seen map[string]bool
	if err == nil {
		seen, err = store.SeenExternalIDs(ctx, r.pool, c.Key, c.StartedAt.Add(-intake.SeenWindow))
	}
	if err != nil {
		r.finishWithError(ctx, c, info, log, store.Counts{}, "store", err)
		return
	}

	res, fetchErr := adapter.Fetch(ctx, sources.Request{
		Profile:     profile.ForAdapters(terms),
		HomeCountry: r.cfg.HomeCountry,
		Cutoff:      c.StartedAt.Add(-intake.Freshness),
		HTTP:        r.client.For(info),
		Seen:        func(id string) bool { return seen[id] },
	})
	counts := store.Counts{Fetched: len(res.Postings) + len(res.Failures), ParseFailed: len(res.Failures)}
	prepared := make([]intake.Prepared, 0, len(res.Postings))
	for _, raw := range res.Postings {
		p, reason := intake.Prepare(raw)
		if reason != "" {
			counts.ParseFailed++
			log.Debug("posting not readable", zap.String("external_id", raw.ExternalID), zap.String("reason", reason))
			continue
		}
		prepared = append(prepared, p)
	}
	for _, f := range res.Failures {
		log.Debug("posting not readable", zap.String("external_id", f.ExternalID), zap.String("reason", f.Reason))
	}

	fe := sources.Classify(fetchErr)
	outcome, code := store.OutcomeOK, ""
	switch {
	case fe != nil && fe.Kind == sources.KindBlocked:
		outcome, code = store.OutcomeBlocked, fe.Code
	case fe != nil && len(res.Postings) > 0:
		outcome, code = store.OutcomePartial, fe.Code
	case fe != nil:
		outcome, code = store.OutcomeFailed, fe.Code
	case counts.ParseFailed > 0:
		outcome, code = store.OutcomePartial, "parse"
	}
	blockedRuns, next := r.schedule(c, info, outcome, fe)

	var created []uuid.UUID
	err = database.InTx(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		written, ids, err := intake.Write(ctx, tx, intake.Run{Source: c.Key, StartedAt: c.StartedAt, Seed: !succeeded}, prepared, r.newID)
		if err != nil {
			return err
		}
		counts.Kept, counts.TooOld, counts.New, counts.Updated, counts.Merged =
			written.Kept, written.TooOld, written.New, written.Updated, written.Merged
		// Postings the intake could not take in (no title and not stored before) are unreadable too.
		counts.ParseFailed += written.ParseFailed
		if written.ParseFailed > 0 && outcome == store.OutcomeOK {
			outcome, code = store.OutcomePartial, "parse"
		}
		finished := r.now()
		if err := store.FinishRun(ctx, tx, store.RunOutcome{RunID: c.RunID, Key: c.Key, Outcome: outcome, Counts: counts,
			ErrorCode: code, FinishedAt: finished, Duration: finished.Sub(c.StartedAt), NextRunAt: next,
			BlockedRuns: blockedRuns}); err != nil {
			return err
		}
		created = ids
		// Last: the feed clock's lock is held until commit (store.AssignFeedSeq).
		return store.AssignFeedSeq(ctx, tx, ids)
	})
	if err != nil {
		r.finishWithError(ctx, c, info, log, counts, "store", err)
		return
	}
	if fe != nil {
		span.SetStatus(codes.Error, fe.Code)
	}
	span.SetAttributes(attribute.String("cvenhanced.outcome", outcome), attribute.Int("cvenhanced.new", counts.New))
	r.record(c, outcome, counts)
	fields := []zap.Field{zap.String("outcome", outcome), zap.Int("fetched", counts.Fetched), zap.Int("kept", counts.Kept),
		zap.Int("too_old", counts.TooOld), zap.Int("new", counts.New), zap.Int("updated", counts.Updated),
		zap.Int("merged", counts.Merged), zap.Int("parse_failed", counts.ParseFailed), zap.Bool("seed", !succeeded && len(created) > 0),
		zap.Duration("duration", r.now().Sub(c.StartedAt)), zap.Time("next_run_at", next)}
	if code != "" {
		fields = append(fields, zap.String("error_code", code))
	}
	switch outcome {
	case store.OutcomeOK:
		log.Info("scrape run", fields...)
	default:
		// The error itself (never a URL with data, never a body) for the operator.
		if fetchErr != nil {
			fields = append(fields, zap.String("error", fetchErr.Error()))
		}
		log.Warn("scrape run", fields...)
	}
}

// schedule decides the next run: the run's start plus the interval (never shorter than the
// adapter's minimum); after a blocked run the interval doubles per blocked run in a row, capped,
// and at least what the source's Retry-After asked for (D-08).
func (r *Runner) schedule(c store.Claim, info sources.Info, outcome string, fe *sources.Error) (int, time.Time) {
	interval := max(time.Duration(c.IntervalMinutes)*time.Minute, info.MinInterval)
	now := r.now()
	if outcome != store.OutcomeBlocked {
		return 0, maxTime(c.StartedAt.Add(interval), now)
	}
	blocked := c.BlockedRuns + 1
	backoff := interval << min(blocked, 6)
	if backoff > r.cfg.MaxBackoff || backoff <= 0 {
		backoff = r.cfg.MaxBackoff
	}
	if fe != nil && fe.RetryAfter > backoff {
		backoff = fe.RetryAfter
	}
	return blocked, now.Add(backoff)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// finishWithError records a run that could not be stored as failed, outside the cancelled or
// failed context, and releases the source for its next interval.
func (r *Runner) finishWithError(ctx context.Context, c store.Claim, info sources.Info, log *zap.Logger, counts store.Counts, code string, err error) {
	trace.SpanFromContext(ctx).SetStatus(codes.Error, code)
	_, next := r.schedule(c, info, store.OutcomeFailed, nil)
	finished := r.now()
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	counts.Kept, counts.TooOld, counts.New, counts.Updated, counts.Merged = 0, 0, 0, 0, 0
	if ferr := store.FinishRun(bg, r.pool, store.RunOutcome{RunID: c.RunID, Key: c.Key, Outcome: store.OutcomeFailed,
		Counts: counts, ErrorCode: code, FinishedAt: finished, Duration: finished.Sub(c.StartedAt), NextRunAt: next}); ferr != nil {
		log.Error("scrape run not recorded", zap.Error(ferr))
	}
	r.record(c, store.OutcomeFailed, counts)
	log.Error("scrape run failed", zap.String("error_code", code), zap.Error(err))
}

type metrics struct {
	runs       metric.Int64Counter
	duration   metric.Float64Histogram
	postings   metric.Int64Counter
	discovered metric.Int64Counter
}

func newMetrics() *metrics {
	meter := otel.Meter("github.com/KriszW/cvenhanced/listings")
	m := &metrics{}
	m.runs, _ = meter.Int64Counter(telemetry.MetricName("listings_scrape_runs"),
		metric.WithDescription("Source runs, by source and outcome (ok, partial, failed, blocked)"))
	m.duration, _ = meter.Float64Histogram(telemetry.MetricName("listings_scrape_duration"), metric.WithUnit("s"),
		metric.WithDescription("Duration of a source run, by source"))
	m.postings, _ = meter.Int64Counter(telemetry.MetricName("listings_postings"),
		metric.WithDescription("Postings a run handled, by source and result (new, updated, merged, too_old, parse_failed)"))
	m.discovered, _ = meter.Int64Counter(telemetry.MetricName("listings_discovered"),
		metric.WithDescription("New listings discovered, by source"))
	return m
}

func (r *Runner) record(c store.Claim, outcome string, counts store.Counts) {
	ctx := context.Background()
	source := attribute.String("source", c.Key)
	r.metrics.runs.Add(ctx, 1, metric.WithAttributes(source, attribute.String("outcome", outcome)))
	r.metrics.duration.Record(ctx, r.now().Sub(c.StartedAt).Seconds(), metric.WithAttributes(source))
	for result, n := range map[string]int{"new": counts.New, "updated": counts.Updated, "merged": counts.Merged,
		"too_old": counts.TooOld, "parse_failed": counts.ParseFailed} {
		if n > 0 {
			r.metrics.postings.Add(ctx, int64(n), metric.WithAttributes(source, attribute.String("result", result)))
		}
	}
	if counts.New > 0 {
		r.metrics.discovered.Add(ctx, int64(counts.New), metric.WithAttributes(source))
	}
}
