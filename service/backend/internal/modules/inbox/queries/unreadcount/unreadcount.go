// Package unreadcount is the query behind GET /api/v1/inbox/unread-count: the number on the bell.
package unreadcount

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Handler answers getInboxUnreadCount.
type Handler struct {
	query cqrs.Handler[uuid.UUID, int64]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("inbox.unread_count", s.UnreadCount)}
}

// Handle implements the getInboxUnreadCount operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetInboxUnreadCountRequestObject) (api.GetInboxUnreadCountResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	n, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.GetInboxUnreadCount200JSONResponse{Count: n}, nil
}
