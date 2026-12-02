// Package savecoverletter is the command behind PUT /api/v1/tailorings/{id}/cover-letter: the
// owner's edited letter replaces the stored text, if the editor loaded the stored revision; the
// previous text is kept as a revision. Audited as tailoring.cover_letter.save.
package savecoverletter

import (
	"context"
	"errors"
	"strings"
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
	OwnerID  uuid.UUID
	ID       uuid.UUID
	Revision int
	Content  domain.LetterContent
}

// Output is the letter's new revision.
type Output struct {
	Revision  int
	UpdatedAt time.Time
}

// Handler answers saveCoverLetter.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID) *Handler {
	return &Handler{command: cqrs.Command("tailoring.save_cover_letter", func(ctx context.Context, in Input) (Output, error) {
		content, err := clean(in.Content)
		if err != nil {
			return Output{}, err
		}
		var out Output
		err = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.ID); errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			} else if err != nil {
				return err
			}
			letter, err := tx.CoverLetterForUpdate(ctx, in.ID)
			switch {
			case errors.Is(err, store.ErrNotFound):
				return apierrors.CoverLetterNotReady.Err()
			case err != nil:
				return err
			case letter.Status == domain.StatusPending || letter.Status == domain.StatusRunning:
				return apierrors.CoverLetterInProgress.Err()
			case letter.Content == nil:
				return apierrors.CoverLetterNotReady.Err()
			case letter.Revision != in.Revision:
				return apierrors.CoverLetterRevisionConflict.WithDetails(map[string]any{"current_revision": letter.Revision})
			}
			now := domain.Now(clock)
			if err := tx.InsertLetterRevision(ctx, domain.LetterRevision{ID: newID(), TailoringID: letter.TailoringID, OwnerID: letter.OwnerID,
				Revision: letter.Revision, Content: *letter.Content, SavedAt: letter.UpdatedAt, ReplacedAt: now}); err != nil {
				return err
			}
			previous := letter.Revision
			letter.Content, letter.Revision, letter.Status, letter.ErrorCode, letter.UpdatedAt = &content, letter.Revision+1, domain.StatusReady, "", now
			if err := tx.SaveCoverLetter(ctx, letter); err != nil {
				return err
			}
			out = Output{Revision: letter.Revision, UpdatedAt: now}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionLetterSave, TargetType: store.TargetCoverLetter, TargetID: letter.TailoringID.String(),
				Before: map[string]any{"revision": previous}, After: map[string]any{"revision": letter.Revision, "paragraphs": len(content.Paragraphs)}})
		})
		return out, err
	})}
}

// clean trims the letter and drops empty paragraphs; a letter needs one paragraph.
func clean(c domain.LetterContent) (domain.LetterContent, error) {
	out := domain.LetterContent{Greeting: strings.TrimSpace(c.Greeting), Closing: strings.TrimSpace(c.Closing),
		Signature: strings.TrimSpace(c.Signature), Paragraphs: []string{}}
	for _, p := range c.Paragraphs {
		if p = strings.TrimSpace(p); p != "" {
			out.Paragraphs = append(out.Paragraphs, p)
		}
	}
	if len(out.Paragraphs) == 0 {
		return out, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/content/paragraphs", Reason: "must have a paragraph that is not blank"})
	}
	return out, nil
}

// Handle implements the saveCoverLetter operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveCoverLetterRequestObject) (api.SaveCoverLetterResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a letter is required"})
	}
	b := req.Body.Content
	out, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id, Revision: int(req.Body.Revision),
		Content: domain.LetterContent{Greeting: b.Greeting, Paragraphs: b.Paragraphs, Closing: b.Closing, Signature: b.Signature}})
	if err != nil {
		return nil, err
	}
	return api.SaveCoverLetter200JSONResponse{Revision: int32(out.Revision), UpdatedAt: out.UpdatedAt}, nil //nolint:gosec // a revision fits
}
