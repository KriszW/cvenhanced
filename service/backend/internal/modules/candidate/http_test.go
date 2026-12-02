package candidate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/queries/previewcv"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// anonymous marks a test request without an identity.
const anonymous = "X-Test-Anonymous"

type env struct {
	t      *testing.T
	owner  uuid.UUID
	store  *storetest.Memory
	blobs  *blobstore.FS
	wiring candidate.Wiring
	h      http.Handler
	reader *sdkmetric.ManualReader
	logs   *observer.ObservedLogs
	// now is the clock's last time; clockMu guards it (background work reads the clock too).
	clockMu sync.Mutex
	now     time.Time
	// pdf is what the fake renderer answers.
	pdf func(w http.ResponseWriter, r *http.Request)
}

func newEnv(t *testing.T) *env { return newEnvWith(t, nil) }

// advance moves the clock forward.
func (e *env) advance(d time.Duration) {
	e.clockMu.Lock()
	defer e.clockMu.Unlock()
	e.now = e.now.Add(d)
}

// newEnvWith is newEnv with an AI gateway (nil: not configured).
func newEnvWith(t *testing.T, client ai.Client) *env {
	t.Helper()
	telemetry.SetMetricPrefix("cvenhanced")
	e := &env{t: t, owner: uuid.Must(uuid.NewV7()), store: storetest.New(), reader: sdkmetric.NewManualReader(),
		now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
	var err error
	if e.blobs, err = blobstore.NewFS(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	e.pdf = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("%PDF-1.7 test")) }
	gotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.pdf(w, r) }))
	t.Cleanup(gotenberg.Close)
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader)).Meter("test")
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: gotenberg.URL, Timeout: time.Second}, Meter: meter})
	if err != nil {
		t.Fatal(err)
	}
	core, logs := observer.New(zap.DebugLevel)
	e.logs = logs
	logger := zap.New(core)
	e.wiring = candidate.New(candidate.Params{
		Store: e.store, Blobs: e.blobs, Renderer: renderer, Meter: meter, Logger: logger, AI: client,
		Clock: func() time.Time {
			e.clockMu.Lock()
			defer e.clockMu.Unlock()
			e.now = e.now.Add(time.Second)
			return e.now
		},
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
	})
	hooks := access.Hooks{
		BeforeAuthentication: func(next http.Handler) http.Handler { return next },
		AfterAuthentication: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(anonymous) == "" {
					id := &auth.TokenIdentity{Id: e.owner.String(), UserName: "owner", Roles: []string{permissions.RoleOwner}}
					r = r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: id}))
				}
				next.ServeHTTP(w, r)
			})
		},
	}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{e.wiring.Routes}, Logger: logger,
		BodyLimits: []middlewares.BodyLimit{candidate.PhotoBodyLimit, candidate.ImportBodyLimit, candidate.ProfileImportBodyLimit}})
	return e
}

func (e *env) do(method, path string, body any, headers ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	return apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Body: body, Headers: h})
}

func (e *env) getCV() api.MainCv {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/cv", nil)
	if rec.Code != 200 {
		e.t.Fatalf("get CV: %d %s", rec.Code, rec.Body.String())
	}
	var cv api.MainCv
	apptest.Decode(e.t, rec, &cv)
	return cv
}

func (e *env) save(revision int32, doc cvdoc.Document) api.CvSaved {
	e.t.Helper()
	rec := e.do("PUT", "/api/v1/cv", api.SaveMainCv{Revision: revision, Document: doc})
	if rec.Code != 200 {
		e.t.Fatalf("save CV: %d %s", rec.Code, rec.Body.String())
	}
	var saved api.CvSaved
	apptest.Decode(e.t, rec, &saved)
	return saved
}

func (e *env) upload(data []byte) *httptest.ResponseRecorder {
	e.t.Helper()
	return uploadRequest(e.t, e.h, data)
}

// uploadRequest sends a photo as the web app does: multipart, field "file".
func uploadRequest(t *testing.T, h http.Handler, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", "photo.jpg")
	_, _ = part.Write(data)
	_ = w.Close()
	return apptest.Do(t, h, apptest.Request{Method: "PUT", Path: "/api/v1/cv/photo", Body: buf.Bytes(),
		Headers: map[string]string{"Content-Type": w.FormDataContentType()}})
}

func counter(t *testing.T, reader *sdkmetric.ManualReader, name, kind string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if !strings.HasSuffix(m.Name, name) {
				continue
			}
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, dp := range sum.DataPoints {
					if v, ok := dp.Attributes.Value("kind"); kind == "" || (ok && v.AsString() == kind) {
						total += dp.Value
					}
				}
			}
		}
	}
	return total
}

func photoJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTheEditorStartsFromTheSample(t *testing.T) {
	e := newEnv(t)
	cv := e.getCV()
	if !cv.IsSample || cv.Revision != 0 || cv.UpdatedAt != nil || cv.Document.Basics.Name != cvdoc.Sample().Basics.Name {
		t.Fatalf("got %+v", cv)
	}
	if len(e.store.Audits()) != 0 {
		t.Error("reading wrote something")
	}
}

func TestSaveWithOptimisticConcurrency(t *testing.T) {
	e := newEnv(t)
	doc := e.getCV().Document
	doc.Basics.Name = "Kim Example"
	first := e.save(0, doc)
	if first.Revision != 1 {
		t.Fatalf("first save %+v", first)
	}
	cv := e.getCV()
	if cv.IsSample || cv.Revision != 1 || cv.Document.Basics.Name != "Kim Example" || cv.UpdatedAt == nil || !cv.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("after save %+v", cv)
	}

	// A second editor that still has revision 0 (or any other stale one) gets 409 and changes nothing.
	doc.Basics.Name = "Stale Editor"
	for _, stale := range []int32{0, 5} {
		rec := e.do("PUT", "/api/v1/cv", api.SaveMainCv{Revision: stale, Document: doc})
		body := apptest.ExpectError(t, rec, apierrors.CvRevisionConflict)
		if body.Details["current_revision"] != float64(1) {
			t.Errorf("details %v", body.Details)
		}
	}
	if e.getCV().Document.Basics.Name != "Kim Example" {
		t.Error("a stale save changed the CV")
	}

	second := e.save(1, doc)
	if second.Revision != 2 {
		t.Errorf("second save %+v", second)
	}
	revs := e.store.Revisions()
	if len(revs) != 1 || revs[0].Revision != 1 || revs[0].Document.Basics.Name != "Kim Example" {
		t.Errorf("revisions %+v", revs)
	}
	audits := e.store.Audits()
	if len(audits) != 2 || audits[0].Action != store.ActionCVSave || audits[0].TargetID != e.owner.String() {
		t.Errorf("audits %+v", audits)
	}
	// The audit record holds revision numbers, never the document.
	raw, _ := json.Marshal(audits)
	if strings.Contains(string(raw), "Kim Example") || strings.Contains(string(raw), "Stale Editor") {
		t.Error("the audit record holds the CV's content")
	}
	if n := counter(t, e.reader, "candidate_cv_saves", "edit"); n != 2 {
		t.Errorf("cv saves %d", n)
	}
}

func TestSaveValidates(t *testing.T) {
	e := newEnv(t)
	doc := cvdoc.Sample()
	doc.Work[0].EndDate = "2001-01" // before its start
	rec := e.do("PUT", "/api/v1/cv", api.SaveMainCv{Revision: 0, Document: doc})
	body := apptest.ExpectError(t, rec, apierrors.ValidationFailed)
	if !strings.Contains(rec.Body.String(), "/document/work/0/end_date") {
		t.Errorf("details %v", body.Details)
	}
	// The contract refuses what it can express (an unknown accent) before the handler runs.
	raw := strings.Replace(mustJSON(t, api.SaveMainCv{Document: cvdoc.Sample()}), `"accent":"teal"`, `"accent":"#ff0000"`, 1)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/cv", raw), apierrors.ValidationFailed)
	// A photo id that is not one of the owner's photos.
	doc = cvdoc.Sample()
	id := uuid.Must(uuid.NewV7())
	doc.Basics.PhotoID = &id
	rec = e.do("PUT", "/api/v1/cv", api.SaveMainCv{Revision: 0, Document: doc})
	apptest.ExpectError(t, rec, apierrors.ValidationFailed)
	if !strings.Contains(rec.Body.String(), "/document/basics/photo_id") {
		t.Errorf("got %s", rec.Body.String())
	}
	if len(e.store.Audits()) != 0 {
		t.Error("a refused save was audited")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPreviewIsTheSavedCVWithAStrictPolicy(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/v1/cv/preview", nil)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("preview of the sample: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != previewcv.ContentSecurityPolicy || !strings.Contains(got, "default-src 'none'") ||
		strings.Contains(got, "script") {
		t.Errorf("CSP %q", got)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), "Jordan Sample") || strings.Contains(strings.ToLower(rec.Body.String()), "<script") {
		t.Error("not the sample's HTML")
	}

	doc := cvdoc.Sample()
	doc.Basics.Name = "Kim Example"
	e.save(0, doc)
	rec = e.do("GET", "/api/v1/cv/preview?template=modern_two_column&accent=plum", nil)
	html := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(html, "Kim Example") || !strings.Contains(html, `class="t-modern_two_column"`) ||
		!strings.Contains(html, cvdoc.PaletteFor(cvdoc.AccentPlum).Accent) {
		t.Errorf("preview with overrides: %d", rec.Code)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/preview?template=fancy", nil), apierrors.ValidationFailed)
}

func TestExportDownloads(t *testing.T) {
	e := newEnv(t)
	var form string
	e.pdf = func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		form = r.FormValue("paperWidth")
		_, _ = w.Write([]byte("%PDF-1.7 test"))
	}
	doc := cvdoc.Sample()
	doc.Basics.Name = "Árvíz Tükör"
	e.save(0, doc)

	rec := e.do("GET", "/api/v1/cv/export?format=pdf", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || rec.Body.String() != "%PDF-1.7 test" || form != "8.2677" {
		t.Fatalf("pdf: %d %s %q (paper %s)", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String(), form)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="_rv_z T_k_r - CV.pdf"; filename*=UTF-8''%C3%81rv%C3%ADz%20T%C3%BCk%C3%B6r%20-%20CV.pdf` {
		t.Errorf("disposition %q", got)
	}

	rec = e.do("GET", "/api/v1/cv/export?format=docx&template=compact", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != cvdoc.ContentTypeDOCX || !bytes.HasPrefix(rec.Body.Bytes(), []byte("PK")) ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "CV.docx") {
		t.Fatalf("docx: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	e.pdf = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/export?format=pdf", nil), apierrors.RenderUnavailable)
	e.pdf = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/export?format=pdf", nil), apierrors.RenderFailed)
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/export", nil), apierrors.ValidationFailed)
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/export?format=odt", nil), apierrors.ValidationFailed)
}

func TestTemplates(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/v1/cv/templates", nil)
	var list api.CvTemplateList
	apptest.Decode(t, rec, &list)
	if rec.Code != 200 || len(list.Items) != 3 || list.Items[0].Id != cvdoc.TemplateATSClassic || list.Items[1].Columns != 2 ||
		list.Items[0].NameKey != "templates.ats_classic.name" || len(list.Accents) != len(cvdoc.Accents) {
		t.Errorf("templates %d %+v", rec.Code, list)
	}
}

func TestPhotoUploadRemoveAndLimits(t *testing.T) {
	e := newEnv(t)
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/photo", nil), apierrors.CvPhotoNotFound)

	// While no CV is saved, an upload saves the sample with the photo, switched on.
	rec := e.upload(photoJPEG(t, 900, 1000))
	if rec.Code != 200 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var saved api.CvPhotoSaved
	apptest.Decode(t, rec, &saved)
	cv := e.getCV()
	if saved.PhotoId == nil || saved.Revision != 1 || cv.IsSample || cv.Document.Basics.PhotoID == nil ||
		*cv.Document.Basics.PhotoID != *saved.PhotoId || !cv.Document.Layout.PhotoVisible {
		t.Fatalf("after upload %+v, cv %+v", saved, cv.Document.Basics)
	}
	rec = e.do("GET", "/api/v1/cv/photo", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("get photo %d", rec.Code)
	}
	img, err := jpeg.DecodeConfig(rec.Body)
	if err != nil || img.Width != 720 || img.Height != 800 {
		t.Errorf("stored photo %+v %v (scaled to 800 on the long side)", img, err)
	}
	if !strings.Contains(e.do("GET", "/api/v1/cv/preview", nil).Body.String(), `src="data:image/jpeg;base64,`) {
		t.Error("the preview does not show the photo")
	}

	// A second photo retires the first; the CV keeps going up in revisions.
	first := *saved.PhotoId
	apptest.Decode(t, e.upload(photoJPEG(t, 50, 60)), &saved)
	if saved.Revision != 2 || *saved.PhotoId == first {
		t.Errorf("second upload %+v", saved)
	}
	photos := e.store.Photos()
	if len(photos) != 2 || photos[0].RetiredAt == nil || photos[1].RetiredAt != nil {
		t.Errorf("photos %+v", photos)
	}

	rec = e.do("DELETE", "/api/v1/cv/photo", nil)
	apptest.Decode(t, rec, &saved)
	if rec.Code != 200 || saved.Revision != 3 || saved.PhotoId != nil || e.getCV().Document.Basics.PhotoID != nil {
		t.Errorf("remove %d %+v", rec.Code, saved)
	}
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/photo", nil), apierrors.CvPhotoNotFound)
	// Removing again changes nothing.
	rec = e.do("DELETE", "/api/v1/cv/photo", nil)
	apptest.Decode(t, rec, &saved)
	if saved.Revision != 3 {
		t.Errorf("second remove %+v", saved)
	}
	actions := []string{}
	for _, a := range e.store.Audits() {
		actions = append(actions, a.Action)
	}
	if strings.Join(actions, ",") != "candidate.cv.photo.upload,candidate.cv.photo.upload,candidate.cv.photo.remove" {
		t.Errorf("audits %v", actions)
	}
	// Files stay for the revisions that name them.
	for _, p := range e.store.Photos() {
		b, err := e.blobs.Open(context.Background(), p.BlobKey)
		if err != nil {
			t.Errorf("the file of photo %s is gone: %v", p.ID, err)
			continue
		}
		_ = b.Close()
	}

	// Limits: the type comes from the content, not the name; size; broken images.
	apptest.ExpectError(t, e.upload([]byte("GIF89a not a photo at all")), apierrors.CvPhotoUnsupported)
	apptest.ExpectError(t, e.upload([]byte("%PDF-1.7 a pdf")), apierrors.CvPhotoUnsupported)
	big := append(photoJPEG(t, 8, 8), make([]byte, 2<<20)...)
	body := apptest.ExpectError(t, e.upload(big), apierrors.CvPhotoTooLarge)
	if body.Details["max_bytes"] != float64(2<<20) {
		t.Errorf("details %v", body.Details)
	}
	broken := photoJPEG(t, 8, 8)[:40]
	apptest.ExpectError(t, e.upload(broken), apierrors.CvPhotoInvalid)
	// Over the module's body limit the base answers before anything reads the body.
	apptest.ExpectError(t, e.upload(make([]byte, 4<<20)), apierrors.PayloadTooLarge)
	if n := len(e.store.Photos()); n != 2 {
		t.Errorf("%d photos after refused uploads", n)
	}
}

func TestPNGPhotosAreFlattenedToJPEG(t *testing.T) {
	e := newEnv(t)
	img := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img) // fully transparent
	if rec := e.upload(buf.Bytes()); rec.Code != 200 {
		t.Fatalf("png upload %d %s", rec.Code, rec.Body.String())
	}
	rec := e.do("GET", "/api/v1/cv/photo", nil)
	decoded, err := jpeg.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := decoded.At(5, 5).RGBA(); r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Error("transparency is not flattened onto white")
	}
}

func TestRevisionsListAndRestore(t *testing.T) {
	e := newEnv(t)
	doc := cvdoc.Sample()
	names := []string{"First", "Second", "Third", "Fourth"}
	for i, name := range names {
		doc.Basics.Name = name
		e.save(int32(i), doc)
	}
	rec := e.do("GET", "/api/v1/cv/revisions?limit=2", nil)
	var page api.CvRevisionPage
	apptest.Decode(t, rec, &page)
	if rec.Code != 200 || len(page.Items) != 2 || page.Items[0].Name != "Third" || page.Items[0].Revision != 3 ||
		page.Items[1].Name != "Second" || page.NextCursor == nil || page.Items[0].TemplateId != cvdoc.TemplateATSClassic {
		t.Fatalf("first page %d %+v", rec.Code, page)
	}
	rec = e.do("GET", "/api/v1/cv/revisions?limit=2&before="+*page.NextCursor, nil)
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 1 || page.Items[0].Name != "First" || page.NextCursor != nil {
		t.Fatalf("second page %+v", page)
	}
	first := page.Items[0].Id

	rec = e.do("POST", "/api/v1/cv/revisions/"+first.String()+"/restore", nil)
	var saved api.CvSaved
	apptest.Decode(t, rec, &saved)
	if rec.Code != 200 || saved.Revision != 5 || e.getCV().Document.Basics.Name != "First" {
		t.Fatalf("restore %d %+v", rec.Code, saved)
	}
	// The version that was current is kept, so the restore can be undone.
	rec = e.do("GET", "/api/v1/cv/revisions?limit=1", nil)
	apptest.Decode(t, rec, &page)
	if page.Items[0].Name != "Fourth" || page.Items[0].Revision != 4 {
		t.Errorf("after restore %+v", page.Items)
	}
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/revisions/"+uuid.Must(uuid.NewV7()).String()+"/restore", nil), apierrors.CvRevisionNotFound)
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/revisions?before=nonsense", nil), apierrors.ValidationFailed)
	audits := e.store.Audits()
	if last := audits[len(audits)-1]; last.Action != store.ActionCVRestore {
		t.Errorf("last audit %+v", last)
	}
	if n := counter(t, e.reader, "candidate_cv_saves", "restore"); n != 1 {
		t.Errorf("restores counted %d", n)
	}
}

func TestProfile(t *testing.T) {
	e := newEnv(t)
	// Before anything is saved: an empty default (the sample's contact is never a default).
	rec := e.do("GET", "/api/v1/profile", nil)
	var view api.ApplicationProfileView
	apptest.Decode(t, rec, &view)
	if rec.Code != 200 || !view.IsDefault || view.UpdatedAt != nil || view.Profile.Contact.Email != "" || view.Profile.RemotePreference != contracts.RemoteAny {
		t.Fatalf("empty default %d %+v", rec.Code, view)
	}
	doc := cvdoc.Sample()
	doc.Basics.Name = "Kim Lee Example"
	e.save(0, doc)
	apptest.Decode(t, e.do("GET", "/api/v1/profile", nil), &view)
	c := view.Profile.Contact
	if !view.IsDefault || c.GivenName != "Kim Lee" || c.FamilyName != "Example" || c.Email != doc.Basics.Email || c.Address.City != "Budapest" {
		t.Errorf("default from the CV %+v", c)
	}

	days := 30
	profile := view.Profile
	profile.Salary = &contracts.SalaryExpectation{Period: contracts.SalaryYear, Negotiable: true}
	profile.Salary.Amount.AmountMinor, profile.Salary.Amount.Currency = 2_400_000_000, "HUF"
	profile.NoticePeriodDays = &days
	profile.References = []contracts.ProfileReference{{Name: "Sam Referee", Relation: "Former lead", Contact: "sam@example.com"}}
	if rec := e.do("PUT", "/api/v1/profile", profile); rec.Code != 204 {
		t.Fatalf("save profile %d %s", rec.Code, rec.Body.String())
	}
	rec = e.do("GET", "/api/v1/profile", nil)
	// Money is an integer of minor units on the wire.
	if !strings.Contains(rec.Body.String(), `"amount":{"amount_minor":2400000000,"currency":"HUF"}`) {
		t.Errorf("money on the wire: %s", rec.Body.String())
	}
	apptest.Decode(t, rec, &view)
	if view.IsDefault || view.UpdatedAt == nil || view.Profile.References[0].Name != "Sam Referee" || *view.Profile.NoticePeriodDays != 30 {
		t.Errorf("saved %+v", view)
	}

	// The contract refuses a fraction; the handler an unknown currency.
	raw := strings.Replace(mustJSON(t, profile), `"amount_minor":2400000000`, `"amount_minor":24000000.5`, 1)
	apptest.ExpectError(t, e.do("PUT", "/api/v1/profile", raw), apierrors.ValidationFailed)
	profile.Salary.Amount.Currency = "XYZ"
	rec = e.do("PUT", "/api/v1/profile", profile)
	apptest.ExpectError(t, rec, apierrors.ValidationFailed)
	if !strings.Contains(rec.Body.String(), "/salary/amount/currency") {
		t.Errorf("got %s", rec.Body.String())
	}

	// Saving the same profile again changes nothing and writes no audit record.
	profile.Salary.Amount.Currency = "HUF"
	_ = e.do("PUT", "/api/v1/profile", profile)
	var profileAudits int
	for _, a := range e.store.Audits() {
		if a.Action == store.ActionProfileSave {
			profileAudits++
			raw, _ := json.Marshal(a)
			if strings.Contains(string(raw), "Sam Referee") || strings.Contains(string(raw), "sam@example.com") {
				t.Error("the audit record holds a reference")
			}
		}
	}
	if profileAudits != 1 {
		t.Errorf("%d profile audits", profileAudits)
	}
	for _, entry := range e.logs.All() {
		line, _ := json.Marshal(entry.ContextMap())
		if strings.Contains(entry.Message+string(line), "Sam Referee") {
			t.Errorf("a log line holds a reference: %s", entry.Message)
		}
	}
}

func TestEveryOperationNeedsAnIdentity(t *testing.T) {
	e := newEnv(t)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/cv"}, {"GET", "/api/v1/cv/preview"}, {"GET", "/api/v1/cv/export?format=docx"},
		{"GET", "/api/v1/cv/templates"}, {"GET", "/api/v1/cv/photo"}, {"DELETE", "/api/v1/cv/photo"},
		{"GET", "/api/v1/cv/revisions"}, {"POST", "/api/v1/cv/revisions/" + uuid.Must(uuid.NewV7()).String() + "/restore"},
		{"GET", "/api/v1/profile"},
	} {
		apptest.ExpectError(t, e.do(r.method, r.path, nil, anonymous, "1"), apierrors.LoginRequired)
	}
	apptest.ExpectError(t, e.do("PUT", "/api/v1/cv", api.SaveMainCv{Document: cvdoc.Sample()}, anonymous, "1"), apierrors.LoginRequired)
	if len(e.store.Audits()) != 0 {
		t.Error("an anonymous request changed something")
	}
}

// The query contract other modules use: no CV before one is saved, then the saved one; photos by
// id; the profile with its default flag.
func TestTheQueryContract(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.wiring.Candidate
	if _, err := c.CurrentCV(ctx, e.owner); !errors.Is(err, contracts.ErrNoMainCV) {
		t.Errorf("before a save: %v", err)
	}
	var saved api.CvPhotoSaved
	apptest.Decode(t, e.upload(photoJPEG(t, 30, 40)), &saved)
	cv, err := c.CurrentCV(ctx, e.owner)
	if err != nil || cv.Revision != 1 || cv.Document.Basics.PhotoID == nil {
		t.Fatalf("current %+v %v", cv, err)
	}
	photo, err := c.CVPhoto(ctx, e.owner, *saved.PhotoId)
	if err != nil || photo.ContentType != "image/jpeg" || len(photo.Data) == 0 {
		t.Errorf("photo %v", err)
	}
	if _, err := c.CVPhoto(ctx, uuid.Must(uuid.NewV7()), *saved.PhotoId); !errors.Is(err, contracts.ErrPhotoNotFound) {
		t.Errorf("another owner's photo: %v", err)
	}
	if v, err := c.Profile(ctx, e.owner); err != nil || !v.IsDefault || v.Profile.Contact.Email == "" {
		t.Errorf("profile %+v %v", v, err)
	}
}
