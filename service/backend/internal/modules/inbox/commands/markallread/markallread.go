// Package markallread is the command behind POST /api/v1/inbox/read-all: every unread notification
// of the owner is marked read through the shared base's Inbox. Audited as
// inbox.notification.read_all (with how many) when it changed any.
package markallread

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Handler answers markAllNotificationsRead.
type Handler struct {
	command cqrs.Handler[uuid.UUID, int64]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{command: cqrs.Command("inbox.mark_all_read", func(ctx context.Context, ownerID uuid.UUID) (int64, error) {
		var n int64
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			var err error
			if n, err = tx.MarkAllRead(ctx, ownerID); err != nil || n == 0 {
				return err
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionNotificationReadAll, TargetType: store.TargetInbox,
				TargetID: ownerID.String(), After: map[string]any{"marked_read": n}})
		})
		return n, err
	})}
}

// Handle implements the markAllNotificationsRead operation.
func (h *Handler) Handle(ctx context.Context, _ api.MarkAllNotificationsReadRequestObject) (api.MarkAllNotificationsReadResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, ownerID); err != nil {
		return nil, err
	}
	return api.MarkAllNotificationsRead204Response{}, nil
}
