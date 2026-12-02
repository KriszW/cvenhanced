package extract

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
)

// Place is a city of a listing, resolved through the gazetteer when possible (then Name is the
// gazetteer's name and Point its coordinates).
type Place struct {
	Name    string     `json:"name"`
	Country string     `json:"country,omitempty"`
	Point   *geo.Point `json:"point,omitempty"`
}

// Location is where a listing is: its cities and its countries (alpha-2).
type Location struct {
	Cities    []Place
	Countries []string
}

// Words that say how, not where ("Remote - Berlin", "Hybrid in Wien").
var notPlaceWords = map[string]bool{
	"remote": true, "hybrid": true, "onsite": true, "on site": true, "anywhere": true, "worldwide": true,
	"home office": true, "homeoffice": true, "office": true, "in": true, "based": true, "based in": true,
	"only": true, "from": true, "or": true, "and": true, "tavmunka": true, "hibrid": true, "full remote": true,
	"fully remote": true, "remote first": true, "multiple locations": true, "various locations": true,
}

var usStates = map[string]bool{
	"AL": true, "AK": true, "AZ": true, "AR": true, "CA": true, "CO": true, "CT": true, "DE": true, "FL": true,
	"GA": true, "HI": true, "ID": true, "IL": true, "IN": true, "IA": true, "KS": true, "KY": true, "LA": true,
	"ME": true, "MD": true, "MA": true, "MI": true, "MN": true, "MS": true, "MO": true, "MT": true, "NE": true,
	"NV": true, "NH": true, "NJ": true, "NM": true, "NY": true, "NC": true, "ND": true, "OH": true, "OK": true,
	"OR": true, "PA": true, "RI": true, "SC": true, "SD": true, "TN": true, "TX": true, "UT": true, "VT": true,
	"VA": true, "WA": true, "WV": true, "WI": true, "WY": true, "DC": true,
}

var placeSeparators = regexp.MustCompile(`\s*(?:[,;/|()\[\]•·]|\s[-–—]\s|\s(?:or|and|oder|und|vagy|és)\s)\s*`)

func splitPlaces(text string) []string {
	var out []string
	for _, seg := range placeSeparators.Split(text, -1) {
		seg = strings.TrimFunc(seg, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) && r != '.' })
		seg = strings.TrimSpace(strings.TrimRight(seg, "."))
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// cleanPlace drops leading and trailing words that are not part of a place ("Remote in Germany").
func cleanPlace(seg string) string {
	words := strings.Fields(seg)
	for len(words) > 0 && notPlaceWords[geo.Fold(words[0])] {
		words = words[1:]
	}
	for len(words) > 0 && notPlaceWords[geo.Fold(words[len(words)-1])] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// Locate resolves a listing's places: the cities and countries the source states, then the
// location text ("Budapest, Hungary", "Wien, Österreich", "Remote - Poland", "Austin, TX").
// Countries are found first, so a city is looked up in its country when the text names exactly
// one ("Vienna, Austria"); a city found anywhere adds its country. Text segments that are neither
// a country, a region nor a known city are left out; cities the source states are kept even when
// the gazetteer does not know them.
func Locate(text string, cities, countries []string) Location {
	var loc Location
	addCountry := func(cc string) {
		if cc != "" && !slices.Contains(loc.Countries, cc) {
			loc.Countries = append(loc.Countries, cc)
		}
	}
	addPlace := func(p Place) {
		for _, have := range loc.Cities {
			if strings.EqualFold(have.Name, p.Name) && have.Country == p.Country {
				return
			}
		}
		loc.Cities = append(loc.Cities, p)
		addCountry(p.Country)
	}
	for _, c := range countries {
		if cc, ok := geo.LookupCountry(c); ok {
			addCountry(cc)
		} else if cc, ok := geo.LookupCountry(strings.ToUpper(strings.TrimSpace(c))); ok {
			addCountry(cc)
		}
	}

	segments := splitPlaces(text)
	var rest []string
	for _, raw := range segments {
		seg := cleanPlace(raw)
		if seg == "" {
			continue
		}
		if cc, ok := geo.LookupCountry(seg); ok && (len(seg) != 2 || !usStates[seg] || len(rest) == 0) {
			addCountry(cc)
			continue
		}
		if _, ok := geo.LookupRegion(seg); ok {
			continue
		}
		rest = append(rest, seg)
	}
	hint := ""
	if len(loc.Countries) == 1 {
		hint = loc.Countries[0]
	}
	resolve := func(name, hint string) (Place, bool) {
		c, ok := geo.LookupCity(name, hint)
		if !ok {
			return Place{}, false
		}
		p := c.Point
		return Place{Name: c.Name, Country: c.Country, Point: &p}, true
	}
	for _, c := range cities {
		c = cleanPlace(OneLine(c))
		if c == "" {
			continue
		}
		// A country given as a city ("Österreich") is the country, unless it is a city too
		// ("Luxembourg").
		if cc, ok := geo.LookupCountry(c); ok {
			if _, city := geo.LookupCity(c, cc); !city {
				addCountry(cc)
				continue
			}
		}
		if p, ok := resolve(c, hint); ok {
			addPlace(p)
		} else {
			addPlace(Place{Name: c, Country: hint})
		}
	}
	for i, p := range rest {
		if len(p) == 2 && strings.ToUpper(p) == p {
			// A state or country code after a city: "Berlin, DE" is Germany, "Austin, TX" the US.
			if i > 0 {
				if place, ok := resolve(rest[i-1], p); ok {
					addPlace(place)
					continue
				}
			}
			if usStates[p] {
				addCountry("US")
				continue
			}
			if cc, ok := geo.LookupCountry(p); ok {
				addCountry(cc)
			}
			continue
		}
		if place, ok := resolve(p, hint); ok {
			addPlace(place)
		}
	}
	return loc
}

// RemoteScope reads where a remote listing may be worked from (A-01) out of the text the source
// gives for it ("Anywhere", "Remote (Europe)", "EU only", "USA only", "US/Canada", "UTC-2 to
// UTC+3", "CET ±2h", "Remote in Germany", "Remote - Poland"): regions, countries and a time-zone
// band, or worldwide when the text says so and names no restriction, otherwise unknown. Anything
// after "except", "excluding" and the like is not a restriction. Text keeps the original.
func RemoteScope(text string) geo.Scope {
	text = strings.TrimSpace(text)
	if text == "" {
		return geo.Scope{Kind: geo.ScopeUnknown}
	}
	s := geo.Scope{Text: text}
	tz, tzTokens := timezoneBand(text)
	s.Timezone = tz

	tokens := tokenize(text)
	for i := 0; i < len(tokens); {
		f := geo.Fold(tokens[i])
		if negations[f] {
			break
		}
		if _, zone := tzAnchors[tokens[i]]; zone || tzTokens[tokens[i]] {
			i++
			continue
		}
		matched := 0
		for n := min(4, len(tokens)-i); n >= 1 && matched == 0; n-- {
			phrase := strings.Join(tokens[i:i+n], " ")
			if n == 1 && len(phrase) <= 3 && strings.ToUpper(phrase) != phrase {
				// Short lower-case words ("us", "eu" excepted below) are words, not codes.
				if code, ok := geo.LookupRegion(phrase); ok && geo.Fold(phrase) == "eu" {
					s.Regions = append(s.Regions, code)
					matched = n
				}
				continue
			}
			if code, ok := geo.LookupRegion(phrase); ok {
				s.Regions = append(s.Regions, code)
				matched = n
			} else if cc, ok := geo.LookupCountry(phrase); ok {
				s.Countries = append(s.Countries, cc)
				matched = n
			}
		}
		if matched == 0 {
			matched = 1
		}
		i += matched
	}
	s = s.Normalized()
	if s.Kind == geo.ScopeUnknown && fold(text).has(worldwidePhrases...) {
		s.Kind = geo.ScopeWorldwide
	}
	return s
}

var negations = map[string]bool{
	"except": true, "excluding": true, "excl": true, "exclude": true, "not": true, "outside": true,
	"kiveve": true, "ausser": true, "ausgenommen": true, "ohne": true, "but": true,
}

var worldwidePhrases = []string{
	"anywhere", "worldwide", "world wide", "global", "globally", "any location", "any country",
	"weltweit", "uberall", "überall", "barhol", "bárhol", "barhonnan", "bárhonnan", "vilagszerte", "világszerte",
	"remote anywhere", "work from anywhere",
}

var tokenPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)

func tokenize(text string) []string {
	return tokenPattern.FindAllString(text, -1)
}

// Time-zone names and their standard offsets in minutes.
var tzAnchors = map[string]int{
	"UTC": 0, "GMT": 0, "WET": 0, "BST": 0, "WEST": 60, "CET": 60, "CEST": 60, "EET": 120, "EEST": 120,
	"MSK": 180, "IST": 330, "SGT": 480, "JST": 540, "AEST": 600, "AEDT": 600,
	"EST": -300, "EDT": -300, "CST": -360, "CDT": -360, "MST": -420, "MDT": -420, "PST": -480, "PDT": -480,
}

// North American zone abbreviations that are also country codes (Ethiopia, Malta, Portugal):
// zones only when the text speaks of time.
var shortZones = map[string]int{"ET": -300, "CT": -360, "MT": -420, "PT": -480}

var (
	offsetPattern = regexp.MustCompile(`\b(UTC|GMT)\s*([+-])\s*(\d{1,2})(?::?([0-5]\d))?\b`)
	zonePattern   = regexp.MustCompile(`\b(UTC|GMT|WET|WEST|BST|CET|CEST|EET|EEST|MSK|IST|SGT|JST|AEST|AEDT|EST|EDT|CST|CDT|MST|MDT|PST|PDT|ET|CT|MT|PT)\b`)
	plusMinus     = regexp.MustCompile(`(?i)^\s*(?:±|\+/-|\+-|plus or minus|plus/minus)\s*(\d{1,2})\s*(?:h\b|hours?\b|hrs?\b|óra|stunden?\b)?`)
	bareOffset    = regexp.MustCompile(`^\s*(?:to|until|bis|and|–|-|—|…|\.\.)\s*([+-])\s*(\d{1,2})(?::?([0-5]\d))?\b`)
)

// timezoneBand finds the UTC offsets a text names: two or more give the band from the lowest to
// the highest ("UTC-2 to UTC+3", "EST to PST"); one with "±N h" gives that band ("CET ±2h");
// one alone gives ±1 hour around it ("CET"). It returns the tokens it read as zones.
func timezoneBand(text string) (*geo.TimezoneRange, map[string]bool) {
	text = strings.NewReplacer("−", "-", "–", "-", "—", "-", "＋", "+").Replace(text)
	used := map[string]bool{}
	timeContext := fold(text).has("time", "timezone", "timezones", "time zone", "time zones", "hours", "tz", "overlap", "zeitzone")
	type anchor struct{ at, end, minutes int }
	var anchors []anchor
	for _, m := range offsetPattern.FindAllStringSubmatchIndex(text, -1) {
		minutes := atoi(text[m[6]:m[7]]) * 60
		if m[8] >= 0 {
			minutes += atoi(text[m[8]:m[9]])
		}
		if text[m[4]:m[5]] == "-" {
			minutes = -minutes
		}
		anchors = append(anchors, anchor{m[0], m[1], minutes})
		used[text[m[2]:m[3]]] = true
	}
	for _, m := range zonePattern.FindAllStringSubmatchIndex(text, -1) {
		name := text[m[2]:m[3]]
		if slices.ContainsFunc(anchors, func(a anchor) bool { return m[0] >= a.at && m[0] < a.end }) {
			continue
		}
		minutes, ok := tzAnchors[name]
		if !ok {
			if !timeContext {
				continue
			}
			minutes = shortZones[name]
		}
		anchors = append(anchors, anchor{m[0], m[1], minutes})
		used[name] = true
	}
	if len(anchors) == 0 {
		return nil, used
	}
	slices.SortFunc(anchors, func(a, b anchor) int { return a.at - b.at })
	// "UTC-2 to +3": a bare offset after the first anchor.
	if len(anchors) == 1 {
		if m := bareOffset.FindStringSubmatch(text[anchors[0].end:]); m != nil {
			minutes := atoi(m[2]) * 60
			if m[3] != "" {
				minutes += atoi(m[3])
			}
			if m[1] == "-" {
				minutes = -minutes
			}
			anchors = append(anchors, anchor{minutes: minutes})
		}
	}
	if len(anchors) >= 2 {
		lo, hi := anchors[0].minutes, anchors[0].minutes
		for _, a := range anchors[1:] {
			lo, hi = min(lo, a.minutes), max(hi, a.minutes)
		}
		return &geo.TimezoneRange{FromMinutes: lo, ToMinutes: hi}, used
	}
	spread := 60
	if m := plusMinus.FindStringSubmatch(text[anchors[0].end:]); m != nil {
		spread = atoi(m[1]) * 60
	}
	return &geo.TimezoneRange{FromMinutes: anchors[0].minutes - spread, ToMinutes: anchors[0].minutes + spread}, used
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}
