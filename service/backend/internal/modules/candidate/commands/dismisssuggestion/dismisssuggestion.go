// Package dismisssuggestion is the command behind POST /api/v1/cv/suggestions/{id}/items/{n}/dismiss:
// the suggestion is marked dismissed; the CV does not change. Audited as
// candidate.cv.suggestion.dismiss.
package dismisssuggestion

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	RunID   uuid.UUID
	N       int
}

// Handler answers dismissCvSuggestion.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.dismiss_suggestion", func(ctx context.Context, in Input) (struct{}, error) {
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			run, err := tx.SuggestionRunForUpdate(ctx, in.OwnerID, in.RunID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.CvSuggestionsNotFound.Err()
			}
			if err != nil {
				return err
			}
			if in.N < 0 || in.N >= len(run.Items) {
				return apierrors.CvSuggestionsNotFound.Err()
			}
			item := run.Items[in.N]
			if item.State != domain.SuggestionOpen {
				return apierrors.CvSuggestionClosed.WithDetails(map[string]any{"state": item.State})
			}
			now := domain.Now(clock)
			item.State, item.DecidedAt = domain.SuggestionDismissed, &now
			run.Items[in.N] = item
			if err := tx.UpdateSuggestionRun(ctx, run); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionSuggestionDismiss, TargetType: store.TargetSuggestionRun, TargetID: run.ID.String(),
				After: map[string]any{"n": in.N, "field": item.Field, "source": item.Source, "kind": item.Kind},
			})
		})
		if err != nil {
			return struct{}{}, err
		}
		m.SuggestionDecided(ctx, domain.SuggestionDismissed)
		return struct{}{}, nil
	})}
}

// Handle implements the dismissCvSuggestion operation.
func (h *Handler) Handle(ctx context.Context, req api.DismissCvSuggestionRequestObject) (api.DismissCvSuggestionResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, RunID: req.Id, N: int(req.N)}); err != nil {
		return nil, err
	}
	return api.DismissCvSuggestion204Response{}, nil
}
