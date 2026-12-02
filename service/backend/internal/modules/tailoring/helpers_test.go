package tailoring_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/aitask"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// anonymous marks a test request without an identity.
const anonymous = "X-Test-Anonymous"

// fakeCandidate answers contracts.Candidate from a document.
type fakeCandidate struct {
	mu       sync.Mutex
	cv       *cvdoc.Document
	revision int
}

// CurrentCV hands every caller the same document memory on purpose (a provider may cache): the
// race detector then catches a consumer that changes it instead of a copy (cvdoc.Document.Clone).
func (f *fakeCandidate) CurrentCV(_ context.Context, _ uuid.UUID) (contracts.MainCV, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cv == nil {
		return contracts.MainCV{}, contracts.ErrNoMainCV
	}
	return contracts.MainCV{Document: *f.cv, Revision: f.revision, UpdatedAt: time.Now()}, nil
}

func (f *fakeCandidate) CVPhoto(context.Context, uuid.UUID, uuid.UUID) (cvdoc.Photo, error) {
	return cvdoc.Photo{}, contracts.ErrPhotoNotFound
}

func (f *fakeCandidate) Profile(context.Context, uuid.UUID) (contracts.ProfileView, error) {
	return contracts.ProfileView{}, nil
}

// fakeJobs answers contracts.Jobs from a map, for one owner.
type fakeJobs struct {
	owner    uuid.UUID
	listings map[uuid.UUID]contracts.JobListing
}

func (f *fakeJobs) Listing(_ context.Context, ownerID, listingID uuid.UUID) (contracts.JobListing, error) {
	l, ok := f.listings[listingID]
	if !ok || ownerID != f.owner {
		return contracts.JobListing{}, apierrors.ListingNotFound.Err()
	}
	return l, nil
}

type env struct {
	t         *testing.T
	owner     uuid.UUID
	store     *storetest.Memory
	fake      *aitest.Fake
	candidate *fakeCandidate
	jobs      *fakeJobs
	listing   contracts.JobListing
	wiring    tailoring.Wiring
	h         http.Handler
	reader    *sdkmetric.ManualReader
	meter     metric.Meter
	mu        sync.Mutex
	now       time.Time
	pdfCalls  int
}

func newEnv(t *testing.T, client ai.Client) *env {
	t.Helper()
	telemetry.SetMetricPrefix("cvenhanced")
	sample := cvdoc.Sample()
	e := &env{t: t, owner: uuid.Must(uuid.NewV7()), store: storetest.New(), reader: sdkmetric.NewManualReader(),
		now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), candidate: &fakeCandidate{cv: &sample, revision: 7}}
	e.listing = contracts.JobListing{
		ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.", Language: "en",
		Requirements: []string{"5+ years of Go in production", "PostgreSQL", "Rust"}, NiceToHave: []string{"GraphQL"},
		Responsibilities: []string{}, Benefits: []string{}, ExtraInfo: []contracts.JobListingFact{},
		DescriptionText: "Senior Go Developer at Example Systems Kft.",
	}
	e.jobs = &fakeJobs{owner: e.owner, listings: map[uuid.UUID]contracts.JobListing{e.listing.ID: e.listing}}
	if client == nil {
		e.fake = aitest.NewFake()
		client = e.fake
	}
	gotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		e.mu.Lock()
		e.pdfCalls++
		e.mu.Unlock()
		_, _ = w.Write([]byte("%PDF-1.7 test"))
	}))
	t.Cleanup(gotenberg.Close)
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader)).Meter("test")
	e.meter = meter
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: gotenberg.URL, Timeout: time.Second}, Meter: meter})
	if err != nil {
		t.Fatal(err)
	}
	e.wiring = tailoring.New(tailoring.Params{
		Store: e.store, AI: client, Candidate: e.candidate, Jobs: e.jobs, Renderer: renderer, Meter: meter,
		Clock: e.clock, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, RetryDelay: time.Minute,
	})
	hooks := access.Hooks{
		BeforeAuthentication: func(next http.Handler) http.Handler { return next },
		AfterAuthentication: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(anonymous) == "" {
					owner := e.owner.String()
					if other := r.Header.Get("X-Test-Owner"); other != "" {
						owner = other
					}
					id := &auth.TokenIdentity{Id: owner, UserName: "owner", Roles: []string{permissions.RoleOwner}}
					r = r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: id}))
				}
				next.ServeHTTP(w, r)
			})
		},
	}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{e.wiring.Routes}})
	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func (e *env) do(method, path string, body any, headers ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	return apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Body: body, Headers: h})
}

// answer scripts the AI's tailoring answer.
func (e *env) answer(edit func(a *aitask.TailorOutput)) {
	e.t.Helper()
	a := aitask.Echo(cvdoc.Sample())
	a.Match.MatchedKeywords = []string{"Go", "PostgreSQL"}
	a.Match.MissingKeywords = []string{"Rust", "GraphQL"}
	if edit != nil {
		edit(&a)
	}
	data, err := json.Marshal(a)
	if err != nil {
		e.t.Fatal(err)
	}
	e.fake.On(aitask.TaskTailor, string(data))
}

func (e *env) create(body map[string]any) api.Tailoring {
	e.t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if _, ok := body["listing_id"]; !ok {
		body["listing_id"] = e.listing.ID
	}
	rec := e.do("POST", "/api/v1/tailorings", body)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var t api.Tailoring
	apptest.Decode(e.t, rec, &t)
	e.advance(time.Second)
	return t
}

func (e *env) get(id uuid.UUID) api.Tailoring {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/tailorings/"+id.String(), nil)
	if rec.Code != 200 {
		e.t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var t api.Tailoring
	apptest.Decode(e.t, rec, &t)
	return t
}

func (e *env) run() {
	e.t.Helper()
	if err := e.wiring.Worker.Run(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) ready() api.Tailoring {
	e.t.Helper()
	e.answer(nil)
	t := e.create(nil)
	e.run()
	got := e.get(t.Id)
	if got.Status != api.TailoringStatus("ready") {
		e.t.Fatalf("not ready: %+v", got)
	}
	return got
}

// metricSum is the sum of a counter's points whose attributes contain the given pairs.
func (e *env) metricSum(name string, attrs ...string) int64 {
	e.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.reader.Collect(context.Background(), &rm); err != nil {
		e.t.Fatal(err)
	}
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if !strings.HasSuffix(m.Name, name) {
				continue
			}
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, p := range sum.DataPoints {
					match := true
					for i := 0; i+1 < len(attrs); i += 2 {
						if v, ok := p.Attributes.Value(attribute.Key(attrs[i])); !ok || v.AsString() != attrs[i+1] {
							match = false
						}
					}
					if match {
						total += p.Value
					}
				}
			}
		}
	}
	return total
}

func (e *env) auditActions() []string {
	var out []string
	for _, a := range e.store.Audits() {
		out = append(out, a.Action)
	}
	return out
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
