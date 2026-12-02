package geo

import (
	_ "embed"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed countries.tsv
var countriesTSV string

// Country is one ISO 3166-1 country.
type Country struct {
	// Code is the alpha-2 code (HU); ISO3 the alpha-3 code (HUN).
	Code, ISO3 string
	// Continent is the GeoNames continent code: AF, AN, AS, EU, NA, OC, SA.
	Continent string
	// Names in English, Hungarian, German and the country's first official language.
	NameEN, NameHU, NameDE, NameLocal string
	// The lowest and highest standard (non-summer) UTC offsets in the country, in minutes.
	TZMinMinutes, TZMaxMinutes int
}

var countries = sync.OnceValues(loadCountries)

type countryIndex struct {
	byCode map[string]Country
	byISO3 map[string]string
	byName map[string]string
	codes  []string
}

// Country names people write that are not in the generated names (folded).
var countryAliases = map[string]string{
	"usa": "US", "u s a": "US", "u s": "US", "united states of america": "US", "america": "US", "the us": "US",
	"the united states": "US", "uk": "GB", "u k": "GB", "great britain": "GB", "britain": "GB", "england": "GB",
	"scotland": "GB", "wales": "GB", "northern ireland": "GB", "the uk": "GB", "united kingdom of great britain": "GB",
	"czech republic": "CZ", "csehorszag": "CZ", "tschechien": "CZ", "holland": "NL", "the netherlands": "NL",
	"south korea": "KR", "korea": "KR", "uae": "AE", "emirates": "AE", "russia": "RU", "turkey": "TR",
	"turkiye": "TR", "ivory coast": "CI", "vatican": "VA", "macedonia": "MK", "north macedonia": "MK",
	"bosnia": "BA", "kosovo": "XK", "moldova": "MD", "slovak republic": "SK", "deutschland": "DE",
	"osterreich": "AT", "oesterreich": "AT", "schweiz": "CH", "suisse": "CH", "svizzera": "CH",
	"polska": "PL", "magyarorszag": "HU", "cesko": "CZ", "slovensko": "SK", "hrvatska": "HR",
	"slovenija": "SI", "srbija": "RS", "romania": "RO", "espana": "ES", "italia": "IT", "brasil": "BR",
	"mexico": "MX", "viet nam": "VN", "taiwan": "TW", "hong kong": "HK", "the philippines": "PH",
	"philippines": "PH",
}

func loadCountries() (*countryIndex, error) {
	idx := &countryIndex{byCode: map[string]Country{}, byISO3: map[string]string{}, byName: map[string]string{}}
	for _, line := range strings.Split(countriesTSV, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 9 {
			continue
		}
		tzMin, _ := strconv.Atoi(f[7])
		tzMax, _ := strconv.Atoi(f[8])
		c := Country{Code: f[0], ISO3: f[1], Continent: f[2], NameEN: f[3], NameHU: f[4], NameDE: f[5], NameLocal: f[6],
			TZMinMinutes: tzMin, TZMaxMinutes: tzMax}
		idx.byCode[c.Code] = c
		idx.byISO3[c.ISO3] = c.Code
		idx.codes = append(idx.codes, c.Code)
		for _, n := range []string{c.NameEN, c.NameHU, c.NameDE, c.NameLocal} {
			if k := Fold(n); k != "" {
				if _, taken := idx.byName[k]; !taken {
					idx.byName[k] = c.Code
				}
			}
		}
	}
	for alias, code := range countryAliases {
		idx.byName[alias] = code
	}
	sort.Strings(idx.codes)
	return idx, nil
}

func countryIdx() *countryIndex {
	idx, err := countries()
	if err != nil {
		panic(err)
	}
	return idx
}

// CountryByCode returns the country with the alpha-2 code (upper case).
func CountryByCode(code string) (Country, bool) {
	c, ok := countryIdx().byCode[code]
	return c, ok
}

// CountryCodes returns every alpha-2 code, sorted.
func CountryCodes() []string {
	return append([]string(nil), countryIdx().codes...)
}

// LookupCountry finds a country by a name in English, Hungarian, German or its own language
// (with or without accents, any case), a common alias ("USA", "UK", "Czech Republic"), or its
// alpha-2 or alpha-3 code written in upper case ("US", "DEU"; "us" or "in" in running text are
// words, not codes).
func LookupCountry(name string) (string, bool) {
	idx := countryIdx()
	trimmed := strings.TrimSpace(name)
	if isUpperCode(trimmed) {
		switch len(trimmed) {
		case 2:
			if _, ok := idx.byCode[trimmed]; ok {
				return trimmed, true
			}
			if trimmed == "UK" {
				return "GB", true
			}
		case 3:
			if code, ok := idx.byISO3[trimmed]; ok {
				return code, true
			}
		}
	}
	code, ok := idx.byName[Fold(trimmed)]
	return code, ok
}

func isUpperCode(s string) bool {
	if len(s) < 2 || len(s) > 3 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
