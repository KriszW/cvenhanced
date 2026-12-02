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
	"go.uber.org/zap"
)

func (w *Worker) writeLetter(ctx context.Context, c domain.CoverLetter) {
	logger := w.d.Logger.With(zap.String("tailoring_id", c.TailoringID.String()), zap.Int("attempt", c.Attempts), zap.String("kind", "cover_letter"))
	outcome, f := w.letterOnce(ctx, c, logger)
	if outcome == "" {
		outcome = w.endLetter(ctx, c, f, logger)
	}
	if outcome != "" {
		w.d.Metrics.CoverLetter(context.WithoutCancel(ctx), outcome)
	}
}

func (w *Worker) letterOnce(ctx context.Context, c domain.CoverLetter, logger *zap.Logger) (string, failure) {
	if c.Attempts > maxRuns {
		return "", failure{code: apierrors.Internal.Name}
	}
	t, err := w.d.Store.Tailoring(ctx, c.OwnerID, c.TailoringID)
	if err != nil {
		return "", classify(ctx, err)
	}
	if t.Status != domain.StatusReady || t.Document == nil || t.Source == nil {
		return "", failure{code: apierrors.TailoringNotReady.Name}
	}
	listing, err := w.d.Jobs.Listing(ctx, t.OwnerID, t.ListingID)
	var apiErr *apierrors.Error
	switch {
	case errors.As(err, &apiErr) && apiErr.Entry == apierrors.ListingNotFound:
		// The listing is gone: the letter is written from what the tailoring kept of it.
		listing = contracts.JobListing{ID: t.ListingID, Title: t.ListingTitle, Company: t.ListingCompany, Language: t.Language}
	case err != nil:
		return "", classify(ctx, err)
	}
	aiCtx, cancel := context.WithTimeout(ctx, max(w.d.Lease-time.Minute, time.Minute))
	out, _, err := ai.GenerateJSON[aitask.CoverLetterOutput](aiCtx, w.d.AI, aitask.CoverLetterRequest(aitask.CoverLetterInput{
		Tailored: *t.Document, Listing: listing, Language: c.Language, Tone: c.Tone, Length: c.Length,
	}))
	cancel()
	if err != nil {
		return "", classify(ctx, err)
	}
	content, findings, ok := aitask.CheckLetter(out, *t.Source, *t.Document, listing, c.Language, t.Document.Basics.Name)
	w.d.Metrics.RevertedChanges(context.WithoutCancel(ctx), "cover_letter", len(findings))
	if !ok {
		return "", failure{code: apierrors.CoverLetterNothingTruthful.Name}
	}
	err = w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.CoverLetterForUpdate(ctx, c.TailoringID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, c.Attempts) {
			return errTakenOver
		}
		now := w.now()
		if cur.Content != nil && cur.Revision > 0 {
			if err := tx.InsertLetterRevision(ctx, domain.LetterRevision{ID: w.d.NewID(), TailoringID: cur.TailoringID, OwnerID: cur.OwnerID,
				Revision: cur.Revision, Content: *cur.Content, SavedAt: cur.UpdatedAt, ReplacedAt: now}); err != nil {
				return err
			}
		}
		honesty := domain.NewHonestyReport(findings)
		cur.Status, cur.ErrorCode, cur.LeaseUntil, cur.UpdatedAt = domain.StatusReady, "", nil, now
		cur.Content, cur.Honesty, cur.Revision = &content, &honesty, cur.Revision+1
		if err := tx.SaveCoverLetter(ctx, cur); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionLetterComplete, TargetType: store.TargetCoverLetter, TargetID: cur.TailoringID.String(),
			After: map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "revision": cur.Revision,
				"reverted_changes": len(findings), "attempt": c.Attempts}})
	})
	if errors.Is(err, errTakenOver) {
		logger.Warn("cover letter was taken over by another run; its result is not written")
		return metrics.OutcomeReleased, failure{}
	}
	if err != nil {
		logger.Error("cover letter: store the result", zap.Error(err))
		return "", failure{code: apierrors.Internal.Name, transient: true}
	}
	logger.Info("cover letter ready", zap.Int("reverted_changes", len(findings)), zap.Int("paragraphs", len(content.Paragraphs)))
	return metrics.OutcomeReady, failure{}
}

func (w *Worker) endLetter(ctx context.Context, c domain.CoverLetter, f failure, logger *zap.Logger) string {
	outcome := metrics.OutcomeFailed
	switch {
	case f.canceled:
		outcome = metrics.OutcomeReleased
	case f.transient && c.Attempts < MaxAttempts:
		outcome = metrics.OutcomeRetry
	}
	err := w.d.Store.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.CoverLetterForUpdate(ctx, c.TailoringID)
		if err != nil {
			return err
		}
		if !owned(cur.Status, cur.Attempts, c.Attempts) {
			return errTakenOver
		}
		now := w.now()
		cur.LeaseUntil, cur.UpdatedAt = nil, now
		switch outcome {
		case metrics.OutcomeReleased:
			cur.Status, cur.Attempts, cur.NextAttemptAt = domain.StatusPending, cur.Attempts-1, now
			return tx.SaveCoverLetter(ctx, cur)
		case metrics.OutcomeRetry:
			cur.Status, cur.NextAttemptAt = domain.StatusPending, now.Add(max(w.d.RetryDelay, f.retryAfter))
			return tx.SaveCoverLetter(ctx, cur)
		}
		cur.Status, cur.ErrorCode = domain.StatusFailed, f.code
		if err := tx.SaveCoverLetter(ctx, cur); err != nil {
			return err
		}
		return tx.Audit(ctx, audit.Entry{Action: store.ActionLetterComplete, TargetType: store.TargetCoverLetter, TargetID: cur.TailoringID.String(),
			After: map[string]any{"status": cur.Status, "owner_id": cur.OwnerID.String(), "error_code": f.code, "attempt": c.Attempts}})
	})
	if errors.Is(err, errTakenOver) {
		return metrics.OutcomeReleased
	}
	if err != nil {
		logger.Error("cover letter: store the outcome", zap.Error(err))
		return ""
	}
	logger.Info("cover letter run ended without a result", zap.String("outcome", outcome), zap.String("error_code", f.code))
	return outcome
}
