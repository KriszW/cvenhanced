package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
	alertsapi "github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill"
	autofillstoretest "github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate"
	candidatestore "github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox"
	inboxstoretest "github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs"
	jobsstoretest "github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	listingsapi "github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/cvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/maincvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring"
	tailoringstoretest "github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/system"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/zap"
)

const appOrigin = "http://localhost:8480"

// newHandler is every module's routes in the real chain, with the identity module on an in-memory
// store (the same wiring as Options, without a database).
func newHandler(t *testing.T, localOwner bool, logger *zap.Logger, extra ...hosting.RouteRegistrar) (http.Handler, identity.Wiring) {
	t.Helper()
	w, err := identity.New(context.Background(), identity.Params{
		Store:  storetest.New(),
		Config: config.Identity{LocalOwner: localOwner, AllowedOrigins: []string{appOrigin}},
		Clock:  time.Now,
		NewID:  func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Meter:  noop.NewMeterProvider().Meter(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	candidateWiring := newCandidate(t)
	jobsWiring := jobs.New(jobs.Params{
		Store: jobsstoretest.New(), AI: ai.NotConfigured(ai.Options{}), Clock: time.Now,
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, Meter: noop.NewMeterProvider().Meter(""),
	})
	tailoringWiring := newTailoring(t, candidateWiring.Candidate, JobsContract(jobsWiring.Listings))
	readEmptyTerms := func(context.Context) ([]store.Term, error) { return nil, nil }
	routes := append([]hosting.RouteRegistrar{
		system.Routes(system.Info{Build: system.Build{Version: "1.2.3", Commit: "abc1234"}, Env: "test", OwnerMode: localOwner}),
		w.Routes,
		candidateWiring.Routes,
		jobsWiring.Routes,
		tailoringWiring.Routes,
		newAutofill(t, candidateWiring.Candidate, JobsContract(jobsWiring.Listings), tailoringWiring.Tailoring).Routes,
		inbox.New(inbox.Params{Store: inboxstoretest.New(time.Now)}).Routes,
		listings.Routes(guardedListingsServer{
			cv:     cvsuggestions.New(readEmptyTerms, zap.NewNop()),
			mainCV: maincvsuggestions.New(candidateWiring.Candidate, readEmptyTerms),
		}),
		alerts.Routes(guardedAlertsServer{}),
	}, extra...)
	return apptest.Handler(t, apptest.Options{Hooks: &w.Hooks, Routes: routes, Logger: logger,
		BodyLimits: []middlewares.BodyLimit{
			candidate.PhotoBodyLimit,
			autofill.BodyLimitRule,
			{Prefix: cvsuggestions.Path, Bytes: cvsuggestions.MaxBodyBytes},
		}}), w
}

type guardedListingsServer struct {
	cv     cvsuggestions.Handler
	mainCV maincvsuggestions.Handler
}

func (guardedListingsServer) ListDiscoverListings(context.Context, listingsapi.ListDiscoverListingsRequestObject) (listingsapi.ListDiscoverListingsResponseObject, error) {
	return listingsapi.ListDiscoverListings200JSONResponse{Items: []listingsapi.DiscoverListing{}}, nil
}

func (guardedListingsServer) MarkDiscoverListingsSeen(context.Context, listingsapi.MarkDiscoverListingsSeenRequestObject) (listingsapi.MarkDiscoverListingsSeenResponseObject, error) {
	return listingsapi.MarkDiscoverListingsSeen204Response{}, nil
}

func (guardedListingsServer) ListDiscoverTechFacets(context.Context, listingsapi.ListDiscoverTechFacetsRequestObject) (listingsapi.ListDiscoverTechFacetsResponseObject, error) {
	return listingsapi.ListDiscoverTechFacets200JSONResponse{}, nil
}

func (guardedListingsServer) GetDiscoverListing(context.Context, listingsapi.GetDiscoverListingRequestObject) (listingsapi.GetDiscoverListingResponseObject, error) {
	return nil, apierrors.DiscoverListingNotFound.Err()
}

func (guardedListingsServer) SetDiscoverListingState(context.Context, listingsapi.SetDiscoverListingStateRequestObject) (listingsapi.SetDiscoverListingStateResponseObject, error) {
	return nil, apierrors.DiscoverListingNotFound.Err()
}

func (guardedListingsServer) TrackDiscoverListing(context.Context, listingsapi.TrackDiscoverListingRequestObject) (listingsapi.TrackDiscoverListingResponseObject, error) {
	return nil, apierrors.DiscoverListingNotFound.Err()
}

func (guardedListingsServer) GetSearchProfile(context.Context, listingsapi.GetSearchProfileRequestObject) (listingsapi.GetSearchProfileResponseObject, error) {
	return listingsapi.GetSearchProfile200JSONResponse{Terms: []listingsapi.SearchTerm{}}, nil
}

func (guardedListingsServer) SaveSearchProfile(context.Context, listingsapi.SaveSearchProfileRequestObject) (listingsapi.SaveSearchProfileResponseObject, error) {
	return listingsapi.SaveSearchProfile200JSONResponse{Terms: []listingsapi.SearchTerm{}}, nil
}

func (s guardedListingsServer) SuggestSearchTermsFromCv(ctx context.Context, r listingsapi.SuggestSearchTermsFromCvRequestObject) (listingsapi.SuggestSearchTermsFromCvResponseObject, error) {
	return s.cv.SuggestSearchTermsFromCv(ctx, r)
}

func (s guardedListingsServer) SuggestSearchTermsFromMainCv(ctx context.Context, r listingsapi.SuggestSearchTermsFromMainCvRequestObject) (listingsapi.SuggestSearchTermsFromMainCvResponseObject, error) {
	return s.mainCV.SuggestSearchTermsFromMainCv(ctx, r)
}

func (guardedListingsServer) ListSources(context.Context, listingsapi.ListSourcesRequestObject) (listingsapi.ListSourcesResponseObject, error) {
	return listingsapi.ListSources200JSONResponse{Items: []listingsapi.Source{}}, nil
}

func (guardedListingsServer) UpdateSource(context.Context, listingsapi.UpdateSourceRequestObject) (listingsapi.UpdateSourceResponseObject, error) {
	return listingsapi.UpdateSource204Response{}, nil
}

func (guardedListingsServer) ListSourceRuns(context.Context, listingsapi.ListSourceRunsRequestObject) (listingsapi.ListSourceRunsResponseObject, error) {
	return listingsapi.ListSourceRuns200JSONResponse{Items: []listingsapi.Run{}}, nil
}

func (guardedListingsServer) RequestSourceRun(context.Context, listingsapi.RequestSourceRunRequestObject) (listingsapi.RequestSourceRunResponseObject, error) {
	return listingsapi.RequestSourceRun202Response{}, nil
}

type guardedAlertsServer struct{}

func (guardedAlertsServer) GetAlertDeliveryStatus(context.Context, alertsapi.GetAlertDeliveryStatusRequestObject) (alertsapi.GetAlertDeliveryStatusResponseObject, error) {
	return alertsapi.GetAlertDeliveryStatus200JSONResponse{}, nil
}

func (guardedAlertsServer) GetAlertFilter(context.Context, alertsapi.GetAlertFilterRequestObject) (alertsapi.GetAlertFilterResponseObject, error) {
	return alertsapi.GetAlertFilter200JSONResponse{}, nil
}

func (guardedAlertsServer) SaveAlertFilter(context.Context, alertsapi.SaveAlertFilterRequestObject) (alertsapi.SaveAlertFilterResponseObject, error) {
	return alertsapi.SaveAlertFilter200JSONResponse{}, nil
}

func (guardedAlertsServer) ListAlertInbox(context.Context, alertsapi.ListAlertInboxRequestObject) (alertsapi.ListAlertInboxResponseObject, error) {
	return alertsapi.ListAlertInbox200JSONResponse{}, nil
}

func (guardedAlertsServer) MarkAlertInboxRead(context.Context, alertsapi.MarkAlertInboxReadRequestObject) (alertsapi.MarkAlertInboxReadResponseObject, error) {
	return alertsapi.MarkAlertInboxRead200JSONResponse{}, nil
}

func (guardedAlertsServer) SendAlertTestDigest(context.Context, alertsapi.SendAlertTestDigestRequestObject) (alertsapi.SendAlertTestDigestResponseObject, error) {
	return alertsapi.SendAlertTestDigest200JSONResponse{}, nil
}

func (guardedAlertsServer) SendAlertTestMessage(context.Context, alertsapi.SendAlertTestMessageRequestObject) (alertsapi.SendAlertTestMessageResponseObject, error) {
	return alertsapi.SendAlertTestMessage200JSONResponse{}, nil
}

// newAutofill is the autofill module on an in-memory store, reading through the other modules'
// contracts, without an AI provider and with its renderer on a closed port.
func newAutofill(t *testing.T, cand contracts.Candidate, listings contracts.Jobs, tailored contracts.Tailoring) autofill.Wiring {
	t.Helper()
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	return autofill.New(autofill.Params{
		Store: autofillstoretest.New(), AI: ai.NotConfigured(ai.Options{}), Candidate: cand, Jobs: listings, Tailoring: tailored,
		Renderer: renderer, Clock: time.Now, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
	})
}

// newTailoring is the tailoring module on an in-memory store, reading through the other modules'
// contracts, without an AI provider and with its renderer on a closed port.
func newTailoring(t *testing.T, cand contracts.Candidate, listings contracts.Jobs) tailoring.Wiring {
	t.Helper()
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	return tailoring.New(tailoring.Params{
		Store: tailoringstoretest.New(), AI: ai.NotConfigured(ai.Options{}), Candidate: cand, Jobs: listings, Renderer: renderer,
		Clock: time.Now, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
	})
}

// newCandidate is the candidate module on an in-memory store and a temporary blob folder; its PDF
// renderer points at a closed port (no Gotenberg in these tests: PDFs answer RENDER_UNAVAILABLE).
func newCandidate(t *testing.T) candidate.Wiring {
	t.Helper()
	blobs, err := blobstore.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	return candidate.New(candidate.Params{
		Store: candidatestore.New(), Blobs: blobs, Renderer: renderer, Clock: time.Now,
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
	})
}

// apiRoutes lists the router's /api routes as "METHOD /path".
func apiRoutes(t *testing.T, h http.Handler) map[string]bool {
	t.Helper()
	routes, ok := h.(chi.Routes)
	if !ok {
		t.Fatalf("the router is a %T", h)
	}
	out := map[string]bool{}
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if len(route) >= 5 && route[:5] == "/api/" {
			out[method+" "+route] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
