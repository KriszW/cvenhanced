// Package worker is the tailoring module's background job (running in-process in the service):
// it claims pending tailorings, cover letters and interview preparations, reads
// the main CV and the listing through the query contracts, asks the AI, runs the honesty check and
// stores the result.
//
// It is safe to run twice, also in two instances at once: a row is claimed with SKIP LOCKED and
// reserved for a lease; the result is written only if the row is still this run's (still running,
// same attempt), so a run that outlived its lease never overwrites the run that took over. A
// transient AI failure (rate limit, timeout, provider failure, an invalid answer) is retried once,
// later; anything else fails the tailoring with the catalogue name of the error.
package worker

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// Defaults of the job.
const (
	// DefaultLease is how long a claimed row belongs to one run: longer than the worst AI call
	// (90 s per attempt, two retries, one repeat of an invalid answer).
	DefaultLease = 10 * time.Minute
	// DefaultRetryDelay is the wait before the one retry after a transient AI failure.
	DefaultRetryDelay = 30 * time.Second
	// MaxAttempts is the first run and one retry.
	MaxAttempts = 2
	// maxRuns bounds runs that died without a result (their lease ran out); past it the row fails.
	maxRuns = 4
	batch   = 4
	// maxCondensePasses bounds extra AI passes when a tailored CV exceeds its target page limit.
	maxCondensePasses = 2
	// JobName names the job's spans, metrics and log lines.
	JobName = "tailoring.run"
)

// PageCounter renders a tailored CV to PDF and returns its printed page count.
type PageCounter func(ctx context.Context, t domain.Tailoring, d cvdoc.Document) (int, error)

// Deps are what the job needs.
type Deps struct {
	Store       store.Store
	AI          ai.Client
	Candidate   contracts.Candidate
	Jobs        contracts.Jobs
	PageCounter PageCounter
	Clock       func() time.Time
	NewID       func() uuid.UUID
	Metrics     metrics.Metrics
	Logger      *zap.Logger
	// Lease and RetryDelay default to DefaultLease and DefaultRetryDelay.
	Lease      time.Duration
	RetryDelay time.Duration
}

// Worker runs the job.
type Worker struct {
	d    Deps
	kick chan struct{}
}

// New returns the worker.
func New(d Deps) *Worker {
	if d.Lease <= 0 {
		d.Lease = DefaultLease
	}
	if d.RetryDelay <= 0 {
		d.RetryDelay = DefaultRetryDelay
	}
	if d.Logger == nil {
		d.Logger = zap.NewNop()
	}
	return &Worker{d: d, kick: make(chan struct{}, 1)}
}

// Kick asks the loop to run now rather than at its next tick (a command queued work).
func (w *Worker) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// Loop runs the job every interval, and at once when kicked, until ctx ends. Each run is traced,
// counted and timed by the base's jobs package.
func (w *Worker) Loop(ctx context.Context, interval time.Duration) {
	job := jobs.Job{Name: JobName, Interval: interval, Run: w.Run}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-w.kick:
		}
		_ = jobs.RunOnce(ctx, job, w.d.Logger) // a failed run is logged there and tried again next tick
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(interval)
	}
}

// Run works off every due tailoring, cover letter and interview preparation (one job run).
func (w *Worker) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		tailorings, err := w.runTailorings(ctx)
		if err != nil {
			return err
		}
		letters, err := w.runLetters(ctx)
		if err != nil {
			return err
		}
		preps, err := w.runPreps(ctx)
		if err != nil {
			return err
		}
		if tailorings == 0 && letters == 0 && preps == 0 {
			return nil
		}
	}
	return nil
}

func (w *Worker) now() time.Time { return domain.Now(w.d.Clock) }

func (w *Worker) runTailorings(ctx context.Context) (int, error) {
	now := w.now()
	claimed, err := w.d.Store.ClaimTailorings(ctx, now, now.Add(w.d.Lease), batch)
	if err != nil {
		return 0, err
	}
	for _, t := range claimed {
		w.tailor(ctx, t)
	}
	return len(claimed), nil
}

func (w *Worker) runLetters(ctx context.Context) (int, error) {
	now := w.now()
	claimed, err := w.d.Store.ClaimCoverLetters(ctx, now, now.Add(w.d.Lease), batch)
	if err != nil {
		return 0, err
	}
	for _, c := range claimed {
		w.writeLetter(ctx, c)
	}
	return len(claimed), nil
}

// failure is how a run ended without a result.
type failure struct {
	code       string
	transient  bool
	retryAfter time.Duration
	canceled   bool
}

// classify turns an error into a failure: its catalogue name, and whether it is worth one retry.
func classify(ctx context.Context, err error) failure {
	if ctx.Err() != nil {
		return failure{canceled: true}
	}
	f := failure{code: apierrors.Internal.Name, transient: true}
	var apiErr *apierrors.Error
	if errors.As(err, &apiErr) {
		f.code = apiErr.Entry.Name
		switch apiErr.Entry {
		case apierrors.AIRateLimited, apierrors.AITimeout, apierrors.AIProviderFailed, apierrors.AIOutputInvalid, apierrors.Unavailable:
			f.transient = true
		default:
			f.transient = false
		}
	}
	var aiErr *ai.Error
	if errors.As(err, &aiErr) {
		f.retryAfter = aiErr.RetryAfter
	}
	return f
}

// owned locks the row and reports whether it is still the claiming run's.
func owned(status domain.Status, attempts int, claimedAttempts int) bool {
	return status == domain.StatusRunning && attempts == claimedAttempts
}

func (w *Worker) tailor(ctx context.Context, t domain.Tailoring) {
	start := time.Now()
	logger := w.d.Logger.With(zap.String("tailoring_id", t.ID.String()), zap.Int("attempt", t.Attempts))
	outcome, f := w.tailorOnce(ctx, t, logger)
	if outcome == "" {
		outcome = w.endTailoring(ctx, t, f, logger)
	}
	if outcome != "" {
		w.d.Metrics.Run(context.WithoutCancel(ctx), outcome, time.Since(start))
	}
}

// tailorOnce makes the tailored CV; it returns the outcome when it stored one, else the failure.
func (w *Worker) tailorOnce(ctx context.Context, t domain.Tailoring, logger *zap.Logger) (string, failure) {
	if t.Attempts > maxRuns {
		return "", failure{code: apierrors.Internal.Name}
	}
	listing, err := w.d.Jobs.Listing(ctx, t.OwnerID, t.ListingID)
	if err != nil {
		return "", classify(ctx, err)
	}
	cv, err := w.d.Candidate.CurrentCV(ctx, t.OwnerID)
	if errors.Is(err, contracts.ErrNoMainCV) {
		return "", failure{code: apierrors.TailoringMainCvMissing.Name}
	}
	if err != nil {
		return "", classify(ctx, err)
	}
	in := aitask.TailorInput{Main: cv.Document, Listing: listing, Language: t.Language, TargetPages: t.TargetPages}
	deadline := time.Now().Add(max(w.d.Lease-time.Minute, time.Minute))
	aiCtx, cancel := context.WithDeadline(ctx, deadline)
	out, _, err := ai.GenerateJSON[aitask.TailorOutput](aiCtx, w.d.AI, aitask.TailorRequest(in))
	cancel()
	if err != nil {
		return "", classify(ctx, err)
	}
	res, err := aitask.Check(out, in, t.TemplateID)
	if err != nil {
		return "", failure{code: apierrors.AIOutputInvalid.Name, transient: true}
	}
	pageCount, condensePasses := w.fitTargetPages(ctx, deadline, t, in, &res, logger)
	var letterQueued bool
	err = w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.TailoringForUpdate(ctx, uuid.Nil, t.ID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, t.Attempts) {
			return errTakenOver
		}
		now := w.now()
		// The main CV as stored with the result: a copy, the contract's document may be shared.
		source, doc, match, honesty := cv.Document.Clone(), res.Document, res.Match, res.Honesty
		source.Normalise()
		cur.Status, cur.ErrorCode, cur.LeaseUntil, cur.CompletedAt, cur.UpdatedAt = domain.StatusReady, "", nil, &now, now
		cur.ListingTitle, cur.ListingCompany = listing.Title, listing.Company
		cur.SourceRevision, cur.Source, cur.Document, cur.Revision, cur.PageCount = cv.Revision, &source, &doc, 1, pageCount
		cur.Match, cur.Honesty, cur.ChangeLog = &match, &honesty, domain.AppendChanges(nil, res.Changes...)
		if err := tx.UpdateTailoring(ctx, cur); err != nil {
			return err
		}
		if cur.IncludeCoverLetter {
			if _, err := tx.CoverLetterForUpdate(ctx, cur.ID); errors.Is(err, store.ErrNotFound) {
				letterQueued = true
				if err := tx.SaveCoverLetter(ctx, domain.NewCoverLetter(cur, domain.ToneFormal, domain.LengthMedium, now)); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		after := map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "listing_id": cur.ListingID.String(),
			"source_cv_revision": cv.Revision, "score": match.Score, "changes": len(res.Changes),
			"reverted_changes": len(honesty.RejectedChanges), "attempt": t.Attempts, "cover_letter_queued": letterQueued}
		if cur.TargetPages > 0 {
			after["target_pages"] = cur.TargetPages
		}
		if cur.PageCount > 0 {
			after["page_count"] = cur.PageCount
		}
		if condensePasses > 0 {
			after["condense_passes"] = condensePasses
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionComplete, TargetType: store.TargetTailoring, TargetID: cur.ID.String(),
			After: after})
	})
	if errors.Is(err, errTakenOver) {
		logger.Warn("tailoring was taken over by another run; its result is not written")
		return metrics.OutcomeReleased, failure{}
	}
	if err != nil {
		logger.Error("tailoring: store the result", zap.Error(err))
		return "", failure{code: apierrors.Internal.Name, transient: true}
	}
	w.d.Metrics.RevertedChanges(context.WithoutCancel(ctx), "cv", len(res.Honesty.RejectedChanges))
	logger.Info("tailoring ready", zap.Int("changes", len(res.Changes)), zap.Int("reverted_changes", len(res.Honesty.RejectedChanges)),
		zap.Int("score", res.Match.Score), zap.Int("target_pages", t.TargetPages), zap.Int("page_count", pageCount),
		zap.Int("condense_passes", condensePasses), zap.Bool("cover_letter_queued", letterQueued))
	return metrics.OutcomeReady, failure{}
}

// fitTargetPages measures the rendered PDF page count when a PageCounter is configured and, if the
// tailoring has a TargetPages limit that the draft exceeds, runs up to maxCondensePasses focused
// AI condensation passes (each verified against in.Main). Any renderer or condensation error logs
// a warning and keeps the best valid tailored CV already produced.
func (w *Worker) fitTargetPages(ctx context.Context, deadline time.Time, t domain.Tailoring, in aitask.TailorInput, res *aitask.Tailored, logger *zap.Logger) (int, int) {
	if w.d.PageCounter == nil {
		return 0, 0
	}
	pages, err := w.d.PageCounter(ctx, t, res.Document)
	if err != nil {
		logger.Warn("tailoring: measure PDF page count", zap.Error(err))
		return 0, 0
	}
	if t.TargetPages <= 0 || pages <= t.TargetPages {
		return pages, 0
	}
	baseMatch := res.Match
	passes := 0
	for pages > t.TargetPages && passes < maxCondensePasses {
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		passes++
		cCtx, cancel := context.WithDeadline(ctx, deadline)
		out, _, err := ai.GenerateJSON[aitask.TailorOutput](cCtx, w.d.AI, aitask.CondenseRequest(in, res.Document, pages))
		cancel()
		if err != nil {
			logger.Warn("tailoring: condensation pass failed; keeping earlier draft",
				zap.Int("pass", passes), zap.Int("pages", pages), zap.Int("target_pages", t.TargetPages), zap.Error(err))
			break
		}
		condensed, err := aitask.Check(out, in, t.TemplateID)
		if err != nil {
			logger.Warn("tailoring: condensed draft failed validation; keeping earlier draft",
				zap.Int("pass", passes), zap.Int("pages", pages), zap.Error(err))
			break
		}
		nextPages, err := w.d.PageCounter(ctx, t, condensed.Document)
		if err != nil {
			logger.Warn("tailoring: measure condensed PDF page count; keeping earlier draft",
				zap.Int("pass", passes), zap.Error(err))
			break
		}
		if nextPages > pages {
			logger.Info("tailoring: condensation pass did not shorten CV; keeping earlier draft",
				zap.Int("pass", passes), zap.Int("before_pages", pages), zap.Int("after_pages", nextPages))
			break
		}
		// Keep Pass 1's match analysis so match score and coverage reflect the full main CV.
		condensed.Match = baseMatch
		*res = condensed
		if nextPages == pages {
			pages = nextPages
			if passes < maxCondensePasses {
				continue
			}
			break
		}
		pages = nextPages
	}
	return pages, passes
}

var errTakenOver = errors.New("taken over by another run")

// endTailoring stores a run that ended without a result: released (the service is stopping, the
// attempt does not count), retried later (a transient failure, once) or failed.
func (w *Worker) endTailoring(ctx context.Context, t domain.Tailoring, f failure, logger *zap.Logger) string {
	outcome := metrics.OutcomeFailed
	switch {
	case f.canceled:
		outcome = metrics.OutcomeReleased
	case f.transient && t.Attempts < MaxAttempts:
		outcome = metrics.OutcomeRetry
	}
	err := w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.TailoringForUpdate(ctx, uuid.Nil, t.ID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, t.Attempts) {
			return errTakenOver
		}
		now := w.now()
		cur.LeaseUntil, cur.UpdatedAt = nil, now
		switch outcome {
		case metrics.OutcomeReleased:
			cur.Status, cur.Attempts, cur.NextAttemptAt = domain.StatusPending, cur.Attempts-1, now
			return tx.UpdateTailoring(ctx, cur)
		case metrics.OutcomeRetry:
			cur.Status, cur.NextAttemptAt = domain.StatusPending, now.Add(max(w.d.RetryDelay, f.retryAfter))
			return tx.UpdateTailoring(ctx, cur)
		}
		cur.Status, cur.ErrorCode, cur.CompletedAt = domain.StatusFailed, f.code, &now
		if err := tx.UpdateTailoring(ctx, cur); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionComplete, TargetType: store.TargetTailoring, TargetID: cur.ID.String(),
			After: map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "listing_id": cur.ListingID.String(),
				"error_code": f.code, "attempt": t.Attempts}})
	})
	if errors.Is(err, errTakenOver) {
		return metrics.OutcomeReleased
	}
	if err != nil {
		logger.Error("tailoring: store the outcome", zap.Error(err))
		return ""
	}
	logger.Info("tailoring run ended without a result", zap.String("outcome", outcome), zap.String("error_code", f.code))
	return outcome
}
