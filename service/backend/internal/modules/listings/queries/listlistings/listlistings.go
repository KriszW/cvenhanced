// Package listlistings is the query slice behind GET /api/v1/listings: one page of the listings
// posted within the last hours asked for (72 by default, D-19), filtered, newest posting first
// (posting time, then id), each with the caller's own mark; those the caller dismissed only when
// the state filter asks for them. Read-only on the pool. Guarded by listings.read.
package listlistings

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/google/uuid"
)

// Reader lists listings (store.ListListings on the pool; a fake in tests).
type Reader func(ctx context.Context, f store.ListFilter, after *store.ListingKey, limit int) ([]store.Listing, error)

// Handler implements the listDiscoverListings operation.
type Handler struct {
	query cqrs.Handler[api.ListDiscoverListingsParams, api.DiscoverListingList]
}

// New builds the slice.
func New(read Reader, cat views.Catalog, now func() time.Time) Handler {
	return Handler{query: cqrs.Query("listings.listlistings", func(ctx context.Context, p api.ListDiscoverListingsParams) (api.DiscoverListingList, error) {
		pageSize, err := views.PageSize(p.Limit)
		if err != nil {
			return api.DiscoverListingList{}, err
		}
		hours, err := views.Hours(p.PostedWithinHours)
		if err != nil {
			return api.DiscoverListingList{}, err
		}
		f := store.ListFilter{Since: now().Add(-time.Duration(hours) * time.Hour)}
		if p.Q != nil {
			f.Q = *p.Q
		}
		if p.Source != nil {
			f.Source = *p.Source
		}
		if p.WorkMode != nil {
			f.WorkMode = string(*p.WorkMode)
		}
		if p.Seniority != nil {
			f.Seniority = string(*p.Seniority)
		}
		if p.Country != nil {
			f.Country = *p.Country
		}
		if p.Tech != nil {
			f.Tech = *p.Tech
		}
		if p.AllowedLanguage != nil {
			f.AllowedLanguages = *p.AllowedLanguage
		}
		if user := auth.Current(ctx); user != nil {
			f.User = user.Id
		}
		if p.State != nil {
			for _, s := range *p.State {
				f.States = append(f.States, string(s))
			}
		}
		f.Unseen = p.Unseen
		var after *store.ListingKey
		if p.Before != nil {
			t, id, err := views.DecodeTimeCursor(*p.Before)
			parsed, perr := uuid.Parse(id)
			if err != nil || perr != nil {
				return api.DiscoverListingList{}, views.BadCursor()
			}
			after = &store.ListingKey{PostedAt: t, ID: parsed}
		}
		rows, err := read(ctx, f, after, pageSize+1) // one more tells whether a next page exists
		if err != nil {
			return api.DiscoverListingList{}, err
		}
		out := api.DiscoverListingList{Items: make([]api.DiscoverListing, 0, min(len(rows), pageSize))}
		if len(rows) > pageSize {
			rows = rows[:pageSize]
			last := rows[len(rows)-1]
			cursor := views.EncodeTimeCursor(last.PostedAt, last.ID.String())
			out.NextCursor = &cursor
		}
		for _, r := range rows {
			out.Items = append(out.Items, views.Listing(r, cat))
		}
		return out, nil
	})}
}

// ListDiscoverListings answers the operation.
func (h Handler) ListDiscoverListings(ctx context.Context, req api.ListDiscoverListingsRequestObject) (api.ListDiscoverListingsResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, req.Params)
	if err != nil {
		return nil, err
	}
	return api.ListDiscoverListings200JSONResponse(out), nil
}
