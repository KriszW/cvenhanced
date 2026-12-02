// Package getlisting is the query slice behind GET /api/v1/listings/{id}: one listing with its
// description and the caller's own mark. Read-only on the pool. Guarded by listings.read.
package getlisting

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Reader reads one listing (store.GetListing on the pool).
type Reader func(ctx context.Context, id uuid.UUID, user string) (store.Listing, error)

// Handler implements the getDiscoverListing operation.
type Handler struct {
	query cqrs.Handler[uuid.UUID, api.DiscoverListingDetail]
}

// New builds the slice.
func New(read Reader, cat views.Catalog) Handler {
	return Handler{query: cqrs.Query("listings.getlisting", func(ctx context.Context, id uuid.UUID) (api.DiscoverListingDetail, error) {
		user := ""
		if u := auth.Current(ctx); u != nil {
			user = u.Id
		}
		l, err := read(ctx, id, user)
		if errors.Is(err, store.ErrNotFound) {
			return api.DiscoverListingDetail{}, apierrors.DiscoverListingNotFound.Err()
		}
		if err != nil {
			return api.DiscoverListingDetail{}, err
		}
		return views.ListingDetail(l, cat), nil
	})}
}

// GetDiscoverListing answers the operation.
func (h Handler) GetDiscoverListing(ctx context.Context, req api.GetDiscoverListingRequestObject) (api.GetDiscoverListingResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetDiscoverListing200JSONResponse(out), nil
}
