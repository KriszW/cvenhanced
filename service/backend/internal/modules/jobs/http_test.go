package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// ownerHeader picks the owner a test request acts for; "anonymous" makes it carry no identity.
const ownerHeader = "X-Test-Owner"

var (
	owner      = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41")
	otherOwner = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99")
)

// asOwner stands in for the identity module: every request is the owner's unless the test says
// otherwise.
func asOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := owner.String()
		switch v := r.Header.Get(ownerHeader); v {
		case "anonymous":
			next.ServeHTTP(w, r)
			return
		case "":
		default:
			id = v
		}
		identity := &auth.TokenIdentity{Id: id, UserName: "owner", Roles: []string{permissions.RoleOwner}}
		next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: identity})))
	})
}

type env struct {
	t      *testing.T
	store  *storetest.Memory
	fake   *aitest.Fake
	h      http.Handler
	reader *sdkmetric.ManualReader
	wiring jobs.Wiring
	now    time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith builds the module on the in-memory store; client nil = the scripted fake.
func newEnvWith(t *testing.T, client ai.Client) *env {
	t.Helper()
	telemetry.SetMetricPrefix("cvenhanced")
	e := &env{t: t, store: storetest.New(), fake: aitest.NewFake(), reader: sdkmetric.NewManualReader(), now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}
	if client == nil {
		client = e.fake
	}
	e.wiring = jobs.New(jobs.Params{
		Store: e.store,
		AI:    client,
		Clock: func() time.Time {
			e.now = e.now.Add(time.Second)
			return e.now
		},
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Meter: sdkmetric.NewMeterProvider(sdkmetric.WithReader(e.reader)).Meter("test"),
	})
	hooks := access.Hooks{BeforeAuthentication: func(next http.Handler) http.Handler { return next }, AfterAuthentication: asOwner}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{e.wiring.Routes}})
	return e
}

func (e *env) do(method, path string, body any, headers ...string) (int, string) {
	e.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Body: body, Headers: h})
	return rec.Code, rec.Body.String()
}

func expectError(t *testing.T, status int, body string, want apierrors.Entry) apierrors.Body {
	t.Helper()
	var b apierrors.Body
	if err := json.Unmarshal([]byte(body), &b); err != nil || status != want.HTTP || b.StatusName != want.Name || b.StatusCode != want.Code || b.TraceID == "" {
		t.Fatalf("got %d %s, want %d %s", status, body, want.HTTP, want.Name)
	}
	return b
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// capture is the fixture as a map, to change a field for one test.
func capture(t *testing.T, name string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(fixture(t, name), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (e *env) save(body any) (int, api.ListingSaved) {
	e.t.Helper()
	status, raw := e.do("POST", "/api/v1/jobs/listings", body)
	if status != 200 && status != 201 {
		e.t.Fatalf("save: %d %s", status, raw)
	}
	var saved api.ListingSaved
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		e.t.Fatal(err)
	}
	return status, saved
}

func (e *env) get(id uuid.UUID) api.Listing {
	e.t.Helper()
	status, raw := e.do("GET", "/api/v1/jobs/listings/"+id.String(), nil)
	if status != 200 {
		e.t.Fatalf("get: %d %s", status, raw)
	}
	var l api.Listing
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		e.t.Fatal(err)
	}
	return l
}

func (e *env) actions() string {
	var actions []string
	for _, a := range e.store.Audits() {
		actions = append(actions, a.Action)
		if a.ActorID != owner.String() {
			e.t.Errorf("%s audited with actor %q", a.Action, a.ActorID)
		}
	}
	return strings.Join(actions, " ")
}

// counter sums a counter's points whose attributes include every given key=value.
func (e *env) counter(name string, attrs ...string) int64 {
	e.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := e.reader.Collect(context.Background(), &rm); err != nil {
		e.t.Fatal(err)
	}
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
		points:
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				for i := 0; i+1 < len(attrs); i += 2 {
					if v, ok := dp.Attributes.Value(attribute.Key(attrs[i])); !ok || v.AsString() != attrs[i+1] {
						continue points
					}
				}
				total += dp.Value
			}
		}
	}
	return total
}

// The extension sends exactly its ListingCapture (testdata/capture.json follows the type in
// extension/src/shared/listing.ts, as parseListingCapture leaves it); it is saved field by field.
func TestTheExtensionsCaptureIsSavedAsItIs(t *testing.T) {
	e := newEnv(t)
	status, saved := e.save(fixture(t, "capture.json"))
	if status != http.StatusCreated || !saved.Created {
		t.Fatalf("got %d %+v", status, saved)
	}
	l := saved.Listing
	want := capture(t, "capture.json")
	if *l.Url != want["url"] || *l.CanonicalUrl != want["canonical_url"] || l.Source != "greenhouse" || l.Detection != "json_ld" ||
		l.Title != want["title"] || l.Company != want["company"] || l.Location != want["location"] ||
		l.EmploymentType != "full_time" || l.WorkplaceType == nil || *l.WorkplaceType != "hybrid" ||
		l.SalaryText != want["salary_text"] || l.DescriptionText != want["description_text"] ||
		*l.Language != "en" || *l.ApplyUrl != want["apply_url"] || l.Confidence != 0.95 {
		t.Errorf("listing %+v", l)
	}
	if !l.PostedAt.Equal(time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)) || !l.CapturedAt.Equal(time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("dates %v %v", l.PostedAt, l.CapturedAt)
	}
	if strings.Join(l.Requirements, "|") != "5+ years of Go in production|Solid PostgreSQL knowledge" ||
		strings.Join(l.Benefits, "|") != "Flexible hours|A yearly learning budget" || len(l.Responsibilities) != 2 || len(l.NiceToHave) != 1 {
		t.Errorf("sections %+v", l)
	}
	// Labels stay as the page's JSON-LD named them (the extension translates them).
	if len(l.ExtraInfo) != 2 || l.ExtraInfo[0].Label != "validThrough" || l.ExtraInfo[1].Value != "ACME-4821" {
		t.Errorf("extra info %+v", l.ExtraInfo)
	}
	if l.Status != api.ListingStatusSaved || l.AppliedAt != nil || l.Notes != "" || l.Deadline != nil {
		t.Errorf("tracker %+v", l)
	}
	if len(l.StatusHistory) != 1 || l.StatusHistory[0].FromStatus != nil || l.StatusHistory[0].ToStatus != api.ListingStatusSaved {
		t.Errorf("history %+v", l.StatusHistory)
	}

	// A capture with only the required fields, from a generic page.
	status, minimal := e.save(fixture(t, "capture-heuristic.json"))
	if status != http.StatusCreated || minimal.Listing.Company != "" || minimal.Listing.CanonicalUrl != nil ||
		minimal.Listing.WorkplaceType != nil || minimal.Listing.PostedAt != nil || minimal.Listing.Title != "Backend fejlesztő" {
		t.Errorf("minimal %d %+v", status, minimal.Listing)
	}
	if got := e.actions(); got != "jobs.listing.create jobs.listing.create" {
		t.Errorf("audit %s", got)
	}
	if n := e.counter("cvenhanced_jobs_listings_captured", "source", "greenhouse", "created", "true"); n != 1 {
		t.Errorf("captured metric %d", n)
	}
}

// The same page again (its tracking parameters differ) merges into the saved listing: richer
// fields win, nothing is blanked, edited fields stay; nothing new means no write at all.
func TestARecaptureMergesIntoTheSavedListing(t *testing.T) {
	e := newEnv(t)
	_, first := e.save(fixture(t, "capture.json"))
	id := first.Listing.Id

	// The owner edits the title; a later capture must not undo it.
	if status, body := e.do("PATCH", "/api/v1/jobs/listings/"+id.String(), map[string]any{"title": "Go Developer (my title)"}); status != 204 {
		t.Fatalf("patch: %d %s", status, body)
	}
	again := capture(t, "capture.json")
	again["url"] = "https://BOARDS.example.com/acme-example/jobs/4821/?utm_campaign=x#apply"
	delete(again, "canonical_url")
	delete(again, "company")
	delete(again, "salary_text")
	again["title"] = "Senior Go Developer — Budapest office, hybrid"
	again["requirements"] = []string{"5+ years of Go in production", "Solid PostgreSQL knowledge", "Experience with message queues"}
	again["extra_info"] = []map[string]string{{"label": "VALIDTHROUGH", "value": "other"}, {"label": "Team", "value": "Platform"}}
	again["confidence"] = 0.99
	again["source"] = "generic"
	status, merged := e.save(again)
	l := merged.Listing
	if status != http.StatusOK || merged.Created || l.Id != id {
		t.Fatalf("got %d %+v", status, merged)
	}
	if l.Title != "Go Developer (my title)" || l.Company != "Acme Example Kft." || l.SalaryText == "" || l.CanonicalUrl == nil {
		t.Errorf("blanked or overwritten: %+v", l)
	}
	if len(l.Requirements) != 3 || len(l.ExtraInfo) != 3 || l.ExtraInfo[2].Label != "Team" || l.Confidence != 0.99 || l.Source != "greenhouse" {
		t.Errorf("not merged: %+v", l)
	}
	if len(l.StatusHistory) != 1 {
		t.Errorf("history %+v", l.StatusHistory)
	}

	// Nothing richer: answered as it is, nothing written.
	before := len(e.store.Audits())
	status, same := e.save(fixture(t, "capture.json"))
	if status != http.StatusOK || same.Created || len(e.store.Audits()) != before || len(e.store.Listings()) != 1 {
		t.Errorf("unchanged capture: %d %+v, %d audits", status, same, len(e.store.Audits()))
	}
	if got := e.actions(); got != "jobs.listing.create jobs.listing.update jobs.listing.merge" {
		t.Errorf("audit %s", got)
	}
	merge := e.store.Audits()[2]
	data, _ := json.Marshal(merge.After)
	if !strings.Contains(string(data), `"changed_fields":["requirements","extra_info","confidence"]`) || strings.Contains(string(data), "message queues") {
		t.Errorf("merge audit %s", data)
	}
	if n := e.counter("cvenhanced_jobs_listings_captured", "created", "false"); n != 2 {
		t.Errorf("merged captures metric %d", n)
	}
}

func TestEveryJobsRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t)
	id := uuid.Must(uuid.NewV7()).String()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/jobs/listings", nil},
		{"POST", "/api/v1/jobs/listings", fixture(t, "capture.json")},
		{"POST", "/api/v1/jobs/listings/manual", map[string]string{"title": "x", "company": "y", "description_text": "z"}},
		{"GET", "/api/v1/jobs/listings/lookup?url=https%3A%2F%2Fexample.com%2Fjob", nil},
		{"GET", "/api/v1/jobs/listings/" + id, nil},
		{"PATCH", "/api/v1/jobs/listings/" + id, map[string]string{"notes": "x"}},
		{"POST", "/api/v1/jobs/listings/" + id + "/status", map[string]string{"status": "applied"}},
		{"POST", "/api/v1/jobs/listings/" + id + "/refine", nil},
		{"POST", "/api/v1/jobs/extract", map[string]string{"page_text": "x"}},
		{"GET", "/api/v1/jobs/reminder-settings", nil},
		{"PUT", "/api/v1/jobs/reminder-settings", map[string]any{"enabled": true, "deadline_days_before": []int{1}, "follow_up_after_days": nil, "time_zone": "UTC"}},
	} {
		status, body := e.do(r.method, r.path, r.body, ownerHeader, "anonymous")
		expectError(t, status, body, apierrors.LoginRequired)
	}
	if len(e.store.Listings()) != 0 || len(e.fake.Calls()) != 0 {
		t.Error("an anonymous request did something")
	}
}

func TestACaptureIsCheckedAsTheExtensionChecksIt(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name  string
		edit  func(m map[string]any)
		field string
	}{
		{"an unknown key", func(m map[string]any) { m["salary_min"] = 1 }, ""},
		{"null for an optional field", func(m map[string]any) { m["title"] = nil }, "/title"},
		{"no url", func(m map[string]any) { delete(m, "url") }, ""},
		{"a javascript address", func(m map[string]any) { m["url"] = "javascript:alert(1)" }, "/url"},
		{"an address with credentials", func(m map[string]any) { m["apply_url"] = "https://user:secret@example.com/apply" }, "/apply_url"},
		{"an ftp canonical address", func(m map[string]any) { m["canonical_url"] = "ftp://example.com/job" }, "/canonical_url"},
		{"the manual source", func(m map[string]any) { m["source"] = "manual" }, "/source"},
		{"an unknown detection", func(m map[string]any) { m["detection"] = "ai" }, "/detection"},
		{"an unknown workplace", func(m map[string]any) { m["workplace_type"] = "office" }, "/workplace_type"},
		{"confidence over 1", func(m map[string]any) { m["confidence"] = 1.5 }, "/confidence"},
		{"a language that is no tag", func(m map[string]any) { m["language"] = "english!" }, "/language"},
		{"a date that does not parse", func(m map[string]any) { m["captured_at"] = "yesterday" }, "/captured_at"},
		{"a posting date that does not parse", func(m map[string]any) { m["posted_at"] = "last week" }, "/posted_at"},
		{"101 requirements", func(m map[string]any) { m["requirements"] = make([]string, 101) }, "/requirements"},
		{"51 extra facts", func(m map[string]any) {
			m["extra_info"] = make([]map[string]string, 51)
			for i := range 51 {
				m["extra_info"].([]map[string]string)[i] = map[string]string{"label": "l", "value": "v"}
			}
		}, "/extra_info"},
		{"an item over 2000 characters", func(m map[string]any) { m["benefits"] = []string{strings.Repeat("x", 2001)} }, "/benefits/0"},
		{"no requirements list", func(m map[string]any) { delete(m, "requirements") }, ""},
		{"an extra fact with another key", func(m map[string]any) {
			m["extra_info"] = []map[string]string{{"label": "a", "value": "b", "note": "c"}}
		}, "/extra_info/0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := capture(t, "capture.json")
			tt.edit(m)
			status, body := e.do("POST", "/api/v1/jobs/listings", m)
			b := expectError(t, status, body, apierrors.ValidationFailed)
			if tt.field != "" && !strings.Contains(body, `"field":"`+tt.field) {
				t.Errorf("field %s not named: %s", tt.field, body)
			}
			if strings.Contains(fmt.Sprint(b.Details), "secret") {
				t.Errorf("the answer repeats a value: %s", body)
			}
		})
	}

	// Whitespace is cleaned as the extension cleans it; empty items and facts are dropped.
	m := capture(t, "capture.json")
	m["title"] = "  Senior\n\tGo   Developer "
	m["requirements"] = []string{" Go ", "", "   "}
	m["extra_info"] = []map[string]string{{"label": " ", "value": "x"}, {"label": "Team", "value": " Platform\n"}}
	m["description_text"] = "Line one   with  spaces\r\n\r\n\r\n\r\nLine two  \n"
	_, saved := e.save(m)
	l := saved.Listing
	if l.Title != "Senior Go Developer" || strings.Join(l.Requirements, "|") != "Go" || len(l.ExtraInfo) != 1 ||
		l.ExtraInfo[0].Value != "Platform" || l.DescriptionText != "Line one with spaces\n\nLine two" {
		t.Errorf("cleaned %q %q %+v %q", l.Title, l.Requirements, l.ExtraInfo, l.DescriptionText)
	}

	// The description holds at most 60 000 characters (UTF-16 units, as the extension counts).
	m = capture(t, "capture.json")
	m["url"] = "https://example.com/long"
	delete(m, "canonical_url")
	m["description_text"] = strings.Repeat("é", 60_000)
	if status, body := e.do("POST", "/api/v1/jobs/listings", m); status != 201 {
		t.Errorf("60 000 characters: %d %s", status, body)
	}
	m["description_text"] = strings.Repeat("a", 60_001)
	status, body := e.do("POST", "/api/v1/jobs/listings", m)
	b := expectError(t, status, body, apierrors.ListingTextTooLong)
	if b.Details["field"] != "/description_text" || b.Details["max_chars"] != float64(60_000) {
		t.Errorf("details %v", b.Details)
	}
}

func TestManualListings(t *testing.T) {
	e := newEnv(t)
	body := map[string]any{
		"title": " Platform Engineer ", "company": "Sample Cloud Ltd.", "url": "https://careers.example.org/platform?utm_source=x",
		"description_text": "Platform Engineer\nYou will run our clusters.", "requirements": []string{"Kubernetes"},
		"workplace_type": "remote", "language": "en",
	}
	status, raw := e.do("POST", "/api/v1/jobs/listings/manual", body)
	if status != http.StatusCreated {
		t.Fatalf("got %d %s", status, raw)
	}
	var saved api.ListingSaved
	_ = json.Unmarshal([]byte(raw), &saved)
	l := saved.Listing
	if !saved.Created || l.Source != "manual" || l.Detection != "manual" || l.Confidence != 1 || l.Title != "Platform Engineer" ||
		l.Status != "saved" || len(l.StatusHistory) != 1 || strings.Join(l.Requirements, "") != "Kubernetes" || len(l.Benefits) != 0 {
		t.Errorf("manual %+v", l)
	}

	// The same address again, also as a capture's: the saved listing is named.
	status, raw = e.do("POST", "/api/v1/jobs/listings/manual", map[string]any{
		"title": "Again", "company": "Sample Cloud Ltd.", "url": "https://careers.example.org/platform/", "description_text": "x",
	})
	b := expectError(t, status, raw, apierrors.ListingAlreadySaved)
	if b.Details["listing_id"] != l.Id.String() {
		t.Errorf("details %v", b.Details)
	}
	// Without an address there is nothing to deduplicate by.
	for range 2 {
		if status, raw := e.do("POST", "/api/v1/jobs/listings/manual", map[string]any{"title": "T", "company": "C", "description_text": "D"}); status != 201 {
			t.Fatalf("no address: %d %s", status, raw)
		}
	}
	for name, body := range map[string]map[string]any{
		"blank title":       {"title": "  ", "company": "C", "description_text": "D"},
		"blank company":     {"title": "T", "company": " \n ", "description_text": "D"},
		"blank text":        {"title": "T", "company": "C", "description_text": " \n\t "},
		"no company":        {"title": "T", "description_text": "D"},
		"a relative url":    {"title": "T", "company": "C", "description_text": "D", "url": "/jobs/1"},
		"a status":          {"title": "T", "company": "C", "description_text": "D", "status": "applied"},
		"an unknown source": {"title": "T", "company": "C", "description_text": "D", "source": "linkedin"},
	} {
		t.Run(name, func(t *testing.T) {
			status, raw := e.do("POST", "/api/v1/jobs/listings/manual", body)
			expectError(t, status, raw, apierrors.ValidationFailed)
		})
	}
	if len(e.store.Listings()) != 3 {
		t.Errorf("%d listings", len(e.store.Listings()))
	}
}

func TestLookupFindsTheListingOfAPage(t *testing.T) {
	e := newEnv(t)
	_, saved := e.save(fixture(t, "capture.json"))
	for _, query := range []string{
		"url=" + urlQuery("https://boards.example.com/acme-example/jobs/4821?gh_src=a1b2c3&utm_medium=mail"),
		"url=" + urlQuery("http://boards.example.com/acme-example/jobs/4821/"),
		"url=" + urlQuery("https://example.net/elsewhere") + "&canonical_url=" + urlQuery("https://boards.example.com/acme-example/jobs/4821#top"),
	} {
		status, raw := e.do("GET", "/api/v1/jobs/listings/lookup?"+query, nil)
		var found api.ListingLookup
		_ = json.Unmarshal([]byte(raw), &found)
		if status != 200 || found.Listing == nil || found.Listing.Id != saved.Listing.Id || found.Listing.Status != "saved" {
			t.Errorf("%s: %d %s", query, status, raw)
		}
	}
	status, raw := e.do("GET", "/api/v1/jobs/listings/lookup?url="+urlQuery("https://boards.example.com/acme-example/jobs/9999"), nil)
	if status != 200 || strings.TrimSpace(raw) != "{}" {
		t.Errorf("unknown page: %d %s", status, raw)
	}
	// Another owner's listing is not found.
	status, raw = e.do("GET", "/api/v1/jobs/listings/lookup?url="+urlQuery("https://boards.example.com/acme-example/jobs/4821"), nil, ownerHeader, otherOwner.String())
	if status != 200 || strings.TrimSpace(raw) != "{}" {
		t.Errorf("other owner: %d %s", status, raw)
	}
	for _, query := range []string{"", "url=", "url=" + urlQuery("mailto:jobs@example.com"), "url=https%3A%2F%2Fexample.com&canonical_url=" + urlQuery("ftp://x")} {
		status, raw := e.do("GET", "/api/v1/jobs/listings/lookup?"+query, nil)
		expectError(t, status, raw, apierrors.ValidationFailed)
	}
}

func urlQuery(s string) string {
	return strings.NewReplacer(":", "%3A", "/", "%2F", "?", "%3F", "&", "%26", "=", "%3D", "#", "%23").Replace(s)
}

func TestTheTracker(t *testing.T) {
	e := newEnv(t)
	_, saved := e.save(fixture(t, "capture.json"))
	path := "/api/v1/jobs/listings/" + saved.Listing.Id.String() + "/status"
	applied := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

	steps := []struct {
		body any
		want apierrors.Entry
	}{
		{map[string]any{"status": "applied", "at": applied.Format(time.RFC3339)}, apierrors.Entry{}},
		{map[string]any{"status": "applied"}, apierrors.Entry{}}, // the same status: nothing changes
		{map[string]any{"status": "interviewing"}, apierrors.Entry{}},
		{map[string]any{"status": "archived"}, apierrors.Entry{}},
		{map[string]any{"status": "offer"}, apierrors.ListingArchived},
		{map[string]any{"status": "offer", "restore": false}, apierrors.ListingArchived},
		{map[string]any{"status": "offer", "restore": true}, apierrors.Entry{}},
		{map[string]any{"status": "saved"}, apierrors.Entry{}}, // any status may follow any other
		{map[string]any{"status": "rejected", "at": "2099-01-01T00:00:00Z"}, apierrors.ValidationFailed},
		{map[string]any{"status": "hired"}, apierrors.ValidationFailed},
		{map[string]any{"status": "rejected", "at": "yesterday"}, apierrors.ValidationFailed},
	}
	for i, s := range steps {
		status, body := e.do("POST", path, s.body)
		if s.want.Name == "" {
			if status != 204 {
				t.Fatalf("step %d: %d %s", i, status, body)
			}
			continue
		}
		expectError(t, status, body, s.want)
	}
	l := e.get(saved.Listing.Id)
	if l.Status != "saved" || l.AppliedAt == nil || !l.AppliedAt.Equal(applied) {
		t.Errorf("listing %s applied %v", l.Status, l.AppliedAt)
	}
	var moves []string
	for _, c := range l.StatusHistory {
		from := "-"
		if c.FromStatus != nil {
			from = string(*c.FromStatus)
		}
		moves = append(moves, from+">"+string(c.ToStatus))
	}
	if got := strings.Join(moves, " "); got != "->saved saved>applied applied>interviewing interviewing>archived archived>offer offer>saved" {
		t.Errorf("history %s", got)
	}
	if !l.StatusHistory[1].At.Equal(applied) || l.StatusHistory[1].RecordedAt.Equal(applied) {
		t.Errorf("the applied entry %+v", l.StatusHistory[1])
	}
	if n := strings.Count(e.actions(), store.ActionListingStatus); n != 5 {
		t.Errorf("%d status audits: %s", n, e.actions())
	}
	if n := e.counter("cvenhanced_jobs_status_changes", "from", "archived", "to", "offer"); n != 1 {
		t.Errorf("status change metric %d", n)
	}

	unknown := "/api/v1/jobs/listings/" + uuid.Must(uuid.NewV7()).String() + "/status"
	status, body := e.do("POST", unknown, map[string]string{"status": "applied"})
	expectError(t, status, body, apierrors.ListingNotFound)
	status, body = e.do("POST", path, map[string]string{"status": "applied"}, ownerHeader, otherOwner.String())
	expectError(t, status, body, apierrors.ListingNotFound)
}

// The status history keeps who made each move (A-09): the extension marking a sent application by
// itself, the owner's Undo in the extension, the web app (no origin: manual). The list and the
// lookup carry the origin of the move that set the current status.
func TestTheHistorySaysWhoMovedTheListing(t *testing.T) {
	e := newEnv(t)
	_, saved := e.save(fixture(t, "capture.json"))
	id := saved.Listing.Id
	path := "/api/v1/jobs/listings/" + id.String() + "/status"
	if saved.Listing.StatusHistory[0].Origin == nil || *saved.Listing.StatusHistory[0].Origin != api.ListingStatusOriginManual {
		t.Errorf("first entry %+v", saved.Listing.StatusHistory[0])
	}
	lookup := func() api.ListingSummary {
		t.Helper()
		status, raw := e.do("GET", "/api/v1/jobs/listings/lookup?url="+urlQuery(*saved.Listing.Url), nil)
		var found api.ListingLookup
		if err := json.Unmarshal([]byte(raw), &found); status != 200 || err != nil || found.Listing == nil || found.Listing.StatusOrigin == nil {
			t.Fatalf("lookup: %d %s", status, raw)
		}
		return *found.Listing
	}
	if got := *lookup().StatusOrigin; got != api.ListingStatusOriginManual {
		t.Errorf("saved: origin %s", got)
	}

	sent := time.Date(2026, 11, 28, 8, 30, 0, 0, time.UTC)
	if status, body := e.do("POST", path, map[string]any{"status": "applied", "at": sent.Format(time.RFC3339), "origin": "extension_auto"}); status != 204 {
		t.Fatalf("automatic: %d %s", status, body)
	}
	if got := lookup(); *got.StatusOrigin != api.ListingStatusOriginExtensionAuto || got.Status != api.ListingStatusApplied || !got.AppliedAt.Equal(sent) {
		t.Errorf("after the automatic mark: %+v", got)
	}
	status, raw := e.do("GET", "/api/v1/jobs/listings?status=applied", nil)
	var page api.ListingPage
	if err := json.Unmarshal([]byte(raw), &page); status != 200 || err != nil || len(page.Items) != 1 || *page.Items[0].StatusOrigin != api.ListingStatusOriginExtensionAuto {
		t.Errorf("list: %d %s", status, raw)
	}
	// The same status again changes nothing, whoever says it.
	if status, body := e.do("POST", path, map[string]any{"status": "applied", "origin": "extension_manual"}); status != 204 {
		t.Fatalf("again: %d %s", status, body)
	}
	if status, body := e.do("POST", path, map[string]any{"status": "saved", "origin": "extension_manual"}); status != 204 {
		t.Fatalf("undo: %d %s", status, body)
	}
	if got := *lookup().StatusOrigin; got != api.ListingStatusOriginExtensionManual {
		t.Errorf("after the undo: origin %s", got)
	}
	if status, body := e.do("POST", path, map[string]any{"status": "interviewing"}); status != 204 {
		t.Fatalf("web app: %d %s", status, body)
	}
	status, body := e.do("POST", path, map[string]any{"status": "offer", "origin": "a_robot"})
	if b := expectError(t, status, body, apierrors.ValidationFailed); !strings.Contains(fmt.Sprint(b.Details), "origin") {
		t.Errorf("refusal names the field: %+v", b.Details)
	}

	var origins []string
	for _, c := range e.get(id).StatusHistory {
		if c.Origin == nil {
			t.Fatalf("an entry without its origin: %+v", c)
		}
		origins = append(origins, string(c.ToStatus)+":"+string(*c.Origin))
	}
	if got := strings.Join(origins, " "); got != "saved:manual applied:extension_auto saved:extension_manual interviewing:manual" {
		t.Errorf("history %s", got)
	}
	var audited []string
	for _, a := range e.store.Audits() {
		if a.Action != store.ActionListingStatus {
			continue
		}
		after, _ := json.Marshal(a.After)
		audited = append(audited, string(after))
	}
	if len(audited) != 3 || !strings.Contains(audited[0], `"origin":"extension_auto"`) || !strings.Contains(audited[1], `"origin":"extension_manual"`) || !strings.Contains(audited[2], `"origin":"manual"`) {
		t.Errorf("audit records %v", audited)
	}
	if n := e.counter("cvenhanced_jobs_status_changes", "from", "saved", "to", "applied", "origin", "extension_auto"); n != 1 {
		t.Errorf("automatic marks counted %d", n)
	}
	if n := e.counter("cvenhanced_jobs_status_changes", "from", "applied", "to", "saved", "origin", "extension_manual"); n != 1 {
		t.Errorf("undos counted %d", n)
	}
}

func TestEditingAListing(t *testing.T) {
	e := newEnv(t)
	_, saved := e.save(fixture(t, "capture.json"))
	_, other := e.save(fixture(t, "capture-heuristic.json"))
	path := "/api/v1/jobs/listings/" + saved.Listing.Id.String()

	status, body := e.do("PATCH", path, map[string]any{
		"notes": "Ask about on-call.\n\nSalary negotiable?", "deadline": "2026-12-15", "workplace_type": "",
		"requirements": []string{"Go", "  ", "SQL"}, "apply_url": "", "language": "en-GB",
	})
	if status != 204 {
		t.Fatalf("patch: %d %s", status, body)
	}
	l := e.get(saved.Listing.Id)
	if l.Notes != "Ask about on-call.\n\nSalary negotiable?" || l.Deadline == nil || l.Deadline.String() != "2026-12-15" ||
		l.WorkplaceType != nil || strings.Join(l.Requirements, "|") != "Go|SQL" || l.ApplyUrl != nil || *l.Language != "en-GB" {
		t.Errorf("edited %+v", l)
	}
	if status, _ := e.do("PATCH", path, map[string]any{"deadline": ""}); status != 204 || e.get(saved.Listing.Id).Deadline != nil {
		t.Error("the deadline was not cleared")
	}
	audits := e.store.Audits()
	data, _ := json.Marshal(audits[2].After)
	if audits[2].Action != store.ActionListingUpdate || strings.Contains(string(data), "on-call") ||
		!strings.Contains(string(data), `"changed_fields":["workplace_type","requirements","language","apply_url","notes","deadline"]`) {
		t.Errorf("update audit %s", data)
	}

	// Nothing changes: no audit record.
	before := len(e.store.Audits())
	if status, _ := e.do("PATCH", path, map[string]any{"notes": "Ask about on-call.\n\nSalary negotiable?"}); status != 204 || len(e.store.Audits()) != before {
		t.Error("an edit without a change was written")
	}

	// Another listing's address: refused, naming it.
	status, body = e.do("PATCH", path, map[string]any{"url": "https://careers.example.org/positions/backend-fejleszto?utm_source=x"})
	b := expectError(t, status, body, apierrors.ListingAlreadySaved)
	if b.Details["listing_id"] != other.Listing.Id.String() {
		t.Errorf("details %v", b.Details)
	}
	for name, edit := range map[string]map[string]any{
		"nothing":          {},
		"a blank title":    {"title": " "},
		"a wrong deadline": {"deadline": "15.12.2026"},
		"no such date":     {"deadline": "2026-02-30"},
		"a status":         {"status": "applied"},
		"clearing the url": {"url": ""},
		"a bad apply url":  {"apply_url": "apply here"},
		"notes too long":   {"notes": strings.Repeat("n", 20_001)},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := e.do("PATCH", path, edit)
			expectError(t, status, body, apierrors.ValidationFailed)
		})
	}
	status, body = e.do("PATCH", path, map[string]any{"description_text": strings.Repeat("d", 60_001)})
	expectError(t, status, body, apierrors.ListingTextTooLong)
	status, body = e.do("PATCH", "/api/v1/jobs/listings/"+uuid.Must(uuid.NewV7()).String(), map[string]any{"notes": "x"})
	expectError(t, status, body, apierrors.ListingNotFound)
	status, body = e.do("GET", path, nil, ownerHeader, otherOwner.String())
	expectError(t, status, body, apierrors.ListingNotFound)
	status, body = e.do("GET", "/api/v1/jobs/listings/not-a-uuid", nil)
	expectError(t, status, body, apierrors.ValidationFailed)
}

func TestListingPagesFiltersAndSearch(t *testing.T) {
	e := newEnv(t)
	titles := []string{"Backend fejlesztő", "Go Developer", "Árvíztűrő Engineer", "Frontend Developer", "Data Analyst"}
	ids := map[string]uuid.UUID{}
	for i, title := range titles {
		status, raw := e.do("POST", "/api/v1/jobs/listings/manual", map[string]any{
			"title": title, "company": fmt.Sprintf("Example %d Kft.", i), "description_text": "Text", "url": fmt.Sprintf("https://example.com/jobs/%d", i),
		})
		if status != 201 {
			t.Fatalf("%d %s", status, raw)
		}
		var saved api.ListingSaved
		_ = json.Unmarshal([]byte(raw), &saved)
		ids[title] = saved.Listing.Id
	}
	e.do("POST", "/api/v1/jobs/listings/"+ids["Go Developer"].String()+"/status", map[string]string{"status": "applied"})
	e.do("POST", "/api/v1/jobs/listings/"+ids["Data Analyst"].String()+"/status", map[string]string{"status": "archived"})

	list := func(query string) []string {
		t.Helper()
		var names []string
		path := "/api/v1/jobs/listings?" + query
		for pages := 0; ; pages++ {
			status, raw := e.do("GET", path, nil)
			if status != 200 || pages > 5 {
				t.Fatalf("%s: %d %s", path, status, raw)
			}
			var page api.ListingPage
			_ = json.Unmarshal([]byte(raw), &page)
			for _, item := range page.Items {
				names = append(names, item.Title)
			}
			if page.NextCursor == nil {
				return names
			}
			path = "/api/v1/jobs/listings?" + query + "&before=" + *page.NextCursor
		}
	}
	tests := []struct{ query, want string }{
		{"limit=2", "Data Analyst|Frontend Developer|Árvíztűrő Engineer|Go Developer|Backend fejlesztő"},
		{"status=saved&status=applied", "Frontend Developer|Árvíztűrő Engineer|Go Developer|Backend fejlesztő"},
		{"status=archived", "Data Analyst"},
		{"q=fejleszto", "Backend fejlesztő"},
		{"q=ARVIZTURO", "Árvíztűrő Engineer"},
		{"q=developer&limit=1", "Frontend Developer|Go Developer"},
		{"q=developer%20example%201", "Go Developer"},
		{"q=developer&status=applied", "Go Developer"},
		{"q=nobody", ""},
		{"q=100%25", ""},
	}
	for _, tt := range tests {
		if got := strings.Join(list(tt.query), "|"); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.query, got, tt.want)
		}
	}
	for _, query := range []string{"status=hired", "before=not-a-cursor", "limit=0", "q="} {
		status, body := e.do("GET", "/api/v1/jobs/listings?"+query, nil)
		expectError(t, status, body, apierrors.ValidationFailed)
	}
	status, raw := e.do("GET", "/api/v1/jobs/listings", nil, ownerHeader, otherOwner.String())
	if status != 200 || strings.TrimSpace(raw) != `{"items":[],"next_cursor":null}` {
		t.Errorf("other owner: %d %s", status, raw)
	}
}

// fakeAnswer is an AI answer with one invented requirement and one invented fact.
func fakeAnswer() map[string]any {
	return map[string]any{
		"is_job_listing": true, "confidence": 0.9,
		"title": "Senior Go Developer", "company": "Acme Example Kft.", "location": "Budapest", "employment_type": "FULL_TIME",
		"workplace_type": "hybrid", "salary_text": "EUR 9000",
		"requirements":     []string{"5+ years of Go in production.", "solid postgresql KNOWLEDGE", "A PhD in physics"},
		"nice_to_have":     []string{"Kubernetes experience"},
		"responsibilities": []string{"Design and build backend services in Go", "Review code and mentor two developers"},
		"benefits":         []string{"Flexible hours"},
		"extra_info":       []map[string]string{{"label": "Team", "value": "fictional bakeries"}, {"label": "Bonus", "value": "a free car"}},
		"language":         "en",
	}
}

func TestExtractionKeepsOnlyWhatThePageSays(t *testing.T) {
	e := newEnv(t)
	e.fake.Script("jobs.extract", aitest.JSON(fakeAnswer()))
	page := capture(t, "capture.json")["description_text"].(string)
	status, raw := e.do("POST", "/api/v1/jobs/extract", map[string]any{
		"url": "https://example.com/job/1", "page_title": "Senior Go Developer | Acme Example Kft.", "page_text": page, "html_lang": "en",
	})
	if status != 200 {
		t.Fatalf("got %d %s", status, raw)
	}
	var got api.ListingExtraction
	_ = json.Unmarshal([]byte(raw), &got)
	l := got.Listing
	if strings.Join(l.Requirements, "|") != "5+ years of Go in production.|solid postgresql KNOWLEDGE" || len(l.Responsibilities) != 2 || len(l.ExtraInfo) != 1 {
		t.Errorf("sections %+v", l)
	}
	if got.Dropped.Requirements != 1 || got.Dropped.ExtraInfo != 1 || got.Dropped.Total != 2 || strings.Join(got.Dropped.Fields, ",") != "salary_text" {
		t.Errorf("dropped %+v", got.Dropped)
	}
	if *l.Title != "Senior Go Developer" || *l.Company != "Acme Example Kft." || l.SalaryText != nil || *l.EmploymentType != "full_time" ||
		*l.Url != "https://example.com/job/1" || l.Source != "generic" || l.Detection != "heuristic" || l.Confidence != 0.9 || l.DescriptionText != page {
		t.Errorf("listing %+v", l)
	}
	if len(e.store.Listings()) != 0 || len(e.store.Audits()) != 0 {
		t.Error("extract stored something")
	}
	// It is a complete ListingCapture: createListing takes it as it is.
	var whole map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &whole); err != nil {
		t.Fatal(err)
	}
	status, saved := e.save([]byte(whole["listing"]))
	if status != 201 || len(saved.Listing.Requirements) != 2 {
		t.Errorf("save the extraction: %d %+v", status, saved)
	}
	calls := e.fake.CallsFor("jobs.extract")
	if len(calls) != 1 || !strings.Contains(calls[0].Messages[len(calls[0].Messages)-1].Text, "5+ years of Go in production") {
		t.Errorf("calls %+v", calls)
	}
	if n := e.counter("cvenhanced_jobs_extractions", "outcome", "dropped"); n != 1 {
		t.Errorf("extractions metric %d", n)
	}
}

func TestExtractionWithTheExtensionsPartialCapture(t *testing.T) {
	e := newEnv(t)
	answer := fakeAnswer()
	answer["title"] = "Go Developer"
	answer["requirements"] = []string{}
	answer["language"] = nil
	e.fake.Script("jobs.extract", aitest.JSON(answer))
	partial := capture(t, "capture.json")
	status, raw := e.do("POST", "/api/v1/jobs/extract", map[string]any{
		"url": partial["url"], "page_text": partial["description_text"], "partial": partial,
	})
	if status != 200 {
		t.Fatalf("got %d %s", status, raw)
	}
	var got api.ListingExtraction
	_ = json.Unmarshal([]byte(raw), &got)
	l := got.Listing
	// JSON-LD is trusted for one-line fields; a section the AI found nothing for stays detected.
	if *l.Title != "Senior Go Developer" || len(l.Requirements) != 2 || *l.Language != "en" || l.Source != "greenhouse" ||
		l.Detection != "json_ld" || l.CapturedAt != "2026-11-28T10:00:00Z" || *l.CanonicalUrl != partial["canonical_url"] ||
		*l.PostedAt != "2026-11-20T08:00:00Z" || len(l.ExtraInfo) != 3 {
		t.Errorf("listing %+v", l)
	}
	// The partial capture is checked as createListing checks it.
	partial["source"] = "manual"
	status, raw = e.do("POST", "/api/v1/jobs/extract", map[string]any{"page_text": "x", "partial": partial})
	if b := expectError(t, status, raw, apierrors.ValidationFailed); !strings.Contains(raw, `"field":"/partial/source"`) {
		t.Errorf("details %v", b.Details)
	}
}

func TestExtractionFailures(t *testing.T) {
	notConfigured := newEnvWith(t, ai.NotConfigured(ai.Options{}))
	status, raw := notConfigured.do("POST", "/api/v1/jobs/extract", map[string]string{"page_text": "A job"})
	expectError(t, status, raw, apierrors.AINotConfigured)
	if n := notConfigured.counter("cvenhanced_jobs_extractions", "outcome", "not_configured"); n != 1 {
		t.Errorf("not configured metric %d", n)
	}

	e := newEnv(t)
	e.fake.Script("jobs.extract", aitest.RateLimited(0))
	status, raw = e.do("POST", "/api/v1/jobs/extract", map[string]string{"page_text": "A job"})
	expectError(t, status, raw, apierrors.AIRateLimited)
	status, raw = e.do("POST", "/api/v1/jobs/extract", map[string]string{"page_text": strings.Repeat("p", 60_001)})
	if b := expectError(t, status, raw, apierrors.ListingTextTooLong); b.Details["field"] != "/page_text" {
		t.Errorf("details %v", b.Details)
	}
	for name, body := range map[string]map[string]string{
		"blank text":   {"page_text": " \n "},
		"no text":      {"url": "https://example.com"},
		"a bad url":    {"page_text": "x", "url": "example.com/job"},
		"unknown keys": {"page_text": "x", "html": "<p>"},
	} {
		t.Run(name, func(t *testing.T) {
			status, raw := e.do("POST", "/api/v1/jobs/extract", body)
			expectError(t, status, raw, apierrors.ValidationFailed)
		})
	}
	if n := e.counter("cvenhanced_jobs_extractions", "outcome", "failed"); n != 1 {
		t.Errorf("failed metric %d", n)
	}
}

func TestRefiningASavedListing(t *testing.T) {
	e := newEnv(t)
	heuristic := capture(t, "capture.json")
	for _, key := range []string{"requirements", "nice_to_have", "responsibilities", "benefits"} {
		heuristic[key] = []string{}
	}
	delete(heuristic, "location")
	heuristic["extra_info"] = []map[string]string{}
	_, saved := e.save(heuristic)
	e.fake.Script("jobs.extract", aitest.JSON(fakeAnswer()))

	path := "/api/v1/jobs/listings/" + saved.Listing.Id.String() + "/refine"
	status, raw := e.do("POST", path, nil)
	if status != 200 {
		t.Fatalf("got %d %s", status, raw)
	}
	var refined api.ListingRefined
	_ = json.Unmarshal([]byte(raw), &refined)
	if strings.Join(refined.ChangedFields, ",") != "location,requirements,nice_to_have,responsibilities,benefits,extra_info" || refined.Dropped.Total != 2 {
		t.Errorf("refined %+v", refined)
	}
	l := e.get(saved.Listing.Id)
	if l.Location != "Budapest" || len(l.Requirements) != 2 || l.Title != "Senior Go Developer" || l.SalaryText == "EUR 9000" {
		t.Errorf("listing %+v", l)
	}
	if got := e.actions(); got != "jobs.listing.create jobs.listing.refine" {
		t.Errorf("audit %s", got)
	}

	// Without a description there is nothing to read.
	_, raw = e.do("POST", "/api/v1/jobs/listings/manual", map[string]string{"title": "T", "company": "C", "description_text": "D"})
	var manual api.ListingSaved
	_ = json.Unmarshal([]byte(raw), &manual)
	if status, raw := e.do("PATCH", "/api/v1/jobs/listings/"+manual.Listing.Id.String(), map[string]string{"description_text": ""}); status != 204 {
		t.Fatalf("clear the text: %d %s", status, raw)
	}
	status, raw = e.do("POST", "/api/v1/jobs/listings/"+manual.Listing.Id.String()+"/refine", nil)
	expectError(t, status, raw, apierrors.ListingTextMissing)
	status, raw = e.do("POST", "/api/v1/jobs/listings/"+uuid.Must(uuid.NewV7()).String()+"/refine", nil)
	expectError(t, status, raw, apierrors.ListingNotFound)

	notConfigured := newEnvWith(t, ai.NotConfigured(ai.Options{}))
	_, saved = notConfigured.save(fixture(t, "capture.json"))
	status, raw = notConfigured.do("POST", "/api/v1/jobs/listings/"+saved.Listing.Id.String()+"/refine", nil)
	expectError(t, status, raw, apierrors.AINotConfigured)
}

// The read contract for tailoring: the owner's listing, never another owner's.
func TestTheReadContract(t *testing.T) {
	e := newEnv(t)
	_, saved := e.save(fixture(t, "capture.json"))
	got, err := e.wiring.Listings.Listing(context.Background(), owner, saved.Listing.Id)
	if err != nil || got.Title != "Senior Go Developer" || got.Language != "en" || len(got.Requirements) != 2 ||
		got.ExtraInfo[0].Label != "validThrough" || got.Status != "saved" || got.DescriptionText == "" {
		t.Fatalf("got %+v %v", got, err)
	}
	var apiErr *apierrors.Error
	if _, err := e.wiring.Listings.Listing(context.Background(), otherOwner, saved.Listing.Id); !errors.As(err, &apiErr) || apiErr.Entry.Name != "LISTING_NOT_FOUND" {
		t.Errorf("other owner: %v", err)
	}
}
