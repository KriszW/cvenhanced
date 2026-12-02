package devjobsat_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/devjobsat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Recorded 2026-11-28: /jobs/go (its streamed route data, long strings cut) and two job pages
// (their JSON-LD). /jobs/backend-developer does not exist on the site (404), as here.
const (
	mavoco  = "8e46dd3e7d0789a736a0834474fe5b43" // refreshed 2026-11-27, posted 2026-11-12, hybrid
	mavoco2 = "eb07198c99c8e37fd9621dab578d55db" // refreshed 2026-11-27
	fiskaly = "3980fb24eb4eca16fa473c46515efc3b" // posted 2026-11-23, fully remote or hybrid
)

var fixtures = map[string]string{
	"/jobs/go":        "list-go.html",
	"/job/" + mavoco:  "job-" + mavoco + ".html",
	"/job/" + fiskaly: "job-" + fiskaly + ".html",
}

func TestPagesFromTheProfile(t *testing.T) {
	got := devjobsat.Pages(sources.Profile{Skills: []string{"Go", "C++", "Go"}, Roles: []string{"Full Stack Developer", "go developer"}})
	want := "/jobs/go|/jobs/c-plus-plus|/jobs/full-stack-developer|/jobs/go-developer"
	if strings.Join(got, "|") != want {
		t.Errorf("pages %q", got)
	}
}

// Jobs refreshed within the cut-off and not seen before get their job page; jobs seen before come
// with the list's fields (no title, no date) and no request; the rest of the list is left out.
func TestFetchReadsJobPagesOfRecentJobs(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := devjobsat.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC))
	req.Seen = func(id string) bool { return id == mavoco2 }

	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// robots.txt, /jobs/go, /jobs/backend-developer (404, skipped), two job pages.
	if *count != 5 || len(res.Postings) != 3 || len(res.Failures) != 0 {
		t.Fatalf("%d requests, %d postings, failures %v", *count, len(res.Postings), res.Failures)
	}
	got := map[string]sources.RawPosting{}
	for _, p := range res.Postings {
		got[p.ExternalID] = p
	}
	if s := got[mavoco2]; s.URL != srv.URL+"/job/"+mavoco2 || s.Title != "" || s.PostedAt != nil || s.Company == "" || len(s.JSONLD) != 0 {
		t.Errorf("seen job %+v, want the list's fields", s)
	}
	m := got[mavoco]
	if m.Title != "Product Owner" || m.Company != "MAVOCO AG" || m.WorkMode != extract.Hybrid || m.Seniority != extract.Mid ||
		m.EmploymentType != extract.FullTime || m.URL != srv.URL+"/job/"+mavoco || len(m.JSONLD) == 0 ||
		m.PostedAt == nil || !m.PostedAt.Equal(time.Date(2026, 11, 12, 9, 36, 48, 182_000_000, time.UTC)) {
		t.Errorf("mavoco %+v", m)
	}
	if m.Salary == nil || *m.Salary.Min != 6_500_000 || *m.Salary.Max != 8_000_000 || m.Salary.Currency != "EUR" || m.Salary.Period != extract.PerYear {
		t.Errorf("salary %+v", m.Salary)
	}
	if tech := extract.TechStack(m.Tags, m.Title, ""); !contains(tech, "Go") || !contains(tech, "JavaScript") {
		t.Errorf("tech %v from %v", tech, m.Tags)
	}
	f := got[fiskaly]
	if f.Title != "Senior Backend Engineer" || f.WorkMode != extract.Remote || f.Seniority != extract.Senior || f.Salary != nil ||
		f.PostedAt == nil || f.PostedAt.Before(req.Cutoff) {
		t.Errorf("fiskaly %+v", f)
	}
	// The job page's JSON-LD names the places and the remote restriction (Austria).
	jp, ok := extract.ParseJobPosting(f.JSONLD)
	if !ok || strings.Join(jp.Cities, ",") != "Wien" || strings.Join(jp.Countries, ",") != "AT" ||
		geo.ScopeAllows(extract.RemoteScope(jp.RemoteText), "HU") {
		t.Errorf("json-ld %+v", jp)
	}

	// The next run: both jobs are stored now, so their pages are not read again.
	*count = 0
	req.Seen = func(id string) bool { return id == mavoco2 || id == mavoco || id == fiskaly }
	again, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if *count != 2 || len(again.Postings) != 3 {
		t.Errorf("second run: %d requests, %d postings", *count, len(again.Postings))
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// With the whole list refreshed before the cut-off no job page is read.
func TestTheCutoffSavesJobPages(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := devjobsat.NewWithBaseURL(srv.URL)
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	if *count != 3 || len(res.Postings) != 0 {
		t.Errorf("%d requests, %d postings", *count, len(res.Postings))
	}
}

func TestBlockedAndChangedPages(t *testing.T) {
	tests := []struct {
		name string
		page func(w http.ResponseWriter)
		kind sources.Kind
		code string
	}{
		{"blocked", func(w http.ResponseWriter) { w.WriteHeader(http.StatusTooManyRequests) }, sources.KindBlocked, "http_429"},
		{"no route data", func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html><body>new layout</body></html>")) }, sources.KindFailed, "parse"},
		{"route data without jobs", func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`<script>window.__reactRouterContext.streamController.enqueue("[{\"_1\":2},\"loaderData\",{\"_3\":4},\"root\",{\"_5\":6},\"jobs\",3400]");</script>`))
		}, sources.KindFailed, "parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					http.NotFound(w, r)
					return
				}
				tt.page(w)
			}))
			t.Cleanup(srv.Close)
			a := devjobsat.NewWithBaseURL(srv.URL)
			res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Now().Add(-72*time.Hour)))
			if e := sources.Classify(err); e == nil || e.Kind != tt.kind || e.Code != tt.code {
				t.Errorf("error %v, want %s %s", err, tt.kind, tt.code)
			}
			if len(res.Postings) != 0 {
				t.Errorf("%d postings", len(res.Postings))
			}
		})
	}
}

// A job page without a JobPosting is a parse failure of that posting; the run goes on.
func TestJobPageWithoutJSONLD(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/jobs/go":
			http.ServeFile(w, r, "testdata/list-go.html")
		case strings.HasPrefix(r.URL.Path, "/job/"):
			_, _ = w.Write([]byte("<html><body>no structured data</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	a := devjobsat.NewWithBaseURL(srv.URL)
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 0 || len(res.Failures) != 2 || res.Failures[0].Reason != "job page: parse" {
		t.Errorf("%d postings, failures %v", len(res.Postings), res.Failures)
	}
}

func TestInfoFollowsTheRules(t *testing.T) {
	info := devjobsat.New().Info()
	if info.Key != "devjobsat" || info.Robots != sources.ObeyRobots || info.MinInterval < 30*time.Minute || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
