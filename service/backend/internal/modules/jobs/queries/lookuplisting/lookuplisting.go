// Package lookuplisting is the query behind GET /api/v1/jobs/listings/lookup: whether one of the
// owner's listings was saved from a page (compared as createListing deduplicates), so the
// extension can say "already saved" or "applied".
package lookuplisting

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID      uuid.UUID
	URL          string
	CanonicalURL string
}

// Output is the listing, or nil.
type Output struct {
	Listing *domain.Summary
}

// Handler answers lookupListing.
type Handler struct {
	query cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("jobs.lookup_listing", func(ctx context.Context, in Input) (Output, error) {
		problems := []apierrors.FieldError{}
		if !domain.IsHTTPURL(in.URL) {
			problems = append(problems, apierrors.FieldError{Location: "query", Field: "url", Reason: "is not an http or https address"})
		}
		if in.CanonicalURL != "" && !domain.IsHTTPURL(in.CanonicalURL) {
			problems = append(problems, apierrors.FieldError{Location: "query", Field: "canonical_url", Reason: "is not an http or https address"})
		}
		if len(problems) > 0 {
			return Output{}, apierrors.Validation(problems...)
		}
		found, err := s.FindByKeys(ctx, in.OwnerID, domain.AddressKeys(in.URL, in.CanonicalURL), domain.DedupeKey(in.URL, in.CanonicalURL))
		if errors.Is(err, store.ErrNotFound) {
			return Output{}, nil
		}
		if err != nil {
			return Output{}, err
		}
		return Output{Listing: &found}, nil
	})}
}

// Handle implements the lookupListing operation.
func (h *Handler) Handle(ctx context.Context, req api.LookupListingRequestObject) (api.LookupListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, URL: req.Params.Url}
	if req.Params.CanonicalUrl != nil {
		in.CanonicalURL = *req.Params.CanonicalUrl
	}
	out, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	var answer api.LookupListing200JSONResponse
	if out.Listing != nil {
		summary := apimap.Summary(*out.Listing)
		answer.Listing = &summary
	}
	return answer, nil
}
