package geo

import (
	"slices"
	"sort"
)

// ScopeKind says what a remote listing's restriction is made of.
type ScopeKind string

// Scope kinds. A scope that names regions and countries together is of kind regions; one that
// names only countries is countries; only a time-zone band, timezones.
const (
	ScopeWorldwide ScopeKind = "worldwide"
	ScopeRegions   ScopeKind = "regions"
	ScopeCountries ScopeKind = "countries"
	ScopeTimezones ScopeKind = "timezones"
	ScopeUnknown   ScopeKind = "unknown"
)

// TimezoneRange is a band of UTC offsets in minutes, both ends inclusive (UTC-2 to UTC+3 is
// -120 to 180).
type TimezoneRange struct {
	FromMinutes int `json:"from_minutes"`
	ToMinutes   int `json:"to_minutes"`
}

// Scope is where a remote listing may be worked from (A-01): anywhere, a set of regions and
// countries, a band of time zones, or not known; Text keeps what the source wrote.
type Scope struct {
	Kind      ScopeKind      `json:"kind"`
	Regions   []string       `json:"regions,omitempty"`
	Countries []string       `json:"countries,omitempty"`
	Timezone  *TimezoneRange `json:"timezone,omitempty"`
	Text      string         `json:"text,omitempty"`
}

// Normalized sorts and dedupes the scope's regions and countries and sets its kind from what it
// holds; a worldwide scope keeps no regions or countries.
func (s Scope) Normalized() Scope {
	out := Scope{Text: s.Text, Timezone: s.Timezone}
	if s.Kind == ScopeWorldwide {
		out.Kind = ScopeWorldwide
		out.Timezone = nil
		return out
	}
	out.Regions = sortedUnique(s.Regions)
	out.Countries = sortedUnique(s.Countries)
	switch {
	case len(out.Regions) > 0:
		out.Kind = ScopeRegions
	case len(out.Countries) > 0:
		out.Kind = ScopeCountries
	case out.Timezone != nil:
		out.Kind = ScopeTimezones
	default:
		out.Kind = ScopeUnknown
	}
	return out
}

func sortedUnique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := append([]string(nil), in...)
	sort.Strings(out)
	return slices.Compact(out)
}

// ScopeAllows reports whether someone in the country (alpha-2) may take a remote job with this
// scope (D-10): a worldwide or unknown scope allows everyone; otherwise the country must be one
// of the scope's countries, belong to one of its regions, or have a standard UTC offset inside
// its time-zone band.
func ScopeAllows(s Scope, country string) bool {
	switch s.Kind {
	case ScopeWorldwide, ScopeUnknown, "":
		return true
	}
	if slices.Contains(s.Countries, country) {
		return true
	}
	for _, r := range s.Regions {
		if InRegion(r, country) {
			return true
		}
	}
	if s.Timezone != nil {
		if c, ok := CountryByCode(country); ok {
			return c.TZMaxMinutes >= s.Timezone.FromMinutes && c.TZMinMinutes <= s.Timezone.ToMinutes
		}
	}
	return false
}
