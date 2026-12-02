// Package createplan is the command behind POST /api/v1/autofill/plans: the extension sends the
// fields of an application form; the planner decides each field (sensitive questions first and
// always skipped, then the profile and the CV, the answer library, the AI), and the plan is
// stored with the use of the library answers it took, and audited as autofill.plan.create with
// counts only (never a value, a label or the page's title).
package createplan

import (
	"context"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/planner"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Planner *planner.Planner
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
}

// Handler answers createFillPlan.
type Handler struct {
	command cqrs.Handler[planner.Input, domain.Plan]
}

// record is what the audit log keeps of a plan: counts, never values.
type record struct {
	ListingID   *uuid.UUID            `json:"listing_id,omitempty"`
	PageHost    string                `json:"page_host"`
	Language    string                `json:"language,omitempty"`
	Fields      int                   `json:"fields"`
	Filled      int                   `json:"filled"`
	Skipped     int                   `json:"skipped"`
	Sensitive   int                   `json:"sensitive"`
	NeedsReview int                   `json:"needs_review"`
	BySource    map[domain.Source]int `json:"by_source"`
	AIStatus    domain.AIStatus       `json:"ai_status"`
	AIQuestions int                   `json:"ai_questions"`
	FileKind    domain.FileKind       `json:"file_kind,omitempty"`
	CoverLetter bool                  `json:"cover_letter,omitempty"`
	AnswersUsed int                   `json:"answers_used"`
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("autofill.create_plan", func(ctx context.Context, in planner.Input) (domain.Plan, error) {
		answers, err := d.Store.ActiveAnswers(ctx, in.OwnerID)
		if err != nil {
			return domain.Plan{}, err
		}
		in.Answers = answers
		out, err := d.Planner.Build(ctx, in)
		if err != nil {
			return domain.Plan{}, err
		}
		plan := out.Plan
		plan.ID, plan.CreatedAt = d.NewID(), domain.Now(d.Clock)
		s := plan.Summary()
		rec := record{ListingID: plan.ListingID, PageHost: store.PageHost(plan.PageURL), Language: plan.Language,
			Fields: s.Fields, Filled: s.Filled, Skipped: s.Skipped, Sensitive: s.Sensitive, NeedsReview: s.NeedsReview,
			BySource: s.BySource, AIStatus: plan.AIStatus, AIQuestions: out.AIQuestions, AnswersUsed: len(plan.AnswersUsed)}
		if plan.File != nil {
			rec.FileKind = plan.File.Kind
		}
		rec.CoverLetter = plan.CoverLetterFile != nil
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertPlan(ctx, plan); err != nil {
				return err
			}
			if err := tx.MarkAnswersUsed(ctx, plan.OwnerID, plan.AnswersUsed, plan.CreatedAt); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{Action: store.ActionPlanCreate, TargetType: store.TargetPlan,
				TargetID: plan.ID.String(), After: rec})
		})
		if err != nil {
			return domain.Plan{}, err
		}
		d.Metrics.Plan(ctx, plan)
		return plan, nil
	})}
}

// Handle implements the createFillPlan operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateFillPlanRequestObject) (api.CreateFillPlanResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	b := req.Body
	fields := apimap.Fields(b.Fields)
	seen := map[string]bool{}
	var errs []apierrors.FieldError
	for i, f := range fields {
		if seen[f.Key] {
			errs = append(errs, apierrors.FieldError{Location: "body", Field: fmt.Sprintf("/fields/%d/key", i), Reason: "is used by another field"})
		}
		seen[f.Key] = true
	}
	if len(errs) > 0 {
		return nil, apierrors.Validation(errs...)
	}
	in := planner.Input{OwnerID: ownerID, PageURL: b.PageUrl, PageTitle: b.PageTitle, ListingID: b.ListingId, Fields: fields}
	if b.Language != nil {
		in.Language = *b.Language
	}
	plan, err := h.command(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateFillPlan201JSONResponse(apimap.Plan(plan)), nil
}
