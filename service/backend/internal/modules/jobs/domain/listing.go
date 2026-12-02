// Package domain holds the jobs module's plain types and rules: job listings and their place in
// the application tracker, the browser extension's capture shape with its cleaning and checks
// (mirroring extension/src/shared/listing.ts), the addresses listings are deduplicated by, how a
// new capture merges into a saved listing, and the status rules. No SQL, no HTTP.
package domain

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/textsearch"
	"github.com/google/uuid"
)

// Status is where an application stands.
type Status string

// The tracker's statuses. Archived retires a listing (nothing is deleted); it is left only by a
// restore.
const (
	StatusSaved        Status = "saved"
	StatusApplied      Status = "applied"
	StatusInterviewing Status = "interviewing"
	StatusOffer        Status = "offer"
	StatusRejected     Status = "rejected"
	StatusWithdrawn    Status = "withdrawn"
	StatusArchived     Status = "archived"
)

// Statuses lists every status in tracker order.
var Statuses = []Status{StatusSaved, StatusApplied, StatusInterviewing, StatusOffer, StatusRejected, StatusWithdrawn, StatusArchived}

// Valid reports whether s is a status.
func (s Status) Valid() bool { return slices.Contains(Statuses, s) }

// StatusOrigin is who made a status change (A-09): the owner in the web app (manual, also any
// client that does not say), the browser extension by itself when it saw the owner send an
// application (extension_auto), or the owner's click in the extension (extension_manual).
type StatusOrigin string

// The origins of status changes. Only ever added; a reader shows an unknown one as manual.
const (
	OriginManual          StatusOrigin = "manual"
	OriginExtensionAuto   StatusOrigin = "extension_auto"
	OriginExtensionManual StatusOrigin = "extension_manual"
)

// StatusOrigins lists every origin.
var StatusOrigins = []StatusOrigin{OriginManual, OriginExtensionAuto, OriginExtensionManual}

// Valid reports whether o is an origin.
func (o StatusOrigin) Valid() bool { return slices.Contains(StatusOrigins, o) }

// OrManual is the origin, manual when unknown or empty (a change recorded before origins existed).
func (o StatusOrigin) OrManual() StatusOrigin {
	if o.Valid() {
		return o
	}
	return OriginManual
}

// SourceManual is the source of listings added in the web app; SourceGeneric the extension's
// source for pages of no known site; SourceDiscover marks listings imported from the Discover feed.
const (
	SourceManual   = "manual"
	SourceGeneric  = "generic"
	SourceDiscover = "discover"
)

// CaptureSources are the sites the extension reads listings from (LISTING_SOURCES).
var CaptureSources = []string{
	"linkedin", "indeed", "glassdoor", "greenhouse", "lever", "workday", "smartrecruiters",
	"ashby", "teamtailor", "personio", "stepstone", "profession_hu", SourceGeneric,
}

// How a listing was found (DETECTION_METHODS), plus manual and discover.
const (
	DetectionSite      = "site"
	DetectionJSONLD    = "json_ld"
	DetectionHeuristic = "heuristic"
	DetectionManual    = "manual"
	DetectionDiscover  = "discover"
)

// CaptureDetections are the extension's detection methods.
var CaptureDetections = []string{DetectionSite, DetectionJSONLD, DetectionHeuristic}

// Workplaces are the workplace types (WORKPLACE_TYPES).
var Workplaces = []string{"onsite", "hybrid", "remote"}

// Limits mirror LISTING_LIMITS of the extension, plus the notes the owner writes. Text lengths
// count UTF-16 code units, as the extension (JavaScript) and the browser's maxlength do.
const (
	MaxDescription = 60_000
	MaxField       = 1_000
	MaxItem        = 2_000
	MaxItems       = 100
	MaxExtraInfo   = 50
	MaxLabel       = 200
	MaxURL         = 2_048
	MaxLanguage    = 35
	MaxDate        = 64
	MaxNotes       = 20_000
)

// ExtraInfo is a labelled fact from the page that fits no other field.
type ExtraInfo struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Content is what a listing says: the fields a capture, a manual listing and an AI extraction
// share. Empty strings mean unknown.
type Content struct {
	Title            string
	Company          string
	Location         string
	EmploymentType   string
	WorkplaceType    string
	SalaryText       string
	DescriptionText  string
	Requirements     []string
	NiceToHave       []string
	Responsibilities []string
	Benefits         []string
	ExtraInfo        []ExtraInfo
	Language         string
	PostedAt         *time.Time
	ApplyURL         string
}

// Listing is a job listing the owner saved, with its tracker fields.
type Listing struct {
	ID           uuid.UUID
	OwnerID      uuid.UUID
	Source       string
	URL          string
	CanonicalURL string
	Content
	Detection  string
	Confidence float64
	CapturedAt time.Time
	Status     Status
	AppliedAt  *time.Time
	Notes      string
	// Deadline is a date (midnight UTC).
	Deadline *time.Time
	// EditedFields names the fields the owner changed; a capture never overwrites them.
	EditedFields []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Summary is a listing in a list.
type Summary struct {
	ID            uuid.UUID
	Source        string
	URL           string
	Title         string
	Company       string
	Location      string
	WorkplaceType string
	Status        Status
	AppliedAt     *time.Time
	Deadline      *time.Time
	// StatusOrigin is the origin of the change that set the current status (read from the
	// history by the stores).
	StatusOrigin StatusOrigin
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Summary returns the listing's summary; its StatusOrigin is the store's to fill (manual here).
func (l Listing) Summary() Summary {
	return Summary{
		ID: l.ID, Source: l.Source, URL: l.URL, Title: l.Title, Company: l.Company, Location: l.Location,
		WorkplaceType: l.WorkplaceType, Status: l.Status, AppliedAt: l.AppliedAt, Deadline: l.Deadline,
		StatusOrigin: OriginManual, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
}

// StatusChange is one entry of a listing's status history. From is empty for the first entry;
// Origin says who made it (empty is written as manual).
type StatusChange struct {
	ID         uuid.UUID
	ListingID  uuid.UUID
	OwnerID    uuid.UUID
	From       Status
	To         Status
	At         time.Time
	RecordedAt time.Time
	Origin     StatusOrigin
}

// Derived are the columns a store keeps next to a listing for lookups and search.
type Derived struct {
	URLKey       string
	CanonicalKey string
	// DedupeKey is the canonical key, else the address key; empty without an address. One owner
	// has at most one listing per dedupe key.
	DedupeKey string
	// SearchText is the folded title and company (textsearch.Fold).
	SearchText string
}

// Derived computes the lookup and search columns.
func (l Listing) Derived() Derived {
	d := Derived{URLKey: AddressKey(l.URL), CanonicalKey: AddressKey(l.CanonicalURL)}
	d.DedupeKey = d.CanonicalKey
	if d.DedupeKey == "" {
		d.DedupeKey = d.URLKey
	}
	d.SearchText = textsearch.Fold(l.Title + " " + l.Company)
	return d
}

// Matches reports whether the listing was saved from one of the address keys.
func (d Derived) Matches(keys []string) bool {
	for _, k := range keys {
		if k != "" && (k == d.URLKey || k == d.CanonicalKey || k == d.DedupeKey) {
			return true
		}
	}
	return false
}

// MatchesWords reports whether every folded word appears in the search text.
func (d Derived) MatchesWords(words []string) bool {
	for _, w := range words {
		if !strings.Contains(d.SearchText, w) {
			return false
		}
	}
	return true
}

// Now is the clock rounded to what PostgreSQL stores (microseconds), so a value written and read
// back equals the one answered.
func Now(clock func() time.Time) time.Time {
	return clock().UTC().Truncate(time.Microsecond)
}

// OwnerIDFrom returns the owner id of the request's identity; false when anonymous or when the
// identity is not an owner's (an id that is not a UUID).
func OwnerIDFrom(ctx context.Context) (uuid.UUID, bool) {
	identity := auth.Current(ctx)
	if identity == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(identity.Id)
	return id, err == nil
}

// Field names, as the API names them: audit records, edited and changed fields use them.
const (
	FieldTitle            = "title"
	FieldCompany          = "company"
	FieldLocation         = "location"
	FieldEmploymentType   = "employment_type"
	FieldWorkplaceType    = "workplace_type"
	FieldSalaryText       = "salary_text"
	FieldDescriptionText  = "description_text"
	FieldRequirements     = "requirements"
	FieldNiceToHave       = "nice_to_have"
	FieldResponsibilities = "responsibilities"
	FieldBenefits         = "benefits"
	FieldExtraInfo        = "extra_info"
	FieldLanguage         = "language"
	FieldPostedAt         = "posted_at"
	FieldApplyURL         = "apply_url"
	FieldURL              = "url"
	FieldCanonicalURL     = "canonical_url"
	FieldNotes            = "notes"
	FieldDeadline         = "deadline"
	FieldSource           = "source"
	FieldDetection        = "detection"
	FieldConfidence       = "confidence"
)

// Snapshot is what the audit log records of a listing: what identifies it, never its text.
type Snapshot struct {
	Source  string `json:"source"`
	URL     string `json:"url,omitempty"`
	Title   string `json:"title"`
	Company string `json:"company"`
	Status  Status `json:"status"`
}

// Snapshot returns the audited fields.
func (l Listing) Snapshot() Snapshot {
	return Snapshot{Source: l.Source, URL: l.URL, Title: l.Title, Company: l.Company, Status: l.Status}
}
