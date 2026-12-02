package domain

import (
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Countries are recognised by ISO 3166-1 alpha-2 and alpha-3 code and by their English,
// Hungarian and German names (golang.org/x/text's CLDR data) plus a few common short forms; the
// EU and the EEA count as regions of their member states.

type country struct {
	code, iso3 string
	names      []string
}

var (
	countries     []country
	countryByCode = map[string]*country{}
	// countryNames finds a country by any of its names (folded words joined by spaces).
	countryNames = map[string]string{}
	// countryPatterns find a country's name inside a sentence.
	countryPatterns []countryPattern
)

type countryPattern struct {
	code    string
	pattern Pattern
}

// Regions written as one word instead of a country.
const (
	RegionEU  = "EU"
	RegionEEA = "EEA"
)

var euMembers = []string{"AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR", "HU", "IE", "IT", "LV",
	"LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI", "ES", "SE"}

var eeaOnly = []string{"IS", "LI", "NO"}

var countryAliases = map[string][]string{
	"US": {"usa", "us", "u s", "u s a", "united states of america", "america", "egyesult allamok", "usa ban"},
	"GB": {"uk", "u k", "great britain", "britain", "england", "nagy britannia", "egyesult kiralysag", "grossbritannien"},
	"DE": {"deutschland", "nemetorszag"},
	"HU": {"magyarorszag", "hungary", "ungarn"},
	"AT": {"osterreich", "ausztria"},
	"CH": {"schweiz", "svajc", "suisse"},
	"NL": {"holland", "hollandia"},
	"CZ": {"czech republic", "czechia", "csehorszag"},
	"KR": {"south korea", "korea"},
	"AE": {"uae", "emirates"},
}

var regionNames = map[string][]string{
	RegionEU:  {"eu", "european union", "europaische union", "europai unio", "the eu"},
	RegionEEA: {"eea", "european economic area", "ewr", "europaischer wirtschaftsraum", "egt", "europai gazdasagi terseg"},
}

func init() {
	namers := []display.Namer{display.Regions(language.English), display.Regions(language.Hungarian), display.Regions(language.German)}
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			code := string([]rune{a, b})
			r, err := language.ParseRegion(code)
			if err != nil || !r.IsCountry() || r.String() != code || r.Canonicalize() != r {
				continue // not a country, or a code that was replaced (DD, YU, …)
			}
			c := country{code: code, iso3: r.ISO3()}
			for _, n := range namers {
				if name := n.Name(r); name != "" {
					c.names = append(c.names, name)
				}
			}
			c.names = append(c.names, countryAliases[code]...)
			countries = append(countries, c)
		}
	}
	for i := range countries {
		c := &countries[i]
		countryByCode[c.code] = c
		for _, n := range c.names {
			key := Normalise(n)
			if key == "" {
				continue
			}
			if _, taken := countryNames[key]; !taken {
				countryNames[key] = c.code
			}
			spec := key
			if !strings.Contains(key, " ") && len(key) >= 5 {
				spec += "*" // Hungarian and German endings: "Magyarországon", "Deutschlands"
			}
			if len(key) > 2 {
				countryPatterns = append(countryPatterns, countryPattern{code: c.code, pattern: P(spec)})
			}
		}
	}
	for code, names := range regionNames {
		for _, n := range names {
			countryPatterns = append(countryPatterns, countryPattern{code: code, pattern: P(n)})
		}
	}
	for _, short := range []struct{ code, name string }{{"US", "the us"}, {"US", "in us"}, {"GB", "the uk"}, {"GB", "in uk"}} {
		countryPatterns = append(countryPatterns, countryPattern{code: short.code, pattern: P(short.name)})
	}
}

// CountryCode reads a country (or the EU or the EEA) from a code or a name; "" when it is none.
func CountryCode(s string) string {
	t := strings.TrimSpace(s)
	if len(t) == 2 {
		if c, ok := countryByCode[strings.ToUpper(t)]; ok {
			return c.code
		}
	}
	key := Normalise(t)
	for code, names := range regionNames {
		if slices.Contains(names, key) {
			return code
		}
	}
	if len(t) == 3 {
		for _, c := range countries {
			if strings.EqualFold(c.iso3, t) {
				return c.code
			}
		}
	}
	return countryNames[key]
}

// CountriesIn are the countries (and the EU or the EEA) a sentence names, most specific first.
func CountriesIn(text string) []string {
	words := Tokens(text)
	type hit struct {
		code   string
		weight int
	}
	var hits []hit
	for _, cp := range countryPatterns {
		if cp.pattern.Match(words) {
			hits = append(hits, hit{cp.code, cp.pattern.weight})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.weight - a.weight })
	var out []string
	for _, h := range hits {
		if !slices.Contains(out, h.code) {
			out = append(out, h.code)
		}
	}
	return out
}

// CountryName is a country's name in a language (en, hu or de; English otherwise).
func CountryName(code, lang string) string {
	r, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	tag := language.English
	switch lang {
	case "hu":
		tag = language.Hungarian
	case "de":
		tag = language.German
	}
	if name := display.Regions(tag).Name(r); name != "" {
		return name
	}
	return code
}

// InEU and InEEA report membership.
func InEU(code string) bool { return slices.Contains(euMembers, code) }

// InEEA reports whether a country is in the European Economic Area.
func InEEA(code string) bool { return InEU(code) || slices.Contains(eeaOnly, code) }

// RegionCovers reports whether being allowed to work in region (a country, the EU or the EEA)
// covers target (a country, the EU or the EEA), and whether that is certain.
func RegionCovers(region, target string) (covers, certain bool) {
	switch {
	case region == target:
		return true, true
	case region == RegionEU && target != RegionEEA:
		return InEU(target), true
	case region == RegionEEA:
		return InEEA(target) || target == RegionEU, true
	case target == RegionEU && InEU(region), target == RegionEEA && InEEA(region):
		// A member state's permit is not always the whole union's.
		return true, false
	}
	return false, true
}

// countryScore scores an option as the country code: its value or label is the code, the
// alpha-3 code, or one of the country's names (or starts with one: "Hungary (+36)").
func countryScore(o Option, code string) float64 {
	if code == "" {
		return 0
	}
	c, ok := countryByCode[code]
	if !ok {
		return 0
	}
	for _, s := range []string{o.Value, o.Label} {
		t := strings.TrimSpace(s)
		if strings.EqualFold(t, c.code) || strings.EqualFold(t, c.iso3) {
			return 1
		}
		key := Normalise(t)
		if key == "" {
			continue
		}
		if countryNames[key] == code {
			return 1
		}
		for _, n := range c.names {
			name := Normalise(n)
			if name != "" && (strings.HasPrefix(key, name+" ") || strings.HasSuffix(key, " "+name)) {
				return 0.9
			}
		}
	}
	return 0
}
