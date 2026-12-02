// Package candidate is the candidate module (D-04): the main CV (a structured editor, D-06) with
// its revisions, photo (D-08), HTML preview and PDF/DOCX downloads (D-07, D-22, rendered by
// internal/platform/cvdoc), the application profile (D-18), CV import from PDF, DOCX or JSON
// Resume (D-06) or from the owner's LinkedIn profile as the browser extension read it (D-30), and
// improvement suggestions for the main CV (D-10). Schema `candidate`, error range 3000-3999, API
// tag `candidate`.
//
// Layout: domain/ (types, profile rules), store/ (Postgres, the in-memory test store, the shared
// "replace the main CV" step), cvsource/ (what queries render: saved CV or sample, photos,
// profile or its default), reader/ (the query contract other modules use,
// contracts.Candidate), importing/ (reading CV files into a draft, the check against the text,
// replace and merge), suggesting/ (the checks without AI, the AI's suggestions, accepting one),
// apimap/ (records to API shapes), metrics/, commands/ and queries/ (one slice per operation; the
// background ones are run by background.go), api/ (generated), migrations/.
package candidate

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/acceptsuggestion"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/applyimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/createimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/createprofileimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/createsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/deleteimportfiles"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/deletephoto"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/discardimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/dismisssuggestion"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/processimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/processsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/restorerevision"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/savecv"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/saveprofile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/uploadphoto"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/migrations"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/exportcv"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/getcv"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/getimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/getphoto"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/getprofile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/latestsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/listimports"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/listrevisions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/listtemplates"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/previewcv"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/reader"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Name is the module's name: schema, migration source, API tag and log "tool".
const Name = "candidate"

// PhotoBodyLimit lets a photo upload through the base's body limit: the 2 MiB photo and its form.
var PhotoBodyLimit = middlewares.BodyLimit{Prefix: "/api/v1/cv/photo", Bytes: 3 << 20}

// ImportBodyLimit lets a CV file through the base's body limit: the 10 MB file and its form (the
// local stack's proxy allows 10 MiB in all).
var ImportBodyLimit = middlewares.BodyLimit{Prefix: "/api/v1/cv/imports", Bytes: 11 << 20}

// ProfileImportBodyLimit keeps a profile capture (JSON, no file) at the default 1 MiB, which the longer
// prefix of ImportBodyLimit would otherwise raise.
var ProfileImportBodyLimit = middlewares.BodyLimit{Prefix: "/api/v1/cv/imports/profile", Bytes: 1 << 20}

// Params are what the module needs.
type Params struct {
	Store    store.Store
	Blobs    blobstore.Store
	Renderer *cvdoc.Renderer
	// AI structures imported CVs and suggests improvements (nil: not configured).
	AI     ai.Client
	Clock  func() time.Time
	NewID  func() uuid.UUID
	Meter  metric.Meter
	Logger *zap.Logger
}

// Wiring is what the module gives the app.
type Wiring struct {
	Routes hosting.RouteRegistrar
	// Candidate is the query contract the other modules use.
	Candidate contracts.Candidate
	// Background is the module's background work (started by Module with the app).
	Background *Background
}

// New builds the module's routes, its query contract and its background work.
func New(p Params) Wiring {
	m := metrics.New(p.Meter)
	if p.AI == nil {
		p.AI = ai.NotConfigured(ai.Options{})
	}
	if p.Logger == nil {
		p.Logger = zap.NewNop()
	}
	src := cvsource.Source{Store: p.Store, Blobs: p.Blobs}
	bg := newBackground(
		processimport.New(processimport.Deps{Store: p.Store, Blobs: p.Blobs, AI: p.AI, Clock: p.Clock, NewID: p.NewID, Metrics: m, Logger: p.Logger}),
		processsuggestions.New(processsuggestions.Deps{Store: p.Store, AI: p.AI, Clock: p.Clock, Metrics: m, Logger: p.Logger}),
		deleteimportfiles.New(deleteimportfiles.Deps{Store: p.Store, Blobs: p.Blobs, Clock: p.Clock, Metrics: m}),
	)
	srv := server{
		getCV:         getcv.New(src),
		saveCV:        savecv.New(p.Store, p.Clock, p.NewID, m),
		previewCV:     previewcv.New(src, p.Renderer),
		exportCV:      exportcv.New(src, p.Renderer),
		listTemplates: listtemplates.New(),
		getPhoto:      getphoto.New(src),
		uploadPhoto: uploadphoto.New(uploadphoto.Deps{Store: p.Store, Blobs: p.Blobs, Clock: p.Clock, NewID: p.NewID,
			Metrics: m, Logger: p.Logger}),
		deletePhoto:     deletephoto.New(p.Store, p.Clock, p.NewID, m),
		listRevisions:   listrevisions.New(p.Store),
		restoreRevision: restorerevision.New(p.Store, p.Clock, p.NewID, m),
		getProfile:      getprofile.New(src),
		saveProfile:     saveprofile.New(p.Store, p.Clock, m),
		listImports:     listimports.New(p.Store),
		createImport: createimport.New(createimport.Deps{Store: p.Store, Blobs: p.Blobs, AI: p.AI, Clock: p.Clock, NewID: p.NewID,
			Metrics: m, Logger: p.Logger, Kick: kick(bg.importKick)}),
		createProfileImport: createprofileimport.New(p.Store, p.Clock, p.NewID, m),
		getImport:           getimport.New(p.Store),
		applyImport:         applyimport.New(p.Store, p.Clock, p.NewID, m),
		discardImport:       discardimport.New(p.Store, p.Clock),
		createSuggestions: createsuggestions.New(createsuggestions.Deps{Store: p.Store, Source: src, AI: p.AI, Clock: p.Clock,
			NewID: p.NewID, Metrics: m, Kick: kick(bg.suggestKick)}),
		latestSuggestions: latestsuggestions.New(p.Store),
		acceptSuggestion:  acceptsuggestion.New(p.Store, p.Clock, p.NewID, m),
		dismissSuggestion: dismisssuggestion.New(p.Store, p.Clock, m),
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
	return Wiring{Routes: routes, Candidate: reader.New(src), Background: bg}
}

// server is the generated strict server interface, one slice per operation.
type server struct {
	getCV               *getcv.Handler
	saveCV              *savecv.Handler
	previewCV           *previewcv.Handler
	exportCV            *exportcv.Handler
	listTemplates       *listtemplates.Handler
	getPhoto            *getphoto.Handler
	uploadPhoto         *uploadphoto.Handler
	deletePhoto         *deletephoto.Handler
	listRevisions       *listrevisions.Handler
	restoreRevision     *restorerevision.Handler
	getProfile          *getprofile.Handler
	saveProfile         *saveprofile.Handler
	listImports         *listimports.Handler
	createImport        *createimport.Handler
	createProfileImport *createprofileimport.Handler
	getImport           *getimport.Handler
	applyImport         *applyimport.Handler
	discardImport       *discardimport.Handler
	createSuggestions   *createsuggestions.Handler
	latestSuggestions   *latestsuggestions.Handler
	acceptSuggestion    *acceptsuggestion.Handler
	dismissSuggestion   *dismisssuggestion.Handler
}

var _ api.StrictServerInterface = server{}

func (s server) GetMainCv(ctx context.Context, r api.GetMainCvRequestObject) (api.GetMainCvResponseObject, error) {
	return s.getCV.Handle(ctx, r)
}

func (s server) SaveMainCv(ctx context.Context, r api.SaveMainCvRequestObject) (api.SaveMainCvResponseObject, error) {
	return s.saveCV.Handle(ctx, r)
}

func (s server) PreviewMainCv(ctx context.Context, r api.PreviewMainCvRequestObject) (api.PreviewMainCvResponseObject, error) {
	return s.previewCV.Handle(ctx, r)
}

func (s server) ExportMainCv(ctx context.Context, r api.ExportMainCvRequestObject) (api.ExportMainCvResponseObject, error) {
	return s.exportCV.Handle(ctx, r)
}

func (s server) ListCvTemplates(ctx context.Context, r api.ListCvTemplatesRequestObject) (api.ListCvTemplatesResponseObject, error) {
	return s.listTemplates.Handle(ctx, r)
}

func (s server) GetCvPhoto(ctx context.Context, r api.GetCvPhotoRequestObject) (api.GetCvPhotoResponseObject, error) {
	return s.getPhoto.Handle(ctx, r)
}

func (s server) UploadCvPhoto(ctx context.Context, r api.UploadCvPhotoRequestObject) (api.UploadCvPhotoResponseObject, error) {
	return s.uploadPhoto.Handle(ctx, r)
}

func (s server) DeleteCvPhoto(ctx context.Context, r api.DeleteCvPhotoRequestObject) (api.DeleteCvPhotoResponseObject, error) {
	return s.deletePhoto.Handle(ctx, r)
}

func (s server) ListCvRevisions(ctx context.Context, r api.ListCvRevisionsRequestObject) (api.ListCvRevisionsResponseObject, error) {
	return s.listRevisions.Handle(ctx, r)
}

func (s server) RestoreCvRevision(ctx context.Context, r api.RestoreCvRevisionRequestObject) (api.RestoreCvRevisionResponseObject, error) {
	return s.restoreRevision.Handle(ctx, r)
}

func (s server) GetApplicationProfile(ctx context.Context, r api.GetApplicationProfileRequestObject) (api.GetApplicationProfileResponseObject, error) {
	return s.getProfile.Handle(ctx, r)
}

func (s server) SaveApplicationProfile(ctx context.Context, r api.SaveApplicationProfileRequestObject) (api.SaveApplicationProfileResponseObject, error) {
	return s.saveProfile.Handle(ctx, r)
}

func (s server) ListCvImports(ctx context.Context, r api.ListCvImportsRequestObject) (api.ListCvImportsResponseObject, error) {
	return s.listImports.Handle(ctx, r)
}

func (s server) CreateCvImport(ctx context.Context, r api.CreateCvImportRequestObject) (api.CreateCvImportResponseObject, error) {
	return s.createImport.Handle(ctx, r)
}

func (s server) CreateCvProfileImport(ctx context.Context, r api.CreateCvProfileImportRequestObject) (api.CreateCvProfileImportResponseObject, error) {
	return s.createProfileImport.Handle(ctx, r)
}

func (s server) GetCvImport(ctx context.Context, r api.GetCvImportRequestObject) (api.GetCvImportResponseObject, error) {
	return s.getImport.Handle(ctx, r)
}

func (s server) ApplyCvImport(ctx context.Context, r api.ApplyCvImportRequestObject) (api.ApplyCvImportResponseObject, error) {
	return s.applyImport.Handle(ctx, r)
}

func (s server) DiscardCvImport(ctx context.Context, r api.DiscardCvImportRequestObject) (api.DiscardCvImportResponseObject, error) {
	return s.discardImport.Handle(ctx, r)
}

func (s server) CreateCvSuggestions(ctx context.Context, r api.CreateCvSuggestionsRequestObject) (api.CreateCvSuggestionsResponseObject, error) {
	return s.createSuggestions.Handle(ctx, r)
}

func (s server) GetLatestCvSuggestions(ctx context.Context, r api.GetLatestCvSuggestionsRequestObject) (api.GetLatestCvSuggestionsResponseObject, error) {
	return s.latestSuggestions.Handle(ctx, r)
}

func (s server) AcceptCvSuggestion(ctx context.Context, r api.AcceptCvSuggestionRequestObject) (api.AcceptCvSuggestionResponseObject, error) {
	return s.acceptSuggestion.Handle(ctx, r)
}

func (s server) DismissCvSuggestion(ctx context.Context, r api.DismissCvSuggestionRequestObject) (api.DismissCvSuggestionResponseObject, error) {
	return s.dismissSuggestion.Handle(ctx, r)
}

// Module wires the candidate module into the app: its migrations, its routes, the body limits of
// photo and CV file uploads, contracts.Candidate for the other modules, and its background work.
// It needs the blob store (blobstore.Module), the CV renderer (cvdoc.Module) and the AI gateway
// (ai.Module), which the composition root provides.
var Module = fx.Module(Name,
	database.AsMigrations(Name, migrations.FS),
	middlewares.AsBodyLimit(PhotoBodyLimit),
	middlewares.AsBodyLimit(ImportBodyLimit),
	middlewares.AsBodyLimit(ProfileImportBodyLimit),
	fx.Provide(
		fx.Private,
		func(pool *pgxpool.Pool, writer *audit.Writer) store.Store { return store.NewPostgres(pool, writer) },
		newWiring,
	),
	fx.Provide(
		func(w Wiring) contracts.Candidate { return w.Candidate },
		hosting.AsRoutes(func(w Wiring) hosting.RouteRegistrar { return w.Routes }),
	),
	fx.Invoke(runBackground),
)

type fxParams struct {
	fx.In
	Store     store.Store
	Blobs     blobstore.Store
	Renderer  *cvdoc.Renderer
	AI        ai.Client
	Clock     func() time.Time
	NewID     func() uuid.UUID
	Telemetry *telemetry.Telemetry
	Logger    *zap.Logger
}

func newWiring(p fxParams) Wiring {
	return New(Params{
		Store:    p.Store,
		Blobs:    p.Blobs,
		Renderer: p.Renderer,
		AI:       p.AI,
		Clock:    p.Clock,
		NewID:    p.NewID,
		Meter:    p.Telemetry.Meter("github.com/KriszW/cvenhanced/candidate"),
		Logger:   p.Logger.Named(Name),
	})
}
