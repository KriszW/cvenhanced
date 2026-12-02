package reextract_test

import (
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/reextract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// stored is a listing as an earlier release stored it, built from audited examples (AUDIT.md).
func stored() store.ListingFields {
	vienna := geo.Point{Lat: 48.2085, Lon: 16.3721}
	return store.ListingFields{
		Title:        "Chef de projet Senior",
		LocationText: "Vienna",
		Description: "<p class=\"css-k4eprn\">Gehalt: 1.500 Euro pro Monat (brutto).</p>\n" +
			"Hybrides Arbeiten möglich. Vollzeit. Our Vault of data.", //nolint:misspell // German
		WorkMode:       extract.Onsite,
		Seniority:      extract.Mid,
		EmploymentType: extract.EmploymentUnknown,
		Cities:         []extract.Place{{Name: "Vienna", Country: "AT", Point: &vienna}, {Name: "Österreich", Country: "AT"}},
		Countries:      []string{"AT"},
		RemoteScope:    geo.Scope{Kind: geo.ScopeUnknown},
		// Chef, Vault and CSS were read from the text by looser rules; Kotlin came from a tag.
		Tech: []string{"Chef", "Kotlin", "CSS", "Vault"},
	}
}

func TestDerive(t *testing.T) {
	got := reextract.Derive(stored())
	if !slices.Equal(got.Tech, []string{"Kotlin"}) {
		t.Errorf("tech %v, want [Kotlin]", got.Tech)
	}
	if got.Salary == nil || *got.Salary.Min != 150_000 || got.Salary.Currency != "EUR" || got.Salary.Period != "month" {
		t.Errorf("salary %+v", got.Salary)
	}
	// Known values may be the source's own: they stay. Unknown ones are read.
	if got.WorkMode != extract.Onsite || got.Seniority != extract.Mid || got.EmploymentType != extract.FullTime {
		t.Errorf("work mode %s, seniority %s, employment %s", got.WorkMode, got.Seniority, got.EmploymentType)
	}
	if len(got.Cities) != 1 || got.Cities[0].Name != "Vienna" || !slices.Equal(got.Countries, []string{"AT"}) {
		t.Errorf("places %+v %v", got.Cities, got.Countries)
	}
	if !slices.Equal(got.RequiredLanguages, []string{"de"}) {
		t.Errorf("required languages %v, want [de]", got.RequiredLanguages)
	}
	in := stored()
	if got.Title != in.Title || got.Description != in.Description || got.LocationText != in.LocationText {
		t.Error("the stored texts changed")
	}
	if again := reextract.Derive(got); len(reextract.ChangedFields(got, again)) != 0 {
		t.Errorf("a second pass changed %v", reextract.ChangedFields(got, again))
	}
	// A description trimmed by retention names nothing: the technologies and previously extracted
	// required languages stay.
	trimmed := stored()
	trimmed.Title, trimmed.Description, trimmed.RequiredLanguages = "Platform Engineer", "", []string{"de"}
	if got := reextract.Derive(trimmed); !slices.Equal(got.Tech, trimmed.Tech) || !slices.Equal(got.RequiredLanguages, []string{"de"}) {
		t.Errorf("trimmed listing: tech %v, langs %v", got.Tech, got.RequiredLanguages)
	}
}

func TestDeriveFillsUnknownsAndReadsTheScopeAgain(t *testing.T) {
	l := store.ListingFields{
		Title:       "Associate Software Engineer",
		Description: "Fully remote. Base salary: $110k–$130k USD.",
		WorkMode:    extract.Remote,
		Seniority:   extract.SeniorityUnknown,
		// As stored: a value is never empty.
		EmploymentType: extract.EmploymentUnknown,
		RemoteScope:    geo.Scope{Kind: geo.ScopeUnknown, Text: "EU only"},
	}
	got := reextract.Derive(l)
	if got.Seniority != extract.Junior || got.Salary == nil || *got.Salary.Max != 13_000_000 {
		t.Errorf("seniority %s, salary %+v", got.Seniority, got.Salary)
	}
	if got.RemoteScope.Kind != geo.ScopeRegions || !slices.Contains(got.RemoteScope.Regions, "EU") {
		t.Errorf("scope %+v", got.RemoteScope)
	}
	if fields := reextract.ChangedFields(l, got); !slices.Equal(fields, []string{"salary", "seniority", "remote_scope"}) {
		t.Errorf("changed %v", fields)
	}
}
