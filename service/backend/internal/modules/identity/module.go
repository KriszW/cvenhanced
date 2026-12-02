// Package identity is the identity module (D-04, D-19): the single owner, personal access tokens
// for the browser extension, and local-owner mode with its Origin check. Schema `identity`, error
// range 2000-2999, API tag `identity`.
//
// Layout: domain/ (owner, token rules), store/ (Postgres and the in-memory test store), resolve/
// (the identity hooks around the base's authentication), bootstrap/ (the owner on startup),
// commands/ and queries/ (one slice per operation), api/ (generated), migrations/.
package identity

import (
	"context"
	"io"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/bootstrap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/commands/createtoken"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/commands/revoketoken"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/commands/updateme"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/queries/getme"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/queries/listtokens"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/resolve"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Name is the module's name: schema, migration source, API tag and log "tool".
const Name = "identity"

// Params are what the module needs.
type Params struct {
	Store        store.Store
	Config       config.Identity
	AuthBasePath string
	Clock        func() time.Time
	NewID        func() uuid.UUID
	Meter        metric.Meter
	Logger       *zap.Logger
	// Random is the tokens' randomness; nil = crypto/rand.
	Random io.Reader
}

// Wiring is what the module gives the app.
type Wiring struct {
	Owner  domain.Owner
	Routes hosting.RouteRegistrar
	Hooks  access.Hooks
}

// New bootstraps the owner and builds the module's routes and identity hooks.
func New(ctx context.Context, p Params) (Wiring, error) {
	owner, err := bootstrap.EnsureOwner(ctx, p.Store, p.Clock, p.NewID)
	if err != nil {
		return Wiring{}, err
	}
	m := metrics.New(p.Meter)
	srv := server{
		getMe:       getme.New(p.Store),
		updateMe:    updateme.New(p.Store, p.Clock),
		listTokens:  listtokens.New(p.Store),
		createToken: createtoken.New(createtoken.Deps{Store: p.Store, Clock: p.Clock, NewID: p.NewID, Metrics: m, Random: p.Random}),
		revokeToken: revoketoken.New(p.Store, p.Clock, m),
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
	resolver := resolve.New(resolve.Params{
		Store: p.Store, Owner: owner, Config: p.Config, AuthBasePath: p.AuthBasePath, Clock: p.Clock, Metrics: m, Logger: p.Logger,
	})
	return Wiring{Owner: owner, Routes: routes, Hooks: resolver.Hooks()}, nil
}

// server is the generated strict server interface, one slice per operation.
type server struct {
	getMe       *getme.Handler
	updateMe    *updateme.Handler
	listTokens  *listtokens.Handler
	createToken *createtoken.Handler
	revokeToken *revoketoken.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) GetMe(ctx context.Context, r api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	return s.getMe.Handle(ctx, r)
}

func (s server) UpdateMe(ctx context.Context, r api.UpdateMeRequestObject) (api.UpdateMeResponseObject, error) {
	return s.updateMe.Handle(ctx, r)
}

func (s server) ListTokens(ctx context.Context, r api.ListTokensRequestObject) (api.ListTokensResponseObject, error) {
	return s.listTokens.Handle(ctx, r)
}

func (s server) CreateToken(ctx context.Context, r api.CreateTokenRequestObject) (api.CreateTokenResponseObject, error) {
	return s.createToken.Handle(ctx, r)
}

func (s server) RevokeToken(ctx context.Context, r api.RevokeTokenRequestObject) (api.RevokeTokenResponseObject, error) {
	return s.revokeToken.Handle(ctx, r)
}

// Module wires the identity module into the app: its migrations, its routes and the identity
// hooks the composition root puts into the base's chain.
var Module = fx.Module(Name,
	database.AsMigrations(Name, migrations.FS),
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, writer *audit.Writer) store.Store { return store.NewPostgres(pool, writer) },
		newWiring,
	),
	fx.Provide(
		func(w Wiring) domain.Owner { return w.Owner },
		func(w Wiring) access.Hooks { return w.Hooks },
		fx.Annotate(store.NewSessions, fx.As(new(oidclogin.SessionStore))),
		hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes }),
	),
)

type fxParams struct {
	fx.In
	Store     store.Store
	Config    config.Config
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newWiring(p fxParams) (Wiring, error) {
	authBasePath := ""
	if p.Config.Login.Enabled {
		authBasePath = p.Config.Login.OIDC("", "").WithDefaults().BasePath
	}
	return New(context.Background(), Params{
		Store:        p.Store,
		Config:       p.Config.Identity,
		AuthBasePath: authBasePath,
		Clock:        p.Clock,
		NewID:        p.NewID,
		Meter:        p.Telemetry.Meter("github.com/KriszW/cvenhanced/identity"),
		Logger:       p.Logger,
	})
}
