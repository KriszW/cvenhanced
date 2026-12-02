// Package getinterviewprep is the query behind GET /api/v1/tailorings/{id}/interview-prep: the
// newest interview preparation of one of the owner's tailorings (or the one of `version`), with
// the owner's notes, and how many versions there are. The web app polls it while one is written.
package getinterviewprep

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	// Version nil: the newest.
	Version *int
}

// Handler answers getInterviewPrep.
type Handler struct {
	query cqrs.Handler[Input, api.InterviewPrepLatest]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("tailoring.get_interview_prep", func(ctx context.Context, in Input) (api.InterviewPrepLatest, error) {
		if _, err := s.Tailoring(ctx, in.OwnerID, in.ID); errors.Is(err, store.ErrNotFound) {
			return api.InterviewPrepLatest{}, apierrors.TailoringNotFound.Err()
		} else if err != nil {
			return api.InterviewPrepLatest{}, err
		}
		latest, err := s.LatestPrep(ctx, in.OwnerID, in.ID)
		switch {
		case errors.Is(err, store.ErrNotFound) && in.Version == nil:
			return api.InterviewPrepLatest{VersionCount: 0}, nil
		case errors.Is(err, store.ErrNotFound):
			return api.InterviewPrepLatest{}, apierrors.InterviewPrepNotFound.Err()
		case err != nil:
			return api.InterviewPrepLatest{}, err
		}
		p := latest
		if in.Version != nil && *in.Version != latest.Version {
			p, err = s.PrepVersion(ctx, in.OwnerID, in.ID, *in.Version)
			if errors.Is(err, store.ErrNotFound) {
				return api.InterviewPrepLatest{}, apierrors.InterviewPrepNotFound.Err()
			}
			if err != nil {
				return api.InterviewPrepLatest{}, err
			}
		}
		view := apimap.InterviewPrep(p)
		return api.InterviewPrepLatest{Prep: &view, VersionCount: int32(latest.Version)}, nil //nolint:gosec // a version count fits
	})}
}

// Handle implements the getInterviewPrep operation.
func (h *Handler) Handle(ctx context.Context, req api.GetInterviewPrepRequestObject) (api.GetInterviewPrepResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id}
	if req.Params.Version != nil {
		v := int(*req.Params.Version)
		in.Version = &v
	}
	out, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.GetInterviewPrep200JSONResponse(out), nil
}
