package tracklisting_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/commands/tracklisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type slice struct {
	api.StrictServerInterface
}

type server struct {
	slice
	tracklisting.Handler
}

type stubAdapter struct {
	info sources.Info
}

func (a stubAdapter) Info() sources.Info { return a.info }
func (a stubAdapter) Fetch(context.Context, sources.Request) (sources.Result, error) {
	return sources.Result{}, nil
}

type fakeTracker struct {
	gotOwner uuid.UUID
	gotInput contracts.TrackedListingInput
	res      contracts.TrackedListingResult
	err      error
}

func (f *fakeTracker) TrackFromDiscover(_ context.Context, ownerID uuid.UUID, in contracts.TrackedListingInput) (contracts.TrackedListingResult, error) {
	f.gotOwner = ownerID
	f.gotInput = in
	return f.res, f.err
}

func newServer(t *testing.T, read tracklisting.Reader, cat views.Catalog, tracker contracts.JobsTracker, saveMark tracklisting.MarkSaved, owner *auth.TokenIdentity) http.Handler {
	t.Helper()
	h := api.NewStrictHandlerWithOptions(server{Handler: tracklisting.New(read, cat, tracker, saveMark)}, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	r := chi.NewRouter()
	api.HandlerWithOptions(h, api.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: apierrors.HandleRequestError})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := httpx.WithErrorWriter(req.Context(), apierrors.Writer)
		if owner != nil {
			ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: owner})
		}
		r.ServeHTTP(w, req.WithContext(ctx))
	})
}

func TestTrackDiscoverListing(t *testing.T) {
	ownerID := uuid.Must(uuid.NewV7())
	discoverID := uuid.Must(uuid.NewV7())
	jobsID := uuid.Must(uuid.NewV7())
	posted := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	listing := store.Listing{
		ID: discoverID,
		ListingFields: store.ListingFields{
			Title:             "Senior Go Engineer",
			Company:           "Bluefinch Labs",
			WorkMode:          extract.Remote,
			EmploymentType:    extract.FullTime,
			Cities:            []extract.Place{{Name: "Budapest"}},
			Tech:              []string{"Go", "PostgreSQL"},
			Seniority:         extract.Senior,
			RequiredLanguages: []string{"en"},
			SalaryText:        "EUR 70k - 85k",
			Description:       "Build scalable services.",
			PostedAt:          posted,
		},
		Postings: []store.PostingRef{{Source: "remoteok", URL: "https://remoteok.com/jobs/123"}},
	}

	cat := views.NewCatalog([]sources.Adapter{stubAdapter{info: sources.Info{Key: "remoteok", Name: "Remote OK"}}})
	tracker := &fakeTracker{res: contracts.TrackedListingResult{JobsListingID: jobsID, Created: true, Status: "saved"}}
	var markedUser string
	var markedID, markedJobsID uuid.UUID
	var markedCreated bool
	saveMark := func(_ context.Context, user string, id, jid uuid.UUID, created bool, status string) error {
		markedUser, markedID, markedJobsID, markedCreated = user, id, jid, created
		if status != "saved" {
			t.Errorf("saveMark got status=%q", status)
		}
		return nil
	}
	read := func(_ context.Context, id uuid.UUID, _ string) (store.Listing, error) {
		if id != discoverID {
			return store.Listing{}, store.ErrNotFound
		}
		return listing, nil
	}

	h := newServer(t, read, cat, tracker, saveMark, &auth.TokenIdentity{Id: ownerID.String()})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/discover/listings/"+discoverID.String()+"/track", nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var got api.DiscoverTrackResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Created || got.JobsListingId != jobsID || got.Status != api.ListingStatusSaved {
		t.Errorf("got %+v", got)
	}
	if tracker.gotOwner != ownerID || tracker.gotInput.URL != "https://remoteok.com/jobs/123" ||
		tracker.gotInput.Location != "Budapest" || tracker.gotInput.WorkplaceType != "remote" ||
		tracker.gotInput.Language != "en" || len(tracker.gotInput.ExtraInfo) != 3 {
		t.Errorf("tracker input = %+v", tracker.gotInput)
	}
	if markedUser != ownerID.String() || markedID != discoverID || markedJobsID != jobsID || !markedCreated {
		t.Errorf("saveMark called with %q %v %v created=%v", markedUser, markedID, markedJobsID, markedCreated)
	}

	// Second call when already tracked returns 200 OK.
	tracker.res.Created = false
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/discover/listings/"+discoverID.String()+"/track", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("existing listing HTTP %d, want 200", rec2.Code)
	}

	// Unknown listing returns 404 DISCOVER_LISTING_NOT_FOUND.
	unknown := uuid.Must(uuid.NewV7())
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, httptest.NewRequest(http.MethodPost, "/api/v1/discover/listings/"+unknown.String()+"/track", nil))
	var errBody apierrors.Body
	_ = json.Unmarshal(rec404.Body.Bytes(), &errBody)
	if rec404.Code != apierrors.DiscoverListingNotFound.HTTP || errBody.StatusName != apierrors.DiscoverListingNotFound.Name {
		t.Fatalf("unknown listing: HTTP %d %s", rec404.Code, errBody.StatusName)
	}
}
