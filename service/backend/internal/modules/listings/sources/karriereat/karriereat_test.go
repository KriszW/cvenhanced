package karriereat_test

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
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/karriereat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// Recorded 2026-11-28 at about 19:45 in Vienna: the three pages of the search "backend
// developer" in Vienna (33 jobs), the empty one in Burgenland (items trimmed to the fields the
// adapter reads), and three job pages (their JSON-LD).
var recordedAt = time.Date(2026, 11, 28, 18, 45, 0, 0, time.UTC)

const (
	obb   = "7916957"  // "Gestern", Wien 2. Bezirk (Leopoldstadt), posted 2026-11-27 12:53 in Vienna
	erste = "7888237"  // "Heute", posted 2026-11-28 05:30:08 in Vienna
	mass  = "10039454" // "Heute" on page 2, posted 2026-11-28
	old   = "7904471"  // "vor 6 Tagen"
	older = "7900255"  // "13.11.2026" on page 3
)

var fixtures = map[string]string{
	"/jobs?keywords=backend-developer&locations=wien":        "backend-developer-wien-1.json",
	"/jobs?keywords=backend-developer&locations=wien&page=2": "backend-developer-wien-2.json",
	"/jobs?keywords=backend-developer&locations=wien&page=3": "backend-developer-wien-3.json",
	"/jobs?keywords=backend-developer&locations=burgenland":  "backend-developer-burgenland.json",
	"/jobs/" + obb:   "job-" + obb + ".html",
	"/jobs/" + erste: "job-" + erste + ".html",
	"/jobs/" + mass:  "job-" + mass + ".html",
}

func clock() time.Time { return recordedAt }

func TestSearchesFromTheProfile(t *testing.T) {
	got := karriereat.Searches(sources.Profile{Roles: []string{"Backend Developer", "backend developer", "Full-Stack Entwickler:in"}, Skills: []string{"Go"}})
	want := "/jobs?keywords=backend-developer&locations=wien|/jobs?keywords=backend-developer&locations=burgenland|" +
		"/jobs?keywords=full-stack-entwickler-in&locations=wien|/jobs?keywords=full-stack-entwickler-in&locations=burgenland"
	if strings.Join(got, "|") != want {
		t.Errorf("searches %q", got)
	}
	// Without roles the skills are searched; at most MaxTerms terms.
	got = karriereat.Searches(sources.Profile{Skills: []string{"Go", "Kotlin", "Java", "Python", "Rust", "C#"}})
	if len(got) != 2*karriereat.MaxTerms || got[0] != "/jobs?keywords=go&locations=wien" {
		t.Errorf("skill searches %q", got)
	}
}

// New jobs listed within the cut-off get their job page; jobs seen before come with the list's
// title and company and no request; new jobs listed before the cut-off are left out.
func TestFetchReadsJobPagesOfNewRecentJobs(t *testing.T) {
	srv, count := sourcestest.Serve(t, fixtures)
	a := karriereat.NewWithBaseURL(srv.URL, clock)
	cutoff := recordedAt.Add(-72 * time.Hour)
	req := sourcestest.Request(a, cutoff)
	fresh := map[string]bool{obb: true, erste: true, mass: true, old: true, older: true}
	req.Seen = func(id string) bool { return !fresh[id] }

	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// robots.txt, three Vienna pages, the Burgenland page, three job pages.
	if *count != 8 || len(res.Postings) != 31 || len(res.Failures) != 0 {
		t.Fatalf("%d requests, %d postings, failures %v", *count, len(res.Postings), res.Failures)
	}
	got := map[string]sources.RawPosting{}
	for _, p := range res.Postings {
		got[p.ExternalID] = p
	}
	if _, ok := got[old]; ok {
		t.Errorf("a new job listed six days ago was returned")
	}
	if s := got["7911911"]; s.Title != "Senior Software Engineer (m/w/d)" || s.Company != "Linsinger Maschinenbau GesmbH" ||
		s.URL != srv.URL+"/jobs/7911911" || s.PostedAt != nil || len(s.Cities) != 0 || len(s.JSONLD) != 0 {
		t.Errorf("seen job %+v, want the list's title and company only", s)
	}

	o := got[obb]
	if o.Title != "Lead Backend Entwickler:in" || o.Company != "ÖBB-Konzern" || o.URL != srv.URL+"/jobs/"+obb ||
		strings.Join(o.Cities, ",") != "Wien" || o.EmploymentType != extract.FullTime || len(o.JSONLD) == 0 ||
		o.PostedAt == nil || !o.PostedAt.Equal(time.Date(2026, 11, 27, 11, 53, 0, 0, time.UTC)) {
		t.Errorf("obb %+v", o)
	}
	// Through the pipeline: Vienna, Austria, the job page's yearly salary and description.
	p, reason := intake.Prepare(o)
	f := p.Fields
	if reason != "" || len(f.Cities) != 1 || f.Cities[0].Name != "Vienna" || strings.Join(f.Countries, ",") != "AT" ||
		f.Seniority != extract.Lead || f.Salary == nil || *f.Salary.Min != 5_685_400 || f.Salary.Period != extract.PerYear ||
		f.Description == "" {
		t.Errorf("prepared %q %+v", reason, f)
	}
	if e := got[erste]; e.PostedAt == nil || !e.PostedAt.Equal(time.Date(2026, 11, 28, 4, 30, 8, 0, time.UTC)) {
		t.Errorf("erste %+v", e)
	}
	if m := got[mass]; m.Title != "Full Stack Developer (m/w/d)" || len(m.JSONLD) == 0 {
		t.Errorf("mass %+v", m)
	}

	// The next run: everything is stored now, so no job page is read again.
	*count = 0
	req.Seen = func(string) bool { return true }
	again, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if *count != 4 || len(again.Postings) != 33 {
		t.Errorf("second run: %d requests, %d postings", *count, len(again.Postings))
	}
}

func TestListDates(t *testing.T) {
	// 2026-11-28 00:30 in Vienna is still 2026-11-27 in UTC.
	now := time.Date(2026, 11, 27, 23, 30, 0, 0, time.UTC)
	vienna, _ := time.LoadLocation("Europe/Vienna")
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, vienna) }
	for in, want := range map[string]time.Time{
		"Heute veröffentlicht":         day(28),
		"vor 2 Stunden veröffentlicht": day(28),
		"Gestern veröffentlicht":       day(27),
		"vor 3 Tagen veröffentlicht":   day(25),
		"vor 1 Tag veröffentlicht":     day(27),
		"20.11.2026":                   day(20),
	} {
		if got, ok := karriereat.ListDate(in, now); !ok || !got.Equal(want) {
			t.Errorf("%q: %v %v, want %v", in, got, ok, want)
		}
	}
	if _, ok := karriereat.ListDate("bald", now); ok {
		t.Error("an unknown date was read")
	}
}

func TestPlaces(t *testing.T) {
	for in, want := range map[string]string{
		"Wien 22. Bezirk (Donaustadt)": "Wien",
		"Erdberg (Wien)":               "Wien",
		"Südliches Wien":               "Wien",
		"Wiener Neustadt":              "Wiener Neustadt",
		"Bezirk Mödling":               "Mödling",
		"Salzburg (Stadt)":             "Salzburg",
		"Eisenstadt":                   "Eisenstadt",
	} {
		if got := karriereat.Place(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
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
		{"blocked", func(w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) }, sources.KindBlocked, "http_403"},
		{"html instead of the state", func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html><body>new layout</body></html>")) }, sources.KindFailed, "parse"},
		{"state without a job list", func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"data":{"layout":{}}}`)) }, sources.KindFailed, "parse"},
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
			a := karriereat.NewWithBaseURL(srv.URL, clock)
			res, err := a.Fetch(context.Background(), sourcestest.Request(a, recordedAt.Add(-72*time.Hour)))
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
		case r.URL.Path == "/jobs" && r.URL.Query().Get("locations") == "wien" && r.URL.Query().Get("page") == "":
			w.Header().Set("Content-Type", "application/json")
			http.ServeFile(w, r, "testdata/backend-developer-wien-1.json")
		case strings.HasPrefix(r.URL.Path, "/jobs/"):
			_, _ = w.Write([]byte("<html><body>no structured data</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	a := karriereat.NewWithBaseURL(srv.URL, clock)
	req := sourcestest.Request(a, time.Date(2026, 11, 27, 23, 0, 0, 0, time.UTC)) // "Heute" only
	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// Page 1 lists four jobs of the day; pages 2 and 3 answer 404 here.
	if len(res.Postings) != 0 || len(res.Failures) != 4 || res.Failures[0].Reason != "job page: parse" {
		t.Errorf("%d postings, failures %v", len(res.Postings), res.Failures)
	}
}

func TestInfoFollowsTheRules(t *testing.T) {
	info := karriereat.New().Info()
	if info.Key != "karriereat" || info.Robots != sources.ObeyRobots || info.MinInterval < 30*time.Minute || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
