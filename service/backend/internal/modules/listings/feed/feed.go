// Package feed is the listings module's contract for the alerts module (A-04, A-09, D-26), wired
// in the composition root (internal/app); the alerts module never imports it and keeps its own
// copy of these shapes (modules never import each other).
//
//   - DiscoveredAfter returns the listings discovered after a cursor, oldest first, with every
//     field the alert filter and the Discord message need, and the seed flag (A-09: true for
//     listings found by their source's first successful run; the alerts module skips them).
//     It never skips a listing whose transaction commits after a later one: positions come from
//     a commit-ordered counter (listings.feed_clock).
//   - SearchProfile returns the current search terms with their kinds (D-26: one source of truth).
package feed

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxPage is the most listings one call returns.
const MaxPage = 500

// ErrBadCursor indicates the cursor is not one this feed made.
var ErrBadCursor = errors.New("feed: unreadable cursor")

// Place is a city of a listing; Point is set when the gazetteer knows it.
type Place struct {
	Name    string
	Country string // ISO 3166-1 alpha-2, may be empty
	Point   *geo.Point
}

// SourceLink is one source showing the listing, with the link back its terms ask for.
type SourceLink struct {
	Key  string
	Name string
	URL  string
}

// Salary is a pay range in the currency's minor unit (never a float).
type Salary struct {
	Min      *int64
	Max      *int64
	Currency string // ISO 4217
	Period   string // hour, day, month, year
}

// Item is one listing as the alerts module needs it.
type Item struct {
	ID                uuid.UUID
	Title             string
	Company           string
	Sources           []SourceLink // in the order the listing was seen on them
	WorkMode          string       // remote, hybrid, onsite, unknown
	Cities            []Place
	Countries         []string
	RemoteScope       geo.Scope // geo.ScopeAllows answers "may the user work from HU?"
	Tech              []string  // canonical names
	RequiredLanguages []string  // ISO 639-1 lower-case codes
	Seniority         string    // intern, junior, mid, senior, lead, unknown
	EmploymentType    string    // full_time, part_time, contract, b2b, internship, unknown
	Salary            *Salary
	PostedAt          time.Time
	PostedAtEstimated bool
	DiscoveredAt      time.Time
	// Seed: discovered by its source's first successful run (A-09); store, do not notify.
	Seed bool
}

// Page is one call's answer. Cursor is where the next call continues; it equals the given cursor
// when nothing new was found. Store it only after the items are handled.
type Page struct {
	Items  []Item
	Cursor string
}

// Term is a search profile term: Kind is "role" or "skill".
type Term struct {
	Term string
	Kind string
}

// Feed reads the listings for the alerts module.
type Feed struct {
	pool  *pgxpool.Pool
	names func(key string) string
}

// New builds the feed on pool; names maps a source key to its display name.
func New(pool *pgxpool.Pool, names func(key string) string) *Feed {
	return &Feed{pool: pool, names: names}
}

// DiscoveredAfter returns up to limit (1 to MaxPage) listings discovered after cursor ("" is the
// beginning), oldest first.
func (f *Feed) DiscoveredAfter(ctx context.Context, cursor string, limit int) (Page, error) {
	key, err := decode(cursor)
	if err != nil {
		return Page{}, err
	}
	limit = min(max(limit, 1), MaxPage)
	rows, err := store.FeedAfter(ctx, f.pool, key, limit)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: make([]Item, 0, len(rows)), Cursor: cursor}
	for _, l := range rows {
		page.Items = append(page.Items, f.item(l))
		page.Cursor = encode(store.FeedKey{Seq: *l.FeedSeq, ID: l.ID})
	}
	return page, nil
}

// SearchProfile returns the search terms, in order.
func (f *Feed) SearchProfile(ctx context.Context) ([]Term, error) {
	terms, _, err := store.SearchTerms(ctx, f.pool)
	if err != nil {
		return nil, err
	}
	out := make([]Term, 0, len(terms))
	for _, t := range terms {
		out = append(out, Term{Term: t.Term, Kind: t.Kind})
	}
	return out, nil
}

func (f *Feed) item(l store.Listing) Item {
	lf := l.ListingFields
	it := Item{
		ID: l.ID, Title: lf.Title, Company: lf.Company, WorkMode: string(lf.WorkMode), Countries: lf.Countries,
		RemoteScope: lf.RemoteScope, Tech: lf.Tech, RequiredLanguages: lf.RequiredLanguages,
		Seniority: string(lf.Seniority), EmploymentType: string(lf.EmploymentType),
		PostedAt: lf.PostedAt.UTC(), PostedAtEstimated: lf.PostedAtEstimated, DiscoveredAt: l.DiscoveredAt.UTC(), Seed: l.Seed,
	}
	for _, c := range lf.Cities {
		it.Cities = append(it.Cities, Place{Name: c.Name, Country: c.Country, Point: c.Point})
	}
	for _, p := range l.Postings {
		it.Sources = append(it.Sources, SourceLink{Key: p.Source, Name: f.names(p.Source), URL: p.URL})
	}
	if s := lf.Salary; s != nil {
		it.Salary = &Salary{Min: s.Min, Max: s.Max, Currency: s.Currency, Period: s.Period}
	}
	return it
}

// The cursor: "f1:<seq>:<id>", base64url.
func encode(k store.FeedKey) string {
	return base64.RawURLEncoding.EncodeToString([]byte("f1:" + strconv.FormatInt(k.Seq, 10) + ":" + k.ID.String()))
}

func decode(cursor string) (store.FeedKey, error) {
	if cursor == "" {
		return store.FeedKey{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return store.FeedKey{}, ErrBadCursor
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != "f1" {
		return store.FeedKey{}, ErrBadCursor
	}
	seq, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || seq < 0 {
		return store.FeedKey{}, ErrBadCursor
	}
	id, err := uuid.Parse(parts[2])
	if err != nil {
		return store.FeedKey{}, ErrBadCursor
	}
	return store.FeedKey{Seq: seq, ID: id}, nil
}
