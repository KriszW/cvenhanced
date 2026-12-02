// Package listtechfacets is the query slice behind GET /api/v1/listings/tech-facets: the
// technologies of the listings posted within the window, with counts, most frequent first (for
// the filter picker). Read-only on the pool. Guarded by listings.read.
package listtechfacets

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
)

// Reader counts technologies (store.TechFacets on the pool).
type Reader func(ctx context.Context, since time.Time) ([]store.Facet, error)

// Handler implements the listDiscoverTechFacets operation.
type Handler struct {
	query cqrs.Handler[api.ListDiscoverTechFacetsParams, api.TechFacets]
}

// New builds the slice.
func New(read Reader, now func() time.Time) Handler {
	return Handler{query: cqrs.Query("listings.listtechfacets", func(ctx context.Context, p api.ListDiscoverTechFacetsParams) (api.TechFacets, error) {
		hours, err := views.Hours(p.PostedWithinHours)
		if err != nil {
			return api.TechFacets{}, err
		}
		facets, err := read(ctx, now().Add(-time.Duration(hours)*time.Hour))
		if err != nil {
			return api.TechFacets{}, err
		}
		out := api.TechFacets{}
		out.Items = make([]struct {
			Count int32  `json:"count"`
			Name  string `json:"name"`
		}, 0, len(facets))
		for _, f := range facets {
			out.Items = append(out.Items, struct {
				Count int32  `json:"count"`
				Name  string `json:"name"`
			}{Count: int32(f.Count), Name: f.Name}) //nolint:gosec // a count of listings
		}
		return out, nil
	})}
}

// ListDiscoverTechFacets answers the operation.
func (h Handler) ListDiscoverTechFacets(ctx context.Context, req api.ListDiscoverTechFacetsRequestObject) (api.ListDiscoverTechFacetsResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, req.Params)
	if err != nil {
		return nil, err
	}
	return api.ListDiscoverTechFacets200JSONResponse(out), nil
}
