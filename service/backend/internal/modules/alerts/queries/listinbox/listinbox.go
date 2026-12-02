// Package listinbox is the query slice behind GET /api/v1/alerts/inbox: the caller's matched
// listings, newest first, paged by a cursor, each with its snapshot, read state and delivery state
// per channel. Reads the base's inbox (notifications.Inbox) and outbox. Read-only. Guarded by
// alerts.read.
package listinbox

import (
	"context"
	"encoding/json"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultLimit is the page size without `limit` (the contract's default).
const DefaultLimit = 50

// Handler implements the listAlertInbox operation.
type Handler struct {
	query cqrs.Handler[api.ListAlertInboxParams, api.AlertInboxPage]
}

// New builds the slice; ownerID is the single-owner mailbox id written by alerts.match (falls back
// to the caller's id when empty in tests).
func New(pool *pgxpool.Pool, ownerID string) Handler {
	return Handler{query: cqrs.Query("alerts.listinbox", func(ctx context.Context, p api.ListAlertInboxParams) (api.AlertInboxPage, error) {
		user := auth.Current(ctx)
		if user == nil || user.Id == "" {
			return api.AlertInboxPage{}, apierrors.LoginRequired.Err()
		}
		mailbox := ownerID
		if mailbox == "" {
			mailbox = user.Id
		}
		limit := DefaultLimit
		if p.Limit != nil {
			limit = int(*p.Limit)
		}
		before := uuid.Nil
		if p.Before != nil {
			id, err := views.DecodeCursor(*p.Before)
			if err != nil {
				return api.AlertInboxPage{}, views.BadCursor()
			}
			before = id
		}
		page, err := store.ListInbox(ctx, pool, mailbox, notice.Type, before, limit)
		if err != nil {
			return api.AlertInboxPage{}, err
		}
		unread, err := store.UnreadInboxCount(ctx, pool, mailbox, notice.Type)
		if err != nil {
			return api.AlertInboxPage{}, err
		}
		ids := make([]uuid.UUID, 0, len(page.Items))
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		deliveries, err := store.Deliveries(ctx, pool, ids)
		if err != nil {
			return api.AlertInboxPage{}, err
		}

		out := api.AlertInboxPage{Items: make([]api.AlertInboxItem, 0, len(page.Items)), UnreadCount: unread}
		for _, it := range page.Items {
			var s notice.Snapshot
			if err := json.Unmarshal(it.Data, &s); err != nil {
				return api.AlertInboxPage{}, err
			}
			out.Items = append(out.Items, api.AlertInboxItem{
				Id: it.ID, CreatedAt: it.CreatedAt, Read: it.ReadAt != nil, Link: it.Link,
				Listing: views.Listing(s), Deliveries: views.Deliveries(deliveries[it.ID]),
			})
		}
		if page.Next != uuid.Nil {
			cursor := views.EncodeCursor(page.Next)
			out.NextCursor = &cursor
		}
		return out, nil
	})}
}

// ListAlertInbox answers the operation.
func (h Handler) ListAlertInbox(ctx context.Context, req api.ListAlertInboxRequestObject) (api.ListAlertInboxResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	out, err := h.query(ctx, req.Params)
	if err != nil {
		return nil, err
	}
	return api.ListAlertInbox200JSONResponse(out), nil
}
