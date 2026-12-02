// Package saveprepnotes is the command behind PUT
// /api/v1/tailorings/{id}/interview-prep/questions/{question_id}/notes: the owner's own notes
// (and answer draft) on one question of a preparation, saved as they are (the owner's text is
// never policed). Audited as tailoring.interview_prep.notes.save, with lengths only.
package saveprepnotes

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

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
	QuestionID  uuid.UUID
	Notes       string
	// AnswerDraft nil keeps the saved draft.
	AnswerDraft *string
}

// Output is where the notes went.
type Output struct {
	PrepID    uuid.UUID
	UpdatedAt time.Time
}

// Handler answers saveInterviewPrepNotes.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("tailoring.save_interview_prep_notes", func(ctx context.Context, in Input) (Output, error) {
		if utf8.RuneCountInString(in.Notes) > domain.MaxOwnerNotes {
			return Output{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/notes", Reason: "is longer than 10000 characters"})
		}
		if in.AnswerDraft != nil && utf8.RuneCountInString(*in.AnswerDraft) > domain.MaxOwnerNotes {
			return Output{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/answer_draft", Reason: "is longer than 10000 characters"})
		}
		var out Output
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.TailoringID); errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			} else if err != nil {
				return err
			}
			p, err := tx.PrepWithQuestionForUpdate(ctx, in.OwnerID, in.TailoringID, in.QuestionID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.InterviewPrepQuestionNotFound.Err()
			}
			if err != nil {
				return err
			}
			now := domain.Now(clock)
			prev := p.Notes.Questions[in.QuestionID]
			next := domain.QuestionNotes{Notes: in.Notes, AnswerDraft: prev.AnswerDraft, UpdatedAt: now}
			if in.AnswerDraft != nil {
				next.AnswerDraft = *in.AnswerDraft
			}
			p.Notes.Questions[in.QuestionID] = next
			p.UpdatedAt = now
			if err := tx.UpdatePrep(ctx, p); err != nil {
				return err
			}
			out = Output{PrepID: p.ID, UpdatedAt: now}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionPrepNotesSave, TargetType: store.TargetInterviewPrep, TargetID: p.ID.String(),
				Before: map[string]any{"notes_length": utf8.RuneCountInString(prev.Notes), "answer_draft_length": utf8.RuneCountInString(prev.AnswerDraft)},
				After: map[string]any{"question_id": in.QuestionID.String(), "notes_length": utf8.RuneCountInString(next.Notes),
					"answer_draft_length": utf8.RuneCountInString(next.AnswerDraft)}})
		})
		return out, err
	})}
}

// Handle implements the saveInterviewPrepNotes operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveInterviewPrepNotesRequestObject) (api.SaveInterviewPrepNotesResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "notes are required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, TailoringID: req.Id, QuestionID: req.QuestionId, Notes: req.Body.Notes,
		AnswerDraft: req.Body.AnswerDraft})
	if err != nil {
		return nil, err
	}
	return api.SaveInterviewPrepNotes200JSONResponse{PrepId: out.PrepID, QuestionId: req.QuestionId, UpdatedAt: out.UpdatedAt}, nil
}
