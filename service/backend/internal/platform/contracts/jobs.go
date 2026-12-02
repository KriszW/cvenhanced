package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Jobs is what the jobs module offers the other modules (D-29: the jobs module predates this
// package, so internal/app adapts its own reader, jobs/contract.Reader, to this interface).
// Tailoring reads a listing to tailor the main CV to it.
type Jobs interface {
	// Listing is one of the owner's job listings. A listing that does not exist or is not the
	// owner's is the catalogue error LISTING_NOT_FOUND (*apierrors.Error), which a slice may
	// return as it is.
	Listing(ctx context.Context, ownerID, listingID uuid.UUID) (JobListing, error)
}

// JobsTracker imports discovered job board listings into the jobs module's tracker idempotently.
// Adapted in internal/app from jobs/contract.Tracker so listings never imports jobs.
type JobsTracker interface {
	TrackFromDiscover(ctx context.Context, ownerID uuid.UUID, in TrackedListingInput) (TrackedListingResult, error)
}

// TrackedListingInput carries clean job fields from a discovered listing into the tracker.
type TrackedListingInput struct {
	DiscoverID      uuid.UUID
	URL             string
	Title           string
	Company         string
	Location        string
	EmploymentType  string
	WorkplaceType   string
	SalaryText      string
	DescriptionText string
	ExtraInfo       []JobListingFact
	Language        string
	PostedAt        *time.Time
}

// TrackedListingResult identifies the tracked job listing and whether it was newly created.
type TrackedListingResult struct {
	JobsListingID uuid.UUID
	Created       bool
	Status        string
}

// JobListing is what other modules read of a job listing: what it asks for and in which
// language. Empty strings mean unknown; lists are never nil.
type JobListing struct {
	ID               uuid.UUID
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
	ExtraInfo        []JobListingFact
	// Language is the BCP 47 tag of the listing's language (D-12: a tailored CV defaults to it).
	Language string
	URL      string
	ApplyURL string
	// Status is the tracker status (saved, applied, …).
	Status string
}

// JobListingFact is a labelled fact of a listing (labels as the page or JSON-LD gave them).
type JobListingFact struct {
	Label string
	Value string
}
