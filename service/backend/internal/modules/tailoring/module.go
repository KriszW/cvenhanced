// Package tailoring is the tailoring module (D-04, D-09 to D-12, D-30): one tailored CV per request
// for one job listing (the AI may only select, reorder, hide, rephrase and translate the main CV's
// items, and the backend checks it before anything is stored), the match analysis with its gaps,
// the deterministic keyword match without AI, cover letters, interview preparation (with its own
// honesty check and an AI-free basic set), and the PDF/DOCX downloads.
// Schema `tailoring`, error range 5000-5999, API tag `tailoring`.
//
// Layout: domain/ (types, the honesty checks, the match check, keywords, numbers, file names, the
// basic interview preparation), aitask/ (the three AI tasks: prompts, schemas, answers), store/
// (Postgres and the in-memory test store), worker/ (the background job: claim, AI, check, store),
// rendering/ (previews and downloads through internal/platform/cvdoc), reader/ (the query
// contract contracts.Tailoring for autofill), apimap/, metrics/, commands/ and queries/ (one
// slice per operation), api/ (generated), migrations/. It reads the main CV and the listing only
// through the query contracts contracts.Candidate and contracts.Jobs, which the composition root
// provides.
package tailoring

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/createcoverletter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/createinterviewprep"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/createtailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/retrytailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/savecoverletter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/savedocument"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/saveprepchecklist"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/commands/saveprepnotes"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/basicprep"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/exportcoverletter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/exportprep"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/exporttailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/getinterviewprep"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/gettailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/listprepversions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/listtailorings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/matchpreview"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/queries/previewtailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/reader"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/rendering"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/worker"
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
const Name = "tailoring"

// JobInterval is how often the background job looks for work it was not woken for (another
// instance's rows, retries, rows whose run died).
const JobInterval = 3 * time.Second

// Params are what the module needs.
type Params struct {
	Store     store.Store
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Renderer  *cvdoc.Renderer
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Meter     metric.Meter
	Logger    *zap.Logger
	// Lease and RetryDelay of the background job (worker defaults when zero).
	Lease      time.Duration
	RetryDelay time.Duration
}

// Wiring is what the module gives the app.
type Wiring struct {
	Routes hosting.RouteRegistrar
	// Tailoring is the query contract the other modules use.
	Tailoring contracts.Tailoring
	// Worker is the background job; the module runs its loop with the app.
	Worker *worker.Worker
}

// New builds the module's routes, its query contract and its background job.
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
	r := rendering.Renderer{R: p.Renderer, Candidate: p.Candidate}
	var pageCounter worker.PageCounter
	if p.Renderer != nil {
		pageCounter = r.PageCount
	}
	w := worker.New(worker.Deps{Store: p.Store, AI: p.AI, Candidate: p.Candidate, Jobs: p.Jobs, PageCounter: pageCounter,
		Clock: p.Clock, NewID: p.NewID, Metrics: m, Logger: logger, Lease: p.Lease, RetryDelay: p.RetryDelay})
	srv := server{
		list: listtailorings.New(p.Store),
		create: createtailoring.New(createtailoring.Deps{Store: p.Store, AI: p.AI, Candidate: p.Candidate, Jobs: p.Jobs,
			Clock: p.Clock, NewID: p.NewID, Kick: w.Kick}),
		matchPreview: matchpreview.New(p.Candidate, p.Jobs),
		get:          gettailoring.New(p.Store),
		saveDocument: savedocument.New(p.Store, p.Clock),
		retry:        retrytailoring.New(p.Store, p.AI, p.Clock, w.Kick),
		preview:      previewtailoring.New(p.Store, r),
		export:       exporttailoring.New(p.Store, r),
		createLetter: createcoverletter.New(p.Store, p.AI, p.Clock, w.Kick),
		saveLetter:   savecoverletter.New(p.Store, p.Clock, p.NewID),
		exportLetter: exportcoverletter.New(p.Store, r, p.Clock),
		createPrep:   createinterviewprep.New(p.Store, p.AI, p.Clock, p.NewID, w.Kick),
		getPrep:      getinterviewprep.New(p.Store),
		listPreps:    listprepversions.New(p.Store),
		basicPrep:    basicprep.New(p.Store, p.Jobs),
		savePrepNote: saveprepnotes.New(p.Store, p.Clock),
		saveChecks:   saveprepchecklist.New(p.Store, p.Clock),
		exportPrep:   exportprep.New(p.Store, r),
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
	return Wiring{Routes: routes, Tailoring: reader.New(p.Store, r, p.Clock), Worker: w}
}

// server is the generated strict server interface, one slice per operation.
type server struct {
	list         *listtailorings.Handler
	create       *createtailoring.Handler
	matchPreview *matchpreview.Handler
	get          *gettailoring.Handler
	saveDocument *savedocument.Handler
	retry        *retrytailoring.Handler
	preview      *previewtailoring.Handler
	export       *exporttailoring.Handler
	createLetter *createcoverletter.Handler
	saveLetter   *savecoverletter.Handler
	exportLetter *exportcoverletter.Handler
	createPrep   *createinterviewprep.Handler
	getPrep      *getinterviewprep.Handler
	listPreps    *listprepversions.Handler
	basicPrep    *basicprep.Handler
	savePrepNote *saveprepnotes.Handler
	saveChecks   *saveprepchecklist.Handler
	exportPrep   *exportprep.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) ListTailorings(ctx context.Context, r api.ListTailoringsRequestObject) (api.ListTailoringsResponseObject, error) {
	return s.list.Handle(ctx, r)
}

func (s server) CreateTailoring(ctx context.Context, r api.CreateTailoringRequestObject) (api.CreateTailoringResponseObject, error) {
	return s.create.Handle(ctx, r)
}

func (s server) PreviewTailoringMatch(ctx context.Context, r api.PreviewTailoringMatchRequestObject) (api.PreviewTailoringMatchResponseObject, error) {
	return s.matchPreview.Handle(ctx, r)
}

func (s server) GetTailoring(ctx context.Context, r api.GetTailoringRequestObject) (api.GetTailoringResponseObject, error) {
	return s.get.Handle(ctx, r)
}

func (s server) SaveTailoredDocument(ctx context.Context, r api.SaveTailoredDocumentRequestObject) (api.SaveTailoredDocumentResponseObject, error) {
	return s.saveDocument.Handle(ctx, r)
}

func (s server) RetryTailoring(ctx context.Context, r api.RetryTailoringRequestObject) (api.RetryTailoringResponseObject, error) {
	return s.retry.Handle(ctx, r)
}

func (s server) PreviewTailoring(ctx context.Context, r api.PreviewTailoringRequestObject) (api.PreviewTailoringResponseObject, error) {
	return s.preview.Handle(ctx, r)
}

func (s server) ExportTailoring(ctx context.Context, r api.ExportTailoringRequestObject) (api.ExportTailoringResponseObject, error) {
	return s.export.Handle(ctx, r)
}

func (s server) CreateCoverLetter(ctx context.Context, r api.CreateCoverLetterRequestObject) (api.CreateCoverLetterResponseObject, error) {
	return s.createLetter.Handle(ctx, r)
}

func (s server) SaveCoverLetter(ctx context.Context, r api.SaveCoverLetterRequestObject) (api.SaveCoverLetterResponseObject, error) {
	return s.saveLetter.Handle(ctx, r)
}

func (s server) ExportCoverLetter(ctx context.Context, r api.ExportCoverLetterRequestObject) (api.ExportCoverLetterResponseObject, error) {
	return s.exportLetter.Handle(ctx, r)
}

func (s server) CreateInterviewPrep(ctx context.Context, r api.CreateInterviewPrepRequestObject) (api.CreateInterviewPrepResponseObject, error) {
	return s.createPrep.Handle(ctx, r)
}

func (s server) GetInterviewPrep(ctx context.Context, r api.GetInterviewPrepRequestObject) (api.GetInterviewPrepResponseObject, error) {
	return s.getPrep.Handle(ctx, r)
}

func (s server) ListInterviewPrepVersions(ctx context.Context, r api.ListInterviewPrepVersionsRequestObject) (api.ListInterviewPrepVersionsResponseObject, error) {
	return s.listPreps.Handle(ctx, r)
}

func (s server) GetBasicInterviewPrep(ctx context.Context, r api.GetBasicInterviewPrepRequestObject) (api.GetBasicInterviewPrepResponseObject, error) {
	return s.basicPrep.Handle(ctx, r)
}

func (s server) SaveInterviewPrepNotes(ctx context.Context, r api.SaveInterviewPrepNotesRequestObject) (api.SaveInterviewPrepNotesResponseObject, error) {
	return s.savePrepNote.Handle(ctx, r)
}

func (s server) SaveInterviewPrepChecklist(ctx context.Context, r api.SaveInterviewPrepChecklistRequestObject) (api.SaveInterviewPrepChecklistResponseObject, error) {
	return s.saveChecks.Handle(ctx, r)
}

func (s server) ExportInterviewPrep(ctx context.Context, r api.ExportInterviewPrepRequestObject) (api.ExportInterviewPrepResponseObject, error) {
	return s.exportPrep.Handle(ctx, r)
}

// Module wires the tailoring module into the app: its migrations, its routes, contracts.Tailoring
// for the other modules, and its background job, which runs with the app (started after the
// migrations, stopped before the database closes). It needs contracts.Candidate, contracts.Jobs,
// the AI gateway and the CV renderer, which the composition root provides.
var Module = fx.Module(Name,
	database.AsMigrations(Name, migrations.FS),
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, writer *audit.Writer) store.Store { return store.NewPostgres(pool, writer) },
		newWiring,
	),
	fx.Provide(
		func(w Wiring) contracts.Tailoring { return w.Tailoring },
		hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes }),
	),
	fx.Invoke(runWorker),
)

type fxParams struct {
	fx.In
	Store     store.Store
	AI        ai.Client
	Candidate contracts.Candidate
	Jobs      contracts.Jobs
	Renderer  *cvdoc.Renderer
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newWiring(p fxParams) Wiring {
	return New(Params{
		Store: p.Store, AI: p.AI, Candidate: p.Candidate, Jobs: p.Jobs, Renderer: p.Renderer, Clock: p.Clock, NewID: p.NewID,
		Meter:  p.Telemetry.Meter("github.com/KriszW/cvenhanced/tailoring"),
		Logger: p.Logger.Named(Name),
	})
}

// runWorker starts the job's loop with the app and stops it (the run in progress puts its row
// back) when the app stops.
func runWorker(lc fx.Lifecycle, w Wiring) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.Worker.Loop(ctx, JobInterval)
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
