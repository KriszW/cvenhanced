// Package restorerevision is the command behind POST /api/v1/cv/revisions/{id}/restore: an
// earlier version becomes the main CV again; the current one is kept as a revision first, so a
// restore can be undone the same way. Audited as candidate.cv.restore.
package restorerevision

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

// Input is the command's input.
type Input struct {
	OwnerID    uuid.UUID
	RevisionID uuid.UUID
}

// Output is the CV's new revision.
type Output struct {
	Revision  int
	UpdatedAt time.Time
}

// Handler answers restoreCvRevision.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.restore_revision", func(ctx context.Context, in Input) (Output, error) {
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			rev, err := tx.Revision(ctx, in.OwnerID, in.RevisionID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.CvRevisionNotFound.Err()
			}
			if err != nil {
				return err
			}
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: in.OwnerID, Document: rev.Document, Now: domain.Now(clock), NewID: newID})
			if err != nil {
				return err
			}
			out = Output{Revision: res.CV.Revision, UpdatedAt: res.CV.UpdatedAt}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionCVRestore, TargetType: store.TargetMainCV, TargetID: in.OwnerID.String(),
				Before: map[string]any{"revision": res.Previous},
				After: map[string]any{"revision": res.CV.Revision, "restored_revision_id": rev.ID.String(),
					"restored_revision": rev.Revision},
			})
		})
		if err != nil {
			return Output{}, err
		}
		m.CVSaved(ctx, metrics.KindRestore)
		return out, nil
	})}
}

// Handle implements the restoreCvRevision operation.
func (h *Handler) Handle(ctx context.Context, req api.RestoreCvRevisionRequestObject) (api.RestoreCvRevisionResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, RevisionID: req.Id})
	if err != nil {
		return nil, err
	}
	return api.RestoreCvRevision200JSONResponse{Revision: int32(out.Revision), UpdatedAt: out.UpdatedAt}, nil //nolint:gosec // a revision fits
}
