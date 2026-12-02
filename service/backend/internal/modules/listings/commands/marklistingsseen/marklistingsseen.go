// Package marklistingsseen is the command slice behind POST /api/v1/discover/listings/seen: the caller marks
// listings seen. The caller's own view state, like read marks: a signed-in caller, not audited.
// Ids of listings that do not exist are skipped.
package marklistingsseen

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MaxIDs is the most ids one call marks (the contract's maxItems).
const MaxIDs = 500

// Handler implements the markListingsSeen operation.
type Handler struct {
	command cqrs.Handler[[]uuid.UUID, struct{}]
}

// New builds the slice on w.
func New(w store.Writer) Handler {
	return Handler{command: cqrs.Command("listings.marklistingsseen", func(ctx context.Context, ids []uuid.UUID) (struct{}, error) {
		user := auth.Current(ctx)
		if user == nil || user.Id == "" {
			return struct{}{}, apierrors.LoginRequired.Err()
		}
		if len(ids) == 0 || len(ids) > MaxIDs {
			return struct{}{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "ids",
				Reason: "give between 1 and 500 ids"})
		}
		return struct{}{}, w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return store.MarkSeen(ctx, tx, user.Id, ids, w.Now())
		})
	})}
}

// MarkDiscoverListingsSeen answers the operation.
func (h Handler) MarkDiscoverListingsSeen(ctx context.Context, req api.MarkDiscoverListingsSeenRequestObject) (api.MarkDiscoverListingsSeenResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	if _, err := h.command(ctx, req.Body.Ids); err != nil {
		return nil, err
	}
	return api.MarkDiscoverListingsSeen204Response{}, nil
}
