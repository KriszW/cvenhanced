// Package savedocument is the command behind PUT /api/v1/tailorings/{id}/document: the owner's
// edited tailored CV replaces the stored one, if the editor loaded the stored revision. The owner
// may add facts (only AI output is policed), but the edit is still compared with the main CV it was
// made from and what that does not have is reported (honesty_report.user_unverified). Each changed
// item goes to the change log as user_edit. Audited as tailoring.document.save.
package savedocument

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	ID       uuid.UUID
	Revision int
	Document cvdoc.Document
}

// Output is the new revision and the report of the edit.
type Output struct {
	Revision  int
	UpdatedAt time.Time
	Honesty   domain.HonestyReport
}

// Handler answers saveTailoredDocument.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("tailoring.save_document", func(ctx context.Context, in Input) (Output, error) {
		doc := in.Document
		doc.Normalise()
		if errs := cvdoc.Validate(&doc, "/document"); len(errs) > 0 {
			return Output{}, apierrors.Validation(errs...)
		}
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			t, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			}
			if err != nil {
				return err
			}
			if t.Status != domain.StatusReady || t.Document == nil || t.Source == nil {
				return apierrors.TailoringNotReady.Err()
			}
			if t.Revision != in.Revision {
				return apierrors.TailoringRevisionConflict.WithDetails(map[string]any{"current_revision": t.Revision})
			}
			// A photo can only be the main CV's (photos are uploaded there).
			if id := doc.Basics.PhotoID; id != nil && (t.Source.Basics.PhotoID == nil || *t.Source.Basics.PhotoID != *id) {
				return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/document/basics/photo_id", Reason: "is not the main CV's photo"})
			}
			var gaps []string
			if t.Match != nil {
				gaps = t.Match.MissingKeywords
			}
			unverified := domain.AuditUserEdit(domain.CheckInput{Main: *t.Source, Draft: doc, Language: doc.Layout.Language, GapTerms: gaps})
			edits := domain.UserEdits(*t.Document, doc)
			honesty := domain.NewHonestyReport(nil)
			if t.Honesty != nil {
				honesty = *t.Honesty
			}
			honesty.UserUnverified = unverified
			now := domain.Now(clock)
			previous := t.Revision
			t.Document, t.Revision, t.UpdatedAt, t.Honesty = &doc, t.Revision+1, now, &honesty
			t.Language, t.TemplateID, t.PageCount = doc.Layout.Language, doc.Layout.TemplateID, 0
			t.ChangeLog = domain.AppendChanges(t.ChangeLog, edits...)
			if err := tx.UpdateTailoring(ctx, t); err != nil {
				return err
			}
			out = Output{Revision: t.Revision, UpdatedAt: now, Honesty: honesty}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionDocumentSave, TargetType: store.TargetTailoring, TargetID: t.ID.String(),
				Before: map[string]any{"revision": previous},
				After:  map[string]any{"revision": t.Revision, "edits": len(edits), "user_unverified": len(unverified)}})
		})
		return out, err
	})}
}

// Handle implements the saveTailoredDocument operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveTailoredDocumentRequestObject) (api.SaveTailoredDocumentResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a CV document is required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id, Revision: int(req.Body.Revision), Document: req.Body.Document})
	if err != nil {
		return nil, err
	}
	return api.SaveTailoredDocument200JSONResponse{Revision: int32(out.Revision), UpdatedAt: out.UpdatedAt, //nolint:gosec // a revision fits
		HonestyReport: apimap.Honesty(out.Honesty)}, nil
}
