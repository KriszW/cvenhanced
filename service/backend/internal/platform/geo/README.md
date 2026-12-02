# `internal/platform/geo`

The one shared model of places (general rules §5): countries, regions, time zones, the remote
scope of a listing and a gazetteer of cities. The `listings` module resolves postings through it;
the `alerts` module answers its location questions with the same data (D-10, A-13).

| API | What |
|---|---|
| `Fold(s)` | The comparison form of a name: lower case, no accents, punctuation as spaces. |
| `LookupCountry(name)`, `CountryByCode(code)`, `CountryCodes()` | ISO 3166-1 alpha-2 countries; names in English, Hungarian, German and the country's own language, common aliases (`USA`, `UK`), upper-case alpha-2 and alpha-3 codes. Each country has its standard UTC offsets. |
| `LookupRegion(name)`, `RegionCountries(code)`, `InRegion(region, country)` | Regions (`EU`, `EEA`, `EUROPE`, `EMEA`, `AMERICAS`, `NORTH_AMERICA`, `LATAM`, `APAC`, `UK_IRELAND`, `DACH`, `CEE`, `NORDICS`, `BALTICS`, `BALKANS`, `BENELUX`, `WESTERN_EUROPE`, `MIDDLE_EAST`, `MENA`, `AFRICA`, `ASIA`, `OCEANIA`, `SCHENGEN`). |
| `Scope`, `ScopeAllows(scope, country)` | A remote listing's restriction (worldwide, regions, countries, a time-zone band, unknown) and whether a country may work under it. Unknown allows (D-10). |
| `LookupCity(name, countryHint)`, `Cities()`, `DistanceKm(a, b)` | The gazetteer: names in English, Hungarian, German and local languages, with or without accents; great-circle distance. |

## Data (`countries.tsv`, `cities.tsv`)

Generated, never edited by hand. Source: [GeoNames](https://www.geonames.org) (`countryInfo.txt`,
`timeZones.txt`, `cities5000.zip`, `alternatenames/<CC>.zip`), licensed under
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/): **contains data from GeoNames.org**.
Country names in Hungarian and German come from the Unicode CLDR through `golang.org/x/text`.

The gazetteer holds every Hungarian and Austrian place of `cities5000` (over 5,000 inhabitants),
places of the neighbouring countries (and Poland) over 30,000, the rest of Europe over 100,000,
and capitals and places over 1,000,000 elsewhere: about 2,800 places, 165 KB. To regenerate
(needs the network; the downloads are cached in the gitignored `test-results/`):

```sh
cd service/backend
go run ./internal/platform/geo/gen -cache ../../test-results/geonames -out internal/platform/geo
```
