package profession_test

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/profession"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch/browserfetchtest"
)

// Recorded 2026-11-28 about 11:20 Budapest time through the browser sidecar: the IT searches for
// "backend developer" and "golang" of the last 3 days, two pages of "developer" (three cards
// each; the second page's next link removed), and a job page (its JSON-LD), trimmed.
var recorded = time.Date(2026, 11, 28, 11, 30, 0, 0, time.FixedZone("CET", 3600))

const mindfly = "3060281" // Tegnap 09:41, Hibrid • Budapest XIII.kerület, Br. 1,2M - 1,5M Ft havi bér

func setup(t *testing.T, cutoff time.Time) (*profession.Adapter, *browserfetchtest.Fake, sources.Request, string) {
	t.Helper()
	srv, _ := sourcestest.Serve(t, nil) // robots.txt: none
	a := profession.NewWithBaseURL(srv.URL, func() time.Time { return recorded })
	fake := browserfetchtest.New()
	client := sources.NewClient(sources.ClientOptions{
		Browser:    fake,
		HostDelay:  time.Nanosecond,
		MaxRetries: -1,
		Sleep:      func(context.Context, time.Duration) error { return nil },
	})
	req := sources.Request{
		Profile:     sources.Profile{Roles: []string{"backend developer"}, Skills: []string{"Go"}},
		HomeCountry: "HU",
		Cutoff:      cutoff,
		HTTP:        client.For(a.Info()),
		Seen:        func(string) bool { return false },
	}
	return a, fake, req, srv.URL
}

func TestTermsAndSearchURL(t *testing.T) {
	got := profession.Terms(sources.Profile{Skills: []string{"Go", "Kotlin"}, Roles: []string{"Backend  Developer", "golang", "a, b"}})
	if strings.Join(got, "|") != "golang|kotlin|backend developer|a b" {
		t.Errorf("terms %q", got)
	}
	want := "https://www.profession.hu/allasok/it-programozas-fejlesztes/2,10,0,backend%20developer" + strings.Repeat(",0", 36) + ",4,1"
	if u := profession.SearchURL(profession.DefaultBaseURL, "backend developer", 2); u != want {
		t.Errorf("url %s", u)
	}
}

// Fresh postings not seen before get their job page; seen ones and old ones (by the card's date)
// come as their card gives them, with no render.
func TestFetchReadsJobPagesOfNewPostingsOnly(t *testing.T) {
	a, fake, req, origin := setup(t, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
	fake.File(t, profession.SearchURL(origin, "golang", 1), "testdata/list-golang.html").
		File(t, profession.SearchURL(origin, "backend developer", 1), "testdata/list-backend-developer.html").
		File(t, origin+"/allas/test-automation-engineer-playwright-jmeter-mindfly-kft-budapest-3060281", "testdata/job-3060281.html")
	req.Seen = func(id string) bool { return id != mindfly }

	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// Two searches and one job page; every card comes back.
	if n := len(fake.Requests()); n != 3 || len(res.Postings) != 7 || len(res.Failures) != 0 {
		t.Fatalf("%d renders, %d postings, failures %v", n, len(res.Postings), res.Failures)
	}
	var m sources.RawPosting
	for _, p := range res.Postings {
		if p.ExternalID == mindfly {
			m = p
		} else if len(p.JSONLD) != 0 || p.Title == "" || p.PostedAt == nil {
			t.Errorf("%s: want the card's fields only, got %+v", p.ExternalID, p)
		}
	}
	if m.Title != "Test Automation Engineer – Playwright & JMeter" || m.Company != "MindFly Kft." || m.WorkMode != extract.Hybrid ||
		m.LocationText != "Budapest" || m.EmploymentType != extract.FullTime || len(m.JSONLD) == 0 ||
		m.PostedAt == nil || !m.PostedAt.Equal(time.Date(2026, 11, 27, 8, 41, 0, 0, time.UTC)) ||
		m.URL != origin+"/allas/test-automation-engineer-playwright-jmeter-mindfly-kft-budapest-3060281" {
		t.Errorf("posting %q %q %s %q %s %v %s", m.Title, m.Company, m.WorkMode, m.LocationText, m.EmploymentType, m.PostedAt, m.URL)
	}
	if m.Salary == nil || *m.Salary.Min != 120_000_000 || *m.Salary.Max != 150_000_000 || m.Salary.Currency != "HUF" || m.Salary.Period != extract.PerMonth {
		t.Errorf("salary of %q: %+v", m.SalaryText, m.Salary)
	}
	p, reason := intake.Prepare(m)
	if reason != "" || len(p.Fields.Cities) == 0 || p.Fields.Cities[0].Name != "Budapest" || p.Fields.WorkMode != extract.Hybrid ||
		!contains(p.Fields.Tech, "Playwright") || !strings.Contains(p.Fields.Description, "test automation") {
		t.Errorf("prepared %q %+v", reason, p.Fields)
	}

	// The next run: the job is stored now, so its page is not rendered again.
	req.Seen = func(string) bool { return true }
	again, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(fake.Requests()); n != 5 || len(again.Postings) != 7 {
		t.Errorf("second run: %d renders in all, %d postings", n, len(again.Postings))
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

// A card without a date takes the job page's datePosted (a day, UTC).
func TestCardWithoutDate(t *testing.T) {
	a, fake, req, origin := setup(t, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
	page, err := os.ReadFile("testdata/list-backend-developer.html")
	if err != nil {
		t.Fatal(err)
	}
	undated := regexp.MustCompile(`(?s)<div id="detailed-job-card-3060281-details-start-date".*?</div>`).ReplaceAll(page, nil)
	req.Profile = sources.Profile{Roles: []string{"backend developer"}}
	req.Seen = func(id string) bool { return id != mindfly }
	fake.Page(profession.SearchURL(origin, "backend developer", 1), browserfetch.Page{HTML: string(undated)}).
		File(t, origin+"/allas/test-automation-engineer-playwright-jmeter-mindfly-kft-budapest-3060281", "testdata/job-3060281.html")
	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Postings {
		if p.ExternalID == mindfly && (p.PostedAt == nil || !p.PostedAt.Equal(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC))) {
			t.Errorf("posted %v", p.PostedAt)
		}
	}
	if len(res.Postings) != 5 {
		t.Errorf("%d postings", len(res.Postings))
	}
}

func TestPagingFollowsTheNextLink(t *testing.T) {
	tests := []struct {
		name    string
		pages   []string
		renders int
	}{
		{"until a page without a next link", []string{"list-page1.html", "list-page2.html"}, 2},
		{"at most MaxPages", []string{"list-page1.html", "list-page1.html", "list-page1.html", "list-page1.html"}, profession.MaxPages},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, fake, req, origin := setup(t, recorded.Add(time.Hour))
			req.Profile = sources.Profile{Roles: []string{"developer"}}
			for i, f := range tt.pages {
				fake.File(t, profession.SearchURL(origin, "developer", i+1), "testdata/"+f)
			}
			res, err := a.Fetch(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(fake.Requests()); n != tt.renders || len(res.Postings) == 0 {
				t.Errorf("%d renders, %d postings", n, len(res.Postings))
			}
			for _, r := range fake.Requests() {
				if r.Timeout <= 0 || len(r.BlockResources) == 0 {
					t.Errorf("render request %+v", r)
				}
			}
		})
	}
}

func TestBlockedUnavailableAndChangedPages(t *testing.T) {
	tests := []struct {
		name string
		set  func(f *browserfetchtest.Fake, u string)
		kind sources.Kind
		code string
	}{
		{"block page", func(f *browserfetchtest.Fake, u string) {
			f.Page(u, browserfetch.Page{Status: 500, HTML: "<html><body><h1>The URL you requested has been blocked</h1></body></html>"})
		}, sources.KindBlocked, browserfetch.BlockPage},
		{"sidecar down", func(f *browserfetchtest.Fake, u string) {
			f.Error(u, &browserfetch.Error{Kind: browserfetch.ErrUnavailable, Reason: "connection refused"})
		}, sources.KindTemporary, "browser_unavailable"},
		{"changed page", func(f *browserfetchtest.Fake, u string) {
			f.Page(u, browserfetch.Page{HTML: "<html><body><main>a new layout</main></body></html>"})
		}, sources.KindFailed, "parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, fake, req, origin := setup(t, recorded.Add(-72*time.Hour))
			req.Profile = sources.Profile{Roles: []string{"backend developer"}}
			tt.set(fake, profession.SearchURL(origin, "backend developer", 1))
			res, err := a.Fetch(context.Background(), req)
			if e := sources.Classify(err); e == nil || e.Kind != tt.kind || e.Code != tt.code {
				t.Errorf("error %v, want %s %s", err, tt.kind, tt.code)
			}
			if len(res.Postings) != 0 {
				t.Errorf("%d postings", len(res.Postings))
			}
		})
	}
}

// The site answers a search without results with 404: no postings, no error.
func TestSearchWithoutResults(t *testing.T) {
	a, fake, req, origin := setup(t, recorded.Add(-72*time.Hour))
	req.Profile = sources.Profile{Roles: []string{"backend developer"}}
	fake.Page(profession.SearchURL(origin, "backend developer", 1), browserfetch.Page{Status: 404, HTML: "<html><body>Nincs találat</body></html>"})
	res, err := a.Fetch(context.Background(), req)
	if err != nil || len(res.Postings) != 0 {
		t.Errorf("%d postings, error %v", len(res.Postings), err)
	}
}

// A blocked job page ends the run as blocked and keeps what was read.
func TestBlockedJobPage(t *testing.T) {
	a, fake, req, origin := setup(t, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
	req.Profile = sources.Profile{Roles: []string{"backend developer"}}
	fake.File(t, profession.SearchURL(origin, "backend developer", 1), "testdata/list-backend-developer.html").
		Page(origin+"/allas/test-automation-engineer-playwright-jmeter-mindfly-kft-budapest-3060281", browserfetch.Page{Status: 429})
	res, err := a.Fetch(context.Background(), req)
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 3 { // the three older than the cut-off
		t.Errorf("%d postings kept", len(res.Postings))
	}
}

func TestInfoFollowsTheRules(t *testing.T) {
	info := profession.New().Info()
	if info.Key != "profession" || info.Robots != sources.ObeyRobots || info.MinInterval < time.Hour || info.HostDelay < 5*time.Second {
		t.Errorf("info %+v", info)
	}
}
