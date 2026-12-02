// Command gen builds the geo package's embedded data files from GeoNames (CC BY 4.0,
// https://www.geonames.org): countries.tsv (ISO codes, names in English, Hungarian and German,
// continent, standard UTC offsets) and cities.tsv (the gazetteer). It downloads the GeoNames dump
// files into a cache folder and is run by hand, never by go generate (it needs the network):
//
//	cd service/backend
//	go run ./internal/platform/geo/gen -cache ../../test-results/geonames -out internal/platform/geo
//
// Which cities: every Hungarian and Austrian place of the GeoNames cities5000 file (populated
// places above 5,000 inhabitants), places of the neighbouring countries above 30,000, the rest of
// Europe above 100,000, and every capital plus places above 1,000,000 elsewhere. Names: the GeoNames
// name and ASCII name, and for European countries the alternate names in English, German,
// Hungarian and the country's own languages (no historic or colloquial names).
package main

import (
	"archive/zip"
	"bufio"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

const dump = "https://download.geonames.org/export/dump/"

// Everything that borders Hungary or Austria, plus Poland (the region's other big market).
var neighbours = map[string]bool{
	"SK": true, "CZ": true, "SI": true, "HR": true, "RS": true, "RO": true, "UA": true,
	"DE": true, "CH": true, "IT": true, "LI": true, "PL": true,
}

func main() {
	cache := flag.String("cache", "geonames-cache", "folder for the downloaded GeoNames files")
	out := flag.String("out", ".", "folder to write countries.tsv and cities.tsv to")
	flag.Parse()
	if err := run(*cache, *out); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

type country struct {
	code, iso3, continent, name string
	languages                   []string
	tzMin, tzMax                int
	hasTZ                       bool
}

type city struct {
	id              string
	name, ascii, cc string
	lat, lon        string
	population      int
	capital         bool
	aliases         []string
}

func run(cache, out string) error {
	if err := os.MkdirAll(cache, 0o750); err != nil {
		return err
	}
	countries, err := readCountries(cache)
	if err != nil {
		return err
	}
	if err := readTimezones(cache, countries); err != nil {
		return err
	}
	cities, err := readCities(cache, countries)
	if err != nil {
		return err
	}
	europe := map[string]bool{}
	for _, c := range cities {
		if countries[c.cc] != nil && countries[c.cc].continent == "EU" {
			europe[c.cc] = true
		}
	}
	for _, cc := range sortedKeys(europe) {
		if err := readAlternateNames(cache, cc, countries[cc], cities); err != nil {
			return err
		}
	}
	if err := writeCountries(filepath.Join(out, "countries.tsv"), countries); err != nil {
		return err
	}
	return writeCities(filepath.Join(out, "cities.tsv"), cities)
}

func fetch(cache, name string) (string, error) {
	path := filepath.Join(cache, strings.ReplaceAll(name, "/", "_"))
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	res, err := http.Get(dump + name) //nolint:noctx // a fixed public URL, run by hand
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: HTTP %d", name, res.StatusCode)
	}
	f, err := os.Create(path) //nolint:gosec // the cache folder given on the command line
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, res.Body); err != nil {
		_ = f.Close()
		return "", err
	}
	return path, f.Close()
}

// eachLine calls fn with the tab-separated fields of every non-comment line of a GeoNames file,
// zipped (the one data .txt inside) or plain.
func eachLine(path string, fn func([]string)) error {
	var r io.Reader
	if strings.HasSuffix(path, ".zip") {
		z, err := zip.OpenReader(path)
		if err != nil {
			return err
		}
		defer func() { _ = z.Close() }()
		for _, f := range z.File {
			if strings.HasSuffix(f.Name, ".txt") && !strings.Contains(f.Name, "readme") {
				rc, err := f.Open()
				if err != nil {
					return err
				}
				defer func() { _ = rc.Close() }()
				r = rc
				break
			}
		}
		if r == nil {
			return fmt.Errorf("%s: no .txt inside", path)
		}
	} else {
		f, err := os.Open(path) //nolint:gosec // a file of the cache folder
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 1<<20), 1<<24)
	for s.Scan() {
		line := s.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fn(strings.Split(line, "\t"))
	}
	return s.Err()
}

func readCountries(cache string) (map[string]*country, error) {
	path, err := fetch(cache, "countryInfo.txt")
	if err != nil {
		return nil, err
	}
	out := map[string]*country{}
	err = eachLine(path, func(f []string) {
		if len(f) < 16 {
			return
		}
		var langs []string
		for _, l := range strings.Split(f[15], ",") {
			l = strings.SplitN(strings.TrimSpace(l), "-", 2)[0]
			if l != "" && !slices.Contains(langs, l) {
				langs = append(langs, l)
			}
		}
		out[f[0]] = &country{code: f[0], iso3: f[1], name: f[4], continent: f[8], languages: langs}
	})
	return out, err
}

func readTimezones(cache string, countries map[string]*country) error {
	path, err := fetch(cache, "timeZones.txt")
	if err != nil {
		return err
	}
	return eachLine(path, func(f []string) {
		if len(f) < 5 || f[0] == "CountryCode" {
			return
		}
		c := countries[f[0]]
		raw, err := strconv.ParseFloat(f[4], 64)
		if c == nil || err != nil {
			return
		}
		m := int(raw * 60)
		if !c.hasTZ || m < c.tzMin {
			c.tzMin = m
		}
		if !c.hasTZ || m > c.tzMax {
			c.tzMax = m
		}
		c.hasTZ = true
	})
}

func readCities(cache string, countries map[string]*country) (map[string]*city, error) {
	path, err := fetch(cache, "cities5000.zip")
	if err != nil {
		return nil, err
	}
	out := map[string]*city{}
	err = eachLine(path, func(f []string) {
		if len(f) < 15 {
			return
		}
		code := f[7]
		switch code {
		case "PPLX", "PPLH", "PPLQ", "PPLW", "PPLCH":
			return
		}
		pop, _ := strconv.Atoi(f[14])
		cc := f[8]
		capital := code == "PPLC"
		c := countries[cc]
		var keep bool
		switch {
		case cc == "HU" || cc == "AT":
			keep = true
		case neighbours[cc]:
			keep = pop >= 30_000 || capital
		case c != nil && c.continent == "EU":
			keep = pop >= 100_000 || capital
		default:
			keep = pop >= 1_000_000 || capital
		}
		if !keep {
			return
		}
		out[f[0]] = &city{id: f[0], name: f[1], ascii: f[2], cc: cc, lat: trimCoord(f[4]), lon: trimCoord(f[5]),
			population: pop, capital: capital}
	})
	return out, err
}

// trimCoord keeps four decimals (about 11 m), plenty for distances between towns.
func trimCoord(s string) string {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	return strconv.FormatFloat(v, 'f', 4, 64)
}

func readAlternateNames(cache, cc string, c *country, cities map[string]*city) error {
	path, err := fetch(cache, "alternatenames/"+cc+".zip")
	if err != nil {
		return err
	}
	langs := map[string]bool{"en": true, "de": true, "hu": true}
	for _, l := range c.languages {
		langs[l] = true
	}
	return eachLine(path, func(f []string) {
		if len(f) < 8 {
			return
		}
		ct := cities[f[1]]
		if ct == nil || !langs[f[2]] || f[6] == "1" || f[7] == "1" {
			return
		}
		name := strings.TrimSpace(f[3])
		if name == "" || name == ct.name || slices.Contains(ct.aliases, name) {
			return
		}
		ct.aliases = append(ct.aliases, name)
	})
}

func writeCountries(path string, countries map[string]*country) error {
	var b strings.Builder
	b.WriteString("# code\tiso3\tcontinent\tenglish\thungarian\tgerman\tlocal\ttz_min_minutes\ttz_max_minutes\n")
	b.WriteString("# Generated by internal/platform/geo/gen from GeoNames (CC BY 4.0) and CLDR names; do not edit.\n")
	en, hu, de := display.English.Regions(), display.Hungarian.Regions(), display.German.Regions()
	for _, code := range sortedKeys(countries) {
		c := countries[code]
		region, err := language.ParseRegion(code)
		if err != nil {
			continue
		}
		local := ""
		if len(c.languages) > 0 {
			if tag, err := language.Parse(c.languages[0]); err == nil {
				if namer := display.Regions(tag); namer != nil {
					local = namer.Name(region)
				}
			}
		}
		english := en.Name(region)
		if english == "" {
			english = c.name
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\n", code, c.iso3, c.continent, english,
			hu.Name(region), de.Name(region), local, c.tzMin, c.tzMax)
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func writeCities(path string, cities map[string]*city) error {
	list := make([]*city, 0, len(cities))
	for _, c := range cities {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].cc != list[j].cc {
			return list[i].cc < list[j].cc
		}
		if list[i].population != list[j].population {
			return list[i].population > list[j].population
		}
		return list[i].id < list[j].id
	})
	var b strings.Builder
	b.WriteString("# geonameid\tname\tcountry\tlatitude\tlongitude\tpopulation\tcapital\tother names (|)\n")
	b.WriteString("# Generated by internal/platform/geo/gen from GeoNames (CC BY 4.0, https://www.geonames.org); do not edit.\n")
	clean := strings.NewReplacer("|", " ", "\t", " ")
	for _, c := range list {
		aliases := c.aliases
		if c.ascii != "" && c.ascii != c.name && !slices.Contains(aliases, c.ascii) {
			aliases = append([]string{c.ascii}, aliases...)
		}
		for i, a := range aliases {
			aliases[i] = clean.Replace(a)
		}
		capital := "0"
		if c.capital {
			capital = "1"
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n", c.id, c.name, c.cc, c.lat, c.lon, c.population, capital,
			strings.Join(aliases, "|"))
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
