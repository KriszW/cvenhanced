// Package getphoto is the query behind GET /api/v1/cv/photo: the photo the saved main CV names,
// as the stored JPEG.
package getphoto

import (
	"bytes"
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Handler answers getCvPhoto.
type Handler struct {
	query cqrs.Handler[uuid.UUID, cvdoc.Photo]
}

// New returns the handler.
func New(src cvsource.Source) *Handler {
	return &Handler{query: cqrs.Query("candidate.get_photo", func(ctx context.Context, ownerID uuid.UUID) (cvdoc.Photo, error) {
		cv, err := src.Store.MainCV(ctx, ownerID)
		if errors.Is(err, store.ErrNotFound) {
			return cvdoc.Photo{}, apierrors.CvPhotoNotFound.Err()
		}
		if err != nil {
			return cvdoc.Photo{}, err
		}
		if cv.Document.Basics.PhotoID == nil {
			return cvdoc.Photo{}, apierrors.CvPhotoNotFound.Err()
		}
		photo, _, err := src.Photo(ctx, ownerID, *cv.Document.Basics.PhotoID)
		if errors.Is(err, cvsource.ErrPhotoNotFound) {
			return cvdoc.Photo{}, apierrors.CvPhotoNotFound.Err()
		}
		return photo, err
	})}
}

// Handle implements the getCvPhoto operation.
func (h *Handler) Handle(ctx context.Context, _ api.GetCvPhotoRequestObject) (api.GetCvPhotoResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	photo, err := h.query(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	cache := "private, no-cache"
	return api.GetCvPhoto200ImagejpegResponse{Body: bytes.NewReader(photo.Data), ContentLength: int64(len(photo.Data)),
		Headers: api.GetCvPhoto200ResponseHeaders{CacheControl: &cache}}, nil
}
