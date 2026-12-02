// Package autofill is the autofill module (D-04, A-03, D-15 to D-18): fill plans for the
// application forms the browser extension scans (which field gets which value; sensitive
// questions always left alone; nothing is ever submitted) and the answer library of the owner's
// answers to application questions. Schema `autofill`, error range 6000-6999, API tag `autofill`.
//
// Layout: domain/ (fields and fills, the sensitive-question classifier, what a field asks for,
// values from the profile and the CV, option matching, years of experience, the library's
// question matching, the check of AI drafts), planner/ (one plan: the contracts, the domain's
// steps, the library, the AI task "autofill.draft", the CV file), store/ (Postgres and the
// in-memory test store), apimap/, metrics/, commands/ and queries/ (one slice per operation),
// api/ (generated), migrations/. It reads the profile, the CVs, the listing and the tailored CV
// only through contracts.Candidate, contracts.Jobs and contracts.Tailoring, which the composition
// root provides.
package autofill

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/commands/createanswer"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/commands/createplan"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/commands/learnanswers"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/commands/retireanswer"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/commands/updateanswer"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/planner"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/queries/getfillfile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/queries/listanswers"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Name is the module's name: schema, migration source, API tag and log "tool".
const Name = "autofill"

// BodyLimit is the largest request body of the module's routes: a form of 300 fields with long
// option lists (countries, years) can pass the default 1 MiB.
const BodyLimit = 4 << 20

// BodyLimitRule is the module's body limit for the base's middleware.
var BodyLimitRule = middlewares.BodyLimit{Prefix: "/api/v1/autofill/", Bytes: BodyLimit}

// Params are what the module needs.
type Params struct {
	Store     store.Store
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Tailoring contracts.Tailoring
	Renderer  *cvdoc.Renderer
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Meter     metric.Meter
	Logger    *zap.Logger
	// AITimeout bounds a plan's AI call (planner.DefaultAITimeout when zero).
	AITimeout time.Duration
}

// Wiring is what the module gives the app.
type Wiring struct {
	Routes hosting.RouteRegistrar
}

// New builds the module's routes.
func New(p Params) Wiring {
	meter := p.Meter
	if meter == nil {
		meter = noop.NewMeterProvider().Meter("")
	}
	m := metrics.New(meter)
	logger := p.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	pl := planner.New(planner.Deps{AI: p.AI, Candidate: p.Candidate, Jobs: p.Jobs, Tailoring: p.Tailoring, Clock: p.Clock,
		Logger: logger, AITimeout: p.AITimeout})
	srv := server{
		createPlan:   createplan.New(createplan.Deps{Store: p.Store, Planner: pl, Clock: p.Clock, NewID: p.NewID, Metrics: m}),
		getFile:      getfillfile.New(getfillfile.Deps{Candidate: p.Candidate, Tailoring: p.Tailoring, Renderer: p.Renderer}),
		listAnswers:  listanswers.New(p.Store),
		createAnswer: createanswer.New(p.Store, p.Clock, p.NewID),
		updateAnswer: updateanswer.New(p.Store, p.Clock),
		retireAnswer: retireanswer.New(p.Store, p.Clock),
		learnAnswers: learnanswers.New(learnanswers.Deps{Store: p.Store, Jobs: p.Jobs, Clock: p.Clock, NewID: p.NewID, Metrics: m}),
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
	createPlan   *createplan.Handler
	getFile      *getfillfile.Handler
	listAnswers  *listanswers.Handler
	createAnswer *createanswer.Handler
	updateAnswer *updateanswer.Handler
	retireAnswer *retireanswer.Handler
	learnAnswers *learnanswers.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) CreateFillPlan(ctx context.Context, r api.CreateFillPlanRequestObject) (api.CreateFillPlanResponseObject, error) {
	return s.createPlan.Handle(ctx, r)
}

func (s server) GetFillFile(ctx context.Context, r api.GetFillFileRequestObject) (api.GetFillFileResponseObject, error) {
	return s.getFile.Handle(ctx, r)
}

func (s server) ListAnswers(ctx context.Context, r api.ListAnswersRequestObject) (api.ListAnswersResponseObject, error) {
	return s.listAnswers.Handle(ctx, r)
}

func (s server) CreateAnswer(ctx context.Context, r api.CreateAnswerRequestObject) (api.CreateAnswerResponseObject, error) {
	return s.createAnswer.Handle(ctx, r)
}

func (s server) UpdateAnswer(ctx context.Context, r api.UpdateAnswerRequestObject) (api.UpdateAnswerResponseObject, error) {
	return s.updateAnswer.Handle(ctx, r)
}

func (s server) RetireAnswer(ctx context.Context, r api.RetireAnswerRequestObject) (api.RetireAnswerResponseObject, error) {
	return s.retireAnswer.Handle(ctx, r)
}

func (s server) LearnAnswers(ctx context.Context, r api.LearnAnswersRequestObject) (api.LearnAnswersResponseObject, error) {
	return s.learnAnswers.Handle(ctx, r)
}

// Module wires the autofill module into the app: its migrations, a larger body limit for its
// routes, and its routes. It needs contracts.Candidate, contracts.Jobs, contracts.Tailoring, the
// AI gateway and the CV renderer, which the composition root provides.
var Module = fx.Module(Name,
	database.AsMigrations(Name, migrations.FS),
	middlewares.AsBodyLimit(BodyLimitRule),
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, writer *audit.Writer) store.Store { return store.NewPostgres(pool, writer) },
		newWiring,
	),
	fx.Provide(hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes })),
)

type fxParams struct {
	fx.In
	Store     store.Store
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Tailoring contracts.Tailoring
	Renderer  *cvdoc.Renderer
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newWiring(p fxParams) Wiring {
	return New(Params{
		Store: p.Store, AI: p.AI, Candidate: p.Candidate, Jobs: p.Jobs, Tailoring: p.Tailoring, Renderer: p.Renderer,
		Clock: p.Clock, NewID: p.NewID,
		Meter:  p.Telemetry.Meter("github.com/KriszW/cvenhanced/autofill"),
		Logger: p.Logger.Named(Name),
	})
}
