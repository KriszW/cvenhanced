// Package basicprep is the query behind GET /api/v1/tailorings/{id}/interview-prep/basic: the
// AI-free interview preparation of a ready tailoring, built from the listing's requirements and
// the tailoring's match analysis (domain.BuildBasicPrep), as message codes the web app words.
// Works without an AI provider; stores nothing.
package basicprep

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
}

// Handler answers getBasicInterviewPrep.
type Handler struct {
	query cqrs.Handler[Input, api.BasicInterviewPrep]
}

// New returns the handler.
func New(s store.Store, jobs contracts.Jobs) *Handler {
	return &Handler{query: cqrs.Query("tailoring.basic_interview_prep", func(ctx context.Context, in Input) (api.BasicInterviewPrep, error) {
		t, err := s.Tailoring(ctx, in.OwnerID, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return api.BasicInterviewPrep{}, apierrors.TailoringNotFound.Err()
		}
		if err != nil {
			return api.BasicInterviewPrep{}, err
		}
		if t.Status != domain.StatusReady || t.Source == nil {
			return api.BasicInterviewPrep{}, apierrors.TailoringNotReady.Err()
		}
		var listing *contracts.JobListing
		l, err := jobs.Listing(ctx, in.OwnerID, t.ListingID)
		var apiErr *apierrors.Error
		switch {
		case err == nil:
			listing = &l
		case errors.As(err, &apiErr) && apiErr.Entry == apierrors.ListingNotFound:
			// The listing is gone: the match analysis the tailoring kept is enough.
		default:
			return api.BasicInterviewPrep{}, err
		}
		main := t.Source.Clone()
		main.Normalise()
		b := domain.BuildBasicPrep(domain.BasicPrepInput{Main: main, Listing: listing, Match: t.Match, Title: t.ListingTitle,
			Company: t.ListingCompany})
		return apimap.BasicPrep(t.ID, b), nil
	})}
}

// Handle implements the getBasicInterviewPrep operation.
func (h *Handler) Handle(ctx context.Context, req api.GetBasicInterviewPrepRequestObject) (api.GetBasicInterviewPrepResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ID: req.Id})
	if err != nil {
		return nil, err
	}
	return api.GetBasicInterviewPrep200JSONResponse(out), nil
}
