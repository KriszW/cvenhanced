// Package createanswer is the command behind POST /api/v1/autofill/answers: the owner adds a
// question and its answer to the library. A sensitive question is refused (D-17: never filled,
// so never kept); a question the library has already (by its key) is a conflict naming the saved
// answer. Audited as autofill.answer.create without the texts.
package createanswer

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
	Answer  domain.AnswerInput
}

// Handler answers createAnswer.
type Handler struct {
	command cqrs.Handler[Input, domain.Answer]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, newID func() uuid.UUID) *Handler {
	return &Handler{command: cqrs.Command("autofill.create_answer", func(ctx context.Context, in Input) (domain.Answer, error) {
		if errs := domain.NormaliseAnswerInput(&in.Answer); len(errs) > 0 {
			return domain.Answer{}, apierrors.Validation(errs...)
		}
		if err := domain.CheckQuestion(in.Answer.Question); err != nil {
			return domain.Answer{}, err
		}
		now := domain.Now(clock)
		a := domain.Answer{ID: newID(), OwnerID: in.OwnerID, Question: in.Answer.Question,
			QuestionKey: domain.QuestionKey(in.Answer.Question), Answer: in.Answer.Answer, Language: in.Answer.Language,
			Tags: in.Answer.Tags, Origin: domain.OriginManual, CreatedAt: now, UpdatedAt: now}
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			other, err := tx.ActiveAnswerByKeyForUpdate(ctx, in.OwnerID, a.QuestionKey)
			if err == nil {
				return apierrors.AutofillAnswerExists.WithDetails(map[string]any{"answer_id": other.ID.String()})
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if err := tx.InsertAnswer(ctx, a); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionAnswerCreate, TargetType: store.TargetAnswer,
				TargetID: a.ID.String(), After: domain.RecordOf(a)})
		})
		if errors.Is(err, store.ErrDuplicate) {
			return domain.Answer{}, apierrors.AutofillAnswerExists.Err()
		}
		return a, err
	})}
}

// Handle implements the createAnswer operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateAnswerRequestObject) (api.CreateAnswerResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	a, err := h.command(ctx, Input{OwnerID: ownerID, Answer: apimap.AnswerInput(*req.Body)})
	if err != nil {
		return nil, err
	}
	return api.CreateAnswer201JSONResponse(apimap.Answer(a)), nil
}
