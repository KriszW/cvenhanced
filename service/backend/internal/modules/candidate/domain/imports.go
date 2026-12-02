package domain

import (
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// ImportFormat is what an uploaded CV file was, read from its content.
type ImportFormat string

// The import formats (D-06), and the owner's LinkedIn profile as the browser extension read it
// (D-30: no file; createprofileimport).
const (
	FormatPDF             ImportFormat = "pdf"
	FormatDOCX            ImportFormat = "docx"
	FormatJSONResume      ImportFormat = "json_resume"
	FormatLinkedInProfile ImportFormat = "linkedin_profile"
)

// ImportStatus is where an import is.
type ImportStatus string

// The statuses of an import. Applied and discarded imports are retired: kept, never deleted.
const (
	ImportPending   ImportStatus = "pending"
	ImportReady     ImportStatus = "ready"
	ImportFailed    ImportStatus = "failed"
	ImportApplied   ImportStatus = "applied"
	ImportDiscarded ImportStatus = "discarded"
)

// Modes of applying an import.
const (
	ModeReplace = "replace"
	ModeMerge   = "merge"
)

// MaxImportBytes is the largest CV file an import takes (10 MB; with its form it stays under the
// proxy's 10 MiB body limit).
const MaxImportBytes = 10_000_000

// ImportFileRetention is how long an uploaded CV file is kept (it is personal data); the import and
// its draft stay.
const ImportFileRetention = 7 * 24 * time.Hour

// Import is an uploaded CV file and the draft read from it.
type Import struct {
	ID       uuid.UUID
	OwnerID  uuid.UUID
	Format   ImportFormat
	FileName string
	FileSize int
	// BlobKey is where the uploaded file is (until FileDeletedAt).
	BlobKey string
	Status  ImportStatus
	// Error is the catalogue name of why it failed (status failed).
	Error     string
	TextStats *TextStats
	Draft     *cvdoc.Document
	Flags     []Flag
	CreatedAt time.Time
	// CompletedAt is when the draft was ready, or the import failed.
	CompletedAt     *time.Time
	AppliedAt       *time.Time
	AppliedMode     string
	AppliedRevision int
	DiscardedAt     *time.Time
	FileDeletedAt   *time.Time
	// LeaseUntil is how long the worker that claimed a pending import may take; Attempts counts
	// the claims.
	LeaseUntil *time.Time
	Attempts   int
}

// ImportSummary is an import as the list shows it.
type ImportSummary struct {
	ID        uuid.UUID
	Format    ImportFormat
	FileName  string
	Status    ImportStatus
	Flags     int
	CreatedAt time.Time
}

// ImportBlobKey is where an import's file lives in the blob store.
func ImportBlobKey(ownerID, importID uuid.UUID) string {
	return "cv-imports/" + ownerID.String() + "/" + importID.String()
}

// ProfileImportKey is the blob key of a profile import: it names no file (the column is required
// and unique), and the import is stored with its file already gone, so the clean-up never looks.
func ProfileImportKey(ownerID, importID uuid.UUID) string {
	return "profile-imports/" + ownerID.String() + "/" + importID.String()
}

// TextStats describe the text extracted from a PDF or DOCX (never the text itself).
type TextStats struct {
	Characters int  `json:"characters"`
	Words      int  `json:"words"`
	Lines      int  `json:"lines"`
	Pages      int  `json:"pages,omitempty"`
	Truncated  bool `json:"truncated"`
}

// FlagCode is what an import changed or wants checked.
type FlagCode string

// The flag codes (the contract's CvImportFlag.code).
const (
	FlagOrganisationNotFound FlagCode = "organisation_not_found"
	FlagDateNotFound         FlagCode = "date_not_found"
	FlagDateMonthUnverified  FlagCode = "date_month_unverified"
	FlagNumberNotFound       FlagCode = "number_not_found"
	FlagContactNotFound      FlagCode = "contact_not_found"
	FlagNameNotFound         FlagCode = "name_not_found"
	FlagInvalidValue         FlagCode = "invalid_value"
	FlagLevelMapped          FlagCode = "level_mapped"
	FlagTextShortened        FlagCode = "text_shortened"
	FlagLimitExceeded        FlagCode = "limit_exceeded"
	FlagNotImported          FlagCode = "not_imported"
	FlagNotInText            FlagCode = "not_in_text"
)

// Flag actions: dropped from the draft, or kept in it for the owner to check.
const (
	ActionDropped = "dropped"
	ActionKept    = "kept"
)

// MaxFlagValue is the longest value a flag repeats.
const MaxFlagValue = 600

// Flag is one thing an import changed or wants checked. Path is a JSON pointer into the draft (a
// field, or the section of an item that was left out); Value is the value concerned.
type Flag struct {
	Code   FlagCode `json:"code"`
	Action string   `json:"action"`
	Path   string   `json:"path"`
	Value  string   `json:"value"`
}
