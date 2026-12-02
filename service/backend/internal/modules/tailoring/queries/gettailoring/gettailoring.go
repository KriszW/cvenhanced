// Package gettailoring is the query behind GET /api/v1/tailorings/{id}: one of the owner's
// tailorings with its cover letter (the page polls it while the job runs).
package gettailoring

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
}

// Handler answers getTailoring.
type Handler struct {
	query cqrs.Handler[Input, api.Tailoring]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("tailoring.get_tailoring", func(ctx context.Context, in Input) (api.Tailoring, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return api.Tailoring{}, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return api.Tailoring{}, err
		}
		var letter *domain.CoverLetter
		c, err := s.CoverLetter(ctx, in.OwnerID, in.ID)
		switch {
		case err == nil:
			letter = &c
		case !errors.Is(err, store.ErrNotFound):
			return api.Tailoring{}, err
		}
		return apimap.Tailoring(t, letter), nil
	})}
}

// Handle implements the getTailoring operation.
func (h *Handler) Handle(ctx context.Context, req api.GetTailoringRequestObject) (api.GetTailoringResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	t, err := h.query(ctx, Input{OwnerID: ownerID, ID: req.Id})
	if err != nil {
		return nil, err
	}
	return api.GetTailoring200JSONResponse(t), nil
}
