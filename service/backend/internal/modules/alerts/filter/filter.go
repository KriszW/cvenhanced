// Package filter is the alert filter (D-09, D-10, D-11, D-26, A-13): what it holds, its defaults,
// its validation against the gazetteer, and the rule that decides whether a newly discovered
// listing is notified. Pure functions, no database.
package filter

import (
	"slices"
	"strconv"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/lang"
)

// Limits of a filter (the API contract says the same).
const (
	MaxSkills           = 50
	MaxSkillRunes       = 100
	MaxExclusions       = 50
	MaxExclusionRunes   = 100
	MaxAllowedLanguages = 30
	MaxAreas            = 20
	MaxRemoteCountries  = 50
	MinSkillOverlapMin  = 1
	MinSkillOverlapMax  = 20
)

// Seniorities and work modes a filter may name.
var (
	Seniorities = []string{"intern", "junior", "mid", "senior", "lead"}
	WorkModes   = []string{"remote", "hybrid", "onsite"}
)

// Area is a place where hybrid and onsite listings may be (A-13). Point is the city's position,
// resolved through the gazetteer when the filter is stored.
type Area struct {
	Label    string    `json:"label"`
	City     string    `json:"city"`
	Country  string    `json:"country"`
	RadiusKm int       `json:"radius_km"`
	Point    geo.Point `json:"point"`
}

// Filter is the stored alert filter. When Skills is empty, matching falls back to the search
// profile's terms (read through the listings contract, D-26). When Skills is non-empty, a listing
// must match at least min(MinSkillOverlap, len(Skills)) of those skills. AllowedLanguages lists
// the spoken languages the user speaks (ISO 639-1); empty allows any language.
type Filter struct {
	Skills           []string `json:"skills"`
	MinSkillOverlap  int      `json:"min_skill_overlap"`
	Exclusions       []string `json:"exclusions"`
	AllowedLanguages []string `json:"allowed_languages"`
	// Seniorities: empty means any.
	Seniorities     []string `json:"seniorities"`
	WorkModes       []string `json:"work_modes"`
	Areas           []Area   `json:"areas"`
	RemoteCountries []string `json:"remote_countries"`
	// Delivery is how matches reach Discord (A-18 item 5); stored with the filter, not part of the
	// rule.
	Delivery Delivery `json:"delivery"`
}

// Defaults is the filter before the user changes it (D-09, D-10, A-13): no explicit skill gate
// (uses search profile), skill overlap 2, no exclusions, any language, any seniority, every work
// mode, Budapest 40 km, Vienna 50 km, Sopron 40 km, remote work from Hungary.
func Defaults() Filter {
	return Filter{
		Skills:           []string{},
		MinSkillOverlap:  2,
		Exclusions:       []string{},
		AllowedLanguages: []string{},
		Seniorities:      []string{},
		WorkModes:        slices.Clone(WorkModes),
		Areas: []Area{
			{Label: "Budapest", City: "Budapest", Country: "HU", RadiusKm: 40},
			{Label: "Vienna", City: "Vienna", Country: "AT", RadiusKm: 50},
			{Label: "Sopron", City: "Sopron", Country: "HU", RadiusKm: 40},
		},
		RemoteCountries: []string{"HU"},
		Delivery:        DefaultDelivery(),
	}
}

// Problem says what is wrong with a filter: Field names the body field (body.areas.1.city).
type Problem struct {
	Field string
	// Kind: "unknown_city", "unknown_country", "unknown_language", "unknown_time_zone",
	// "not_allowed", "too_long", "too_many", "out_of_range".
	Kind string
}

func (p *Problem) Error() string { return p.Field + ": " + p.Kind }

// Normalize trims and dedupes the lists (skills and exclusions without regard to case, the first
// wins), validates language codes and country codes, and resolves every area's city through the
// gazetteer. It returns the first problem found.
func Normalize(f Filter) (Filter, error) {
	out := Filter{
		Skills:           []string{},
		MinSkillOverlap:  f.MinSkillOverlap,
		Exclusions:       []string{},
		AllowedLanguages: []string{},
		Seniorities:      []string{},
		WorkModes:        []string{},
		Areas:            []Area{},
		RemoteCountries:  []string{},
	}
	delivery, err := NormalizeDelivery(f.Delivery)
	if err != nil {
		return Filter{}, err
	}
	out.Delivery = delivery
	if f.MinSkillOverlap < MinSkillOverlapMin || f.MinSkillOverlap > MinSkillOverlapMax {
		return Filter{}, &Problem{Field: "body.min_skill_overlap", Kind: "out_of_range"}
	}
	seenSkills := map[string]bool{}
	for _, s := range f.Skills {
		s = strings.Join(strings.Fields(s), " ")
		key := strings.ToLower(s)
		if key == "" || seenSkills[key] {
			continue
		}
		if len([]rune(s)) > MaxSkillRunes {
			return Filter{}, &Problem{Field: "body.skills", Kind: "too_long"}
		}
		seenSkills[key] = true
		out.Skills = append(out.Skills, s)
	}
	if len(out.Skills) > MaxSkills {
		return Filter{}, &Problem{Field: "body.skills", Kind: "too_many"}
	}
	seen := map[string]bool{}
	for _, e := range f.Exclusions {
		e = strings.Join(strings.Fields(e), " ")
		key := Fold(e)
		if key == "" || seen[key] {
			continue
		}
		if len([]rune(e)) > MaxExclusionRunes {
			return Filter{}, &Problem{Field: "body.exclusions", Kind: "too_long"}
		}
		seen[key] = true
		out.Exclusions = append(out.Exclusions, e)
	}
	if len(out.Exclusions) > MaxExclusions {
		return Filter{}, &Problem{Field: "body.exclusions", Kind: "too_many"}
	}
	for i, code := range f.AllowedLanguages {
		l, ok := lang.ByCode(code)
		if !ok {
			return Filter{}, &Problem{Field: field("body.allowed_languages", i, ""), Kind: "unknown_language"}
		}
		if !slices.Contains(out.AllowedLanguages, l.Code) {
			out.AllowedLanguages = append(out.AllowedLanguages, l.Code)
		}
	}
	if len(out.AllowedLanguages) > MaxAllowedLanguages {
		return Filter{}, &Problem{Field: "body.allowed_languages", Kind: "too_many"}
	}
	for _, s := range f.Seniorities {
		if !slices.Contains(Seniorities, s) {
			return Filter{}, &Problem{Field: "body.seniorities", Kind: "not_allowed"}
		}
		if !slices.Contains(out.Seniorities, s) {
			out.Seniorities = append(out.Seniorities, s)
		}
	}
	for _, m := range f.WorkModes {
		if !slices.Contains(WorkModes, m) {
			return Filter{}, &Problem{Field: "body.work_modes", Kind: "not_allowed"}
		}
		if !slices.Contains(out.WorkModes, m) {
			out.WorkModes = append(out.WorkModes, m)
		}
	}
	if len(out.WorkModes) == 0 {
		return Filter{}, &Problem{Field: "body.work_modes", Kind: "too_few"}
	}
	if len(f.Areas) > MaxAreas {
		return Filter{}, &Problem{Field: "body.areas", Kind: "too_many"}
	}
	for i, a := range f.Areas {
		country := strings.ToUpper(strings.TrimSpace(a.Country))
		if _, ok := geo.CountryByCode(country); !ok {
			return Filter{}, &Problem{Field: field("body.areas", i, "country"), Kind: "unknown_country"}
		}
		if a.RadiusKm < 1 || a.RadiusKm > 500 {
			return Filter{}, &Problem{Field: field("body.areas", i, "radius_km"), Kind: "out_of_range"}
		}
		city, ok := geo.LookupCity(a.City, country)
		if !ok {
			return Filter{}, &Problem{Field: field("body.areas", i, "city"), Kind: "unknown_city"}
		}
		label := strings.Join(strings.Fields(a.Label), " ")
		if label == "" {
			label = city.Name
		}
		out.Areas = append(out.Areas, Area{Label: label, City: strings.TrimSpace(a.City), Country: country,
			RadiusKm: a.RadiusKm, Point: city.Point})
	}
	for i, c := range f.RemoteCountries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if _, ok := geo.CountryByCode(c); !ok {
			return Filter{}, &Problem{Field: field("body.remote_countries", i, ""), Kind: "unknown_country"}
		}
		if !slices.Contains(out.RemoteCountries, c) {
			out.RemoteCountries = append(out.RemoteCountries, c)
		}
	}
	if len(out.RemoteCountries) > MaxRemoteCountries {
		return Filter{}, &Problem{Field: "body.remote_countries", Kind: "too_many"}
	}
	return out, nil
}

func field(list string, i int, name string) string {
	f := list + "." + strconv.Itoa(i)
	if name != "" {
		f += "." + name
	}
	return f
}
