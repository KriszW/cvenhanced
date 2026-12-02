// Package retrytailoring is the command behind POST /api/v1/tailorings/{id}/retry: put a failed
// tailoring back to pending, so the background job runs it again with the main CV and the listing
// as they are now. Audited as tailoring.tailoring.retry.
package retrytailoring

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
}

type output struct {
	tailoring domain.Tailoring
	letter    *domain.CoverLetter
}

// Handler answers retryTailoring.
type Handler struct {
	command cqrs.Handler[Input, output]
	kick    func()
}

// New returns the handler.
func New(s store.Store, client ai.Client, clock func() time.Time, kick func()) *Handler {
	return &Handler{kick: kick, command: cqrs.Command("tailoring.retry_tailoring", func(ctx context.Context, in Input) (output, error) {
		var out output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			t, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			}
			if err != nil {
				return err
			}
			if t.Status != domain.StatusFailed {
				return apierrors.TailoringNotFailed.Err()
			}
			if !client.Configured() {
				return apierrors.AINotConfigured.Err()
			}
			before := t.ErrorCode
			now := domain.Now(clock)
			t.Status, t.ErrorCode, t.Attempts, t.NextAttemptAt, t.LeaseUntil, t.CompletedAt, t.UpdatedAt =
				domain.StatusPending, "", 0, now, nil, nil, now
			if err := tx.UpdateTailoring(ctx, t); err != nil {
				return err
			}
			out.tailoring = t
			if c, err := tx.CoverLetterForUpdate(ctx, t.ID); err == nil {
				out.letter = &c
			} else if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionRetry, TargetType: store.TargetTailoring, TargetID: t.ID.String(),
				Before: map[string]any{"status": domain.StatusFailed, "error_code": before}, After: map[string]any{"status": t.Status}})
		})
		return out, err
	})}
}

// Handle implements the retryTailoring operation.
func (h *Handler) Handle(ctx context.Context, req api.RetryTailoringRequestObject) (api.RetryTailoringResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id})
	if err != nil {
		return nil, err
	}
	if h.kick != nil {
		h.kick()
	}
	return api.RetryTailoring202JSONResponse(apimap.Tailoring(out.tailoring, out.letter)), nil
}
