package alerts

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/commands/markinboxread"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/commands/savefilter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/commands/sendtestdigest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/commands/sendtestmessage"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/discord"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/queries/getdeliverystatus"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/queries/getfilter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/queries/listinbox"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
)

// The slices' handlers under their own names, so they can be embedded side by side.
type (
	getFilter         = getfilter.Handler
	saveFilter        = savefilter.Handler
	listInbox         = listinbox.Handler
	markInboxRead     = markinboxread.Handler
	getDeliveryStatus = getdeliverystatus.Handler
	sendTestMessage   = sendtestmessage.Handler
	sendTestDigest    = sendtestdigest.Handler
)

// server puts the slices together into the generated StrictServerInterface: one embedded slice
// handler per operation of the `alerts` tag.
type server struct {
	getFilter
	saveFilter
	listInbox
	markInboxRead
	getDeliveryStatus
	sendTestMessage
	sendTestDigest
}

var _ api.StrictServerInterface = server{}

type routeParams struct {
	fx.In
	Config      Config
	Owner       *Owner `optional:"true"`
	Pool        *pgxpool.Pool
	Feed        FeedReader
	Inbox       *notifications.Inbox
	Sender      *discord.Sender
	AuditWriter *audit.Writer
	Now         func() time.Time
}

// routes registers the module's operations under CVEnhanced's signed-in guard.
func routes(p routeParams) hosting.RouteRegistrar {
	ownerID := resolveOwnerID(ownerParams{Config: p.Config, Owner: p.Owner})
	w := store.NewWriter(p.Pool, p.AuditWriter, p.Now)
	readFilter := func(ctx context.Context) (filter.Filter, time.Time, error) { return store.GetFilter(ctx, p.Pool) }
	return Routes(server{
		getFilter:         getfilter.New(readFilter, p.Feed.SearchProfile, p.Feed.AvailableSkills),
		saveFilter:        savefilter.New(w, p.Feed.SearchProfile, p.Feed.AvailableSkills, p.Feed.CanonicalSkill, Preferences(p.Inbox, ownerID)),
		listInbox:         listinbox.New(p.Pool, ownerID),
		markInboxRead:     markinboxread.New(w, ownerID),
		getDeliveryStatus: getdeliverystatus.New(p.Pool, p.Sender.Configured),
		sendTestMessage:   sendtestmessage.New(w, p.Sender.SendTest),
		sendTestDigest:    sendtestdigest.New(w, ownerID, p.Sender.SendTestDigest),
	})
}

// Routes registers the operations of s.
func Routes(s api.StrictServerInterface) hosting.RouteRegistrar {
	handler := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	return func(r chi.Router) {
		api.HandlerWithOptions(handler, api.ChiServerOptions{
			BaseRouter:       r,
			Middlewares:      []api.MiddlewareFunc{access.Guard(Name)},
			ErrorHandlerFunc: apierrors.HandleRequestError,
		})
	}
}
