// Package inbox is the inbox module (D-31): the HTTP routes of the in-app inbox over the shared
// base's notifications package, which ships no routes. Producers (the jobs module's reminders
// first) write notifications with the base's Notify inside their own transactions; this module
// lists them, counts the unread ones and marks them read, always for the signed-in owner's own
// inbox. It owns no tables: the notification tables are the base's (migration source
// `notifications`). No external channel is wired (general rules §11: the inbox is always on; an
// e-mail or push channel would deliver an inbox notification later). Error range 7000-7999, API tag
// `inbox`.
//
// Layout: domain/ (the notification as the API shows it), store/ (Postgres over the base's Inbox,
// and the in-memory test store), commands/ and queries/ (one slice per operation), api/
// (generated).
package inbox

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/commands/markallread"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/commands/markread"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/queries/listinbox"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/queries/unreadcount"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
)

// Name is the module's name: API tag and log "tool".
const Name = "inbox"

// Params are what the module needs.
type Params struct {
	Store store.Store
}

// Wiring is what the module gives the app.
type Wiring struct {
	Routes hosting.RouteRegistrar
}

// New builds the module's routes.
func New(p Params) Wiring {
	srv := server{
		list:        listinbox.New(p.Store),
		unreadCount: unreadcount.New(p.Store),
		markRead:    markread.New(p.Store),
		markAllRead: markallread.New(p.Store),
	}
	strict := api.NewStrictHandlerWithOptions(srv, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	routes := func(r chi.Router) {
		api.HandlerWithOptions(strict, api.ChiServerOptions{
			BaseRouter:       r,
			Middlewares:      []api.MiddlewareFunc{access.Guard(Name)},
			ErrorHandlerFunc: apierrors.HandleRequestError,
		})
	}
	return Wiring{Routes: routes}
}

// server is the generated strict server interface, one slice per operation.
type server struct {
	list        *listinbox.Handler
	unreadCount *unreadcount.Handler
	markRead    *markread.Handler
	markAllRead *markallread.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) ListInbox(ctx context.Context, r api.ListInboxRequestObject) (api.ListInboxResponseObject, error) {
	return s.list.Handle(ctx, r)
}

func (s server) GetInboxUnreadCount(ctx context.Context, r api.GetInboxUnreadCountRequestObject) (api.GetInboxUnreadCountResponseObject, error) {
	return s.unreadCount.Handle(ctx, r)
}

func (s server) MarkNotificationRead(ctx context.Context, r api.MarkNotificationReadRequestObject) (api.MarkNotificationReadResponseObject, error) {
	return s.markRead.Handle(ctx, r)
}

func (s server) MarkAllNotificationsRead(ctx context.Context, r api.MarkAllNotificationsReadRequestObject) (api.MarkAllNotificationsReadResponseObject, error) {
	return s.markAllRead.Handle(ctx, r)
}

// Module wires the inbox module into the app: its routes over the base's *notifications.Inbox
// (the composition root registers notifications.Module once, with every producer's types).
var Module = fx.Module(Name,
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, inbox *notifications.Inbox, writer *audit.Writer) store.Store {
			return store.NewPostgres(pool, inbox, writer)
		},
		func(s store.Store) Wiring { return New(Params{Store: s}) },
	),
	fx.Provide(hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes })),
)
