// Package contracts holds the small query contracts modules offer each other (module boundaries:
// modules never import each other). A module implements its contract and provides it in its fx
// module; the composition root (internal/app) puts them together; a consumer asks for the
// interface. The types here are the ones both sides need, nothing more.
package contracts

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Candidate is what the candidate module offers: the owner's main CV, its photo and the
// application profile (D-18). Tailoring reads the main CV to tailor it; autofill reads the
// profile and the CV to fill application forms.
type Candidate interface {
	// CurrentCV is the owner's saved main CV; ErrNoMainCV while nothing is saved (the editor's
	// sample is never handed out as a real CV).
	CurrentCV(ctx context.Context, ownerID uuid.UUID) (MainCV, error)
	// CVPhoto is a photo of the owner's CVs by its id (a document's basics.photo_id), current or
	// earlier; ErrPhotoNotFound when the owner has no such photo.
	CVPhoto(ctx context.Context, ownerID, photoID uuid.UUID) (cvdoc.Photo, error)
	// Profile is the owner's application profile; before it is saved, the default built from
	// the main CV (IsDefault).
	Profile(ctx context.Context, ownerID uuid.UUID) (ProfileView, error)
}

// Errors of Candidate.
var (
	ErrNoMainCV      = errors.New("no main CV is saved")
	ErrPhotoNotFound = errors.New("no such photo")
)

// MainCV is the saved main CV. Document may share its memory with other callers: read it, and
// change only a copy (cvdoc.Document.Clone).
type MainCV struct {
	Document  cvdoc.Document
	Revision  int
	UpdatedAt time.Time
}

// ProfileView is the application profile with whether it is still the default.
type ProfileView struct {
	Profile   ApplicationProfile
	IsDefault bool
	// UpdatedAt is nil while the profile is the default.
	UpdatedAt *time.Time
}
