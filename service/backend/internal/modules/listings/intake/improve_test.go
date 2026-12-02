package intake_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

func amount(v int64) *int64 { return &v }

var (
	posted    = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	reposted  = time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)
	firstSeen = time.Date(2026, 11, 28, 6, 0, 0, 0, time.UTC)
	seenNow   = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	budapest  = extract.Place{Name: "Budapest", Country: "HU"}
	vienna    = extract.Place{Name: "Vienna", Country: "AT"}
)

// improveField is one field of a listing for the update rule: a rich value, another value as rich,
// a poorer but not empty value (nil when the field has none) and the empty or unknown value.
type improveField struct {
	name                       string
	rich, other, poorer, empty func(*store.ListingFields)
	get                        func(store.ListingFields) any
}

var improveFields = []improveField{
	{
		name:   "posting date",
		rich:   func(f *store.ListingFields) { f.PostedAt, f.PostedAtEstimated = posted, false },
		other:  func(f *store.ListingFields) { f.PostedAt, f.PostedAtEstimated = reposted, false },
		poorer: nil,
		// Estimated: the stored one is the first-seen time, an incoming one the time of this run
		// (incomingDate).
		empty: func(f *store.ListingFields) { f.PostedAt, f.PostedAtEstimated = firstSeen, true },
		get:   func(f store.ListingFields) any { return [2]any{f.PostedAt, f.PostedAtEstimated} },
	},
	{
		name:  "title",
		rich:  func(f *store.ListingFields) { f.Title = "Senior Go Engineer" },
		other: func(f *store.ListingFields) { f.Title = "Senior Go Engineer (Kotlin too)" },
		empty: func(f *store.ListingFields) { f.Title = "" },
		get:   func(f store.ListingFields) any { return f.Title },
	},
	{
		name:  "company",
		rich:  func(f *store.ListingFields) { f.Company = "Acme Kft." },
		other: func(f *store.ListingFields) { f.Company = "ACME" },
		empty: func(f *store.ListingFields) { f.Company = "" },
		get:   func(f store.ListingFields) any { return f.Company },
	},
	{
		name:   "description",
		rich:   func(f *store.ListingFields) { f.Description = "We build services in Go and PostgreSQL." },
		other:  func(f *store.ListingFields) { f.Description = "We build services in Go and PostgreSQL!" },
		poorer: func(f *store.ListingFields) { f.Description = "Hybrid, 2 days" },
		empty:  func(f *store.ListingFields) { f.Description = "" },
		get:    func(f store.ListingFields) any { return f.Description },
	},
	{
		name:   "tech",
		rich:   func(f *store.ListingFields) { f.Tech = []string{"Go", "PostgreSQL", "Kafka"} },
		other:  func(f *store.ListingFields) { f.Tech = []string{"Go", "PostgreSQL", "Kotlin"} },
		poorer: func(f *store.ListingFields) { f.Tech = []string{"Go"} },
		empty:  func(f *store.ListingFields) { f.Tech = nil },
		get:    func(f store.ListingFields) any { return f.Tech },
	},
	{
		name:   "places",
		rich:   func(f *store.ListingFields) { f.Cities, f.Countries = []extract.Place{budapest}, []string{"HU"} },
		other:  func(f *store.ListingFields) { f.Cities, f.Countries = []extract.Place{vienna}, []string{"AT"} },
		poorer: func(f *store.ListingFields) { f.Cities, f.Countries = nil, []string{"HU"} },
		empty:  func(f *store.ListingFields) { f.Cities, f.Countries = nil, nil },
		get:    func(f store.ListingFields) any { return [2]any{f.Cities, f.Countries} },
	},
	{
		name:  "location text",
		rich:  func(f *store.ListingFields) { f.LocationText = "Budapest, Hungary" },
		other: func(f *store.ListingFields) { f.LocationText = "Budapest XIII." },
		empty: func(f *store.ListingFields) { f.LocationText = "" },
		get:   func(f store.ListingFields) any { return f.LocationText },
	},
	{
		name:  "work mode",
		rich:  func(f *store.ListingFields) { f.WorkMode = extract.Hybrid },
		other: func(f *store.ListingFields) { f.WorkMode = extract.Onsite },
		empty: func(f *store.ListingFields) { f.WorkMode = extract.WorkModeUnknown },
		get:   func(f store.ListingFields) any { return f.WorkMode },
	},
	{
		name: "remote scope",
		rich: func(f *store.ListingFields) {
			f.RemoteScope = geo.Scope{Kind: geo.ScopeRegions, Regions: []string{"EU"}, Text: "EU only"}
		},
		other: func(f *store.ListingFields) { f.RemoteScope = geo.Scope{Kind: geo.ScopeWorldwide, Text: "Anywhere"} },
		empty: func(f *store.ListingFields) { f.RemoteScope = geo.Scope{Kind: geo.ScopeUnknown} },
		get:   func(f store.ListingFields) any { return f.RemoteScope },
	},
	{
		name:  "seniority",
		rich:  func(f *store.ListingFields) { f.Seniority = extract.Senior },
		other: func(f *store.ListingFields) { f.Seniority = extract.Lead },
		empty: func(f *store.ListingFields) { f.Seniority = extract.SeniorityUnknown },
		get:   func(f store.ListingFields) any { return f.Seniority },
	},
	{
		name:  "employment type",
		rich:  func(f *store.ListingFields) { f.EmploymentType = extract.FullTime },
		other: func(f *store.ListingFields) { f.EmploymentType = extract.B2B },
		empty: func(f *store.ListingFields) { f.EmploymentType = extract.EmploymentUnknown },
		get:   func(f store.ListingFields) any { return f.EmploymentType },
	},
	{
		name: "salary",
		rich: func(f *store.ListingFields) {
			f.Salary = &extract.Salary{Min: amount(6_000_000), Max: amount(8_000_000), Currency: "EUR", Period: extract.PerYear}
		},
		other: func(f *store.ListingFields) {
			f.Salary = &extract.Salary{Min: amount(6_500_000), Max: amount(8_500_000), Currency: "EUR", Period: extract.PerYear}
		},
		poorer: func(f *store.ListingFields) {
			f.Salary = &extract.Salary{Min: amount(6_000_000), Currency: "EUR", Period: extract.PerYear}
		},
		empty: func(f *store.ListingFields) { f.Salary = nil },
		get:   func(f store.ListingFields) any { return f.Salary },
	},
	{
		name:  "salary text",
		rich:  func(f *store.ListingFields) { f.SalaryText = "60–80k EUR/year" },
		other: func(f *store.ListingFields) { f.SalaryText = "65–85k EUR/year" },
		empty: func(f *store.ListingFields) { f.SalaryText = "" },
		get:   func(f store.ListingFields) any { return f.SalaryText },
	},
}

// The update rule, field by field: an update never makes a listing worse (an empty, unknown,
// poorer or estimated value never replaces a known one), a richer value improves it from any
// source, and an equally rich one replaces it only from the listing's origin source.
func TestImproveNeverMakesAListingWorse(t *testing.T) {
	type rule struct {
		name       string
		stored, in string // rich, other, poorer, empty
		fromOrigin bool
		want       string // "stored" or "in"
	}
	rules := []rule{
		{"origin source without the field", "rich", "empty", true, "stored"},
		{"another source without the field", "rich", "empty", false, "stored"},
		{"origin source with less", "rich", "poorer", true, "stored"},
		{"another source with less", "rich", "poorer", false, "stored"},
		{"origin source with an equal value", "rich", "other", true, "in"},
		{"another source with an equal value", "rich", "other", false, "stored"},
		{"origin source fills a gap", "empty", "rich", true, "in"},
		{"another source fills a gap (dedupe)", "empty", "rich", false, "in"},
		{"origin source with more", "poorer", "rich", true, "in"},
		{"another source with more (dedupe)", "poorer", "rich", false, "in"},
		{"nothing on either side", "empty", "empty", true, "stored"},
	}
	for _, fd := range improveFields {
		values := map[string]func(*store.ListingFields){"rich": fd.rich, "other": fd.other, "poorer": fd.poorer, "empty": fd.empty}
		for _, r := range rules {
			if values[r.stored] == nil || values[r.in] == nil {
				continue
			}
			t.Run(fd.name+"/"+r.name, func(t *testing.T) {
				stored, in := listingWithEverything(), listingWithEverything()
				values[r.stored](&stored)
				values[r.in](&in)
				in.PostedAt, in.PostedAtEstimated = incomingDate(fd, r.in, in)
				got := intake.Improve(stored, in, r.fromOrigin)
				want := stored
				if r.want == "in" {
					want = in
				}
				if !reflect.DeepEqual(fd.get(got), fd.get(want)) {
					t.Errorf("%s = %v, want the %s value %v", fd.name, fd.get(got), r.want, fd.get(want))
				}
			})
		}
	}
}

// incomingDate is the incoming posting's date: for the date field as the case set it (an estimate
// is the time of this run), for the other fields a real, different date (it must not matter).
func incomingDate(fd improveField, value string, in store.ListingFields) (time.Time, bool) {
	switch {
	case fd.name != "posting date":
		return reposted, false
	case value == "empty":
		return seenNow, true
	}
	return in.PostedAt, in.PostedAtEstimated
}

// listingWithEverything has every field known, the dedupe keys set.
func listingWithEverything() store.ListingFields {
	f := store.ListingFields{TitleKey: "senior go engineer", CompanyKey: "acme", CityKey: "budapest"}
	for _, fd := range improveFields {
		fd.rich(&f)
	}
	return f
}

// The dedupe keys never change with an update (they decide which listing a posting belongs to).
func TestImproveKeepsTheDedupeKeys(t *testing.T) {
	stored := listingWithEverything()
	in := listingWithEverything()
	in.TitleKey, in.CompanyKey, in.CityKey = "other", "other", "other"
	got := intake.Improve(stored, in, true)
	if got.TitleKey != stored.TitleKey || got.CompanyKey != stored.CompanyKey || got.CityKey != stored.CityKey {
		t.Errorf("keys %q %q %q", got.TitleKey, got.CompanyKey, got.CityKey)
	}
}
