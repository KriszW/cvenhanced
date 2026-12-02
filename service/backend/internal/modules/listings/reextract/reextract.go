// Package reextract recomputes the derived fields of stored listings with the current extraction
// rules (A-18 item 2): after a rule fix, the listings stored before it benefit too.
//
// Derived fields are what the extraction computes; the stored source data (title, company,
// description, location and salary texts, times, dedupe keys) is never written. What a source
// stated in its own fields (a work mode, a level, tags, a structured salary) is not stored apart
// from what was derived, and it always wins (D-14), so Derive keeps every stored value the rules
// cannot judge.
package reextract

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// DefaultBatch is the number of listings read, locked and written per transaction.
const DefaultBatch = 200

// Options choose the listings to re-extract.
type Options struct {
	// Since: only listings posted since then (zero: all).
	Since time.Time
	// Batch: listings per transaction (0: DefaultBatch).
	Batch int
}

// Counts are what a run did: listings read and changed, and per derived field the number of
// listings whose value changed.
type Counts struct {
	Read    int
	Changed int
	Fields  map[string]int
}

// Run re-extracts the chosen listings in batches, each in its own transaction with its rows
// locked (an intake that improves one of them waits). Running it again changes nothing. It logs
// counts only.
func Run(ctx context.Context, pool *pgxpool.Pool, opts Options, logger *zap.Logger) (Counts, error) {
	batch := opts.Batch
	if batch <= 0 {
		batch = DefaultBatch
	}
	counts := Counts{Fields: map[string]int{}}
	after := uuid.Nil
	for {
		n, changed := 0, 0
		fields := map[string]int{}
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			rows, err := store.LockListingsAfter(ctx, tx, after, opts.Since, batch)
			if err != nil {
				return err
			}
			n = len(rows)
			for _, l := range rows {
				next := Derive(l.ListingFields)
				names := ChangedFields(l.ListingFields, next)
				if len(names) == 0 {
					continue
				}
				if err := store.UpdateDerived(ctx, tx, l.ID, next); err != nil {
					return err
				}
				changed++
				for _, f := range names {
					fields[f]++
				}
			}
			if n > 0 {
				after = rows[n-1].ID
			}
			return nil
		})
		if err != nil {
			return counts, err
		}
		counts.Read += n
		counts.Changed += changed
		for f, c := range fields {
			counts.Fields[f] += c
		}
		if n > 0 {
			logger.Info("listings.reextract batch", zap.Int("read", counts.Read), zap.Int("changed", counts.Changed))
		}
		if n < batch {
			break
		}
	}
	logger.Info("listings.reextract done", zap.Int("read", counts.Read), zap.Int("changed", counts.Changed),
		zap.Any("fields", counts.Fields))
	return counts, nil
}

// Derive recomputes a stored listing's derived fields from its stored texts:
//
//   - tech: what the rules find in the title and description, plus the stored technologies the
//     text does not name at all (they came from the source's tags); a stored technology the text
//     names but the rules now refuse ("Chef de projet", "Unity Catalog") is dropped;
//   - salary: a stored salary stays; otherwise it is read from the salary text, then from the
//     description;
//   - work mode, seniority, employment type: a known value stays (it may be the source's own,
//     which wins); unknown ones are read by the rules;
//   - places: stored cities that are countries ("Österreich") become countries; places the
//     location text names are added;
//   - remote scope: read again from the text it was read from.
func Derive(l store.ListingFields) store.ListingFields {
	out := l
	desc := extract.Text(l.Description, false)

	found := extract.TechStack(nil, l.Title, desc)
	// The stored description too: text an earlier release read before it was cleaned (escaped HTML).
	named := l.Title + "\n" + desc + "\n" + l.Description
	out.Tech = nil
	for _, t := range l.Tech {
		if slices.Contains(found, t) || !extract.WordInText(t, named) {
			out.Tech = append(out.Tech, t)
		}
	}
	for _, t := range found {
		if !slices.Contains(out.Tech, t) {
			out.Tech = append(out.Tech, t)
		}
	}

	if out.Salary == nil {
		if s, ok := extract.ParseSalary(l.SalaryText); ok {
			out.Salary = &s
		} else if s, ok := extract.SalaryInText(desc); ok {
			out.Salary = &s
		}
	}
	if out.WorkMode == "" || out.WorkMode == extract.WorkModeUnknown {
		out.WorkMode = extract.DetectWorkMode("", l.Title, l.LocationText, desc)
	}
	if out.Seniority == "" || out.Seniority == extract.SeniorityUnknown {
		out.Seniority = extract.DetectSeniority("", l.Title)
	}
	if out.EmploymentType == "" || out.EmploymentType == extract.EmploymentUnknown {
		out.EmploymentType = extract.DetectEmploymentType("", l.Title+" | "+l.SalaryText, desc)
	}

	out.Cities, out.Countries = places(l.Cities, l.Countries, l.LocationText)

	if out.WorkMode == extract.Remote && strings.TrimSpace(l.RemoteScope.Text) != "" {
		out.RemoteScope = extract.RemoteScope(l.RemoteScope.Text).Normalized()
	}

	// Required languages come from the title and description; when retention has trimmed the
	// description, keep previously extracted languages.
	if strings.TrimSpace(desc) != "" {
		out.RequiredLanguages = extract.DetectRequiredLanguages(l.Title, desc)
	} else if len(out.RequiredLanguages) == 0 {
		out.RequiredLanguages = extract.DetectRequiredLanguages(l.Title, "")
	}
	return out
}

// places keeps the stored places, turns cities that are countries into countries and adds what
// the location text names.
func places(cities []extract.Place, countries []string, text string) ([]extract.Place, []string) {
	outCountries := slices.Clone(countries)
	addCountry := func(cc string) {
		if cc != "" && !slices.Contains(outCountries, cc) {
			outCountries = append(outCountries, cc)
		}
	}
	var outCities []extract.Place
	for _, c := range cities {
		if c.Point == nil {
			if cc, ok := geo.LookupCountry(c.Name); ok {
				if _, city := geo.LookupCity(c.Name, cc); !city {
					addCountry(cc)
					continue
				}
			}
		}
		outCities = append(outCities, c)
	}
	loc := extract.Locate(text, nil, nil)
	for _, cc := range loc.Countries {
		addCountry(cc)
	}
	for _, p := range loc.Cities {
		if !slices.ContainsFunc(outCities, func(h extract.Place) bool {
			return strings.EqualFold(h.Name, p.Name) && h.Country == p.Country
		}) {
			outCities = append(outCities, p)
			addCountry(p.Country)
		}
	}
	return outCities, outCountries
}

// ChangedFields names the derived fields whose values differ.
func ChangedFields(a, b store.ListingFields) []string {
	var out []string
	add := func(name string, x, y any) {
		jx, _ := json.Marshal(x)
		jy, _ := json.Marshal(y)
		if string(jx) != string(jy) {
			out = append(out, name)
		}
	}
	add("tech", nonNil(a.Tech), nonNil(b.Tech))
	add("salary", a.Salary, b.Salary)
	add("work_mode", a.WorkMode, b.WorkMode)
	add("seniority", a.Seniority, b.Seniority)
	add("employment_type", a.EmploymentType, b.EmploymentType)
	add("places", []any{nonNilPlaces(a.Cities), nonNil(a.Countries)}, []any{nonNilPlaces(b.Cities), nonNil(b.Countries)})
	add("remote_scope", a.RemoteScope.Normalized(), b.RemoteScope.Normalized())
	add("required_languages", nonNil(a.RequiredLanguages), nonNil(b.RequiredLanguages))
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilPlaces(p []extract.Place) []extract.Place {
	if p == nil {
		return []extract.Place{}
	}
	return p
}
