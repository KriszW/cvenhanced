// Package jobs is the jobs module (D-04, A-02, D-10, D-13, D-30): job listings captured by the
// browser extension or added in the web app, AI extraction of a listing from a page's text, the
// application tracker, and deadline and follow-up reminders in the in-app inbox. Schema `jobs`,
// error range 4000-4999, API tag `jobs`.
//
// Layout: domain/ (listings, capture cleaning, address keys, merge and status rules, reminder
// settings and due dates), store/ (Postgres and the in-memory test store), extraction/ (the AI call
// and its check against the text), apimap/ (API <-> domain), metrics/, contract/ (the read contract
// for tailoring, wired in internal/app), commands/ and queries/ (one slice per operation;
// commands/createreminders is the background reminder job), api/ (generated), migrations/.
package jobs

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/changestatus"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/createlisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/createmanuallisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/createreminders"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/refinelisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/saveremindersettings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/updatelisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/contract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/queries/extractlisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/queries/getlisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/queries/getremindersettings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/queries/listlistings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/queries/lookuplisting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Name is the module's name: schema, migration source, API tag and log "tool".
const Name = "jobs"

// BodyLimit is the largest request body of the module's routes. A capture at the extension's
// limits (60 000 characters of description, four sections of 100 items of 2 000 characters, 50
// facts) can pass the default 1 MiB; this leaves room for it (the proxy allows 10 MB).
const BodyLimit = 4 << 20

// Params are what the module needs.
type Params struct {
	Store  store.Store
	AI     ai.Client
	Clock  func() time.Time
	NewID  func() uuid.UUID
	Meter  metric.Meter
	Logger *zap.Logger
}

// Wiring is what the module gives the app.
type Wiring struct {
	Routes hosting.RouteRegistrar
	// Listings is the read contract for the tailoring module (adapted in internal/app).
	Listings *contract.Reader
	// Tracker imports discovered listings into the tracker for the listings module (adapted in internal/app).
	Tracker *contract.Tracker
	// Reminders is the reminder job; the module runs its loop with the app.
	Reminders *createreminders.Job
}

// NotificationTypes are the inbox notification types the module produces (its reminders), for the
// composition root's notifications.Module. No external channel is on by default: inbox only.
var NotificationTypes = []notifications.Type{{Name: domain.NotificationDeadline}, {Name: domain.NotificationFollowUp}}

// New builds the module's routes, its read contract and its reminder job.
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
	reminders := createreminders.New(createreminders.Deps{Store: p.Store, Clock: p.Clock, NewID: p.NewID, Metrics: m, Logger: logger})
	srv := server{
		listListings:         listlistings.New(p.Store),
		getListing:           getlisting.New(p.Store),
		lookupListing:        lookuplisting.New(p.Store),
		extractListing:       extractlisting.New(extractlisting.Deps{AI: p.AI, Clock: p.Clock, Metrics: m}),
		createListing:        createlisting.New(createlisting.Deps{Store: p.Store, Clock: p.Clock, NewID: p.NewID, Metrics: m}),
		createManual:         createmanuallisting.New(createmanuallisting.Deps{Store: p.Store, Clock: p.Clock, NewID: p.NewID, Metrics: m}),
		updateListing:        updatelisting.New(p.Store, p.Clock, reminders.Kick),
		changeStatus:         changestatus.New(changestatus.Deps{Store: p.Store, Clock: p.Clock, NewID: p.NewID, Metrics: m, Kick: reminders.Kick}),
		refineListing:        refinelisting.New(refinelisting.Deps{Store: p.Store, AI: p.AI, Clock: p.Clock, Metrics: m}),
		getReminderSettings:  getremindersettings.New(p.Store),
		saveReminderSettings: saveremindersettings.New(saveremindersettings.Deps{Store: p.Store, Clock: p.Clock, Kick: reminders.Kick}),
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
	return Wiring{
		Routes:    routes,
		Listings:  contract.NewReader(p.Store),
		Tracker:   contract.NewTracker(p.Store, p.Clock, p.NewID, m),
		Reminders: reminders,
	}
}

// server is the generated strict server interface, one slice per operation.
type server struct {
	listListings         *listlistings.Handler
	getListing           *getlisting.Handler
	lookupListing        *lookuplisting.Handler
	extractListing       *extractlisting.Handler
	createListing        *createlisting.Handler
	createManual         *createmanuallisting.Handler
	updateListing        *updatelisting.Handler
	changeStatus         *changestatus.Handler
	refineListing        *refinelisting.Handler
	getReminderSettings  *getremindersettings.Handler
	saveReminderSettings *saveremindersettings.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) ListListings(ctx context.Context, r api.ListListingsRequestObject) (api.ListListingsResponseObject, error) {
	return s.listListings.Handle(ctx, r)
}

func (s server) GetListing(ctx context.Context, r api.GetListingRequestObject) (api.GetListingResponseObject, error) {
	return s.getListing.Handle(ctx, r)
}

func (s server) LookupListing(ctx context.Context, r api.LookupListingRequestObject) (api.LookupListingResponseObject, error) {
	return s.lookupListing.Handle(ctx, r)
}

func (s server) ExtractListing(ctx context.Context, r api.ExtractListingRequestObject) (api.ExtractListingResponseObject, error) {
	return s.extractListing.Handle(ctx, r)
}

func (s server) CreateListing(ctx context.Context, r api.CreateListingRequestObject) (api.CreateListingResponseObject, error) {
	return s.createListing.Handle(ctx, r)
}

func (s server) CreateManualListing(ctx context.Context, r api.CreateManualListingRequestObject) (api.CreateManualListingResponseObject, error) {
	return s.createManual.Handle(ctx, r)
}

func (s server) UpdateListing(ctx context.Context, r api.UpdateListingRequestObject) (api.UpdateListingResponseObject, error) {
	return s.updateListing.Handle(ctx, r)
}

func (s server) ChangeListingStatus(ctx context.Context, r api.ChangeListingStatusRequestObject) (api.ChangeListingStatusResponseObject, error) {
	return s.changeStatus.Handle(ctx, r)
}

func (s server) RefineListing(ctx context.Context, r api.RefineListingRequestObject) (api.RefineListingResponseObject, error) {
	return s.refineListing.Handle(ctx, r)
}

func (s server) GetReminderSettings(ctx context.Context, r api.GetReminderSettingsRequestObject) (api.GetReminderSettingsResponseObject, error) {
	return s.getReminderSettings.Handle(ctx, r)
}

func (s server) SaveReminderSettings(ctx context.Context, r api.SaveReminderSettingsRequestObject) (api.SaveReminderSettingsResponseObject, error) {
	return s.saveReminderSettings.Handle(ctx, r)
}

// ReminderDelay is how long after startup the reminder job first runs.
const ReminderDelay = 20 * time.Second

// Module wires the jobs module into the app: its migrations, a larger body limit for its routes,
// its routes, the read contract (*contract.Reader) the composition root adapts for tailoring, and
// the reminder job, which runs with the app (jobs.reminders.interval) and writes its notifications
// through the shared base's *notifications.Notifier (the composition root registers
// notifications.Module with NotificationTypes).
var Module = fx.Module(Name,
	database.AsMigrations(Name, migrations.FS),
	middlewares.AsBodyLimit(middlewares.BodyLimit{Prefix: "/api/v1/jobs/", Bytes: BodyLimit}),
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, writer *audit.Writer, notifier *notifications.Notifier) store.Store {
			return store.NewPostgres(pool, writer, notifier)
		},
		newWiring,
	),
	fx.Provide(
		func(w Wiring) *contract.Reader { return w.Listings },
		func(w Wiring) *contract.Tracker { return w.Tracker },
		hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes }),
	),
	fx.Invoke(runReminders),
)

type fxParams struct {
	fx.In
	Store     store.Store
	AI        ai.Client
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newWiring(p fxParams) Wiring {
	return New(Params{
		Store:  p.Store,
		AI:     p.AI,
		Clock:  p.Clock,
		NewID:  p.NewID,
		Meter:  p.Telemetry.Meter("github.com/KriszW/cvenhanced/jobs"),
		Logger: p.Logger.Named(Name),
	})
}

// runReminders starts the reminder job's loop with the app and stops it when the app stops (a run
// cut short leaves the rest to the next start; nothing is half-written, each listing is one
// transaction).
func runReminders(lc fx.Lifecycle, w Wiring, cfg config.Config) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.Reminders.Loop(ctx, cfg.Jobs.Reminders.Interval, min(ReminderDelay, cfg.Jobs.Reminders.Interval))
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			done := make(chan struct{})
			go func() { wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-stopCtx.Done():
			}
			return nil
		},
	})
}
