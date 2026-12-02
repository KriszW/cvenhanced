// Package domain holds the candidate module's plain types and rules: the main CV with its
// revision, earlier revisions, CV photos and the application profile, and who the request is for.
package domain

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// MainCV is the owner's main CV.
type MainCV struct {
	OwnerID   uuid.UUID
	Document  cvdoc.Document
	Revision  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Revision is an earlier version of the main CV: the document as it was before a change.
type Revision struct {
	ID       uuid.UUID
	OwnerID  uuid.UUID
	Revision int
	Document cvdoc.Document
	// SavedAt is when this version was saved; ReplacedAt when it stopped being current.
	SavedAt    time.Time
	ReplacedAt time.Time
}

// RevisionSummary is a revision as the list shows it (without the document).
type RevisionSummary struct {
	ID         uuid.UUID
	Revision   int
	Name       string
	Headline   string
	TemplateID cvdoc.TemplateID
	SavedAt    time.Time
	ReplacedAt time.Time
}

// Photo is a stored CV photo (a re-encoded JPEG in the blob store).
type Photo struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	BlobKey     string
	ContentType string
	Size        int
	Width       int
	Height      int
	CreatedAt   time.Time
	RetiredAt   *time.Time
}

// PhotoBlobKey is where a photo's bytes live in the blob store.
func PhotoBlobKey(ownerID, photoID uuid.UUID) string {
	return "cv-photos/" + ownerID.String() + "/" + photoID.String()
}

// Profile is the stored application profile.
type Profile struct {
	OwnerID   uuid.UUID
	Profile   contracts.ApplicationProfile
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OwnerIDFrom returns the owner id of the request's identity; false when anonymous or when the
// identity's id is not a UUID.
func OwnerIDFrom(ctx context.Context) (uuid.UUID, bool) {
	identity := auth.Current(ctx)
	if identity == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(identity.Id)
	return id, err == nil
}

// Now is the clock's time in UTC, to the microsecond (what PostgreSQL keeps).
func Now(clock func() time.Time) time.Time { return clock().UTC().Truncate(time.Microsecond) }
