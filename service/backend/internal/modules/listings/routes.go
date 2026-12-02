package listings

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/marklistingsseen"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/requestrun"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/savesearchprofile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/setlistingstate"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/tracklisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/updatesource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/cvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/getlisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/getsearchprofile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/listlistings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/listsourceruns"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/listsources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/listtechfacets"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/maincvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

// The slices' handlers under their own names, so they can be embedded side by side.
type (
	listDiscoverListings         = listlistings.Handler
	getDiscoverListing           = getlisting.Handler
	listDiscoverTechFacets       = listtechfacets.Handler
	listSources                  = listsources.Handler
	listSourceRuns               = listsourceruns.Handler
	getSearchProfile             = getsearchprofile.Handler
	updateSource                 = updatesource.Handler
	requestRun                   = requestrun.Handler
	saveSearchProfile            = savesearchprofile.Handler
	suggestSearchTermsFromCv     = cvsuggestions.Handler
	suggestSearchTermsFromMainCv = maincvsuggestions.Handler
	setDiscoverListingState      = setlistingstate.Handler
	markDiscoverListingsSeen     = marklistingsseen.Handler
	trackDiscoverListing         = tracklisting.Handler
)

// server puts the slices together into the generated StrictServerInterface: one embedded slice
// handler per operation of the `listings` tag.
type server struct {
	listDiscoverListings
	getDiscoverListing
	listDiscoverTechFacets
	listSources
	listSourceRuns
	getSearchProfile
	updateSource
	requestRun
	saveSearchProfile
	suggestSearchTermsFromCv
	suggestSearchTermsFromMainCv
	setDiscoverListingState
	markDiscoverListingsSeen
	trackDiscoverListing
}

var _ api.StrictServerInterface = server{}

// routes registers the module's operations under CVEnhanced's signed-in guard.
func routes(rt *runtime, auditWriter *audit.Writer, logger *zap.Logger) hosting.RouteRegistrar {
	pool := rt.pool
	w := store.NewWriter(pool, auditWriter, rt.now)
	readTerms := func(ctx context.Context) ([]store.Term, error) {
		terms, _, err := store.SearchTerms(ctx, pool)
		return terms, err
	}
	readListing := func(ctx context.Context, id uuid.UUID, user string) (store.Listing, error) {
		return store.GetListing(ctx, pool, id, user)
	}
	markTracked := func(ctx context.Context, user string, id, jobsID uuid.UUID, created bool, status string) error {
		return w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			before, err := store.LockMark(ctx, tx, user, id)
			if err != nil {
				return err
			}
			if before.State == "" || before.State == store.StateNone {
				after, _ := setlistingstate.Apply(before, store.StateSaved, before.Note, w.Now())
				if err := store.SaveMark(ctx, tx, user, id, after); err != nil {
					return err
				}
			}
			return w.Record(ctx, tx, audit.Entry{
				Action:     tracklisting.Action,
				TargetType: "listing",
				TargetID:   id.String(),
				After: map[string]any{
					"jobs_listing_id": jobsID.String(),
					"created":         created,
					"status":          status,
				},
			})
		})
	}
	return Routes(server{
		listDiscoverListings: listlistings.New(func(ctx context.Context, f store.ListFilter, after *store.ListingKey, limit int) ([]store.Listing, error) {
			return store.ListListings(ctx, pool, f, after, limit)
		}, rt.catalog, rt.now),
		getDiscoverListing: getlisting.New(readListing, rt.catalog),
		listDiscoverTechFacets: listtechfacets.New(func(ctx context.Context, since time.Time) ([]store.Facet, error) {
			return store.TechFacets(ctx, pool, since)
		}, rt.now),
		listSources: listsources.New(func(ctx context.Context, since time.Time) ([]store.SourceStatus, error) {
			return store.ListSourceStatus(ctx, pool, since)
		}, func(ctx context.Context) (sources.Profile, error) {
			terms, err := readTerms(ctx)
			return profile.ForAdapters(terms), err
		}, rt.catalog, rt.now),
		listSourceRuns: listsourceruns.New(func(ctx context.Context, key string, after *store.RunKey, limit int) ([]store.Run, error) {
			return store.ListRuns(ctx, pool, key, after, limit)
		}, rt.catalog),
		getSearchProfile:             getsearchprofile.New(readTerms),
		updateSource:                 updatesource.New(w, rt.catalog),
		requestRun:                   requestrun.New(w, rt.catalog),
		saveSearchProfile:            savesearchprofile.New(w),
		suggestSearchTermsFromCv:     cvsuggestions.New(readTerms, logger),
		suggestSearchTermsFromMainCv: maincvsuggestions.New(rt.candidate, readTerms),
		setDiscoverListingState:      setlistingstate.New(w),
		markDiscoverListingsSeen:     marklistingsseen.New(w),
		trackDiscoverListing:         tracklisting.New(readListing, rt.catalog, rt.tracker, markTracked),
	})
}

// Routes registers the operations of s.
func Routes(s api.StrictServerInterface) hosting.RouteRegistrar {
	handler := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	return func(r chi.Router) {
		api.HandlerWithOptions(handler, api.ChiServerOptions{
			BaseRouter:       r,
			Middlewares:      []api.MiddlewareFunc{access.Guard(Name)},
			ErrorHandlerFunc: apierrors.HandleRequestError,
		})
	}
}
