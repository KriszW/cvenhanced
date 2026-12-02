// Package listlistings is the query behind GET /api/v1/jobs/listings: the owner's listings, newest
// first, filtered by status and by words of the title or company (accent- and case-insensitive),
// paged by cursor.
package listlistings

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	Filter  store.Filter
	Page    paging.Request
}

// Output is one page.
type Output struct {
	Items      []domain.Summary
	NextCursor *string
}

// Handler answers listListings.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("jobs.list_listings", func(ctx context.Context, in Input) (Output, error) {
		rows, err := s.ListSummaries(ctx, in.OwnerID, in.Filter, in.Page.Before, in.Page.Limit+1)
		if err != nil {
			return Output{}, err
		}
		items, next := paging.Page(rows, in.Page.Limit, func(l domain.Summary) paging.Cursor {
			return paging.Cursor{Time: l.CreatedAt, ID: l.ID}
		})
		return Output{Items: items, NextCursor: next}, nil
	})}
}

// Handle implements the listListings operation.
func (h *Handler) Handle(ctx context.Context, req api.ListListingsRequestObject) (api.ListListingsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	page, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	var f store.Filter
	if req.Params.Status != nil {
		for _, st := range *req.Params.Status {
			f.Statuses = append(f.Statuses, domain.Status(st))
		}
	}
	if req.Params.Q != nil {
		f.Words = textsearch.Words(*req.Params.Q)
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, Filter: f, Page: page})
	if err != nil {
		return nil, err
	}
	items := make([]api.ListingSummary, 0, len(out.Items))
	for _, l := range out.Items {
		items = append(items, apimap.Summary(l))
	}
	return api.ListListings200JSONResponse{Items: items, NextCursor: out.NextCursor}, nil
}
