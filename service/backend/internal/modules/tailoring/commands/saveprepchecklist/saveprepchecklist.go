// Package saveprepchecklist is the command behind PUT
// /api/v1/tailorings/{id}/interview-prep/checklist: which entries of a ready preparation's
// checklist the owner ticked, saved with the owner's notes. Audited as
// tailoring.interview_prep.checklist.save.
package saveprepchecklist

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID     uuid.UUID
	TailoringID uuid.UUID
	PrepID      uuid.UUID
	Checked     []bool
}

// Handler answers saveInterviewPrepChecklist.
type Handler struct {
	command cqrs.Handler[Input, time.Time]
}

func count(flags []bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("tailoring.save_interview_prep_checklist", func(ctx context.Context, in Input) (time.Time, error) {
		var updated time.Time
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.TailoringID); errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			} else if err != nil {
				return err
			}
			p, err := tx.PrepForUpdate(ctx, in.OwnerID, in.TailoringID, in.PrepID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.InterviewPrepNotFound.Err()
			}
			if err != nil {
				return err
			}
			if p.Status != domain.StatusReady || p.Content == nil {
				return apierrors.InterviewPrepNotReady.Err()
			}
			if len(in.Checked) != len(p.Content.Checklist) {
				return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/checked", Reason: "must have one flag per checklist entry"})
			}
			now := domain.Now(clock)
			before := count(p.Notes.Checklist)
			p.Notes.Checklist, p.Notes.ChecklistUpdatedAt, p.UpdatedAt = append([]bool{}, in.Checked...), &now, now
			if err := tx.UpdatePrep(ctx, p); err != nil {
				return err
			}
			updated = now
			return tx.Audit(ctx, audit.Entry{Action: store.ActionPrepChecklistSave, TargetType: store.TargetInterviewPrep, TargetID: p.ID.String(),
				Before: map[string]any{"checked": before}, After: map[string]any{"checked": count(in.Checked), "entries": len(in.Checked)}})
		})
		return updated, err
	})}
}

// Handle implements the saveInterviewPrepChecklist operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveInterviewPrepChecklistRequestObject) (api.SaveInterviewPrepChecklistResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "the checklist is required"})
	}
	updated, err := h.command(ctx, Input{OwnerID: ownerID, TailoringID: req.Id, PrepID: req.Body.PrepId, Checked: req.Body.Checked})
	if err != nil {
		return nil, err
	}
	return api.SaveInterviewPrepChecklist200JSONResponse{PrepId: req.Body.PrepId, UpdatedAt: updated}, nil
}
