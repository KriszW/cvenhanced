package intake_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

func TestPrepareRefusesUnusablePostings(t *testing.T) {
	base := sources.RawPosting{ExternalID: "1", URL: "https://x.example/1", Title: "Go Developer"}
	for name, change := range map[string]func(*sources.RawPosting){
		"no id":    func(r *sources.RawPosting) { r.ExternalID = " " },
		"no url":   func(r *sources.RawPosting) { r.URL = "" },
		"long url": func(r *sources.RawPosting) { r.URL = "https://x.example/" + strings.Repeat("a", 2100) },
	} {
		raw := base
		change(&raw)
		if _, reason := intake.Prepare(raw); reason == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, reason := intake.Prepare(base); reason != "" {
		t.Errorf("a minimal posting was refused: %s", reason)
	}
	// Without a title the posting is prepared with none: Write marks it seen when it is stored and
	// refuses it otherwise.
	for _, title := range []string{"<b></b>", "(m/w/d)"} {
		raw := base
		raw.Title = title
		if p, reason := intake.Prepare(raw); reason != "" || p.Fields.Title != "" {
			t.Errorf("title %q: %q, %q", title, reason, p.Fields.Title)
		}
	}
}

func TestPrepareExtracts(t *testing.T) {
	posted := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	p, reason := intake.Prepare(sources.RawPosting{
		ExternalID: "42", URL: "https://x.example/42", Title: "Senior Backend Engineer (m/w/d) (Remote, EU)",
		Company: "Acme GmbH", PostedAt: &posted, Tags: []string{"golang"},
		Description: "<p>We build with Go, PostgreSQL &amp; Kafka. 100% remote.</p>", DescriptionHTML: true,
		SalaryText: "60.000 - 80.000 EUR brutto/Jahr",
	})
	if reason != "" {
		t.Fatal(reason)
	}
	f := p.Fields
	if f.Title != "Senior Backend Engineer (Remote, EU)" || f.CompanyKey != "acme" || f.TitleKey != "senior backend engineer" ||
		f.WorkMode != extract.Remote || f.Seniority != extract.Senior || f.Description != "We build with Go, PostgreSQL & Kafka. 100% remote." {
		t.Errorf("fields %+v", f)
	}
	if !slices.Equal(f.Tech, []string{"Go", "PostgreSQL", "Kafka"}) {
		t.Errorf("tech %v", f.Tech)
	}
	if f.RemoteScope.Kind != geo.ScopeRegions || !slices.Equal(f.RemoteScope.Regions, []string{"EU"}) || f.RemoteScope.Text != "Remote, EU" {
		t.Errorf("scope %+v (from the title)", f.RemoteScope)
	}
	if f.Salary == nil || *f.Salary.Min != 6_000_000 || f.Salary.Period != "year" || f.CityKey != "" {
		t.Errorf("salary %+v, city key %q", f.Salary, f.CityKey)
	}
	if p.PostedAt == nil || !p.PostedAt.Equal(posted) {
		t.Errorf("posted %v", p.PostedAt)
	}
}

func TestPrepareOnsiteKeepsTheCity(t *testing.T) {
	p, _ := intake.Prepare(sources.RawPosting{ExternalID: "1", URL: "https://x.example/1", Title: "Java Developer",
		Company: "Beta Kft.", LocationText: "Budapest, Magyarország", Description: "Irodai munkavégzés."})
	f := p.Fields
	if f.WorkMode != extract.Onsite || f.CityKey != "budapest" || len(f.Cities) != 1 || f.Cities[0].Point == nil ||
		!slices.Equal(f.Countries, []string{"HU"}) || f.RemoteScope.Kind != geo.ScopeUnknown {
		t.Errorf("fields %+v", f)
	}
}

func TestPrepareFillsFromJSONLD(t *testing.T) {
	p, reason := intake.Prepare(sources.RawPosting{ExternalID: "9", URL: "https://x.example/9", JSONLD: []byte(`{
		"@type": "JobPosting", "title": "Go Entwickler (m/w/d)", "description": "<p>Go &amp; Docker</p>",
		"datePosted": "2026-11-27", "employmentType": "FULL_TIME", "hiringOrganization": {"name": "Delta AG"},
		"jobLocation": {"address": {"addressLocality": "Graz", "addressCountry": "AT"}}}`)})
	if reason != "" {
		t.Fatal(reason)
	}
	f := p.Fields
	if f.Title != "Go Entwickler" || f.Company != "Delta AG" || f.EmploymentType != extract.FullTime || p.PostedAt == nil ||
		len(f.Cities) != 1 || f.Cities[0].Name != "Graz" || !slices.Contains(f.Tech, "Docker") {
		t.Errorf("fields %+v", f)
	}
}
