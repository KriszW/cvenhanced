// Package getlisting is the query behind GET /api/v1/jobs/listings/{id}: one of the owner's
// listings with every section, the notes and the status history.
package getlisting

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
}

// Output is the listing and its history.
type Output struct {
	Listing domain.Listing
	History []domain.StatusChange
}

// Handler answers getListing.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("jobs.get_listing", func(ctx context.Context, in Input) (Output, error) {
		l, err := s.Listing(ctx, in.OwnerID, in.ListingID)
		if errors.Is(err, store.ErrNotFound) {
			return Output{}, apierrors.ListingNotFound.Err()
		}
		if err != nil {
			return Output{}, err
		}
		history, err := s.History(ctx, in.OwnerID, in.ListingID)
		if err != nil {
			return Output{}, err
		}
		return Output{Listing: l, History: history}, nil
	})}
}

// Handle implements the getListing operation.
func (h *Handler) Handle(ctx context.Context, req api.GetListingRequestObject) (api.GetListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ListingID: req.Id})
	if err != nil {
		return nil, err
	}
	return api.GetListing200JSONResponse(apimap.Listing(out.Listing, out.History)), nil
}
