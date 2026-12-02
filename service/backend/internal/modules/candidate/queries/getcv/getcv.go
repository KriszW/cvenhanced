// Package getcv is the query behind GET /api/v1/cv: the owner's main CV with its revision, or the
// fictional sample (is_sample, revision 0) while none is saved.
package getcv

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Handler answers getMainCv.
type Handler struct {
	query cqrs.Handler[uuid.UUID, cvsource.Current]
}

// New returns the handler.
func New(src cvsource.Source) *Handler {
	return &Handler{query: cqrs.Query("candidate.get_cv", src.Current)}
}

// Handle implements the getMainCv operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetMainCvRequestObject) (api.GetMainCvResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	cur, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.GetMainCv200JSONResponse{Document: cur.Document, Revision: int32(cur.Revision), UpdatedAt: cur.UpdatedAt, //nolint:gosec // a revision fits
		IsSample: cur.IsSample}, nil
}
