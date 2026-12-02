package autofill_test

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
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/money"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// anonymous marks a test request without an identity.
const anonymous = "X-Test-Anonymous"

// fakeCandidate answers contracts.Candidate from a document and a profile.
type fakeCandidate struct {
	mu      sync.Mutex
	cv      *cvdoc.Document
	profile contracts.ApplicationProfile
	saved   bool
}

func (f *fakeCandidate) CurrentCV(context.Context, uuid.UUID) (contracts.MainCV, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cv == nil {
		return contracts.MainCV{}, contracts.ErrNoMainCV
	}
	return contracts.MainCV{Document: *f.cv, Revision: 3, UpdatedAt: time.Now()}, nil
}

func (f *fakeCandidate) CVPhoto(context.Context, uuid.UUID, uuid.UUID) (cvdoc.Photo, error) {
	return cvdoc.Photo{}, contracts.ErrPhotoNotFound
}

func (f *fakeCandidate) Profile(context.Context, uuid.UUID) (contracts.ProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return contracts.ProfileView{Profile: f.profile, IsDefault: !f.saved}, nil
}

// fakeJobs answers contracts.Jobs for one owner.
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

// fakeTailoring answers contracts.Tailoring with one ready tailoring per listing.
type fakeTailoring struct {
	mu            sync.Mutex
	owner         uuid.UUID
	ready         map[uuid.UUID]contracts.TailoredCV // by listing
	exports       int
	letterExports int
}

func (f *fakeTailoring) CurrentTailoring(_ context.Context, ownerID, listingID uuid.UUID) (contracts.TailoredCV, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.ready[listingID]
	if !ok || ownerID != f.owner {
		return contracts.TailoredCV{}, contracts.ErrNoTailoring
	}
	return t, nil
}

func (f *fakeTailoring) ExportPDF(_ context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.ready {
		if t.ID == tailoringID && ownerID == f.owner {
			f.exports++
			return cvdoc.File{Data: []byte("%PDF-1.7 tailored"), ContentType: cvdoc.ContentTypePDF,
				Filename: "Jordan Sample - Example Systems Kft - Senior Go Developer.pdf"}, nil
		}
	}
	return cvdoc.File{}, contracts.ErrNoTailoring
}

func (f *fakeTailoring) ExportCoverLetterPDF(_ context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.ready {
		if t.ID == tailoringID && ownerID == f.owner {
			if t.CoverLetter == nil {
				return cvdoc.File{}, contracts.ErrNoCoverLetter
			}
			f.letterExports++
			return cvdoc.File{Data: []byte("%PDF-1.7 letter"), ContentType: cvdoc.ContentTypePDF, Filename: t.CoverLetter.Filename}, nil
		}
	}
	return cvdoc.File{}, contracts.ErrNoTailoring
}

func profile() contracts.ApplicationProfile {
	days := 30
	return contracts.ApplicationProfile{
		Contact: contracts.ProfileContact{GivenName: "Jordan", FamilyName: "Sample", Email: "jordan.sample@example.com",
			Phone: "+36 1 555 0123", Address: contracts.PostalAddress{Street: "1 Example Street", PostalCode: "1011",
				City: "Budapest", CountryCode: "HU"}},
		Links: contracts.ProfileLinks{LinkedIn: "https://www.linkedin.com/in/jordan-sample", GitHub: "https://github.com/jordan-sample",
			Other: []contracts.ProfileLink{}},
		WorkAuthorisation: contracts.WorkAuthorisation{AuthorisedRegions: []string{"EU"}},
		Salary:            &contracts.SalaryExpectation{Amount: money.Money{AmountMinor: 6500000, Currency: "EUR"}, Period: contracts.SalaryYear},
		NoticePeriodDays:  &days, EarliestStart: "2027-02-01",
		Relocation:       contracts.Relocation{Willing: false, Regions: []string{}},
		RemotePreference: contracts.RemoteHybrid,
		DrivingLicence:   contracts.DrivingLicence{Has: true, Categories: []string{"B"}},
		References:       []contracts.ProfileReference{},
	}
}

type env struct {
	t         *testing.T
	owner     uuid.UUID
	store     *storetest.Memory
	fake      *aitest.Fake
	candidate *fakeCandidate
	jobs      *fakeJobs
	tailoring *fakeTailoring
	listing   contracts.JobListing
	h         http.Handler
	reader    *sdkmetric.ManualReader
	mu        sync.Mutex
	now       time.Time
	pdfCalls  int
}

// newEnv builds the module on the in-memory store, with the sample CV saved, a saved profile, one
// listing and the fake AI provider (client nil) or the given client.
func newEnv(t *testing.T, client ai.Client) *env {
	t.Helper()
	telemetry.SetMetricPrefix("cvenhanced")
	sample := cvdoc.Sample()
	e := &env{t: t, owner: uuid.Must(uuid.NewV7()), store: storetest.New(), reader: sdkmetric.NewManualReader(),
		now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), candidate: &fakeCandidate{cv: &sample, profile: profile(), saved: true}}
	e.listing = contracts.JobListing{
		ID: uuid.Must(uuid.NewV7()), Title: "Senior Go Developer", Company: "Example Systems Kft.", Location: "Budapest, Hungary",
		Language: "en", Requirements: []string{"5+ years of Go in production", "PostgreSQL", "Rust"}, NiceToHave: []string{"GraphQL"},
		Responsibilities: []string{"Build payment services"}, Benefits: []string{}, ExtraInfo: []contracts.JobListingFact{},
		DescriptionText: "Example Systems Kft. builds payment services in Go.",
	}
	e.jobs = &fakeJobs{owner: e.owner, listings: map[uuid.UUID]contracts.JobListing{e.listing.ID: e.listing}}
	e.tailoring = &fakeTailoring{owner: e.owner, ready: map[uuid.UUID]contracts.TailoredCV{}}
	if client == nil {
		e.fake = aitest.NewFake()
		client = e.fake
	}
	gotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		e.mu.Lock()
		e.pdfCalls++
		e.mu.Unlock()
		_, _ = w.Write([]byte("%PDF-1.7 main"))
	}))
	t.Cleanup(gotenberg.Close)
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader)).Meter("test")
	renderer, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: gotenberg.URL, Timeout: time.Second}, Meter: meter})
	if err != nil {
		t.Fatal(err)
	}
	w := autofill.New(autofill.Params{
		Store: e.store, AI: client, Candidate: e.candidate, Jobs: e.jobs, Tailoring: e.tailoring, Renderer: renderer,
		Clock: e.clock, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, Meter: meter,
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
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{w.Routes},
		BodyLimits: []middlewares.BodyLimit{autofill.BodyLimitRule}})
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

// tailor gives the listing a ready tailored CV.
func (e *env) tailor() contracts.TailoredCV {
	doc := cvdoc.Sample()
	doc.Basics.Summary = "Backend engineer who builds payment services in Go."
	t := contracts.TailoredCV{ID: uuid.Must(uuid.NewV7()), ListingID: e.listing.ID, Document: doc, Language: "en", Revision: 1}
	e.tailoring.mu.Lock()
	e.tailoring.ready[e.listing.ID] = t
	e.tailoring.mu.Unlock()
	return t
}

// writeLetter gives the listing's tailored CV a written cover letter.
func (e *env) writeLetter() contracts.TailoredCV {
	e.tailoring.mu.Lock()
	defer e.tailoring.mu.Unlock()
	t := e.tailoring.ready[e.listing.ID]
	t.CoverLetter = &contracts.TailoredCoverLetter{Language: "en", Revision: 1,
		Filename: "Jordan Sample - Example Systems Kft - Senior Go Developer - Cover letter.pdf"}
	e.tailoring.ready[e.listing.ID] = t
	return t
}

type field = map[string]any

// planReq is a createFillPlan body for the listing.
func (e *env) planReq(fields ...field) map[string]any {
	if fields == nil {
		fields = []field{}
	}
	return map[string]any{"page_url": "https://jobs.example.com/acme/apply/1", "page_title": "Apply", "listing_id": e.listing.ID,
		"language": "en", "fields": fields}
}

// plan is the answer of createFillPlan as plain JSON maps.
type plan struct {
	ID              string           `json:"id"`
	Fills           []map[string]any `json:"fills"`
	File            map[string]any   `json:"file"`
	CoverLetterFile map[string]any   `json:"cover_letter_file"`
	Summary         map[string]any   `json:"summary"`
	AIStatus        string           `json:"ai_status"`
	Language        string           `json:"language"`
}

func (p plan) fill(key string) map[string]any {
	for _, f := range p.Fills {
		if f["key"] == key {
			return f
		}
	}
	return nil
}

func (e *env) plan(body map[string]any) plan {
	e.t.Helper()
	rec := e.do("POST", "/api/v1/autofill/plans", body)
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}
	var p plan
	apptest.Decode(e.t, rec, &p)
	return p
}

// draft scripts the AI's answer.
func (e *env) draft(answers ...map[string]any) {
	e.t.Helper()
	data, err := json.Marshal(map[string]any{"answers": answers})
	if err != nil {
		e.t.Fatal(err)
	}
	e.fake.On("autofill.draft", string(data))
}

func answer(id, text string, confidence float64) map[string]any {
	return map[string]any{"id": id, "answer": text, "option_ids": []string{}, "checked": nil, "confidence": confidence}
}

func choice(id string, confidence float64, options ...string) map[string]any {
	if options == nil {
		options = []string{}
	}
	return map[string]any{"id": id, "answer": nil, "option_ids": options, "checked": nil, "confidence": confidence}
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
