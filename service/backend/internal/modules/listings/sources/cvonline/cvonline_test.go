package cvonline_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/cvonline"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// Recorded 2026-11-28 at about 22:16 in Budapest: the search "backend developer" (11 jobs, one
// page), the first two pages of "developer" (20 jobs each, more pages linked), a search without
// results, and four job pages (their JSON-LD). Trimmed to the elements the adapter reads.
var recordedAt = time.Date(2026, 11, 28, 21, 16, 0, 0, time.UTC)

const (
	dotnet   = "2028178" // 28.11.2026, "Vienna", Austria
	sap      = "2017690" // 26.11.2026, Randstad Hungary Kft., Budapest
	hardware = "2018248" // 27.11.2026, Hire-One Kft., Veszprém
	fullst   = "2026194" // 25.11.2026: its day started before the cut-off
	old      = "2024121" // 23.11.2026
)

var fixtures = map[string]string{
	"/hu/allashirdetesek?search=backend+developer":             "search-backend-developer.html",
	"/hu/allashirdetesek?search=developer":                     "search-developer-0.html",
	"/hu/allashirdetesek?search=developer&page=1":              "search-developer-1.html",
	"/hu/allashirdetesek?search=qwxzyvutsrq":                   "search-empty.html",
	"/hu/allas/senior-c-net-developer-w-m-d-" + dotnet:         "job-" + dotnet + ".html",
	"/hu/allas/sap-full-stack-developer-" + sap:                "job-" + sap + ".html",
	"/hu/allas/hardverfejleszto-mernok-" + hardware:            "job-" + hardware + ".html",
	"/hu/allas/fullstack-developer-java-and-angular-" + fullst: "job-" + fullst + ".html",
}

var cutoff = recordedAt.Add(-72 * time.Hour)

func TestSearchesFromTheProfile(t *testing.T) {
	got := cvonline.Searches(sources.Profile{Roles: []string{"Backend  Developer", "backend developer", "Szoftverfejlesztő"}, Skills: []string{"Go"}})
	want := "/hu/allashirdetesek?search=backend+developer|/hu/allashirdetesek?search=szoftverfejleszt%C5%91"
	if strings.Join(got, "|") != want {
		t.Errorf("searches %q", got)
	}
	// Without roles the skills are searched; at most MaxTerms terms.
	got = cvonline.Searches(sources.Profile{Skills: []string{"Go", "Kotlin", "Java", "Python", "Rust", "C#"}})
	if len(got) != cvonline.MaxTerms || got[0] != "/hu/allashirdetesek?search=go" {
		t.Errorf("skill searches %q", got)
	}
}

// New jobs listed on a day within the cut-off get their job page; jobs seen before come with the
// list's title and company and no request; new jobs listed on earlier days are left out.
func TestFetchReadsJobPagesOfNewRecentJobs(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := cvonline.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, cutoff)
	fresh := map[string]bool{dotnet: true, sap: true, hardware: true, fullst: true, old: true}
	req.Seen = func(id string) bool { return !fresh[id] }

	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// robots.txt, the search page, three job pages.
	if *count != 5 || len(res.Postings) != 9 || len(res.Failures) != 0 {
		t.Fatalf("%d requests, %d postings, failures %v", *count, len(res.Postings), res.Failures)
	}
	got := map[string]sources.RawPosting{}
	for _, p := range res.Postings {
		got[p.ExternalID] = p
	}
	for _, id := range []string{fullst, old} {
		if _, ok := got[id]; ok {
			t.Errorf("new job %s listed before the cut-off's day was returned", id)
		}
	}
	if s := got["2017752"]; s.Title != "Junior Software Developer" || s.Company != "Randstad Hungary Kft." ||
		s.URL != srv.URL+"/hu/allas/junior-software-developer-2017752" || s.PostedAt != nil || s.LocationText != "" || len(s.JSONLD) != 0 {
		t.Errorf("seen job %+v, want the list's title and company only", s)
	}

	// Through the pipeline: the list's day in Budapest, the job page's town, description and contract.
	s := got[sap]
	if s.Title != "SAP Full Stack developer" || s.URL != srv.URL+"/hu/allas/sap-full-stack-developer-"+sap || len(s.JSONLD) == 0 ||
		s.PostedAt == nil || !s.PostedAt.Equal(time.Date(2026, 11, 25, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("sap %+v", s)
	}
	p, reason := intake.Prepare(s)
	if f := p.Fields; reason != "" || f.Company != "Randstad Hungary Kft." || len(f.Cities) != 1 || f.Cities[0].Name != "Budapest" ||
		strings.Join(f.Countries, ",") != "HU" || f.EmploymentType != extract.FullTime || f.Description == "" || len(f.Tech) == 0 {
		t.Errorf("prepared sap %q %+v", reason, f)
	}
	// A job in Austria without a town; the site names the company after the region.
	p, reason = intake.Prepare(got[dotnet])
	if f := p.Fields; reason != "" || f.Company != "Vienna" || len(f.Cities) != 0 || strings.Join(f.Countries, ",") != "AT" ||
		f.Seniority != extract.Senior || f.Description == "" {
		t.Errorf("prepared dotnet %q %+v", reason, f)
	}
	p, reason = intake.Prepare(got[hardware])
	if f := p.Fields; reason != "" || len(f.Cities) != 1 || f.Cities[0].Name != "Veszprém" || strings.Join(f.Countries, ",") != "HU" {
		t.Errorf("prepared hardware %q %+v", reason, f)
	}

	// The next run: everything is stored now, so no job page is read again.
	*count = 0
	req.Seen = func(string) bool { return true }
	again, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if *count != 1 || len(again.Postings) != 11 {
		t.Errorf("second run: %d requests, %d postings", *count, len(again.Postings))
	}
}

// A search reads at most MaxPages pages although the site links more; a search without
// results is no error.
func TestPagingAndEmptySearch(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := cvonline.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, cutoff)
	req.Profile = sources.Profile{Roles: []string{"developer", "qwxzyvutsrq"}}
	req.Seen = func(string) bool { return true }
	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// robots.txt, two pages of "developer", the empty search.
	if *count != 4 || len(res.Postings) != 40 || len(res.Failures) != 0 {
		t.Errorf("%d requests, %d postings, failures %v", *count, len(res.Postings), res.Failures)
	}
}

func TestListDates(t *testing.T) {
	budapest, _ := time.LoadLocation("Europe/Budapest")
	for in, want := range map[string]time.Time{
		"28.11.2026,": time.Date(2026, 11, 28, 0, 0, 0, 0, budapest),
		"1.3.2027":    time.Date(2027, 3, 1, 0, 0, 0, 0, budapest),
	} {
		if got, ok := cvonline.ListDate(in); !ok || !got.Equal(want) {
			t.Errorf("%q: %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"ma", "31.13.2026", ""} {
		if _, ok := cvonline.ListDate(in); ok {
			t.Errorf("%q was read as a date", in)
		}
	}
}

func TestPlaces(t *testing.T) {
	for in, want := range map[string]struct {
		text      string
		countries string
	}{
		"Budapest":                     {"Budapest", ""},
		"Budapest, Pest":               {"Budapest", ""},
		"Győr, Győr-Moson-Sopron":      {"Győr", ""},
		"Tatabánya, 2800 Magyarország": {"Tatabánya, Magyarország", "HU"},
		"Austria":                      {"Austria", "AT"},
	} {
		text, countries := cvonline.Place(in)
		if text != want.text || strings.Join(countries, ",") != want.countries {
			t.Errorf("%q: %q %v, want %+v", in, text, countries, want)
		}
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
		{"another layout", func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html><body>new layout</body></html>")) }, sources.KindFailed, "parse"},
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
			a := cvonline.NewWithBaseURL(srv.URL)
			res, err := a.Fetch(context.Background(), sourcestest.Request(a, cutoff))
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
		case r.URL.Path == "/hu/allashirdetesek":
			http.ServeFile(w, r, "testdata/search-backend-developer.html")
		case strings.HasPrefix(r.URL.Path, "/hu/allas/"):
			_, _ = w.Write([]byte("<html><body>no structured data</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	a := cvonline.NewWithBaseURL(srv.URL)
	req := sourcestest.Request(a, time.Date(2026, 11, 26, 22, 0, 0, 0, time.UTC)) // 27 and 28 November
	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) != 0 || len(res.Failures) != 2 || res.Failures[0].Reason != "job page: parse" {
		t.Errorf("%d postings, failures %v", len(res.Postings), res.Failures)
	}
}

func TestInfoFollowsTheRules(t *testing.T) {
	info := cvonline.New().Info()
	if info.Key != "cvonline" || info.Robots != sources.ObeyRobots || info.MinInterval < 30*time.Minute ||
		info.HostDelay < 10*time.Second || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
