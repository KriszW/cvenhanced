// Package matchpreview is the query behind GET /api/v1/tailorings/match-preview: the cheap,
// deterministic keyword match of a listing and the saved main CV, without AI.
package matchpreview

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
}

// Handler answers previewTailoringMatch.
type Handler struct {
	query cqrs.Handler[Input, api.MatchPreview]
}

// New returns the handler.
func New(candidate contracts.Candidate, jobs contracts.Jobs) *Handler {
	return &Handler{query: cqrs.Query("tailoring.match_preview", func(ctx context.Context, in Input) (api.MatchPreview, error) {
		listing, err := jobs.Listing(ctx, in.OwnerID, in.ListingID)
		if err != nil {
			return api.MatchPreview{}, err
		}
		cv, err := candidate.CurrentCV(ctx, in.OwnerID)
		if errors.Is(err, contracts.ErrNoMainCV) {
			return api.MatchPreview{}, apierrors.TailoringMainCvMissing.Err()
		}
		if err != nil {
			return api.MatchPreview{}, err
		}
		m := domain.MatchKeywords(domain.ListingKeywords(listing), domain.NewCorpus(domain.DocumentTexts(cv.Document)...))
		return api.MatchPreview{ListingId: in.ListingID, Score: int32(m.Score), Keywords: m.Keywords, //nolint:gosec // 0-100
			MatchedKeywords: m.Matched, MissingKeywords: m.Missing}, nil
	})}
}

// Handle implements the previewTailoringMatch operation.
func (h *Handler) Handle(ctx context.Context, req api.PreviewTailoringMatchRequestObject) (api.PreviewTailoringMatchResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.query(ctx, Input{OwnerID: ownerID, ListingID: req.Params.ListingId})
	if err != nil {
		return nil, err
	}
	return api.PreviewTailoringMatch200JSONResponse(out), nil
}
