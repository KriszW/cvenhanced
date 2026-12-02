// Package createcoverletter is the command behind POST /api/v1/tailorings/{id}/cover-letter:
// queue a cover letter for a ready tailoring, with a tone and a length; the background job writes
// it (AI task tailoring.cover_letter). A letter written before stays readable (and is kept as a
// revision once the new one is ready). Audited as tailoring.cover_letter.create.
package createcoverletter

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
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	Tone    domain.Tone
	Length  domain.Length
}

// Handler answers createCoverLetter.
type Handler struct {
	command cqrs.Handler[Input, domain.CoverLetter]
	kick    func()
}

// New returns the handler.
func New(s store.Store, client ai.Client, clock func() time.Time, kick func()) *Handler {
	return &Handler{kick: kick, command: cqrs.Command("tailoring.create_cover_letter", func(ctx context.Context, in Input) (domain.CoverLetter, error) {
		var out domain.CoverLetter
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			t, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			}
			if err != nil {
				return err
			}
			if t.Status != domain.StatusReady {
				return apierrors.TailoringNotReady.Err()
			}
			if !client.Configured() {
				return apierrors.AINotConfigured.Err()
			}
			now := domain.Now(clock)
			letter, err := tx.CoverLetterForUpdate(ctx, t.ID)
			switch {
			case errors.Is(err, store.ErrNotFound):
				letter = domain.NewCoverLetter(t, in.Tone, in.Length, now)
			case err != nil:
				return err
			case letter.Status == domain.StatusPending || letter.Status == domain.StatusRunning:
				return apierrors.CoverLetterInProgress.Err()
			default:
				letter.Status, letter.Tone, letter.Length, letter.Language = domain.StatusPending, in.Tone, in.Length, t.Language
				letter.Attempts, letter.ErrorCode, letter.NextAttemptAt, letter.LeaseUntil, letter.UpdatedAt = 0, "", now, nil, now
			}
			if err := tx.SaveCoverLetter(ctx, letter); err != nil {
				return err
			}
			out = letter
			return tx.Audit(ctx, audit.Entry{Action: store.ActionLetterCreate, TargetType: store.TargetCoverLetter, TargetID: t.ID.String(),
				After: map[string]any{"tone": in.Tone, "length": in.Length, "language": letter.Language, "status": letter.Status}})
		})
		return out, err
	})}
}

// Handle implements the createCoverLetter operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateCoverLetterRequestObject) (api.CreateCoverLetterResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id, Tone: domain.ToneFormal, Length: domain.LengthMedium}
	if req.Body != nil && req.Body.Tone != nil {
		in.Tone = domain.Tone(*req.Body.Tone)
	}
	if req.Body != nil && req.Body.Length != nil {
		in.Length = domain.Length(*req.Body.Length)
	}
	if !in.Tone.Valid() || !in.Length.Valid() {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "tone or length is not known"})
	}
	letter, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	if h.kick != nil {
		h.kick()
	}
	return api.CreateCoverLetter202JSONResponse(apimap.CoverLetter(letter)), nil
}
