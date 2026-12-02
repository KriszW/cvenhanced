// Package latestsuggestions is the query behind GET /api/v1/cv/suggestions/latest: the most recent
// analysis of the main CV with its suggestions and their state.
package latestsuggestions

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Handler answers getLatestCvSuggestions.
type Handler struct {
	query cqrs.Handler[uuid.UUID, domain.SuggestionRun]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("candidate.latest_suggestions", func(ctx context.Context, ownerID uuid.UUID) (domain.SuggestionRun, error) {
		run, err := s.LatestSuggestionRun(ctx, ownerID)
		if errors.Is(err, store.ErrNotFound) {
			return domain.SuggestionRun{}, apierrors.CvSuggestionsNotFound.Err()
		}
		return run, err
	})}
}

// Handle implements the getLatestCvSuggestions operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetLatestCvSuggestionsRequestObject) (api.GetLatestCvSuggestionsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	run, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.GetLatestCvSuggestions200JSONResponse(apimap.Run(run)), nil
}
