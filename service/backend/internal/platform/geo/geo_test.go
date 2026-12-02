package geo_test

import (
	"math"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"Kraków":          "krakow",
		"GYŐR":            "gyor",
		"Wr. Neustadt":    "wr neustadt",
		"Baden-Baden":     "baden baden",
		"Großwarasdorf":   "grosswarasdorf",
		"Łódź":            "lodz",
		"  São   Paulo  ": "sao paulo",
		"Zürich":          "zurich",
	} {
		if got := geo.Fold(in); got != want {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLookupCountry(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"Hungary", "HU", true}, {"Magyarország", "HU", true}, {"magyarorszag", "HU", true}, {"Ungarn", "HU", true},
		{"Austria", "AT", true}, {"Ausztria", "AT", true}, {"Österreich", "AT", true},
		{"Germany", "DE", true}, {"Németország", "DE", true}, {"Deutschland", "DE", true},
		{"Poland", "PL", true}, {"Polska", "PL", true}, {"Lengyelország", "PL", true},
		{"USA", "US", true}, {"United States", "US", true}, {"Egyesült Államok", "US", true}, {"US", "US", true},
		{"UK", "GB", true}, {"United Kingdom", "GB", true}, {"England", "GB", true},
		{"Czech Republic", "CZ", true}, {"Czechia", "CZ", true}, {"Csehország", "CZ", true},
		{"DEU", "DE", true}, {"HU", "HU", true},
		{"us", "", false}, {"in", "", false}, {"Atlantis", "", false}, {"", "", false},
	}
	for _, tt := range tests {
		got, ok := geo.LookupCountry(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("LookupCountry(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
	hu, ok := geo.CountryByCode("HU")
	if !ok || hu.NameEN != "Hungary" || hu.NameHU != "Magyarország" || hu.NameDE != "Ungarn" || hu.TZMinMinutes != 60 {
		t.Errorf("HU = %+v", hu)
	}
}

func TestRegions(t *testing.T) {
	tests := []struct {
		name    string
		region  string
		country string
		want    bool
	}{
		{"Europe", geo.RegionEurope, "HU", true},
		{"EU", geo.RegionEU, "HU", true},
		{"EU", geo.RegionEU, "GB", false},
		{"EU", geo.RegionEU, "CH", false},
		{"EEA", geo.RegionEEA, "NO", true},
		{"EMEA", geo.RegionEMEA, "HU", true},
		{"EMEA", geo.RegionEMEA, "AE", true},
		{"EMEA", geo.RegionEMEA, "NG", true},
		{"EMEA", geo.RegionEMEA, "US", false},
		{"Americas", geo.RegionAmericas, "BR", true},
		{"North America", geo.RegionNorthAm, "CA", true},
		{"North America", geo.RegionNorthAm, "HU", false},
		{"LATAM", geo.RegionLATAM, "MX", true},
		{"LATAM", geo.RegionLATAM, "US", false},
		{"APAC", geo.RegionAPAC, "AU", true},
		{"APAC", geo.RegionAPAC, "IN", true},
		{"APAC", geo.RegionAPAC, "AE", false},
		{"UK & Ireland", geo.RegionUKIreland, "IE", true},
		{"DACH", geo.RegionDACH, "AT", true},
		{"DACH", geo.RegionDACH, "HU", false},
		{"CEE", geo.RegionCEE, "HU", true},
		{"CEE", geo.RegionCEE, "DE", false},
	}
	for _, tt := range tests {
		code, ok := geo.LookupRegion(tt.name)
		if !ok || code != tt.region {
			t.Errorf("LookupRegion(%q) = %q, %v; want %q", tt.name, code, ok, tt.region)
		}
		if got := geo.InRegion(tt.region, tt.country); got != tt.want {
			t.Errorf("InRegion(%s, %s) = %v, want %v", tt.region, tt.country, got, tt.want)
		}
	}
	for _, name := range []string{"Közép-Európa", "Europäische Union", "Latin America", "Scandinavia", "European timezones"} {
		if _, ok := geo.LookupRegion(name); !ok {
			t.Errorf("LookupRegion(%q) found nothing", name)
		}
	}
	if _, ok := geo.LookupRegion("Budapest"); ok {
		t.Error("Budapest is not a region")
	}
}

func TestScopeAllows(t *testing.T) {
	tz := func(from, to int) *geo.TimezoneRange { return &geo.TimezoneRange{FromMinutes: from, ToMinutes: to} }
	tests := []struct {
		name    string
		scope   geo.Scope
		country string
		want    bool
	}{
		{"worldwide", geo.Scope{Kind: geo.ScopeWorldwide}, "HU", true},
		{"unknown", geo.Scope{Kind: geo.ScopeUnknown}, "HU", true},
		{"EMEA allows HU", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{geo.RegionEMEA}}, "HU", true},
		{"Europe allows HU", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{geo.RegionEurope}}, "HU", true},
		{"LATAM refuses HU", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{geo.RegionLATAM}}, "HU", false},
		{"US only refuses HU", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"US"}}, "HU", false},
		{"US/Canada refuses HU", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"CA", "US"}}, "HU", false},
		{"Germany refuses HU", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"DE"}}, "HU", false},
		{"Hungary allows HU", geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"HU"}}, "HU", true},
		{"UTC-2..+3 allows HU", geo.Scope{Kind: geo.ScopeTimezones, Timezone: tz(-120, 180)}, "HU", true},
		{"UTC-8..-5 refuses HU", geo.Scope{Kind: geo.ScopeTimezones, Timezone: tz(-480, -300)}, "HU", false},
		{"UTC-8..-5 allows US", geo.Scope{Kind: geo.ScopeTimezones, Timezone: tz(-480, -300)}, "US", true},
		{"regions or countries", geo.Scope{Kind: geo.ScopeRegions, Regions: []string{geo.RegionLATAM}, Countries: []string{"HU"}}, "HU", true},
	}
	for _, tt := range tests {
		if got := geo.ScopeAllows(tt.scope, tt.country); got != tt.want {
			t.Errorf("%s: ScopeAllows = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestScopeNormalized(t *testing.T) {
	s := geo.Scope{Countries: []string{"US", "CA", "US"}, Text: "US/Canada"}.Normalized()
	if s.Kind != geo.ScopeCountries || len(s.Countries) != 2 || s.Countries[0] != "CA" {
		t.Errorf("got %+v", s)
	}
	if s := (geo.Scope{}).Normalized(); s.Kind != geo.ScopeUnknown {
		t.Errorf("empty scope is %q", s.Kind)
	}
	if s := (geo.Scope{Kind: geo.ScopeWorldwide, Countries: []string{"US"}}).Normalized(); s.Kind != geo.ScopeWorldwide || s.Countries != nil {
		t.Errorf("worldwide keeps %+v", s)
	}
}

func TestLookupCity(t *testing.T) {
	tests := []struct {
		name, hint, want, country string
	}{
		{"Vienna", "", "Vienna", "AT"},
		{"Wien", "", "Vienna", "AT"},
		{"Bécs", "", "Vienna", "AT"},
		{"becs", "AT", "Vienna", "AT"},
		{"Budapest", "", "Budapest", "HU"},
		{"Sopron", "", "Sopron", "HU"},
		{"Ödenburg", "", "Sopron", "HU"},
		{"Eisenstadt", "", "Eisenstadt", "AT"},
		{"Kismarton", "", "Eisenstadt", "AT"},
		{"Győr", "", "Győr", "HU"},
		{"Gyor", "", "Győr", "HU"},
		{"Warszawa", "", "Warsaw", "PL"},
		{"Warsaw", "PL", "Warsaw", "PL"},
		{"Krakow", "", "Kraków", "PL"},
		{"Praha", "", "Prague", "CZ"},
		{"Pozsony", "", "Bratislava", "SK"},
		{"München", "", "Munich", "DE"},
		{"Zurich", "", "Zürich", "CH"},
		{"New York", "", "New York City", "US"},
		{"London", "", "London", "GB"},
	}
	for _, tt := range tests {
		c, ok := geo.LookupCity(tt.name, tt.hint)
		if !ok || c.Name != tt.want || c.Country != tt.country {
			t.Errorf("LookupCity(%q, %q) = %+v, %v; want %s, %s", tt.name, tt.hint, c, ok, tt.want, tt.country)
		}
	}
	if _, ok := geo.LookupCity("Vienna", "US"); ok {
		t.Error("Vienna with hint US found a place: the gazetteer has no American Vienna")
	}
	if _, ok := geo.LookupCity("Nowhere Town", ""); ok {
		t.Error("an unknown name was found")
	}
	var hu, at int
	for _, c := range geo.Cities() {
		switch c.Country {
		case "HU":
			hu++
		case "AT":
			at++
		}
	}
	if hu < 200 || at < 120 {
		t.Errorf("the gazetteer has %d Hungarian and %d Austrian places; want every town above about 5,000", hu, at)
	}
}

func TestDistanceKm(t *testing.T) {
	city := func(name string) geo.Point {
		c, ok := geo.LookupCity(name, "")
		if !ok {
			t.Fatalf("%s not found", name)
		}
		return c.Point
	}
	tests := []struct {
		a, b     string
		min, max float64
	}{
		{"Sopron", "Eisenstadt", 10, 20},
		{"Budapest", "Vienna", 205, 220},
		{"Sopron", "Vienna", 55, 65},
		{"Budapest", "Budapest", 0, 0.001},
	}
	for _, tt := range tests {
		d := geo.DistanceKm(city(tt.a), city(tt.b))
		if d < tt.min || d > tt.max || math.IsNaN(d) {
			t.Errorf("%s-%s = %.1f km, want %v..%v", tt.a, tt.b, d, tt.min, tt.max)
		}
	}
	if d := geo.DistanceKm(city("Eisenstadt"), city("Sopron")); d > 40 {
		t.Errorf("Eisenstadt is %.1f km from Sopron; A-13 counts it within 40 km", d)
	}
}
