// Package listtailorings is the query behind GET /api/v1/tailorings: the owner's tailorings (of
// one listing, when asked), newest first, paged by cursor.
package listtailorings

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID   uuid.UUID
	ListingID *uuid.UUID
	Page      paging.Request
}

// Handler answers listTailorings.
type Handler struct {
	query cqrs.Handler[Input, api.TailoringPage]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("tailoring.list_tailorings", func(ctx context.Context, in Input) (api.TailoringPage, error) {
		rows, err := s.ListTailorings(ctx, in.OwnerID, in.ListingID, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return api.TailoringPage{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(s domain.Summary) paging.Cursor {
			return paging.Cursor{Time: s.CreatedAt, ID: s.ID}
		})
		out := api.TailoringPage{Items: make([]api.TailoringSummary, 0, len(items)), NextCursor: next}
		for _, s := range items {
			out.Items = append(out.Items, apimap.Summary(s))
		}
		return out, nil
	})}
}

// Handle implements the listTailorings operation.
func (h *Handler) Handle(ctx context.Context, req api.ListTailoringsRequestObject) (api.ListTailoringsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	page, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ListingID: req.Params.ListingId, Page: page})
	if err != nil {
		return nil, err
	}
	return api.ListTailorings200JSONResponse(out), nil
}
