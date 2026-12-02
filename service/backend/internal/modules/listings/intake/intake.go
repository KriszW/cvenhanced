// Package intake is the listings pipeline (D-19, D-20, D-14): it turns a run's raw postings into
// listings. Prepare extracts the metadata of one posting (pure); Write applies freshness and
// dedupe and stores the result in the run's transaction.
package intake

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// Freshness drops postings published longer ago than this before the scrape (A-03, D-19).
	Freshness = 72 * time.Hour
	// DedupeWindow treats postings of the same company and title discovered within it as the same job
	// (D-20).
	DedupeWindow = 14 * 24 * time.Hour
	// SeenWindow makes postings last seen within it count as seen for adapters that fetch detail pages.
	SeenWindow = 7 * 24 * time.Hour

	maxTitleRunes    = 300
	maxCompanyRunes  = 200
	maxLocationRunes = 300
	maxURLBytes      = 2000
)

// Prepared is one posting after extraction.
type Prepared struct {
	ExternalID string
	URL        string
	// PostedAt as the source gave it (nil: not given; the pipeline estimates it).
	PostedAt *time.Time
	Fields   store.ListingFields
}

var remoteInTitle = regexp.MustCompile(`(?i)\(([^()]*\bremote\b[^()]*)\)|\bremote\s*[-–:]\s*(.+)$`)

// Prepare extracts a raw posting's metadata: the JSON-LD fills what the source's fields leave
// empty, then the rules of the extract package. reason is not empty when the posting cannot be
// used at all (no external id or URL). A posting without a title is prepared: Write can still
// mark it seen when it is stored already (an adapter's list fields), and refuses it otherwise.
func Prepare(raw sources.RawPosting) (p Prepared, reason string) {
	mergeJSONLD(&raw)
	title := extract.Truncate(extract.CleanTitle(extract.OneLine(raw.Title)), maxTitleRunes)
	switch {
	case strings.TrimSpace(raw.ExternalID) == "":
		return p, "missing external id"
	case raw.URL == "" || len(raw.URL) > maxURLBytes:
		return p, "missing or too long url"
	}
	company := extract.Truncate(extract.OneLine(raw.Company), maxCompanyRunes)
	location := extract.Truncate(extract.OneLine(raw.LocationText), maxLocationRunes)
	description := extract.Text(raw.Description, raw.DescriptionHTML)

	mode := extract.DetectWorkMode(raw.WorkMode, title, location, description)
	loc := extract.Locate(location, raw.Cities, raw.Countries)
	scope := geo.Scope{Kind: geo.ScopeUnknown}
	if mode == extract.Remote {
		text := strings.TrimSpace(raw.RemoteText)
		if text == "" {
			if m := remoteInTitle.FindStringSubmatch(raw.Title); m != nil {
				text = strings.TrimSpace(m[1] + m[2])
			}
		}
		scope = extract.RemoteScope(text)
	}
	salary := raw.Salary
	if salary == nil && raw.SalaryText != "" {
		if s, ok := extract.ParseSalary(raw.SalaryText); ok {
			salary = &s
		}
	}
	if salary == nil {
		if s, ok := extract.SalaryInText(description); ok {
			salary = &s
		}
	}
	cityKey := ""
	if mode != extract.Remote && len(loc.Cities) > 0 {
		cityKey = geo.Fold(loc.Cities[0].Name)
	}
	p = Prepared{
		ExternalID: strings.TrimSpace(raw.ExternalID),
		URL:        raw.URL,
		PostedAt:   raw.PostedAt,
		Fields: store.ListingFields{
			Title:             title,
			Company:           company,
			TitleKey:          extract.TitleKey(title),
			CompanyKey:        extract.CompanyKey(company),
			CityKey:           cityKey,
			WorkMode:          mode,
			LocationText:      location,
			Cities:            loc.Cities,
			Countries:         loc.Countries,
			RemoteScope:       scope.Normalized(),
			Seniority:         extract.DetectSeniority(raw.Seniority, title),
			EmploymentType:    extract.DetectEmploymentType(raw.EmploymentType, title+" | "+raw.SalaryText, description),
			Salary:            salary,
			SalaryText:        extract.Truncate(extract.OneLine(raw.SalaryText), 200),
			Tech:              extract.TechStack(raw.Tags, title, description),
			RequiredLanguages: extract.DetectRequiredLanguages(title, description),
			Description:       description,
		},
	}
	return p, ""
}

// mergeJSONLD fills the raw posting's empty fields from its schema.org JobPosting.
func mergeJSONLD(raw *sources.RawPosting) {
	if len(raw.JSONLD) == 0 {
		return
	}
	jp, ok := extract.ParseJobPosting(raw.JSONLD)
	if !ok {
		return
	}
	if raw.Title == "" {
		raw.Title = jp.Title
	}
	if raw.Company == "" {
		raw.Company = jp.Company
	}
	if raw.Description == "" && jp.Description != "" {
		raw.Description, raw.DescriptionHTML = jp.Description, true
	}
	if raw.PostedAt == nil {
		raw.PostedAt = jp.DatePosted
	}
	if raw.EmploymentType == "" || raw.EmploymentType == extract.EmploymentUnknown {
		raw.EmploymentType = extract.ParseEmploymentType(jp.EmploymentType)
	}
	if (raw.WorkMode == "" || raw.WorkMode == extract.WorkModeUnknown) && jp.Remote {
		raw.WorkMode = extract.Remote
	}
	if len(raw.Cities) == 0 {
		raw.Cities = jp.Cities
	}
	if len(raw.Countries) == 0 {
		raw.Countries = jp.Countries
	}
	if raw.RemoteText == "" {
		raw.RemoteText = jp.RemoteText
	}
	if raw.Salary == nil {
		raw.Salary = jp.Salary
	}
	if raw.URL == "" {
		raw.URL = jp.URL
	}
}

// Run is the run a write belongs to.
type Run struct {
	Source string
	// StartedAt is the scrape time: freshness is measured from it, and it is the discovery and
	// first-seen time of what the run finds.
	StartedAt time.Time
	// Seed: the source never had a successful run, so what this run discovers is stored silently
	// (A-09).
	Seed bool
}

// Write stores a run's prepared postings in its transaction (D-19, D-20). A posting stored before
// (the same source and external id) is seen again whatever its age: its posting and its listing
// are marked seen now, and the listing's fields only improve (Improve: never an empty, unknown or
// estimated value over a known one). A new posting published more than 72 hours before the scrape
// is dropped and counted; one without a date takes its first-seen time and is marked estimated;
// one without a title cannot be taken in (an adapter may return a posting it saw before with its
// list fields only) and counts as unreadable. Otherwise the same normalised company and title (and
// city, unless remote) within 14 days attach the posting to that listing, which it may improve;
// otherwise it is a new listing. It returns the counts and the ids of the new listings (for the
// feed clock, which the caller takes last).
func Write(ctx context.Context, tx pgx.Tx, run Run, postings []Prepared, newID func() uuid.UUID) (store.Counts, []uuid.UUID, error) {
	var c store.Counts
	var created []uuid.UUID
	now := run.StartedAt
	cutoff := run.StartedAt.Add(-Freshness)
	for _, p := range postings {
		existing, err := store.FindPosting(ctx, tx, run.Source, p.ExternalID)
		if err != nil {
			return c, nil, err
		}
		f := p.Fields
		if p.PostedAt != nil {
			f.PostedAt = *p.PostedAt
		} else {
			f.PostedAt, f.PostedAtEstimated = now, true
		}
		if existing != nil {
			if err := store.UpdatePosting(ctx, tx, existing.ID, p.URL, f.Title, p.PostedAt, now); err != nil {
				return c, nil, err
			}
			if err := improve(ctx, tx, existing.ListingID, f, run.Source, now); err != nil {
				return c, nil, err
			}
			c.Kept++
			c.Updated++
			continue
		}
		if f.Title == "" {
			c.ParseFailed++
			continue
		}
		if f.PostedAt.Before(cutoff) {
			c.TooOld++
			continue
		}
		c.Kept++
		if err := store.LockDedupeKey(ctx, tx, f.CompanyKey, f.TitleKey); err != nil {
			return c, nil, err
		}
		listingID, found, err := store.FindDuplicate(ctx, tx, f.CompanyKey, f.TitleKey, f.CityKey,
			f.WorkMode == extract.Remote, now.Add(-DedupeWindow))
		if err != nil {
			return c, nil, err
		}
		if found {
			c.Merged++
			if err := improve(ctx, tx, listingID, f, run.Source, now); err != nil {
				return c, nil, err
			}
		} else {
			listingID = newID()
			if err := store.InsertListing(ctx, tx, listingID, run.Source, f, now, run.Seed); err != nil {
				return c, nil, err
			}
			created = append(created, listingID)
			c.New++
		}
		if err := store.InsertPosting(ctx, tx, store.NewPosting{ID: newID(), ListingID: listingID, Source: run.Source,
			ExternalID: p.ExternalID, URL: p.URL, Title: f.Title, PostedAt: p.PostedAt}, now); err != nil {
			return c, nil, err
		}
	}
	return c, created, nil
}

// improve locks a listing, improves its fields with a posting of it read now (Improve) and marks
// it seen.
func improve(ctx context.Context, tx pgx.Tx, id uuid.UUID, in store.ListingFields, source string, now time.Time) error {
	stored, origin, err := store.LockListing(ctx, tx, id)
	if err != nil {
		return err
	}
	return store.UpdateListing(ctx, tx, id, Improve(stored, in, origin == source), now)
}
