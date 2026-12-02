package geo

import (
	"slices"
	"sort"
	"strings"
	"sync"
)

// Region codes. A region is a named set of countries; the continents come from the country data,
// the rest are listed here.
const (
	RegionEU          = "EU"
	RegionEEA         = "EEA"
	RegionEurope      = "EUROPE"
	RegionEMEA        = "EMEA"
	RegionAmericas    = "AMERICAS"
	RegionNorthAm     = "NORTH_AMERICA"
	RegionLATAM       = "LATAM"
	RegionAPAC        = "APAC"
	RegionUKIreland   = "UK_IRELAND"
	RegionDACH        = "DACH"
	RegionCEE         = "CEE"
	RegionNordics     = "NORDICS"
	RegionBaltics     = "BALTICS"
	RegionBalkans     = "BALKANS"
	RegionBenelux     = "BENELUX"
	RegionMiddleEast  = "MIDDLE_EAST"
	RegionMENA        = "MENA"
	RegionAfrica      = "AFRICA"
	RegionAsia        = "ASIA"
	RegionOceania     = "OCEANIA"
	RegionSchengen    = "SCHENGEN"
	RegionWesternEuro = "WESTERN_EUROPE"
)

var (
	euMembers = []string{"AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR", "HU", "IE", "IT",
		"LV", "LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI", "ES", "SE"}
	middleEast = []string{"AE", "BH", "CY", "EG", "IL", "IQ", "IR", "JO", "KW", "LB", "OM", "PS", "QA", "SA", "SY", "TR", "YE"}
	latam      = []string{"MX", "GT", "BZ", "SV", "HN", "NI", "CR", "PA", "CU", "DO", "PR", "HT"}
	cee        = []string{"AL", "BA", "BG", "BY", "CZ", "EE", "HR", "HU", "LT", "LV", "MD", "ME", "MK", "PL", "RO", "RS",
		"SI", "SK", "UA", "XK"}
)

// The countries of each region, built once.
var regions = sync.OnceValue(func() map[string][]string {
	byContinent := map[string][]string{}
	for _, code := range CountryCodes() {
		c, _ := CountryByCode(code)
		byContinent[c.Continent] = append(byContinent[c.Continent], code)
	}
	union := func(sets ...[]string) []string {
		var out []string
		for _, s := range sets {
			for _, c := range s {
				if !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
		}
		sort.Strings(out)
		return out
	}
	without := func(set, drop []string) []string {
		var out []string
		for _, c := range set {
			if !slices.Contains(drop, c) {
				out = append(out, c)
			}
		}
		return out
	}
	europe := union(byContinent["EU"], []string{"CY"})
	africa := byContinent["AF"]
	mena := union(middleEast, []string{"DZ", "LY", "MA", "TN", "EG"})
	return map[string][]string{
		RegionEU:          union(euMembers),
		RegionEEA:         union(euMembers, []string{"IS", "LI", "NO"}),
		RegionSchengen:    union(without(euMembers, []string{"CY", "IE"}), []string{"IS", "LI", "NO", "CH"}),
		RegionEurope:      europe,
		RegionEMEA:        union(europe, middleEast, africa),
		RegionAmericas:    union(byContinent["NA"], byContinent["SA"]),
		RegionNorthAm:     union([]string{"US", "CA", "MX"}),
		RegionLATAM:       union(byContinent["SA"], latam),
		RegionAPAC:        union(without(byContinent["AS"], middleEast), byContinent["OC"]),
		RegionUKIreland:   union([]string{"GB", "IE"}),
		RegionDACH:        union([]string{"DE", "AT", "CH"}),
		RegionCEE:         union(cee),
		RegionNordics:     union([]string{"DK", "FI", "IS", "NO", "SE"}),
		RegionBaltics:     union([]string{"EE", "LV", "LT"}),
		RegionBalkans:     union([]string{"AL", "BA", "BG", "GR", "HR", "ME", "MK", "RO", "RS", "SI", "XK"}),
		RegionBenelux:     union([]string{"BE", "NL", "LU"}),
		RegionWesternEuro: union([]string{"AT", "BE", "CH", "DE", "FR", "GB", "IE", "LI", "LU", "MC", "NL", "PT", "ES", "IT"}),
		RegionMiddleEast:  union(middleEast),
		RegionMENA:        mena,
		RegionAfrica:      union(africa),
		RegionAsia:        union(byContinent["AS"]),
		RegionOceania:     union(byContinent["OC"]),
	}
})

// Names of regions as people write them (folded), in English, Hungarian and German.
var regionNames = map[string]string{
	"eu": RegionEU, "european union": RegionEU, "europaische union": RegionEU, "europai unio": RegionEU,
	"eea": RegionEEA, "european economic area": RegionEEA, "ewr": RegionEEA,
	"schengen": RegionSchengen, "schengen area": RegionSchengen,
	"europe": RegionEurope, "european": RegionEurope, "europa": RegionEurope, "europaisch": RegionEurope,
	"european timezones": RegionEurope, "european time zones": RegionEurope, "european countries": RegionEurope,
	"emea":     RegionEMEA,
	"americas": RegionAmericas, "the americas": RegionAmericas,
	"north america": RegionNorthAm, "nordamerika": RegionNorthAm, "eszak amerika": RegionNorthAm,
	"latam": RegionLATAM, "latin america": RegionLATAM, "lateinamerika": RegionLATAM, "south america": RegionLATAM,
	"apac": RegionAPAC, "asia pacific": RegionAPAC, "asia pac": RegionAPAC,
	"uk ireland": RegionUKIreland, "uk and ireland": RegionUKIreland,
	"dach": RegionDACH, "dach region": RegionDACH,
	"cee": RegionCEE, "central eastern europe": RegionCEE, "central and eastern europe": RegionCEE,
	"eastern europe": RegionCEE, "central europe": RegionCEE, "kozep europa": RegionCEE, "kelet europa": RegionCEE,
	"osteuropa": RegionCEE, "mitteleuropa": RegionCEE, "mittel und osteuropa": RegionCEE,
	"nordics": RegionNordics, "nordic countries": RegionNordics, "scandinavia": RegionNordics, "skandinavien": RegionNordics,
	"baltics": RegionBaltics, "baltic states": RegionBaltics, "baltikum": RegionBaltics,
	"balkans": RegionBalkans, "balkan": RegionBalkans,
	"benelux":        RegionBenelux,
	"western europe": RegionWesternEuro, "westeuropa": RegionWesternEuro, "nyugat europa": RegionWesternEuro,
	"middle east": RegionMiddleEast, "naher osten": RegionMiddleEast, "kozel kelet": RegionMiddleEast,
	"mena":   RegionMENA,
	"africa": RegionAfrica, "afrika": RegionAfrica, "afrikai": RegionAfrica,
	"asia": RegionAsia, "asien": RegionAsia, "azsia": RegionAsia,
	"oceania": RegionOceania, "ozeanien": RegionOceania, "oceania region": RegionOceania,
}

// RegionCodes returns every region code, sorted.
func RegionCodes() []string {
	var out []string
	for code := range regions() {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// RegionCountries returns the alpha-2 codes of a region's countries (nil for an unknown code).
func RegionCountries(code string) []string {
	return append([]string(nil), regions()[code]...)
}

// InRegion reports whether the country (alpha-2) belongs to the region.
func InRegion(region, country string) bool {
	return slices.Contains(regions()[region], country)
}

// LookupRegion finds a region by a name as written ("Europe", "EU", "EMEA", "LATAM", "UK &
// Ireland", "Közép-Európa", "DACH").
func LookupRegion(name string) (string, bool) {
	key := Fold(strings.ReplaceAll(name, "&", " and "))
	if code, ok := regionNames[key]; ok {
		return code, true
	}
	code, ok := regionNames[strings.ReplaceAll(key, " and ", " ")]
	return code, ok
}
