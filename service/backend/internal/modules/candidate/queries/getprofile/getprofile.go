// Package getprofile is the query behind GET /api/v1/profile: the application profile (D-18), or
// its default (contact from the saved main CV) while none is saved.
package getprofile

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Handler answers getApplicationProfile.
type Handler struct {
	query cqrs.Handler[uuid.UUID, contracts.ProfileView]
}

// New returns the handler.
func New(src cvsource.Source) *Handler {
	return &Handler{query: cqrs.Query("candidate.get_profile", src.Profile)}
}

// Handle implements the getApplicationProfile operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetApplicationProfileRequestObject) (api.GetApplicationProfileResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	v, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.GetApplicationProfile200JSONResponse{Profile: v.Profile, IsDefault: v.IsDefault, UpdatedAt: v.UpdatedAt}, nil
}
