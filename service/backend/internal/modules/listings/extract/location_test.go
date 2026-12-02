package extract_test

import (
	"slices"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

func TestLocate(t *testing.T) {
	tests := []struct {
		name               string
		text               string
		cities, countries  []string
		wantCities         []string
		wantCountries      []string
		wantPointsResolved bool
	}{
		{"city, country", "Budapest, Hungary", nil, nil, []string{"Budapest"}, []string{"HU"}, true},
		{"HU names", "Budapest, Magyarország", nil, nil, []string{"Budapest"}, []string{"HU"}, true},
		{"DE names", "Wien, Österreich", nil, nil, []string{"Vienna"}, []string{"AT"}, true},
		{"Vienna alone", "Vienna", nil, nil, []string{"Vienna"}, []string{"AT"}, true},
		{"Bécs", "Bécs", nil, nil, []string{"Vienna"}, []string{"AT"}, true},
		{"Warszawa", "Warszawa, Polska", nil, nil, []string{"Warsaw"}, []string{"PL"}, true},
		{"Kraków without accent", "Krakow, Poland", nil, nil, []string{"Kraków"}, []string{"PL"}, true},
		{"Praha", "Praha", nil, nil, []string{"Prague"}, []string{"CZ"}, true},
		{"several cities", "Berlin / München / Hamburg", nil, nil, []string{"Berlin", "Munich", "Hamburg"}, []string{"DE"}, true},
		{"remote prefix", "Remote - Poland", nil, nil, nil, []string{"PL"}, false},
		{"remote in", "Remote in Germany", nil, nil, nil, []string{"DE"}, false},
		{"US state", "Austin, TX", nil, nil, nil, []string{"US"}, false},
		{"DE as country code", "Berlin, DE", nil, nil, []string{"Berlin"}, []string{"DE"}, true},
		{"source fields", "", []string{"Sopron"}, []string{"Hungary"}, []string{"Sopron"}, []string{"HU"}, true},
		{"source city unknown", "", []string{"Kleinkleckersdorf"}, []string{"AT"}, []string{"Kleinkleckersdorf"}, []string{"AT"}, false},
		{"Eisenstadt Burgenland", "Eisenstadt, Burgenland, Austria", nil, nil, []string{"Eisenstadt"}, []string{"AT"}, true},
		{"region is no place", "Europe", nil, nil, nil, nil, false},
		{"worldwide", "Worldwide", nil, nil, nil, nil, false},
		{"Budapest district", "Budapest, XI. kerület", nil, nil, []string{"Budapest"}, []string{"HU"}, true},
		// The audit of 2026-11-28: a source gave the country as a second city.
		{"country as a source city", "Vienna", []string{"Vienna", "Österreich"}, nil, []string{"Vienna"}, []string{"AT"}, true},
		{"city named like its country", "", []string{"Luxembourg"}, nil, []string{"Luxembourg"}, []string{"LU"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc := extract.Locate(tt.text, tt.cities, tt.countries)
			var names []string
			for _, c := range loc.Cities {
				names = append(names, c.Name)
				if tt.wantPointsResolved && c.Point == nil {
					t.Errorf("%s has no coordinates", c.Name)
				}
			}
			if !slices.Equal(names, tt.wantCities) {
				t.Errorf("cities %v, want %v", names, tt.wantCities)
			}
			if !slices.Equal(loc.Countries, tt.wantCountries) {
				t.Errorf("countries %v, want %v", loc.Countries, tt.wantCountries)
			}
		})
	}
}

func TestRemoteScope(t *testing.T) {
	tz := func(from, to int) *geo.TimezoneRange { return &geo.TimezoneRange{FromMinutes: from, ToMinutes: to} }
	tests := []struct {
		text      string
		kind      geo.ScopeKind
		regions   []string
		countries []string
		timezone  *geo.TimezoneRange
	}{
		{"Anywhere", geo.ScopeWorldwide, nil, nil, nil},
		{"Worldwide", geo.ScopeWorldwide, nil, nil, nil},
		{"🌏 Worldwide", geo.ScopeWorldwide, nil, nil, nil},
		{"Remote (Europe)", geo.ScopeRegions, []string{"EUROPE"}, nil, nil},
		{"EU only", geo.ScopeRegions, []string{"EU"}, nil, nil},
		{"USA only", geo.ScopeCountries, nil, []string{"US"}, nil},
		{"US/Canada", geo.ScopeCountries, nil, []string{"CA", "US"}, nil},
		{"Canada Only", geo.ScopeCountries, nil, []string{"CA"}, nil},
		{"UTC-2 to UTC+3", geo.ScopeTimezones, nil, nil, tz(-120, 180)},
		{"UTC-2 to +3", geo.ScopeTimezones, nil, nil, tz(-120, 180)},
		{"CET ±2h", geo.ScopeTimezones, nil, nil, tz(-60, 180)},
		{"CET +/- 2 hours", geo.ScopeTimezones, nil, nil, tz(-60, 180)},
		{"CET", geo.ScopeTimezones, nil, nil, tz(0, 120)},
		{"GMT+1", geo.ScopeTimezones, nil, nil, tz(0, 120)},
		{"EST to PST", geo.ScopeTimezones, nil, nil, tz(-480, -300)},
		{"Remote in Germany", geo.ScopeCountries, nil, []string{"DE"}, nil},
		{"Remote - Poland", geo.ScopeCountries, nil, []string{"PL"}, nil},
		{"Europe, EMEA, Germany, European timezones", geo.ScopeRegions, []string{"EMEA", "EUROPE"}, []string{"DE"}, nil},
		{"Americas", geo.ScopeRegions, []string{"AMERICAS"}, nil, nil},
		{"North America", geo.ScopeRegions, []string{"NORTH_AMERICA"}, nil, nil},
		{"LATAM", geo.ScopeRegions, []string{"LATAM"}, nil, nil},
		{"APAC", geo.ScopeRegions, []string{"APAC"}, nil, nil},
		{"UK & Ireland", geo.ScopeRegions, []string{"UK_IRELAND"}, nil, nil},
		{"DACH", geo.ScopeRegions, []string{"DACH"}, nil, nil},
		{"CEE", geo.ScopeRegions, []string{"CEE"}, nil, nil},
		{"Anywhere in Europe", geo.ScopeRegions, []string{"EUROPE"}, nil, nil},
		{"Worldwide (excluding US)", geo.ScopeWorldwide, nil, nil, nil},
		{"Europe (CET timezone)", geo.ScopeRegions, []string{"EUROPE"}, nil, tz(0, 120)},
		{"Távmunka Magyarországról", geo.ScopeUnknown, nil, nil, nil},
		{"Magyarország", geo.ScopeCountries, nil, []string{"HU"}, nil},
		{"Nur Deutschland", geo.ScopeCountries, nil, []string{"DE"}, nil},
		{"Remote", geo.ScopeUnknown, nil, nil, nil},
		{"", geo.ScopeUnknown, nil, nil, nil},
		{"Portugal (PT)", geo.ScopeCountries, nil, []string{"PT"}, nil},
	}
	for _, tt := range tests {
		s := extract.RemoteScope(tt.text)
		ok := s.Kind == tt.kind && slices.Equal(s.Regions, tt.regions) && slices.Equal(s.Countries, tt.countries) &&
			(s.Timezone == nil) == (tt.timezone == nil) && (s.Timezone == nil || *s.Timezone == *tt.timezone)
		if !ok {
			t.Errorf("RemoteScope(%q) = %+v (tz %v), want %s %v %v %v", tt.text, s, s.Timezone, tt.kind, tt.regions, tt.countries, tt.timezone)
		}
		if tt.text != "" && s.Text != tt.text {
			t.Errorf("RemoteScope(%q) lost the text: %q", tt.text, s.Text)
		}
	}
	if !geo.ScopeAllows(extract.RemoteScope("EMEA"), "HU") || geo.ScopeAllows(extract.RemoteScope("USA only"), "HU") ||
		!geo.ScopeAllows(extract.RemoteScope("CET ±2h"), "HU") {
		t.Error("ScopeAllows disagrees with the parsed scopes")
	}
}
