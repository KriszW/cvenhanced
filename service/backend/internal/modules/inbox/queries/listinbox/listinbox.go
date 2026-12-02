// Package listinbox is the query behind GET /api/v1/inbox: the owner's notifications, newest first
// (by id, a UUIDv7), paged by cursor; unread=true keeps the unread ones. Each carries its stable
// type and parameters; the client writes the text.
package listinbox

import (
	"context"
	"encoding/json"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/paging"
	"github.com/google/uuid"
)

// Input is the query's input.
type Input struct {
	OwnerID    uuid.UUID
	Page       paging.Request
	UnreadOnly bool
}

// Handler answers listInbox.
type Handler struct {
	query cqrs.Handler[Input, domain.Page]
}

// New returns the handler.
func New(s store.Store) *Handler {
	return &Handler{query: cqrs.Query("inbox.list", func(ctx context.Context, in Input) (domain.Page, error) {
		before := uuid.Nil
		if in.Page.Before != nil {
			before = in.Page.Before.ID
		}
		return s.List(ctx, in.OwnerID, before, in.UnreadOnly, in.Page.Limit)
	})}
}

// Handle implements the listInbox operation.
func (h *Handler) Handle(ctx context.Context, req api.ListInboxRequestObject) (api.ListInboxResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	pageReq, err := paging.Parse(req.Params.Limit, req.Params.Before)
	if err != nil {
		return nil, err
	}
	in := Input{OwnerID: ownerID, Page: pageReq, UnreadOnly: req.Params.Unread != nil && *req.Params.Unread}
	page, err := h.query(ctx, in)
	if err != nil {
		return nil, err
	}
	out := api.ListInbox200JSONResponse{Items: make([]api.InboxNotification, 0, len(page.Items))}
	for _, n := range page.Items {
		out.Items = append(out.Items, Notification(n))
	}
	if page.Next != uuid.Nil && len(page.Items) > 0 {
		last := page.Items[len(page.Items)-1]
		next := paging.Cursor{Time: last.CreatedAt, ID: last.ID}.Encode()
		out.NextCursor = &next
	}
	return out, nil
}

// Notification is the answer for one notification. Parameters the contract does not name are left
// out; stored data that is not an object gives none.
func Notification(n domain.Notification) api.InboxNotification {
	out := api.InboxNotification{Id: n.ID, Type: n.Type, CreatedAt: n.CreatedAt, ReadAt: n.ReadAt}
	if n.Link != "" {
		link := n.Link
		out.Link = &link
	}
	var params api.InboxNotificationParams
	if len(n.Data) > 0 && json.Unmarshal(n.Data, &params) == nil {
		out.Params = params
	}
	return out
}
