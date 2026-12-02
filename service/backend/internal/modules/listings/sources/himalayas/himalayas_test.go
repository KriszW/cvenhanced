package himalayas_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/himalayas"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

var pages = map[string]string{
	"/search?country=HU&page=1&q=backend+developer&sort=recent": "search-page1.json",
	"/search?country=HU&page=2&q=backend+developer&sort=recent": "search-page2.json",
	"/search?country=HU&page=1&q=go+developer&sort=recent":      "search-page1.json",
}

func date(s string) time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return t
}

func TestFetchPagesBackToTheCutoff(t *testing.T) {
	tests := []struct {
		name     string
		roles    []string
		cutoff   time.Time
		seen     func(string) bool
		requests int
		postings int
	}{
		// Page 1 reaches back to 2026-11-19 12:36, page 2 to 2026-11-09.
		{"two pages", nil, date("2026-11-18"), nil, 2, 11},
		{"first page only", nil, date("2026-11-25"), nil, 1, 7},
		{"seen page", nil, date("2026-11-18"), func(string) bool { return true }, 1, 7},
		// A second role finds the same jobs: one request more, no posting twice.
		{"two roles", []string{"backend developer", "go developer"}, date("2026-11-25"), nil, 2, 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, count := sourcestest.Serve(t, pages)
			a := himalayas.NewWithURL(srv.URL + "/search")
			req := sourcestest.Request(a, tt.cutoff)
			if tt.roles != nil {
				req.Profile.Roles = tt.roles
			}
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

func fetchPage1(t *testing.T) []sources.RawPosting {
	t.Helper()
	srv, _ := sourcestest.Serve(t, pages)
	a := himalayas.NewWithURL(srv.URL + "/search")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, date("2026-11-25")))
	if err != nil {
		t.Fatal(err)
	}
	return res.Postings
}

func TestPostingFields(t *testing.T) {
	ps := fetchPage1(t)
	first := ps[0]
	if first.ExternalID != "https://himalayas.app/companies/xperteez-technology/jobs/software-engineer-global-remote-contract" ||
		first.URL != "https://himalayas.app/companies/xperteez-technology/jobs/software-engineer-global-remote-contract?utm_source=api" ||
		first.Title != "Software Engineer | Global, Remote - Contract" || first.Company != "Xperteez Technology" ||
		first.WorkMode != extract.Remote || first.EmploymentType != extract.Contract || first.Seniority != extract.Mid ||
		first.PostedAt == nil || first.PostedAt.Format(time.RFC3339) != "2026-11-28T09:34:33Z" || !first.DescriptionHTML {
		t.Errorf("first posting %+v", first)
	}
	tests := []struct {
		i                  int
		min, max           int64
		currency, period   string
		seniority          extract.Seniority
		scope              geo.ScopeKind
		allowsHU, allowsUS bool
	}{
		{0, 5000, 10000, "USD", extract.PerHour, extract.Mid, geo.ScopeWorldwide, true, true},
		{1, 3000, 5000, "EUR", extract.PerHour, extract.Senior, geo.ScopeCountries, true, false},
		{2, 80000000, 120000000, "HUF", extract.PerMonth, extract.Mid, geo.ScopeCountries, true, false},
		{4, 650000, 850000, "EUR", extract.PerMonth, extract.Senior, geo.ScopeCountries, true, false},
	}
	for _, tt := range tests {
		p := ps[tt.i]
		if s := p.Salary; s == nil || *s.Min != tt.min || *s.Max != tt.max || s.Currency != tt.currency || s.Period != tt.period {
			t.Errorf("%s: salary %+v", p.Title, s)
		}
		if p.Seniority != tt.seniority {
			t.Errorf("%s: seniority %q", p.Title, p.Seniority)
		}
		s := extract.RemoteScope(p.RemoteText)
		if s.Kind != tt.scope || geo.ScopeAllows(s, "HU") != tt.allowsHU || geo.ScopeAllows(s, "US") != tt.allowsUS {
			t.Errorf("%s: scope of %.60q: %+v", p.Title, p.RemoteText, s)
		}
	}
	if ps[5].Salary != nil {
		t.Errorf("%s: salary %+v from empty amounts", ps[5].Title, ps[5].Salary)
	}
	if tech := extract.TechStack(ps[3].Tags, ps[3].Title, extract.Text(ps[3].Description, true)); !slices.Contains(tech, "Go") || !slices.Contains(tech, "PHP") {
		t.Errorf("tech of %q: %v", ps[3].Title, tech)
	}
}

// A job restricted only by time zones (a recorded job with its countries removed).
func TestTimezoneRestriction(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/search?country=HU&page=1&q=backend+developer&sort=recent": "search-timezones.json"})
	a := himalayas.NewWithURL(srv.URL + "/search")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if err != nil || len(res.Postings) != 1 {
		t.Fatalf("%v, %d postings", err, len(res.Postings))
	}
	p := res.Postings[0]
	s := extract.RemoteScope(p.RemoteText)
	if p.RemoteText != "UTC-1 to UTC+5:30" || s.Kind != geo.ScopeTimezones || !geo.ScopeAllows(s, "HU") || geo.ScopeAllows(s, "US") {
		t.Errorf("%q: %+v", p.RemoteText, s)
	}
}

func TestAChangedAnswerIsAParseError(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/search?country=HU&page=1&q=backend+developer&sort=recent": "changed.json"})
	a := himalayas.NewWithURL(srv.URL + "/search")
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
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	a := himalayas.NewWithURL(srv.URL + "/search")
	_, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_429" || e.RetryAfter != time.Minute {
		t.Errorf("error %v", err)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := himalayas.New().Info()
	if info.Key != "himalayas" || info.Robots != sources.DocumentedAPI || info.MinInterval < time.Hour || info.Attribution == "" {
		t.Errorf("info %+v: answers are cached for an hour", info)
	}
}
