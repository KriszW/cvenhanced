// Package reader implements the candidate module's query contract (contracts.Candidate) for the
// other modules: the saved main CV, its photos and the application profile.
package reader

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Reader is the candidate module's side of contracts.Candidate.
type Reader struct {
	currentCV cqrs.Handler[uuid.UUID, contracts.MainCV]
	photo     cqrs.Handler[photoKey, cvdoc.Photo]
	profile   cqrs.Handler[uuid.UUID, contracts.ProfileView]
}

type photoKey struct{ owner, photo uuid.UUID }

var _ contracts.Candidate = (*Reader)(nil)

// New returns the reader.
func New(src cvsource.Source) *Reader {
	return &Reader{
		currentCV: cqrs.Query("candidate.contract_current_cv", func(ctx context.Context, ownerID uuid.UUID) (contracts.MainCV, error) {
			cv, err := src.Store.MainCV(ctx, ownerID)
			if errors.Is(err, store.ErrNotFound) {
				return contracts.MainCV{}, contracts.ErrNoMainCV
			}
			if err != nil {
				return contracts.MainCV{}, err
			}
			return contracts.MainCV{Document: cv.Document, Revision: cv.Revision, UpdatedAt: cv.UpdatedAt}, nil
		}),
		photo: cqrs.Query("candidate.contract_cv_photo", func(ctx context.Context, k photoKey) (cvdoc.Photo, error) {
			p, _, err := src.Photo(ctx, k.owner, k.photo)
			if errors.Is(err, cvsource.ErrPhotoNotFound) {
				return cvdoc.Photo{}, contracts.ErrPhotoNotFound
			}
			return p, err
		}),
		profile: cqrs.Query("candidate.contract_profile", src.Profile),
	}
}

// CurrentCV implements contracts.Candidate.
func (r *Reader) CurrentCV(ctx context.Context, ownerID uuid.UUID) (contracts.MainCV, error) {
	return r.currentCV(ctx, ownerID)
}

// CVPhoto implements contracts.Candidate.
func (r *Reader) CVPhoto(ctx context.Context, ownerID, photoID uuid.UUID) (cvdoc.Photo, error) {
	return r.photo(ctx, photoKey{owner: ownerID, photo: photoID})
}

// Profile implements contracts.Candidate.
func (r *Reader) Profile(ctx context.Context, ownerID uuid.UUID) (contracts.ProfileView, error) {
	return r.profile(ctx, ownerID)
}
