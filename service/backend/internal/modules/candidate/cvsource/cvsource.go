// Package cvsource finds what the candidate module's queries render or hand out: the saved main
// CV (or the sample while none is saved), the bytes of a CV photo, and the application profile (or
// its default while none is saved).
package cvsource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// MaxPhotoBytes bounds a stored photo read back (they are re-encoded far below it).
const MaxPhotoBytes = 4 << 20

// ErrPhotoNotFound is returned when the owner has no such photo, or its file is gone.
var ErrPhotoNotFound = errors.New("photo not found")

// Source reads documents and photos.
type Source struct {
	Store store.Store
	Blobs blobstore.Store
}

// Current is the main CV to show.
type Current struct {
	Document cvdoc.Document
	// Revision is 0 and UpdatedAt nil while nothing is saved (the sample).
	Revision  int
	UpdatedAt *time.Time
	IsSample  bool
}

// Current returns the saved main CV, or the sample while none is saved.
func (s Source) Current(ctx context.Context, ownerID uuid.UUID) (Current, error) {
	cv, err := s.Store.MainCV(ctx, ownerID)
	if errors.Is(err, store.ErrNotFound) {
		return Current{Document: cvdoc.Sample(), IsSample: true}, nil
	}
	if err != nil {
		return Current{}, err
	}
	updated := cv.UpdatedAt
	return Current{Document: cv.Document, Revision: cv.Revision, UpdatedAt: &updated}, nil
}

// Photo returns the bytes of one of the owner's photos.
func (s Source) Photo(ctx context.Context, ownerID, photoID uuid.UUID) (cvdoc.Photo, domain.Photo, error) {
	p, err := s.Store.Photo(ctx, ownerID, photoID)
	if errors.Is(err, store.ErrNotFound) {
		return cvdoc.Photo{}, domain.Photo{}, ErrPhotoNotFound
	}
	if err != nil {
		return cvdoc.Photo{}, domain.Photo{}, err
	}
	blob, err := s.Blobs.Open(ctx, p.BlobKey)
	if errors.Is(err, blobstore.ErrNotFound) {
		return cvdoc.Photo{}, domain.Photo{}, ErrPhotoNotFound
	}
	if err != nil {
		return cvdoc.Photo{}, domain.Photo{}, fmt.Errorf("open photo: %w", err)
	}
	defer func() { _ = blob.Close() }()
	data, err := io.ReadAll(io.LimitReader(blob, MaxPhotoBytes))
	if err != nil {
		return cvdoc.Photo{}, domain.Photo{}, fmt.Errorf("read photo: %w", err)
	}
	return cvdoc.Photo{ContentType: p.ContentType, Data: data}, p, nil
}

// PhotoToRender returns the photo a rendering of d shows: nil when the layout hides it, the
// document names none, or it cannot be found (the CV renders without it).
func (s Source) PhotoToRender(ctx context.Context, ownerID uuid.UUID, d cvdoc.Document) (*cvdoc.Photo, error) {
	if !d.Layout.PhotoVisible || d.Basics.PhotoID == nil {
		return nil, nil
	}
	photo, _, err := s.Photo(ctx, ownerID, *d.Basics.PhotoID)
	if errors.Is(err, ErrPhotoNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &photo, nil
}

// Profile returns the owner's application profile; while none is saved, the default built from
// the saved main CV (empty without one: the sample's made-up contact is never a default).
func (s Source) Profile(ctx context.Context, ownerID uuid.UUID) (contracts.ProfileView, error) {
	p, err := s.Store.Profile(ctx, ownerID)
	if err == nil {
		updated := p.UpdatedAt
		return contracts.ProfileView{Profile: p.Profile, UpdatedAt: &updated}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return contracts.ProfileView{}, err
	}
	cv, err := s.Store.MainCV(ctx, ownerID)
	switch {
	case err == nil:
		return contracts.ProfileView{Profile: domain.DefaultProfile(&cv.Document), IsDefault: true}, nil
	case errors.Is(err, store.ErrNotFound):
		return contracts.ProfileView{Profile: domain.DefaultProfile(nil), IsDefault: true}, nil
	}
	return contracts.ProfileView{}, err
}
