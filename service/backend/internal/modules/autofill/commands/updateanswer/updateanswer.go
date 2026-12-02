// Package updateanswer is the command behind PUT /api/v1/autofill/answers/{id}: the owner changes
// a saved answer's question, text, language or tags. The same checks as adding one (a sensitive
// question is refused; another answer with the same question is a conflict); a retired answer is
// gone. Audited as autofill.answer.update with the names of the changed fields only.
package updateanswer

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	ID      uuid.UUID
	Answer  domain.AnswerInput
}

// Handler answers updateAnswer.
type Handler struct {
	command cqrs.Handler[Input, domain.Answer]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("autofill.update_answer", func(ctx context.Context, in Input) (domain.Answer, error) {
		if errs := domain.NormaliseAnswerInput(&in.Answer); len(errs) > 0 {
			return domain.Answer{}, apierrors.Validation(errs...)
		}
		if err := domain.CheckQuestion(in.Answer.Question); err != nil {
			return domain.Answer{}, err
		}
		var saved domain.Answer
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			before, err := tx.AnswerForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) || (err == nil && before.RetiredAt != nil) {
				return apierrors.AutofillAnswerNotFound.Err()
			}
			if err != nil {
				return err
			}
			after := before
			after.Question, after.QuestionKey = in.Answer.Question, domain.QuestionKey(in.Answer.Question)
			after.Answer, after.Language, after.Tags = in.Answer.Answer, in.Answer.Language, in.Answer.Tags
			changed := domain.ChangedAnswerFields(before, after)
			saved = after
			if len(changed) == 0 {
				return nil
			}
			if after.QuestionKey != before.QuestionKey {
				other, err := tx.ActiveAnswerByKeyForUpdate(ctx, in.OwnerID, after.QuestionKey)
				if err == nil && other.ID != after.ID {
					return apierrors.AutofillAnswerExists.WithDetails(map[string]any{"answer_id": other.ID.String()})
				}
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			after.UpdatedAt = domain.Now(clock)
			if err := tx.UpdateAnswer(ctx, after); err != nil {
				return err
			}
			saved = after
			rec := domain.RecordOf(after)
			rec.ChangedFields = changed
			return tx.Audit(ctx, audit.Entry{Action: store.ActionAnswerUpdate, TargetType: store.TargetAnswer,
				TargetID: after.ID.String(), After: rec})
		})
		if errors.Is(err, store.ErrDuplicate) {
			return domain.Answer{}, apierrors.AutofillAnswerExists.Err()
		}
		return saved, err
	})}
}

// Handle implements the updateAnswer operation.
func (h *Handler) Handle(ctx context.Context, req api.UpdateAnswerRequestObject) (api.UpdateAnswerResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	a, err := h.command(ctx, Input{OwnerID: ownerID, ID: req.Id, Answer: apimap.AnswerInput(*req.Body)})
	if err != nil {
		return nil, err
	}
	return api.UpdateAnswer200JSONResponse(apimap.Answer(a)), nil
}
