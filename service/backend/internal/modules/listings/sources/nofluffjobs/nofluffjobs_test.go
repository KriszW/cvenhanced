package nofluffjobs_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/nofluffjobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Recorded 2026-11-28 from the Hungarian site (search-golang: /hu/golang; search-keyword: a
// keyword search; job: the job page of the Andersen posting) and from /pl/golang newest first
// (search-page1, search-page2), trimmed.
const (
	golangPath  = "/hu/?criteria=requirement%3DGolang&sort=newest"
	backendPath = "/hu/?criteria=keyword%3D%22backend%20developer%22&sort=newest"
	andersen    = "senior-software-engineer-technical-lead-andersen-adotanacsado-zrt--Budapest"
	andersenURL = "senior-software-engineer-technical-lead-andersen-adotanacsado-zrt--budapest"
	miaplaza    = "hands-on-engineering-manager-c-vue-miaplaza-Remote"
	sre         = "senior-site-reliability-engineer-sre-devops-diverse-cg-sp-k--Remote"
)

var fixtures = map[string]string{
	golangPath:               "search-golang.html",
	backendPath:              "search-keyword.html",
	"/hu/job/" + andersenURL: "job.html",
}

func byID(res sources.Result) map[string]sources.RawPosting {
	m := map[string]sources.RawPosting{}
	for _, p := range res.Postings {
		m[p.ExternalID] = p
	}
	return m
}

func TestQueriesFromTheProfile(t *testing.T) {
	got := nofluffjobs.Queries(sources.Profile{Skills: []string{"Go", "Kotlin"}, Roles: []string{"backend developer", ` full  "stack" `}})
	want := []string{"requirement=Golang", "requirement=Kotlin", `keyword="backend developer"`, `keyword="full stack"`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("queries %q", got)
	}
	if u := nofluffjobs.SearchURL("https://x", `keyword="backend developer"`, 2); u != "https://x"+backendPath+"&page=2" {
		t.Errorf("url %s", u)
	}
}

// Fresh postings not seen before get their job page; seen ones and old ones come as listed, with
// no request.
func TestFetchReadsJobPagesOfNewPostingsOnly(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := nofluffjobs.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC))
	req.Seen = func(id string) bool { return id == sre || id == miaplaza }

	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// robots.txt, two searches, one job page.
	if *count != 4 || len(res.Postings) != 13 || len(res.Failures) != 0 {
		t.Fatalf("%d requests, %d postings, failures %v", *count, len(res.Postings), res.Failures)
	}
	got := byID(res)
	if s, ok := got[sre]; !ok || s.Title == "" || s.PostedAt == nil || s.DescriptionHTML {
		t.Errorf("a seen fresh posting did not come back with its list fields: %+v", s)
	}
	p := got[andersen]
	if p.Company != "Andersen Adótanácsadó Zrt." || p.WorkMode != extract.Hybrid || p.Seniority != extract.Lead ||
		p.EmploymentType != extract.FullTime || p.Salary != nil || p.PostedAt == nil || p.PostedAt.UnixMilli() != 1795695876674 ||
		strings.Join(p.Cities, ",") != "Budapest" || strings.Join(p.Countries, ",") != "HU" ||
		p.URL != srv.URL+"/hu/job/"+andersenURL || !p.DescriptionHTML || !strings.Contains(p.Description, "Andersen") {
		t.Errorf("job page posting %+v", p)
	}
	if tech := extract.TechStack(p.Tags, p.Title, extract.Text(p.Description, true)); !contains(tech, "JavaScript") || !contains(tech, "C++") {
		t.Errorf("tech %v from tags %v", tech, p.Tags)
	}

	// The next run: the job is stored now, so its page is not read again.
	*count = 0
	req.Seen = func(id string) bool { return id == sre || id == miaplaza || id == andersen }
	again, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if *count != 2 || len(again.Postings) != 13 || byID(again)[andersen].DescriptionHTML {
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

// With every posting older than the cut-off no job page is read; the list's fields are mapped.
func TestListFieldsAndTheCutoff(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := nofluffjobs.NewWithBaseURL(srv.URL)
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	if *count != 3 || len(res.Postings) != 13 {
		t.Fatalf("%d requests, %d postings", *count, len(res.Postings))
	}
	got := byID(res)

	m := got[miaplaza] // remote, published for HU, PL, CZ, UA, SK; 82 000–140 000 EUR a year, civil contract
	if m.WorkMode != extract.Remote || m.EmploymentType != extract.Contract || m.Salary == nil ||
		*m.Salary.Min != 8_200_000 || *m.Salary.Max != 14_000_000 || m.Salary.Currency != "EUR" || m.Salary.Period != extract.PerYear {
		t.Errorf("miaplaza %+v salary %+v", m, m.Salary)
	}
	if scope := extract.RemoteScope(m.RemoteText); !geo.ScopeAllows(scope, "HU") || geo.ScopeAllows(scope, "US") {
		t.Errorf("remote text %q: scope %+v", m.RemoteText, scope)
	}
	s := got[sre] // remote, Polish region only, listed on the Hungarian site: restriction unknown
	if s.WorkMode != extract.Remote || s.RemoteText != "" || s.EmploymentType != extract.B2B || s.Salary == nil ||
		*s.Salary.Min != 14_000 || s.Salary.Period != extract.PerHour || s.SalaryText != "140–155 PLN/hour, b2b" {
		t.Errorf("sre %+v salary %+v", s, s.Salary)
	}
	var h sources.RawPosting // hybrid in Budapest, 1.2–1.5 million HUF a month, employment contract
	for id, p := range got {
		if strings.HasPrefix(id, "test-automation-engineer") {
			h = p
		}
	}
	if h.WorkMode != extract.Hybrid || h.Salary == nil || *h.Salary.Min != 120_000_000 || h.Salary.Currency != "HUF" ||
		h.Salary.Period != extract.PerMonth || h.EmploymentType != extract.FullTime || h.Seniority != extract.Senior {
		t.Errorf("hybrid HUF posting %+v salary %+v", h, h.Salary)
	}
}

func TestPagingStopsAtTheCutoff(t *testing.T) {
	pages := map[string]string{golangPath: "search-page1.html", golangPath + "&page=2": "search-page2.html"}
	tests := []struct {
		name     string
		cutoff   int64 // ms
		requests int
		postings int
	}{
		// Page 1 (20 postings, 4 pages) ends with a posting renewed at 1795786239960.
		{"first page reaches the cut-off", 1795800000000, 1, 20},
		// Page 2 (the first 40) ends at 1795772046681.
		{"second page reaches the cut-off", 1795780000000, 2, 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, count := sourcestest.Serve(t, pages)
			a := nofluffjobs.NewWithBaseURL(srv.URL)
			req := sourcestest.Request(a, time.UnixMilli(tt.cutoff))
			req.Profile = sources.Profile{Skills: []string{"Go"}}
			req.Seen = func(string) bool { return true }
			res, err := a.Fetch(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if *count != tt.requests+1 { // + robots.txt; no job page: every posting was seen before
				t.Errorf("%d requests, want %d", *count-1, tt.requests)
			}
			if len(res.Postings) > tt.postings {
				t.Errorf("%d postings, at most %d", len(res.Postings), tt.postings)
			}
		})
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
		{"forbidden", func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) }, sources.KindBlocked, "http_403"},
		{"no state", func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html><body>new layout</body></html>")) }, sources.KindFailed, "parse"},
		{"state without results", func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`<script id="serverApp-state" type="application/json">{"USER_COUNTRY":{"isoCode":"HU"},"x":{"offers":[]}}</script>`))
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
			a := nofluffjobs.NewWithBaseURL(srv.URL)
			res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Now().Add(-72*time.Hour)))
			if e := sources.Classify(err); e == nil || e.Kind != tt.kind || e.Code != tt.code {
				t.Errorf("error %v, want %s %s", err, tt.kind, tt.code)
			}
			if len(res.Postings) != 0 {
				t.Errorf("%d postings from a refused or unreadable page", len(res.Postings))
			}
		})
	}
}

// A blocked job page ends the run as blocked and keeps what was read.
func TestBlockedJobPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/robots.txt":
			http.NotFound(w, r)
		case strings.HasPrefix(r.URL.Path, "/hu/job/"):
			w.WriteHeader(http.StatusForbidden)
		default:
			body, _ := os.ReadFile("testdata/search-keyword.html")
			_, _ = w.Write(body)
		}
	}))
	t.Cleanup(srv.Close)
	a := nofluffjobs.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC))
	req.Profile = sources.Profile{Roles: []string{"backend developer"}}
	res, err := a.Fetch(context.Background(), req)
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 5 { // the five older than the cut-off
		t.Errorf("%d postings kept", len(res.Postings))
	}
}

func TestInfoFollowsTheRules(t *testing.T) {
	info := nofluffjobs.New().Info()
	if info.Key != "nofluffjobs" || info.Robots != sources.ObeyRobots || info.MinInterval < 30*time.Minute || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
