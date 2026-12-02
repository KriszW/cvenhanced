// Package applyimport is the command behind POST /api/v1/cv/imports/{id}/apply: a ready import's
// draft becomes the main CV (replace: its presentation and photo stay) or is merged into it (merge:
// only what it lacks is added, empty personal details filled). Either way through the same
// revision-checked save as the editor: the revision the review showed must be the stored one, and
// the previous CV is kept as a revision, so restoring it undoes the import. The import is then
// retired as applied. Audited as candidate.cv.import.apply (revision numbers, the import's id, the
// mode and counts, never the document).
package applyimport

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	ImportID uuid.UUID
	Mode     string
	Revision int
}

// Output is the main CV's new revision and what the draft added.
type Output struct {
	Revision  int
	UpdatedAt time.Time
	Applied   importing.Applied
}

// Handler answers applyCvImport.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.apply_import", func(ctx context.Context, in Input) (Output, error) {
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			imp, err := tx.ImportForUpdate(ctx, in.OwnerID, in.ImportID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.CvImportNotFound.Err()
			}
			if err != nil {
				return err
			}
			switch {
			case imp.Status == domain.ImportApplied || imp.Status == domain.ImportDiscarded:
				return apierrors.CvImportClosed.WithDetails(map[string]any{"status": string(imp.Status)})
			case imp.Status != domain.ImportReady || imp.Draft == nil:
				return apierrors.CvImportNotReady.WithDetails(map[string]any{"status": string(imp.Status)})
			}
			var current *cvdoc.Document
			cur, err := tx.MainCVForUpdate(ctx, in.OwnerID)
			switch {
			case err == nil:
				current = &cur.Document
			case !errors.Is(err, store.ErrNotFound):
				return err
			}
			if cur.Revision != in.Revision {
				return store.ErrStale{Current: cur.Revision}
			}
			var doc cvdoc.Document
			var applied importing.Applied
			if in.Mode == domain.ModeMerge {
				doc, applied = importing.Merge(current, *imp.Draft)
			} else {
				doc, applied = importing.Replace(current, *imp.Draft)
			}
			if errs := cvdoc.Validate(&doc, "/document"); len(errs) > 0 {
				return apierrors.Validation(errs...)
			}
			expected := in.Revision
			now := domain.Now(clock)
			res, err := store.Replace(ctx, tx, store.Change{OwnerID: in.OwnerID, Document: doc, Expected: &expected, Now: now, NewID: newID})
			if err != nil {
				return err
			}
			imp.Status, imp.AppliedAt, imp.AppliedMode, imp.AppliedRevision = domain.ImportApplied, &now, in.Mode, res.CV.Revision
			if err := tx.UpdateImport(ctx, imp); err != nil {
				return err
			}
			out = Output{Revision: res.CV.Revision, UpdatedAt: res.CV.UpdatedAt, Applied: applied}
			after := map[string]any{"revision": res.CV.Revision, "import_id": imp.ID.String(), "mode": in.Mode,
				"added": applied.Added, "skipped": applied.Skipped}
			if res.RevisionID != uuid.Nil {
				after["kept_revision_id"] = res.RevisionID.String()
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionImportApply, TargetType: store.TargetMainCV, TargetID: in.OwnerID.String(),
				Before: map[string]any{"revision": res.Previous},
				After:  after,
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
		kind := metrics.KindImportReplace
		if in.Mode == domain.ModeMerge {
			kind = metrics.KindImportMerge
		}
		m.CVSaved(ctx, kind)
		return out, nil
	})}
}

// Handle implements the applyCvImport operation.
func (h *Handler) Handle(ctx context.Context, req api.ApplyCvImportRequestObject) (api.ApplyCvImportResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a mode and a revision are required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, ImportID: req.Id, Mode: string(req.Body.Mode), Revision: int(req.Body.Revision)})
	if err != nil {
		return nil, err
	}
	return api.ApplyCvImport200JSONResponse{
		Revision:  int32(out.Revision), //nolint:gosec // a revision fits
		UpdatedAt: out.UpdatedAt,
		Added:     int32(out.Applied.Added),   //nolint:gosec // bounded by the section limits
		Skipped:   int32(out.Applied.Skipped), //nolint:gosec // bounded by the section limits
	}, nil
}
