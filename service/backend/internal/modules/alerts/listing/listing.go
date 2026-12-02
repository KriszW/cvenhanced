// Package listing is what the alerts module reads about listings: its own copy of the shapes of the
// listings module's feed and search-profile contract (modules never import each other). The
// composition root (internal/app) adapts the listings module's feed onto Reader.
package listing

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
)

// Work modes as the listings module writes them.
const (
	WorkModeRemote  = "remote"
	WorkModeHybrid  = "hybrid"
	WorkModeOnsite  = "onsite"
	WorkModeUnknown = "unknown"
)

// Term kinds of the search profile (D-26).
const (
	KindRole  = "role"
	KindSkill = "skill"
)

// ErrBadCursor indicates the feed did not make the stored cursor.
var ErrBadCursor = errors.New("listing feed: unreadable cursor")

// Place is a city of a listing; Point is set when the gazetteer knows it.
type Place struct {
	Name    string
	Country string
	Point   *geo.Point
}

// Source is one source showing the listing, with its link back.
type Source struct {
	Key  string
	Name string
	URL  string
}

// Salary is a pay range in the currency's minor unit.
type Salary struct {
	Min      *int64
	Max      *int64
	Currency string
	Period   string
}

// Listing is one newly discovered listing.
type Listing struct {
	ID                uuid.UUID
	Title             string
	Company           string
	Sources           []Source
	WorkMode          string
	Cities            []Place
	Countries         []string
	RemoteScope       geo.Scope
	Tech              []string
	RequiredLanguages []string
	Seniority         string
	EmploymentType    string
	Salary            *Salary
	PostedAt          time.Time
	PostedAtEstimated bool
	DiscoveredAt      time.Time
	// Seed: found by its source's first run (A-09): stored silently, never notified.
	Seed bool
}

// Page is one read of the feed. Cursor is where the next read continues.
type Page struct {
	Listings []Listing
	Cursor   string
}

// Term is a search profile term. Skill is the technology's canonical name for a skill term ("Go"
// for "golang"), as listings' tech stacks name it; empty for a role.
type Term struct {
	Term  string
	Kind  string
	Skill string
}

// Reader is the listings module's contract as the alerts module sees it.
type Reader interface {
	// DiscoveredAfter returns up to limit listings discovered after cursor ("" = the beginning),
	// oldest first, in commit order (never skipping one that committed late).
	DiscoveredAfter(ctx context.Context, cursor string, limit int) (Page, error)
	// SearchProfile returns the search profile's terms (its one source of truth).
	SearchProfile(ctx context.Context) ([]Term, error)
	// AvailableSkills returns the canonical technology names the extraction dictionary recognises.
	AvailableSkills() []string
	// CanonicalSkill resolves an alias ("golang") to its canonical technology name ("Go").
	CanonicalSkill(term string) (string, bool)
}
