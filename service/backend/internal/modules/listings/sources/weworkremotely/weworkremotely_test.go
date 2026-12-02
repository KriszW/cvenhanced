package weworkremotely_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/weworkremotely"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

var feeds = map[string]string{
	"/back-end.rss":   "back-end.rss",
	"/full-stack.rss": "full-stack.rss",
	"/changed.rss":    "changed.html",
}

func fetch(t *testing.T, paths ...string) (sources.Result, int, error) {
	t.Helper()
	srv, count := sourcestest.Serve(t, feeds)
	var urls []string
	for _, p := range paths {
		urls = append(urls, srv.URL+p)
	}
	a := weworkremotely.NewWithFeeds(urls...)
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	return res, *count, err
}

func byID(res sources.Result, id string) sources.RawPosting {
	for _, p := range res.Postings {
		if p.ExternalID == id {
			return p
		}
	}
	return sources.RawPosting{}
}

func TestFetchReadsTheRecordedFeeds(t *testing.T) {
	res, requests, err := fetch(t, "/back-end.rss", "/full-stack.rss")
	if err != nil {
		t.Fatal(err)
	}
	// Five back-end items, four full-stack items of which two are one job (one copy per country).
	if requests != 2 || len(res.Postings) != 8 || len(res.Failures) != 0 {
		t.Fatalf("%d requests, %d postings, %d failures; want 2, 8, 0", requests, len(res.Postings), len(res.Failures))
	}
	first := res.Postings[0]
	if first.ExternalID != "pinterest-software-engineer-ii-epd-ads" || first.Company != "Pinterest" ||
		first.Title != "Software Engineer II, EPD Ads" || first.URL != "https://weworkremotely.com/remote-jobs/pinterest-software-engineer-ii-epd-ads" ||
		first.WorkMode != extract.Remote || first.EmploymentType != extract.FullTime || !first.DescriptionHTML ||
		first.PostedAt == nil || first.PostedAt.Format(time.RFC3339) != "2026-11-28T06:01:53Z" {
		t.Errorf("first posting %+v", first)
	}
	// Old items are returned with their date; the pipeline's 72-hour rule drops them.
	if old := byID(res, "dropbox-backend-product-software-engineer-1"); old.PostedAt == nil || old.PostedAt.Format(time.DateOnly) != "2026-10-31" {
		t.Errorf("old item %+v", old)
	}
	contract := byID(res, "lemon-io-senior-magento-developer")
	if contract.EmploymentType != extract.Contract || len(contract.Tags) != 8 || contract.Tags[0] != "Adobe Creative Suite" || contract.Tags[7] != "Magento" {
		t.Errorf("contract job: %q, tags %q", contract.EmploymentType, contract.Tags)
	}
	if tech := extract.TechStack(contract.Tags, contract.Title, ""); !slices.Contains(tech, "PHP") || !slices.Contains(tech, "Magento") {
		t.Errorf("tech from the skills: %v", tech)
	}
}

func TestRemoteScope(t *testing.T) {
	res, _, err := fetch(t, "/back-end.rss", "/full-stack.rss")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id        string
		kind      geo.ScopeKind
		countries []string // a few that must be in the scope
		allowsHU  bool
	}{
		{"pinterest-software-engineer-ii-epd-ads", geo.ScopeWorldwide, nil, true},
		{"gitlab-backend-engineer-trusted-agentic-development", geo.ScopeCountries, []string{"PL"}, false},
		{"hr-a-la-carte-senior-word-press-woocommerce-engineer", geo.ScopeCountries, []string{"CA"}, false},
		// Listed once for Finland and once for Portugal.
		{"celonis-senior-value-engineer-pharma-ai-process-optimization", geo.ScopeCountries, []string{"FI", "PT"}, false},
		// 74 countries, flags and "and" dropped; long official names still resolve.
		{"lemon-io-senior-magento-developer", geo.ScopeCountries, []string{"AT", "BO", "GB", "KR", "MD", "VN", "ZA"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			p := byID(res, tt.id)
			s := extract.RemoteScope(p.RemoteText)
			if s.Kind != tt.kind || geo.ScopeAllows(s, "HU") != tt.allowsHU {
				t.Errorf("%q: scope %+v", p.RemoteText, s)
			}
			for _, c := range tt.countries {
				if !slices.Contains(s.Countries, c) {
					t.Errorf("%q: %s missing from %v", p.RemoteText, c, s.Countries)
				}
			}
		})
	}
	if s := extract.RemoteScope(byID(res, "lemon-io-senior-magento-developer").RemoteText); len(s.Countries) != 74 {
		t.Errorf("%d countries, want 74: %v", len(s.Countries), s.Countries)
	}
}

func TestAFailedFeedKeepsWhatWasRead(t *testing.T) {
	res, _, err := fetch(t, "/back-end.rss", "/missing.rss")
	if e := sources.Classify(err); e == nil || e.Code != "http_404" {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 5 {
		t.Errorf("%d postings kept, want the first feed's 5", len(res.Postings))
	}
}

func TestAChangedFeedIsAParseError(t *testing.T) {
	res, _, err := fetch(t, "/changed.rss")
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindFailed || e.Code != "parse" {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 0 {
		t.Errorf("%d postings from a page that is not a feed", len(res.Postings))
	}
}

func TestRateLimitedIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	a := weworkremotely.NewWithFeeds(srv.URL + "/back-end.rss")
	_, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_429" || e.RetryAfter != 2*time.Minute {
		t.Errorf("error %v", err)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := weworkremotely.New().Info()
	if info.Key != "weworkremotely" || info.Robots != sources.DocumentedAPI || info.MinInterval < time.Hour || info.Attribution == "" {
		t.Errorf("info %+v: the feeds' time to live is an hour", info)
	}
}
