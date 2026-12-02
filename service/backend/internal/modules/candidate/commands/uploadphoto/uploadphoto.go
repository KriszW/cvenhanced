// Package uploadphoto is the command behind PUT /api/v1/cv/photo: a new photo for the main CV
// (D-08). The upload is checked by its content, turned upright, scaled down and re-encoded as JPEG
// without its metadata (process.go), stored in the blob store, and named by the CV's
// basics.photo_id, with photo_visible switched on; the CV's revision increases. Earlier photos are
// retired, never deleted (revisions name them). While no CV is saved, the sample is saved with the
// photo. Audited as candidate.cv.photo.upload.
package uploadphoto

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// FormField is the multipart field that carries the photo.
const FormField = "file"

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Data    []byte
}

// Output is the photo's id and the CV's new revision.
type Output struct {
	PhotoID  uuid.UUID
	Revision int
}

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Blobs   blobstore.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	Logger  *zap.Logger
}

// Handler answers uploadCvPhoto.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(d Deps) *Handler {
	logger := d.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Handler{command: cqrs.Command("candidate.upload_photo", func(ctx context.Context, in Input) (Output, error) {
		if len(in.Data) > MaxUploadBytes {
			return Output{}, apierrors.CvPhotoTooLarge.WithDetails(map[string]any{"max_bytes": MaxUploadBytes})
		}
		p, err := Process(in.Data)
		switch {
		case errors.Is(err, ErrUnsupported):
			return Output{}, apierrors.CvPhotoUnsupported.Err()
		case errors.Is(err, ErrTooLarge):
			return Output{}, apierrors.CvPhotoTooLarge.WithDetails(map[string]any{"max_pixels": MaxPixels})
		case errors.Is(err, ErrInvalid):
			return Output{}, apierrors.CvPhotoInvalid.Err()
		case err != nil:
			return Output{}, err
		}

		now := domain.Now(d.Clock)
		photo := domain.Photo{ID: d.NewID(), OwnerID: in.OwnerID, ContentType: "image/jpeg", Size: len(p.JPEG),
			Width: p.Width, Height: p.Height, CreatedAt: now}
		photo.BlobKey = domain.PhotoBlobKey(in.OwnerID, photo.ID)
		// The file first: a record never names a missing file. A failed transaction removes it again.
		if err := d.Blobs.Put(ctx, photo.BlobKey, bytes.NewReader(p.JPEG)); err != nil {
			return Output{}, err
		}
		var out Output
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			doc := cvdoc.Sample()
			cur, err := tx.MainCVForUpdate(ctx, in.OwnerID)
			switch {
			case err == nil:
				doc = cur.Document
			case !errors.Is(err, store.ErrNotFound):
				return err
			}
			before := doc.Basics.PhotoID
			doc.Basics.PhotoID = &photo.ID
			doc.Layout.PhotoVisible = true
			if err := tx.InsertPhoto(ctx, photo); err != nil {
				return err
			}
			if err := tx.RetirePhotos(ctx, in.OwnerID, photo.ID, now); err != nil {
				return err
			}
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: in.OwnerID, Document: doc, Now: now, NewID: d.NewID})
			if err != nil {
				return err
			}
			out = Output{PhotoID: photo.ID, Revision: res.CV.Revision}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionPhotoUpload, TargetType: store.TargetMainCV, TargetID: in.OwnerID.String(),
				Before: map[string]any{"revision": res.Previous, "photo_id": idOrNil(before)},
				After: map[string]any{"revision": res.CV.Revision, "photo_id": photo.ID.String(), "bytes": photo.Size,
					"width": photo.Width, "height": photo.Height},
			})
		})
		if err != nil {
			if derr := d.Blobs.Delete(context.WithoutCancel(ctx), photo.BlobKey); derr != nil {
				logger.Warn("could not remove the file of a photo that was not saved", zap.String("blob_key", photo.BlobKey), zap.Error(derr))
			}
			return Output{}, err
		}
		d.Metrics.CVSaved(ctx, metrics.KindPhotoUpload)
		return out, nil
	})}
}

func idOrNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

// Handle implements the uploadCvPhoto operation: it reads the "file" part, at most one byte over
// the limit.
func (h *Handler) Handle(ctx context.Context, req api.UploadCvPhotoRequestObject) (api.UploadCvPhotoResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	var data []byte
	if req.Body != nil {
		for {
			part, err := req.Body.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "the form could not be read"})
			}
			if part.FormName() != FormField {
				_ = part.Close()
				continue
			}
			data, err = io.ReadAll(io.LimitReader(part, MaxUploadBytes+1))
			_ = part.Close()
			if err != nil {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/" + FormField, Reason: "the file could not be read"})
			}
			break
		}
	}
	if data == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/" + FormField, Reason: "a file is required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, Data: data})
	if err != nil {
		return nil, err
	}
	id := out.PhotoID
	return api.UploadCvPhoto200JSONResponse{PhotoId: &id, Revision: int32(out.Revision)}, nil //nolint:gosec // a revision fits
}
