// Package revoketoken is the command behind DELETE /api/v1/tokens/{id}: revoke a personal access
// token at once. Revoking a revoked token changes nothing (and writes no audit record); an id that
// is not one of the owner's tokens is TOKEN_NOT_FOUND. Audited as identity.token.revoke.
package revoketoken

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	TokenID uuid.UUID
}

// Output tells whether this call revoked the token (false: it was revoked before).
type Output struct {
	Revoked bool
}

// Handler answers revokeToken.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("identity.revoke_token", func(ctx context.Context, in Input) (Output, error) {
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			before, err := tx.TokenForUpdate(ctx, in.OwnerID, in.TokenID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.TokenNotFound.Err()
			}
			if err != nil || !before.Active() {
				return err
			}
			now := domain.Now(clock)
			if err := tx.RevokeToken(ctx, before.ID, now); err != nil {
				return err
			}
			after := before
			after.RevokedAt = &now
			out.Revoked = true
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionTokenRevoke, TargetType: store.TargetToken, TargetID: before.ID.String(),
				Before: before.Snapshot(), After: after.Snapshot(),
			})
		})
		if err != nil {
			return Output{}, err
		}
		if out.Revoked {
			m.TokensRevoked.Add(ctx, 1)
		}
		return out, nil
	})}
}

// Handle implements the revokeToken operation.
func (h *Handler) Handle(ctx context.Context, req api.RevokeTokenRequestObject) (api.RevokeTokenResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, TokenID: req.Id}); err != nil {
		return nil, err
	}
	return api.RevokeToken204Response{}, nil
}
