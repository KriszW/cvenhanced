// Package getme is the query behind GET /api/v1/me: the owner the request acts for, and how the
// request was identified.
package getme

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID uuid.UUID
}

// Handler answers getMe.
type Handler struct {
	query cqrs.Handler[Input, domain.Owner]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("identity.get_me", func(ctx context.Context, in Input) (domain.Owner, error) {
		owner, err := s.Owner(ctx)
		if errors.Is(err, store.ErrNotFound) || (err == nil && owner.ID != in.OwnerID) {
			return domain.Owner{}, apierrors.LoginRequired.Err()
		}
		return owner, err
	})}
}

// Handle implements the getMe operation. Only identities the identity module resolved (local-owner
// mode or a token) are the owner; anything else is not signed in as far as /me is concerned.
func (h *Handler) Handle(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	method, ok := domain.AuthMethodFrom(ctx)
	ownerID, signedIn := domain.OwnerIDFrom(ctx)
	if !ok || !signedIn {
		return nil, apierrors.LoginRequired.Err()
	}
	owner, err := h.query(ctx, Input{OwnerID: ownerID})
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse{
		Id:          owner.ID,
		DisplayName: owner.DisplayName,
		Locale:      api.Locale(owner.Locale),
		AuthMethod:  api.MeAuthMethod(method),
		LocaleSaved: owner.LocaleSaved,
	}, nil
}
