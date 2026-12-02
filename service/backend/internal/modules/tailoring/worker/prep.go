package worker

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

func (w *Worker) runPreps(ctx context.Context) (int, error) {
	now := w.now()
	claimed, err := w.d.Store.ClaimPreps(ctx, now, now.Add(w.d.Lease), batch)
	if err != nil {
		return 0, err
	}
	for _, p := range claimed {
		w.writePrep(ctx, p)
	}
	return len(claimed), nil
}

func (w *Worker) writePrep(ctx context.Context, p domain.InterviewPrep) {
	logger := w.d.Logger.With(zap.String("tailoring_id", p.TailoringID.String()), zap.String("interview_prep_id", p.ID.String()),
		zap.Int("attempt", p.Attempts), zap.String("kind", "interview_prep"))
	outcome, dropped, f := w.prepOnce(ctx, p, logger)
	if outcome == "" {
		outcome = w.endPrep(ctx, p, f, logger)
	}
	if outcome != "" {
		w.d.Metrics.InterviewPrep(context.WithoutCancel(ctx), outcome, dropped)
	}
}

// prepOnce writes the preparation; it returns the outcome and the talking points dropped when it
// stored one, else the failure.
func (w *Worker) prepOnce(ctx context.Context, p domain.InterviewPrep, logger *zap.Logger) (string, int, failure) {
	if p.Attempts > maxRuns {
		return "", 0, failure{code: apierrors.Internal.Name}
	}
	t, err := w.d.Store.Tailoring(ctx, p.OwnerID, p.TailoringID)
	if err != nil {
		return "", 0, classify(ctx, err)
	}
	if t.Status != domain.StatusReady || t.Document == nil || t.Source == nil {
		return "", 0, failure{code: apierrors.TailoringNotReady.Name}
	}
	listing, err := w.d.Jobs.Listing(ctx, t.OwnerID, t.ListingID)
	var apiErr *apierrors.Error
	switch {
	case errors.As(err, &apiErr) && apiErr.Entry == apierrors.ListingNotFound:
		// The listing is gone: the preparation is written from what the tailoring kept of it.
		listing = contracts.JobListing{ID: t.ListingID, Title: t.ListingTitle, Company: t.ListingCompany, Language: t.Language}
	case err != nil:
		return "", 0, classify(ctx, err)
	}
	in := aitask.InterviewPrepInput{Main: *t.Source, Tailored: *t.Document, Listing: listing, Match: t.Match, Language: p.Language,
		Focus: p.Focus, Count: p.Count}
	aiCtx, cancel := context.WithTimeout(ctx, max(w.d.Lease-time.Minute, time.Minute))
	out, _, err := ai.GenerateJSON[aitask.InterviewPrepOutput](aiCtx, w.d.AI, aitask.InterviewPrepRequest(in))
	cancel()
	if err != nil {
		return "", 0, classify(ctx, err)
	}
	newID := w.d.NewID
	if newID == nil {
		newID = func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	}
	checked := aitask.CheckInterviewPrep(out, in, newID)
	w.d.Metrics.RevertedChanges(context.WithoutCancel(ctx), "interview_prep", len(checked.Honesty.Dropped))
	dropped := checked.Honesty.DroppedTalkingPoints()
	if !checked.OK {
		return "", dropped, failure{code: apierrors.InterviewPrepNothingTruthful.Name}
	}
	err = w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.PrepForUpdate(ctx, uuid.Nil, uuid.Nil, p.ID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, p.Attempts) {
			return errTakenOver
		}
		now := w.now()
		content, honesty := checked.Content, checked.Honesty
		cur.Status, cur.ErrorCode, cur.LeaseUntil, cur.UpdatedAt, cur.CompletedAt = domain.StatusReady, "", nil, now, &now
		cur.Content, cur.Honesty = &content, &honesty
		cur.Notes.Checklist = make([]bool, len(content.Checklist))
		if err := tx.UpdatePrep(ctx, cur); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionPrepComplete, TargetType: store.TargetInterviewPrep, TargetID: cur.ID.String(),
			After: map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "tailoring_id": cur.TailoringID.String(),
				"version": cur.Version, "questions": len(content.Questions), "dropped": len(honesty.Dropped),
				"dropped_talking_points": dropped, "attempt": p.Attempts}})
	})
	if errors.Is(err, errTakenOver) {
		logger.Warn("interview preparation was taken over by another run; its result is not written")
		return metrics.OutcomeReleased, 0, failure{}
	}
	if err != nil {
		logger.Error("interview preparation: store the result", zap.Error(err))
		return "", 0, failure{code: apierrors.Internal.Name, transient: true}
	}
	logger.Info("interview preparation ready", zap.Int("questions", len(checked.Content.Questions)),
		zap.Int("dropped", len(checked.Honesty.Dropped)), zap.Int("dropped_talking_points", dropped))
	return metrics.OutcomeReady, dropped, failure{}
}

// endPrep stores a run that ended without a result: released, retried later (once) or failed.
func (w *Worker) endPrep(ctx context.Context, p domain.InterviewPrep, f failure, logger *zap.Logger) string {
	outcome := metrics.OutcomeFailed
	switch {
	case f.canceled:
		outcome = metrics.OutcomeReleased
	case f.transient && p.Attempts < MaxAttempts:
		outcome = metrics.OutcomeRetry
	}
	err := w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.PrepForUpdate(ctx, uuid.Nil, uuid.Nil, p.ID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, p.Attempts) {
			return errTakenOver
		}
		now := w.now()
		cur.LeaseUntil, cur.UpdatedAt = nil, now
		switch outcome {
		case metrics.OutcomeReleased:
			cur.Status, cur.Attempts, cur.NextAttemptAt = domain.StatusPending, cur.Attempts-1, now
			return tx.UpdatePrep(ctx, cur)
		case metrics.OutcomeRetry:
			cur.Status, cur.NextAttemptAt = domain.StatusPending, now.Add(max(w.d.RetryDelay, f.retryAfter))
			return tx.UpdatePrep(ctx, cur)
		}
		cur.Status, cur.ErrorCode, cur.CompletedAt = domain.StatusFailed, f.code, &now
		if err := tx.UpdatePrep(ctx, cur); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionPrepComplete, TargetType: store.TargetInterviewPrep, TargetID: cur.ID.String(),
			After: map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "tailoring_id": cur.TailoringID.String(),
				"version": cur.Version, "error_code": f.code, "attempt": p.Attempts}})
	})
	if errors.Is(err, errTakenOver) {
		return metrics.OutcomeReleased
	}
	if err != nil {
		logger.Error("interview preparation: store the outcome", zap.Error(err))
		return ""
	}
	logger.Info("interview preparation run ended without a result", zap.String("outcome", outcome), zap.String("error_code", f.code))
	return outcome
}
