// Package createinterviewprep is the command behind POST /api/v1/tailorings/{id}/interview-prep:
// queue a new version of a ready tailoring's interview preparation (focus, count); the background
// job writes it (AI task tailoring.interview_prep). Earlier versions stay readable. Audited as
// tailoring.interview_prep.create.
package createinterviewprep

import (
	"context"
	"errors"
	"slices"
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
	Focus   []domain.QuestionCategory
	Count   int
}

// Handler answers createInterviewPrep.
type Handler struct {
	command cqrs.Handler[Input, domain.InterviewPrep]
	kick    func()
}

// New returns the handler.
func New(s store.Store, client ai.Client, clock func() time.Time, newID func() uuid.UUID, kick func()) *Handler {
	return &Handler{kick: kick, command: cqrs.Command("tailoring.create_interview_prep", func(ctx context.Context, in Input) (domain.InterviewPrep, error) {
		var out domain.InterviewPrep
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			t, err := tx.TailoringForUpdate(ctx, in.OwnerID, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.TailoringNotFound.Err()
			}
			if err != nil {
				return err
			}
			if t.Status != domain.StatusReady || t.Source == nil || t.Document == nil {
				return apierrors.TailoringNotReady.Err()
			}
			if !client.Configured() {
				return apierrors.AINotConfigured.Err()
			}
			version := 1
			latest, err := tx.LatestPrepForUpdate(ctx, t.ID)
			switch {
			case errors.Is(err, store.ErrNotFound):
			case err != nil:
				return err
			case latest.Status == domain.StatusPending || latest.Status == domain.StatusRunning:
				return apierrors.InterviewPrepInProgress.Err()
			default:
				version = latest.Version + 1
			}
			p := domain.NewInterviewPrep(newID(), t, version, in.Focus, in.Count, domain.Now(clock))
			if err := tx.InsertPrep(ctx, p); err != nil {
				return err
			}
			out = p
			return tx.Audit(ctx, audit.Entry{Action: store.ActionPrepCreate, TargetType: store.TargetInterviewPrep, TargetID: p.ID.String(),
				After: map[string]any{"tailoring_id": t.ID.String(), "version": version, "focus": p.Focus, "count": p.Count,
					"language": p.Language, "status": p.Status}})
		})
		return out, err
	})}
}

// Handle implements the createInterviewPrep operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateInterviewPrepRequestObject) (api.CreateInterviewPrepResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	in := Input{OwnerID: ownerID, ID: req.Id, Focus: []domain.QuestionCategory{}, Count: domain.DefaultPrepQuestions}
	if req.Body != nil && req.Body.Count != nil {
		in.Count = int(*req.Body.Count)
	}
	if in.Count < domain.MinPrepQuestions || in.Count > domain.MaxPrepQuestions {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/count", Reason: "must be between 6 and 20"})
	}
	if req.Body != nil && req.Body.Focus != nil {
		for _, f := range *req.Body.Focus {
			c := domain.QuestionCategory(f)
			if !c.Valid() {
				return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/focus", Reason: "is not a known category"})
			}
			if !slices.Contains(in.Focus, c) {
				in.Focus = append(in.Focus, c)
			}
		}
	}
	p, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	if h.kick != nil {
		h.kick()
	}
	return api.CreateInterviewPrep202JSONResponse(apimap.InterviewPrep(p)), nil
}
