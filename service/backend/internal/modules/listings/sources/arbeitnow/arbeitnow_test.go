package arbeitnow_test

import (
	"context"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/arbeitnow"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

var pages = map[string]string{
	"/api?page=1": "page1.json",
	"/api?page=2": "page2.json",
	"/api?page=3": "page3.json",
}

func TestFetchPagesBackToTheCutoff(t *testing.T) {
	tests := []struct {
		name     string
		cutoff   time.Time
		seen     func(string) bool
		requests int
		postings int
	}{
		// Page 1's oldest job (1795825892) is after this cut-off, so is page 2's; page 3 is last.
		// The IT jobs of the 12 are 3 on page 1, 2 on page 2 and one on page 3 (a Microsoft
		// Dynamics 365 project manager: the dictionary names Dynamics 365).
		{"every page", time.Unix(1795800000, 0), nil, 3, 6},
		// Page 1 already reaches back past this cut-off.
		{"first page only", time.Unix(1795830000, 0), nil, 1, 3},
		// A page whose IT jobs were all seen before ends the run.
		{"seen page", time.Unix(1795800000, 0), func(string) bool { return true }, 1, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, count := sourcestest.Serve(t, pages)
			a := arbeitnow.NewWithURL(srv.URL + "/api")
			req := sourcestest.Request(a, tt.cutoff)
			if tt.seen != nil {
				req.Seen = tt.seen
			}
			res, err := a.Fetch(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if *count != tt.requests || len(res.Postings) != tt.postings {
				t.Errorf("%d requests, %d postings; want %d and %d", *count, len(res.Postings), tt.requests, tt.postings)
			}
		})
	}
}

func TestPostingFields(t *testing.T) {
	srv, _ := sourcestest.Serve(t, pages)
	a := arbeitnow.NewWithURL(srv.URL + "/api")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Unix(1795830000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	first := res.Postings[0]
	if first.ExternalID != "senior-backend-engineer-kotlin-cards-berlin-317120" || first.Company != "SumUp" ||
		first.LocationText != "Berlin, Germany" || first.WorkMode != "" || first.PostedAt == nil || first.PostedAt.Unix() != 1795851925 {
		t.Errorf("first posting %+v", first)
	}
	if tech := extract.TechStack(first.Tags, first.Title, extract.Text(first.Description, true)); len(tech) == 0 || tech[0] != "Kotlin" {
		t.Errorf("tech of %q: %v", first.Title, tech)
	}
}

func TestAnErrorKeepsWhatWasRead(t *testing.T) {
	srv, _ := sourcestest.Serve(t, map[string]string{"/api?page=1": "page1.json"}) // page 2 answers 404
	a := arbeitnow.NewWithURL(srv.URL + "/api")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Unix(1795800000, 0)))
	if e := sources.Classify(err); e == nil || e.Code != "http_404" {
		t.Errorf("error %v", err)
	}
	if len(res.Postings) != 3 {
		t.Errorf("%d postings kept, want page 1's 3 IT jobs", len(res.Postings))
	}
}

// live-page1.json is the API's first page as it answered on 2026-11-28 (300 jobs, descriptions
// cut to 200 characters): 106 of them are IT jobs, 194 are not.
func TestOnlyITJobsAreKept(t *testing.T) {
	srv, count := sourcestest.Serve(t, map[string]string{"/api?page=1": "live-page1.json"})
	a := arbeitnow.NewWithURL(srv.URL + "/api")
	res, err := a.Fetch(context.Background(), sourcestest.Request(a, time.Unix(1795772420, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if *count != 1 || len(res.Postings) != 106 || len(res.Failures) != 0 {
		t.Errorf("%d requests, %d postings, %d failures; want 1, 106 and 0", *count, len(res.Postings), len(res.Failures))
	}
	kept := map[string]bool{}
	for _, p := range res.Postings {
		kept[p.Title] = true
	}
	for title, want := range map[string]bool{
		"Senior Go Entwickler (m/w/d)":                        true,
		"Fachinformatiker Systemintegration (m/w/d)":          true,
		"Applikations-Entwickler – SAP Basis & Systembetrieb": true,
		"Administrateur systèmes et réseaux f/h":              true,
		"QA Engineer (EN)":                                    true,
		"Lead Architect – Digital Assets & Tokenization":      true, // its tag: Software Development
		"Kfz-Mechatroniker:in / Kfz-Mechaniker:in (m/w/d) – Campervan-Flotte Stuttgart/Karlsruhe/Heidelberg": false,
		"Senior Avionics System Engineer":                    false,
		"Senior Solutions Engineer - DACH":                   false,
		"Business Developer Junior Romandie – Healthtech":    false,
		"Teamleiter Jahresabschluss / Steuerberater (m/w/d)": false,
	} {
		if kept[title] != want {
			t.Errorf("%q kept: %v, want %v", title, kept[title], want)
		}
	}
	if p := res.Postings[0]; p.WorkMode != extract.Remote || p.ExternalID == "" {
		t.Errorf("first posting %+v, want the remote frontend job", p)
	}
}

func TestInfoFollowsTheTerms(t *testing.T) {
	info := arbeitnow.New().Info()
	if info.Key != "arbeitnow" || info.Robots != sources.DocumentedAPI || info.MinInterval < time.Hour || info.Attribution == "" {
		t.Errorf("info %+v", info)
	}
}
