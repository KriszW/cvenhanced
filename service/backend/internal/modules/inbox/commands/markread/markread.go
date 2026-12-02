// Package markread is the command behind POST /api/v1/inbox/{id}/read: one of the owner's
// notifications is marked read through the shared base's Inbox (one that is read already stays as
// it is; another owner's, or an unknown id, is NOTIFICATION_NOT_FOUND). Audited as
// inbox.notification.read when it changed.
package markread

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

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
}

// Handler answers markNotificationRead.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{command: cqrs.Command("inbox.mark_read", func(ctx context.Context, in Input) (struct{}, error) {
		return struct{}{}, s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			changed, err := tx.MarkRead(ctx, in.OwnerID, in.ID)
			if err != nil {
				return err
			}
			if !changed {
				found, err := tx.Exists(ctx, in.OwnerID, in.ID)
				if err != nil {
					return err
				}
				if !found {
					return apierrors.NotificationNotFound.Err()
				}
				return nil
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionNotificationRead, TargetType: store.TargetNotification,
				TargetID: in.ID.String(), After: map[string]any{"read": true}})
		})
	})}
}

// Handle implements the markNotificationRead operation.
func (h *Handler) Handle(ctx context.Context, req api.MarkNotificationReadRequestObject) (api.MarkNotificationReadResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id}); err != nil {
		return nil, err
	}
	return api.MarkNotificationRead204Response{}, nil
}
