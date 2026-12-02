package maincvsuggestions_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/maincvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type slice struct {
	api.StrictServerInterface
}

type server struct {
	slice
	maincvsuggestions.Handler
}

type fakeCandidate struct {
	owner uuid.UUID
	cv    *cvdoc.Document
}

func (f fakeCandidate) CurrentCV(_ context.Context, ownerID uuid.UUID) (contracts.MainCV, error) {
	if ownerID != f.owner || f.cv == nil {
		return contracts.MainCV{}, contracts.ErrNoMainCV
	}
	return contracts.MainCV{Document: *f.cv, Revision: 1}, nil
}

func (fakeCandidate) CVPhoto(context.Context, uuid.UUID, uuid.UUID) (cvdoc.Photo, error) {
	return cvdoc.Photo{}, contracts.ErrPhotoNotFound
}

func (fakeCandidate) Profile(context.Context, uuid.UUID) (contracts.ProfileView, error) {
	return contracts.ProfileView{}, nil
}

func newServer(t *testing.T, cand contracts.Candidate, profile []store.Term, owner *auth.TokenIdentity) http.Handler {
	t.Helper()
	read := func(context.Context) ([]store.Term, error) { return profile, nil }
	h := api.NewStrictHandlerWithOptions(server{Handler: maincvsuggestions.New(cand, read)}, nil, api.StrictHTTPServerOptions{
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

func TestSuggestSearchTermsFromMainCv(t *testing.T) {
	ownerID := uuid.Must(uuid.NewV7())
	doc := &cvdoc.Document{
		Basics: cvdoc.Basics{
			Headline: "Senior Backend Engineer",
			Summary:  "Building distributed Go microservices with PostgreSQL and Kubernetes.",
		},
		Work: []cvdoc.WorkItem{{
			Position:   "Senior Backend Engineer",
			Summary:    "Go services backed by PostgreSQL and Kafka.",
			Highlights: []string{"Reduced latency with Redis caching and gRPC."},
			Keywords:   []string{"Go", "PostgreSQL", "Kafka"},
		}},
		Skills: []cvdoc.SkillItem{{
			Name:     "Backend",
			Keywords: []string{"Go", "Docker", "Kubernetes"},
		}},
	}
	profile := []store.Term{{Term: "Go", Kind: store.KindSkill}}
	h := newServer(t, fakeCandidate{owner: ownerID, cv: doc}, profile, &auth.TokenIdentity{Id: ownerID.String()})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/search-profile/main-cv-suggestions", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var got api.SearchCvSuggestions
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DocumentType != api.MainCv {
		t.Errorf("document_type = %q, want main_cv", got.DocumentType)
	}
	foundRole := false
	for _, r := range got.Roles {
		if r.Term == "backend engineer" && r.Count >= 2 {
			foundRole = true
		}
	}
	if !foundRole {
		t.Errorf("expected backend engineer in roles, got %+v", got.Roles)
	}
	foundGo := false
	for _, s := range got.Skills {
		if s.Term == "Go" && s.InProfile && s.Count >= 3 {
			foundGo = true
		}
	}
	if !foundGo {
		t.Errorf("expected Go marked in_profile in skills, got %+v", got.Skills)
	}
}

func TestMainCvMissingReturns422(t *testing.T) {
	ownerID := uuid.Must(uuid.NewV7())
	h := newServer(t, fakeCandidate{owner: ownerID, cv: nil}, nil, &auth.TokenIdentity{Id: ownerID.String()})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/search-profile/main-cv-suggestions", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var body apierrors.Body
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != apierrors.DiscoverMainCvMissing.HTTP || body.StatusName != apierrors.DiscoverMainCvMissing.Name {
		t.Fatalf("got HTTP %d %s, want %d %s", rec.Code, body.StatusName, apierrors.DiscoverMainCvMissing.HTTP, apierrors.DiscoverMainCvMissing.Name)
	}

	hNil := newServer(t, nil, nil, &auth.TokenIdentity{Id: ownerID.String()})
	recNil := httptest.NewRecorder()
	hNil.ServeHTTP(recNil, httptest.NewRequest(http.MethodGet, "/api/v1/search-profile/main-cv-suggestions", nil))
	if recNil.Code != apierrors.DiscoverMainCvMissing.HTTP {
		t.Fatalf("nil candidate: HTTP %d, want %d", recNil.Code, apierrors.DiscoverMainCvMissing.HTTP)
	}
}

func TestMainCvRequiresValidOwner(t *testing.T) {
	handler := maincvsuggestions.New(fakeCandidate{}, func(context.Context) ([]store.Term, error) { return nil, nil })
	_, err := handler.SuggestSearchTermsFromMainCv(context.Background(), api.SuggestSearchTermsFromMainCvRequestObject{})
	var apiErr *apierrors.Error
	if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.LoginRequired {
		t.Fatalf("err = %v, want LoginRequired", err)
	}
}
