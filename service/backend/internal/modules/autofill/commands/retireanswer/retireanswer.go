// Package retireanswer is the command behind DELETE /api/v1/autofill/answers/{id}: the answer
// leaves the library (no longer listed or reused) but its row stays, retired. Retiring a retired
// answer changes nothing and writes no audit record. Audited as autofill.answer.retire.
package retireanswer

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
}

// Handler answers retireAnswer.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("autofill.retire_answer", func(ctx context.Context, in Input) (struct{}, error) {
		return struct{}{}, s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			a, err := tx.AnswerForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.AutofillAnswerNotFound.Err()
			}
			if err != nil || a.RetiredAt != nil {
				return err
			}
			now := domain.Now(clock)
			a.RetiredAt, a.UpdatedAt = &now, now
			if err := tx.UpdateAnswer(ctx, a); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionAnswerRetire, TargetType: store.TargetAnswer,
				TargetID: a.ID.String(), After: domain.RecordOf(a)})
		})
	})}
}

// Handle implements the retireAnswer operation.
func (h *Handler) Handle(ctx context.Context, req api.RetireAnswerRequestObject) (api.RetireAnswerResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id}); err != nil {
		return nil, err
	}
	return api.RetireAnswer204Response{}, nil
}
