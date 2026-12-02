package jobicy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/jobicy"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// The recorded first page's cursor was replaced by "page2"; the second page is the last.
var pages = map[string]string{
	"/api/jobs?count=100&industry=engineering":              "jobs-page1.json",
	"/api/jobs?count=100&cursor=page2&industry=engineering": "jobs-page2.json",
}

func date(s string) time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return t
}

func TestFetchPagesBackToTheCutoff(t *testing.T) {
	tests := []struct {
		name     string
		cutoff   time.Time
		seen     func(string) bool
		requests int
		postings int
	}{
		// Page 1 reaches back to 2026-11-25 03:30, page 2 to 2026-11-23.
		{"first page only", date("2026-11-26"), nil, 1, 7},
		{"two pages", date("2026-11-24"), nil, 2, 11},
		{"last page", date("2026-11-20"), nil, 2, 11},
		{"seen page", date("2026-11-24"), func(string) bool { return true }, 1, 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, count := sourcestest.Serve(t, pages)
			a := jobicy.NewWithURL(srv.URL + "/api/jobs")
			req := sourcestest.Request(a, tt.cutoff)
			if tt.seen != nil {
				req.Seen = tt.seen
			}
			res, err := a.Fetch(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if *count != tt.requests || len(res.Postings) != tt.postings || len(res.Failures) != 0 {
				t.Errorf("%d requests, %d postings, %d failures; want %d, %d, 0", *count, len(res.Postings), len(res.Failures), tt.requests, tt.postings)
			}
		})
	}
}

func TestPostingFields(t *testing.T) {
	srv, _ := sourcestest.Serve(t, pages)
	a := jobicy.NewWithURL(srv.URL + "/api/jobs")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, date("2026-11-26")))
	if err != nil {
		t.Fatal(err)
	}
	ps := res.Postings
	first := ps[0]
	if first.ExternalID != "157684" || first.URL != "https://jobicy.com/jobs/157684-senior-engineering-manager-grafana-frontend-united-kingdom-remote" ||
		first.Company != "Grafana Labs" || first.WorkMode != extract.Remote || first.EmploymentType != extract.FullTime ||
		first.Seniority != extract.Senior || first.PostedAt == nil || first.PostedAt.Format(time.RFC3339) != "2026-11-28T03:35:47Z" {
		t.Errorf("first posting %+v", first)
	}
	tests := []struct {
		i                  int
		salary             string // min-max currency period, "" for none
		seniority          extract.Seniority
		employment         extract.EmploymentType
		scope              geo.ScopeKind
		allowsHU, allowsUS bool
	}{
		{0, "11794900-14153900 GBP year", extract.Senior, extract.FullTime, geo.ScopeCountries, false, false},
		{1, "", extract.Lead, extract.FullTime, geo.ScopeRegions, true, true},      // EMEA, USA
		{2, "", extract.Senior, extract.FullTime, geo.ScopeCountries, true, false}, // Hungary
		{3, "", extract.Junior, extract.FullTime, geo.ScopeWorldwide, true, true},  // Anywhere
		{4, "1800-1800 USD hour", extract.SeniorityUnknown, extract.Contract, geo.ScopeCountries, false, false},
		{5, "580000-620000 USD month", extract.Junior, extract.Contract, geo.ScopeCountries, false, false},
	}
	for _, tt := range tests {
		p := ps[tt.i]
		got := ""
		if s := p.Salary; s != nil {
			got = formatSalary(s)
		}
		if got != tt.salary || p.Seniority != tt.seniority || p.EmploymentType != tt.employment {
			t.Errorf("%s: salary %q, seniority %q, employment %q", p.Title, got, p.Seniority, p.EmploymentType)
		}
		s := extract.RemoteScope(p.RemoteText)
		if s.Kind != tt.scope || geo.ScopeAllows(s, "HU") != tt.allowsHU || geo.ScopeAllows(s, "US") != tt.allowsUS {
			t.Errorf("%s: scope of %q: %+v", p.Title, p.RemoteText, s)
		}
	}
}

func formatSalary(s *extract.Salary) string {
	n := func(v *int64) string {
		if v == nil {
			return "?"
		}
		return strconv.FormatInt(*v, 10)
	}
	return n(s.Min) + "-" + n(s.Max) + " " + s.Currency + " " + s.Period
}

func TestAChangedAnswerIsAParseError(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/api/jobs?count=100&industry=engineering": "changed.json"})
	a := jobicy.NewWithURL(srv.URL + "/api/jobs")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindFailed || e.Code != "parse" {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 0 {
		t.Errorf("%d postings from a changed answer", len(res.Postings))
	}
}

func TestRateLimitedIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	a := jobicy.NewWithURL(srv.URL + "/api/jobs")
	_, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_429" || e.RetryAfter != 30*time.Second {
		t.Errorf("error %v", err)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := jobicy.New().Info()
	if info.Key != "jobicy" || info.Robots != sources.DocumentedAPI || info.MinInterval < 30*time.Minute || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
