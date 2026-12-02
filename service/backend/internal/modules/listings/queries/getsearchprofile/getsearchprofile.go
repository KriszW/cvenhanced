// Package getsearchprofile is the query slice behind GET /api/v1/search-profile: the search terms
// with their kinds (D-26), in order. Read-only on the pool. Guarded by listings.read.
package getsearchprofile

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
)

// Reader reads the terms (store.SearchTerms on the pool).
type Reader func(ctx context.Context) ([]store.Term, error)

// Handler implements the getSearchProfile operation.
type Handler struct {
	query cqrs.Handler[struct{}, api.SearchProfile]
}

// New builds the slice.
func New(read Reader) Handler {
	return Handler{query: cqrs.Query("listings.getsearchprofile", func(ctx context.Context, _ struct{}) (api.SearchProfile, error) {
		terms, err := read(ctx)
		if err != nil {
			return api.SearchProfile{}, err
		}
		return View(terms), nil
	})}
}

// View is the profile as the API shows it.
func View(terms []store.Term) api.SearchProfile {
	out := api.SearchProfile{Terms: make([]api.SearchTerm, 0, len(terms))}
	for _, t := range terms {
		out.Terms = append(out.Terms, api.SearchTerm{Term: t.Term, Kind: api.SearchTermKind(t.Kind)})
	}
	return out
}

// GetSearchProfile answers the operation.
func (h Handler) GetSearchProfile(ctx context.Context, _ api.GetSearchProfileRequestObject) (api.GetSearchProfileResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	out, err := h.query(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.GetSearchProfile200JSONResponse(out), nil
}
