// Package createsuggestions is the command behind POST /api/v1/cv/suggestions: an analysis of the
// main CV as it is now (the sample while none is saved). The checks that need no AI run here and are
// in the answer; with an AI provider the CV is kept with the run for the background worker
// (processsuggestions), which adds the AI's suggestions; without one the run is ready at once
// (ai_status not_configured). Audited as candidate.cv.suggestions.create.
package createsuggestions

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/cvsource"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/suggesting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Locale  string
}

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	Source  cvsource.Source
	AI      ai.Client
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	// Kick wakes the background worker after a pending run is stored.
	Kick func()
}

// Handler answers createCvSuggestions.
type Handler struct {
	command cqrs.Handler[Input, domain.SuggestionRun]
	kick    func()
}

// New returns the handler.
func New(d Deps) *Handler {
	kick := d.Kick
	if kick == nil {
		kick = func() {}
	}
	return &Handler{kick: kick, command: cqrs.Command("candidate.create_suggestions", func(ctx context.Context, in Input) (domain.SuggestionRun, error) {
		cur, err := d.Source.Current(ctx, in.OwnerID)
		if err != nil {
			return domain.SuggestionRun{}, err
		}
		now := domain.Now(d.Clock)
		run := domain.SuggestionRun{ID: d.NewID(), OwnerID: in.OwnerID, Locale: in.Locale, CVRevision: cur.Revision,
			Items: suggesting.Checks(cur.Document), CreatedAt: now}
		if d.AI.Configured() {
			doc := cur.Document
			run.Status, run.AIStatus, run.Document = domain.RunPending, domain.AIPending, &doc
		} else {
			run.Status, run.AIStatus, run.CompletedAt = domain.RunReady, domain.AINotConfigured, &now
		}
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := tx.InsertSuggestionRun(ctx, run); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionSuggestionsCreate, TargetType: store.TargetSuggestionRun, TargetID: run.ID.String(),
				After: map[string]any{"cv_revision": run.CVRevision, "checks": len(run.Items), "ai_status": run.AIStatus},
			})
		})
		if err != nil {
			return domain.SuggestionRun{}, err
		}
		for _, s := range run.Items {
			d.Metrics.Suggestion(ctx, s.Source, s.Kind)
		}
		if run.AIStatus == domain.AINotConfigured {
			d.Metrics.SuggestionRun(ctx, domain.AINotConfigured)
		}
		return run, nil
	})}
}

// Handle implements the createCvSuggestions operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateCvSuggestionsRequestObject) (api.CreateCvSuggestionsResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	locale := "en"
	if req.Body != nil && req.Body.Locale != nil {
		locale = string(*req.Body.Locale)
	}
	run, err := h.command(ctx, Input{OwnerID: ownerID, Locale: locale})
	if err != nil {
		return nil, err
	}
	if run.Status == domain.RunPending {
		h.kick()
	}
	out := apimap.Run(run)
	return api.CreateCvSuggestions202JSONResponse(out), nil
}
