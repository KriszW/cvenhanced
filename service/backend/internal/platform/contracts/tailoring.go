package contracts

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Tailoring is what the tailoring module offers the other modules: the tailored CV of a job
// listing, its PDF and its cover letter's PDF. Autofill attaches them to an application form's
// upload fields (D-15) and falls back to the main CV when a listing has no tailored CV.
type Tailoring interface {
	// CurrentTailoring is the newest ready tailoring of one of the owner's listings;
	// ErrNoTailoring when the listing has none ready (none made, or still running, or failed).
	CurrentTailoring(ctx context.Context, ownerID, listingID uuid.UUID) (TailoredCV, error)
	// ExportPDF renders one of the owner's ready tailorings as a PDF named
	// "<name> - <company> - <listing title>.pdf". ErrNoTailoring when the owner has no such
	// tailoring or it is not ready; renderer failures are the catalogue's RENDER_* errors.
	ExportPDF(ctx context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error)
	// ExportCoverLetterPDF renders the cover letter of one of the owner's ready tailorings as a
	// PDF named "<name> - <company> - <listing title> - <Cover letter>.pdf" (the word in the
	// letter's language), dated today; the last written text, also while a new one is being
	// written. ErrNoTailoring when the owner has no such ready tailoring, ErrNoCoverLetter when it
	// has no written letter; renderer failures are the catalogue's RENDER_* errors.
	ExportCoverLetterPDF(ctx context.Context, ownerID, tailoringID uuid.UUID) (cvdoc.File, error)
}

// ErrNoTailoring is returned by Tailoring when there is no ready tailoring to hand out.
var ErrNoTailoring = errors.New("no ready tailored CV")

// ErrNoCoverLetter is returned by Tailoring when a ready tailoring has no written cover letter.
var ErrNoCoverLetter = errors.New("no written cover letter")

// TailoredCV is a ready tailored CV.
type TailoredCV struct {
	ID        uuid.UUID
	ListingID uuid.UUID
	// Document is the tailored CV (the owner's edits included), in Language.
	Document cvdoc.Document
	Language string
	// Revision is the tailored CV's own revision (1 for the AI's version, more after edits).
	Revision  int
	UpdatedAt time.Time
	// CoverLetter is the tailoring's written cover letter; nil when none has been written.
	CoverLetter *TailoredCoverLetter
}

// TailoredCoverLetter is the written cover letter of a ready tailoring.
type TailoredCoverLetter struct {
	Language string
	// Revision is the letter's revision (1 for the first text, more after edits and rewrites).
	Revision  int
	UpdatedAt time.Time
	// Filename is the name ExportCoverLetterPDF gives the PDF.
	Filename string
}
