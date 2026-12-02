// Package markinboxread is the command slice behind POST /api/v1/alerts/inbox/read: the caller
// marks the given inbox entries, or all of them, read. The caller's own view state: not audited
// (as the base decides for its inbox). Answers the new unread count. Guarded by alerts.read.
package markinboxread

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/jackc/pgx/v5"
)

// Handler implements the markAlertInboxRead operation.
type Handler struct {
	command cqrs.Handler[api.AlertInboxRead, int64]
}

// New builds the slice on w; ownerID is the single-owner mailbox id written by alerts.match (falls
// back to the caller's id when empty in tests).
func New(w store.Writer, ownerID string) Handler {
	return Handler{command: cqrs.Command("alerts.markinboxread", func(ctx context.Context, body api.AlertInboxRead) (int64, error) {
		user := auth.Current(ctx)
		if user == nil || user.Id == "" {
			return 0, apierrors.LoginRequired.Err()
		}
		mailbox := ownerID
		if mailbox == "" {
			mailbox = user.Id
		}
		all := body.All != nil && *body.All
		hasIDs := body.Ids != nil && len(*body.Ids) > 0
		if all == hasIDs {
			return 0, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "give either ids or all: true"})
		}
		var unread int64
		err := w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			if all {
				_, err = store.MarkAllInboxRead(ctx, tx, mailbox, notice.Type, w.Now())
			} else {
				_, err = store.MarkInboxRead(ctx, tx, mailbox, notice.Type, w.Now(), (*body.Ids)...)
			}
			if err != nil {
				return err
			}
			unread, err = store.UnreadInboxCount(ctx, tx, mailbox, notice.Type)
			return err
		})
		return unread, err
	})}
}

// MarkAlertInboxRead answers the operation.
func (h Handler) MarkAlertInboxRead(ctx context.Context, req api.MarkAlertInboxReadRequestObject) (api.MarkAlertInboxReadResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	unread, err := h.command(ctx, *req.Body)
	if err != nil {
		return nil, err
	}
	return api.MarkAlertInboxRead200JSONResponse(api.AlertUnreadCount{UnreadCount: unread}), nil
}
