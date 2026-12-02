package geo

import (
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
)

//go:embed cities.tsv
var citiesTSV string

// Point is a position in degrees (WGS 84).
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// City is one place of the gazetteer.
type City struct {
	GeonameID  int
	Name       string // the GeoNames name, usually the English one (Vienna, Warsaw, Győr)
	Country    string // alpha-2
	Point      Point
	Population int
	Capital    bool
}

// Names people write that GeoNames keeps under another one (folded name, country, GeoNames name).
var cityAliases = []struct{ alias, country, name string }{
	{"new york", "US", "New York City"},
	{"nyc", "US", "New York City"},
	{"cologne", "DE", "Köln"},
	{"koln", "DE", "Köln"},
	{"wien", "AT", "Vienna"},
	{"bp", "HU", "Budapest"},
}

type cityIndex struct {
	byName map[string][]*City
	all    []*City
}

var cityData = sync.OnceValue(func() *cityIndex {
	idx := &cityIndex{byName: map[string][]*City{}}
	add := func(name string, c *City) {
		k := Fold(name)
		if k == "" {
			return
		}
		for _, have := range idx.byName[k] {
			if have == c {
				return
			}
		}
		idx.byName[k] = append(idx.byName[k], c)
	}
	for _, line := range strings.Split(citiesTSV, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 8 {
			continue
		}
		id, _ := strconv.Atoi(f[0])
		lat, _ := strconv.ParseFloat(f[3], 64)
		lon, _ := strconv.ParseFloat(f[4], 64)
		pop, _ := strconv.Atoi(f[5])
		c := &City{GeonameID: id, Name: f[1], Country: f[2], Point: Point{Lat: lat, Lon: lon}, Population: pop, Capital: f[6] == "1"}
		idx.all = append(idx.all, c)
		add(c.Name, c)
		for _, alias := range strings.Split(f[7], "|") {
			add(alias, c)
		}
	}
	for _, a := range cityAliases {
		for _, c := range idx.byName[Fold(a.name)] {
			if c.Country == a.country {
				add(a.alias, c)
			}
		}
	}
	return idx
})

// LookupCity finds a city by a name in English, Hungarian, German or its own language, with or
// without accents ("Wien", "Vienna", "Bécs"; "Krakow", "Kraków"). With a country hint (alpha-2)
// only that country's places count; without one, the most populous place of that name wins.
func LookupCity(name, countryHint string) (City, bool) {
	var best *City
	for _, c := range cityData().byName[Fold(name)] {
		if countryHint != "" && c.Country != countryHint {
			continue
		}
		if best == nil || c.Population > best.Population {
			best = c
		}
	}
	if best == nil {
		return City{}, false
	}
	return *best, true
}

// Cities returns every place of the gazetteer (a copy), by country, then by population.
func Cities() []City {
	all := cityData().all
	out := make([]City, len(all))
	for i, c := range all {
		out[i] = *c
	}
	return out
}

// DistanceKm is the great-circle distance between two points in kilometres (haversine, mean
// Earth radius).
func DistanceKm(a, b Point) float64 {
	const earthRadiusKm = 6371.0088
	rad := math.Pi / 180
	dLat := (b.Lat - a.Lat) * rad
	dLon := (b.Lon - a.Lon) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(h)))
}
