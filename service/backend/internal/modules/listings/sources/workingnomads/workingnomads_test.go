package workingnomads_test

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
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/workingnomads"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

func fetch(t *testing.T, fixture string) (sources.Result, error) {
	t.Helper()
	srv, _ := sourcestest.Serve(t, map[string]string{"/api/exposed_jobs/": fixture})
	a := workingnomads.NewWithURL(srv.URL + "/api/exposed_jobs/")
	return a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
}

func TestFetchKeepsTheDevelopmentJobs(t *testing.T) {
	res, err := fetch(t, "exposed_jobs.json")
	if err != nil {
		t.Fatal(err)
	}
	// Seven jobs, one of them in Sales.
	if len(res.Postings) != 6 || len(res.Failures) != 0 {
		t.Fatalf("%d postings, %d failures; want 6 and 0", len(res.Postings), len(res.Failures))
	}
	first := res.Postings[0]
	if first.ExternalID != "2054343" || first.Title != "Senior Back-end Developer" || first.Company != "Lemon.io" ||
		first.URL != "https://www.workingnomads.com/job/go/2054343/" || first.WorkMode != extract.Remote || !first.DescriptionHTML ||
		first.PostedAt == nil || first.PostedAt.Format(time.RFC3339) != "2026-11-27T16:15:47Z" {
		t.Errorf("first posting %+v", first)
	}
	if tech := extract.TechStack(first.Tags, first.Title, ""); !slices.Contains(tech, "Go") || !slices.Contains(tech, "C++") || !slices.Contains(tech, "Python") {
		t.Errorf("tech from the tags %q: %v", first.Tags, tech)
	}
	// Old jobs come with their date; the pipeline's 72-hour rule drops them.
	if last := res.Postings[5]; last.ExternalID != "1981017" || last.PostedAt == nil || last.PostedAt.Format(time.DateOnly) != "2026-10-29" {
		t.Errorf("last posting %+v", last)
	}
}

func TestRemoteScope(t *testing.T) {
	res, err := fetch(t, "exposed_jobs.json")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id       string
		kind     geo.ScopeKind
		allowsHU bool
		allowsUS bool
	}{
		{"2054343", geo.ScopeRegions, true, true},   // EU, India, Singapore, US, ...
		{"2032572", geo.ScopeWorldwide, true, true}, // Global
		{"2016531", geo.ScopeRegions, true, true},   // Europe, LATAM, APAC, the U.S., Canada
		{"2007975", geo.ScopeTimezones, true, false},
	}
	for _, tt := range tests {
		for _, p := range res.Postings {
			if p.ExternalID != tt.id {
				continue
			}
			s := extract.RemoteScope(p.RemoteText)
			if s.Kind != tt.kind || geo.ScopeAllows(s, "HU") != tt.allowsHU || geo.ScopeAllows(s, "US") != tt.allowsUS {
				t.Errorf("%s %q: scope %+v", tt.id, p.RemoteText, s)
			}
		}
	}
	var cet geo.Scope
	for _, p := range res.Postings {
		if p.ExternalID == "2007975" {
			cet = extract.RemoteScope(p.RemoteText)
		}
	}
	// "Time zone: CET (+/- 3 hours)" is UTC-2 to UTC+4.
	if cet.Timezone == nil || cet.Timezone.FromMinutes != -120 || cet.Timezone.ToMinutes != 240 {
		t.Errorf("CET ±3 h: %+v", cet.Timezone)
	}
}

func TestAChangedFeedIsAParseError(t *testing.T) {
	res, err := fetch(t, "changed.json")
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindFailed || e.Code != "parse" {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 0 {
		t.Errorf("%d postings from a changed feed", len(res.Postings))
	}
}

func TestRefusedIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	a := workingnomads.NewWithURL(srv.URL + "/api/exposed_jobs/")
	_, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Time{}))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_403" {
		t.Errorf("error %v", err)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := workingnomads.New().Info()
	if info.Key != "workingnomads" || info.Robots != sources.DocumentedAPI || info.MinInterval < 30*time.Minute || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
