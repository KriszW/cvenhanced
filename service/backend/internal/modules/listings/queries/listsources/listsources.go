// Package listsources is the query slice behind GET /api/v1/sources: every registered source with
// its settings, its last finished run, its listings posted in the last 72 hours, the attribution
// its terms ask for and, for a source that searches by the search profile, how many of its terms
// one run searches, in display order. Read-only on the pool. Guarded by listings.read.
package listsources

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
)

// Reader reads the stored sources (store.ListSourceStatus on the pool).
type Reader func(ctx context.Context, since time.Time) ([]store.SourceStatus, error)

// ProfileReader reads the search profile as the adapters get it.
type ProfileReader func(ctx context.Context) (sources.Profile, error)

// Handler implements the listSources operation.
type Handler struct {
	query cqrs.Handler[struct{}, api.SourceList]
}

// New builds the slice.
func New(read Reader, readProfile ProfileReader, cat views.Catalog, now func() time.Time) Handler {
	return Handler{query: cqrs.Query("listings.listsources", func(ctx context.Context, _ struct{}) (api.SourceList, error) {
		t := now()
		rows, err := read(ctx, t.Add(-views.DefaultHours*time.Hour))
		if err != nil {
			return api.SourceList{}, err
		}
		profile, err := readProfile(ctx)
		if err != nil {
			return api.SourceList{}, err
		}
		byKey := map[string]store.SourceStatus{}
		for _, r := range rows {
			byKey[r.Key] = r
		}
		out := api.SourceList{Items: []api.Source{}}
		for _, info := range cat.Infos() {
			r, ok := byKey[info.Key]
			if !ok {
				continue // not stored yet: the startup inserts it
			}
			s := api.Source{
				Key:                    info.Key,
				Name:                   info.Name,
				HomeUrl:                info.HomeURL,
				Attribution:            info.Attribution,
				Enabled:                r.Enabled,
				IntervalMinutes:        int32(r.IntervalMinutes),                  //nolint:gosec // minutes, bounded by the contract
				DefaultIntervalMinutes: int32(info.DefaultInterval / time.Minute), //nolint:gosec // minutes of a day or so
				MinIntervalMinutes:     int32(info.MinInterval / time.Minute),     //nolint:gosec // minutes of a day or so
				NextRunAt:              r.NextRunAt.UTC(),
				RunRequested:           r.RunRequestedAt != nil,
				Running:                r.LeaseUntil != nil && r.LeaseUntil.After(t),
				ListingsLast72h:        int32(r.RecentListings), //nolint:gosec // a count of listings
			}
			if r.LastRun != nil {
				run := views.Run(*r.LastRun)
				s.LastRun = &run
			}
			if plan, ok := cat.SearchPlan(info.Key, profile); ok {
				s.Search = &api.SourceSearch{Kind: api.SourceSearchKind(plan.Kind), Cap: int32(plan.Cap), //nolint:gosec // a handful of terms
					Searched: int32(plan.Searched), Total: int32(plan.Total)} //nolint:gosec // a handful of terms
			}
			out.Items = append(out.Items, s)
		}
		return out, nil
	})}
}

// ListSources answers the operation.
func (h Handler) ListSources(ctx context.Context, _ api.ListSourcesRequestObject) (api.ListSourcesResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.ListSources200JSONResponse(out), nil
}
