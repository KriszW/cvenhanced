// Package savecv is the command behind PUT /api/v1/cv: replace the whole main CV, if the editor
// loaded the revision that is stored (optimistic concurrency); the previous document is kept as a
// revision. Audited as candidate.cv.save (revision numbers only, never the document).
package savecv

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
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	Revision int
	Document cvdoc.Document
}

// Output is the CV's new revision.
type Output struct {
	Revision  int
	UpdatedAt time.Time
}

// Handler answers saveMainCv.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.save_cv", func(ctx context.Context, in Input) (Output, error) {
		doc := in.Document
		doc.Normalise()
		if errs := cvdoc.Validate(&doc, "/document"); len(errs) > 0 {
			return Output{}, apierrors.Validation(errs...)
		}
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if id := doc.Basics.PhotoID; id != nil {
				ok, err := tx.PhotoExists(ctx, in.OwnerID, *id)
				if err != nil {
					return err
				}
				if !ok {
					return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/document/basics/photo_id", Reason: "is not one of the CV's photos"})
				}
			}
			expected := in.Revision
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: in.OwnerID, Document: doc, Expected: &expected,
				Now: domain.Now(clock), NewID: newID})
			if err != nil {
				return err
			}
			out = Output{Revision: res.CV.Revision, UpdatedAt: res.CV.UpdatedAt}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionCVSave, TargetType: store.TargetMainCV, TargetID: in.OwnerID.String(),
				Before: map[string]any{"revision": res.Previous},
				After:  map[string]any{"revision": res.CV.Revision, "kept_revision_id": nilIfZero(res.RevisionID)},
			})
		})
		var stale store.ErrStale
		if errors.As(err, &stale) {
			details := map[string]any{}
			if stale.Current >= 0 {
				details["current_revision"] = stale.Current
			}
			return Output{}, apierrors.CvRevisionConflict.WithDetails(details)
		}
		if err != nil {
			return Output{}, err
		}
		m.CVSaved(ctx, metrics.KindEdit)
		return out, nil
	})}
}

func nilIfZero(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id.String()
}

// Handle implements the saveMainCv operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveMainCvRequestObject) (api.SaveMainCvResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a CV document is required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, Revision: int(req.Body.Revision), Document: req.Body.Document})
	if err != nil {
		return nil, err
	}
	return api.SaveMainCv200JSONResponse{Revision: int32(out.Revision), UpdatedAt: out.UpdatedAt}, nil //nolint:gosec // a revision fits
}
