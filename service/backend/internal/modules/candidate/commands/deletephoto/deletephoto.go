// Package deletephoto is the command behind DELETE /api/v1/cv/photo: take the photo off the main
// CV (basics.photo_id cleared, revision increased). The photo itself is retired, not deleted:
// earlier revisions name it. Without a photo nothing changes. Audited as candidate.cv.photo.remove.
package deletephoto

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Output is the CV's revision after the command (unchanged when there was no photo).
type Output struct {
	Revision int
	Changed  bool
}

// Handler answers deleteCvPhoto.
type Handler struct {
	command cqrs.Handler[uuid.UUID, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.delete_photo", func(ctx context.Context, ownerID uuid.UUID) (Output, error) {
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			cur, err := tx.MainCVForUpdate(ctx, ownerID)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			out.Revision = cur.Revision
			before := cur.Document.Basics.PhotoID
			if before == nil {
				return nil
			}
			doc := cur.Document
			doc.Basics.PhotoID = nil
			now := domain.Now(clock)
			if err := tx.RetirePhotos(ctx, ownerID, uuid.Nil, now); err != nil {
				return err
			}
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: ownerID, Document: doc, Now: now, NewID: newID})
			if err != nil {
				return err
			}
			out = Output{Revision: res.CV.Revision, Changed: true}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionPhotoRemove, TargetType: store.TargetMainCV, TargetID: ownerID.String(),
				Before: map[string]any{"revision": res.Previous, "photo_id": before.String()},
				After:  map[string]any{"revision": res.CV.Revision, "photo_id": nil},
			})
		})
		if err != nil {
			return Output{}, err
		}
		if out.Changed {
			m.CVSaved(ctx, metrics.KindPhotoRemove)
		}
		return out, nil
	})}
}

// Handle implements the deleteCvPhoto operation.
func (h *Handler) Handle(ctx context.Context, _ api.DeleteCvPhotoRequestObject) (api.DeleteCvPhotoResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.command(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return api.DeleteCvPhoto200JSONResponse{PhotoId: nil, Revision: int32(out.Revision)}, nil //nolint:gosec // a revision fits
}
