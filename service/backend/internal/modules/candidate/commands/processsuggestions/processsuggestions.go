// Package processsuggestions is the background command that asks the AI for improvement
// suggestions of a pending analysis: it claims the oldest pending run (a lease, as processimport),
// sends the CV kept with it (suggesting.Analyse, with its checks against invented numbers) and adds
// the suggestions after the checks, keeping what the owner decided meanwhile. The kept CV is then
// cleared. Safe to run twice and alongside another instance: the claim skips locked rows and the
// result is written only while the claim is still this worker's. A run claimed MaxAttempts times
// fails. Audited as candidate.cv.suggestions.process (no actor: the service did it).
package processsuggestions

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/suggesting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"go.uber.org/zap"
)

// processTimeout bounds one run's AI call with its retries, below the lease.
const processTimeout = 4 * time.Minute

// Deps are what the command needs.
type Deps struct {
	Store   store.Store
	AI      ai.Client
	Clock   func() time.Time
	Metrics metrics.Metrics
	Logger  *zap.Logger
}

// Processor processes pending analyses.
type Processor struct {
	d    Deps
	next cqrs.Handler[struct{}, bool]
}

// New returns the processor.
func New(d Deps) *Processor {
	if d.Logger == nil {
		d.Logger = zap.NewNop()
	}
	p := &Processor{d: d}
	p.next = cqrs.Command("candidate.process_suggestions", func(ctx context.Context, _ struct{}) (bool, error) { return p.step(ctx) })
	return p
}

// Next processes the oldest pending analysis; false when there was none to claim.
func (p *Processor) Next(ctx context.Context) (bool, error) { return p.next(ctx, struct{}{}) }

// Run processes pending analyses until none is left (or ctx ends).
func (p *Processor) Run(ctx context.Context) error {
	for {
		ok, err := p.Next(ctx)
		if err != nil || !ok {
			return err
		}
	}
}

type result struct {
	items   []domain.Suggestion
	dropped domain.SuggestionsDropped
	failure string
}

func (p *Processor) step(ctx context.Context) (bool, error) {
	now := domain.Now(p.d.Clock)
	var claimed domain.SuggestionRun
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		claimed, err = tx.ClaimSuggestionRun(ctx, now, now.Add(domain.Lease))
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	res := result{failure: apierrors.Internal.Name}
	if claimed.Attempts <= domain.MaxAttempts && claimed.Document != nil {
		res = p.process(ctx, claimed)
	}
	if ctx.Err() != nil {
		p.release(claimed)
		return false, ctx.Err()
	}
	return true, p.finish(ctx, claimed, res)
}

func (p *Processor) process(ctx context.Context, run domain.SuggestionRun) result {
	ctx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()
	items, dropped, err := suggesting.Analyse(ctx, p.d.AI, *run.Document, run.Locale)
	if err != nil {
		if entry, ok := ai.Code(err); ok {
			return result{failure: entry.Name}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return result{failure: apierrors.AITimeout.Name}
		}
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return result{failure: apierrors.Internal.Name} // the service is stopping: step gives the claim back
		}
		p.d.Logger.Error("analysing a CV failed", zap.String("run_id", run.ID.String()), zap.Error(err))
		return result{failure: apierrors.Internal.Name}
	}
	return result{items: items, dropped: dropped}
}

func (p *Processor) finish(ctx context.Context, claimed domain.SuggestionRun, res result) error {
	written := false
	var final domain.SuggestionRun
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.SuggestionRunForUpdate(ctx, claimed.OwnerID, claimed.ID)
		if err != nil {
			return err
		}
		if cur.AIStatus != domain.AIPending || !sameTime(cur.LeaseUntil, claimed.LeaseUntil) {
			return nil
		}
		now := domain.Now(p.d.Clock)
		cur.Status, cur.CompletedAt, cur.LeaseUntil, cur.Document = domain.RunReady, &now, nil, nil
		if res.failure != "" {
			cur.AIStatus, cur.AIError = domain.AIFailed, res.failure
		} else {
			// The checks (and what the owner decided about them) stay first; the AI's come after.
			cur.AIStatus, cur.Items, cur.Dropped = domain.AIReady, append(cur.Items, res.items...), res.dropped
		}
		if err := tx.UpdateSuggestionRun(ctx, cur); err != nil {
			return err
		}
		written, final = true, cur
		return tx.Audit(ctx, audit.Entry{
			Action: store.ActionSuggestionsProcess, TargetType: store.TargetSuggestionRun, TargetID: cur.ID.String(),
			Before: map[string]any{"ai_status": domain.AIPending},
			After: map[string]any{"ai_status": cur.AIStatus, "ai_error": cur.AIError, "suggestions": len(res.items),
				"dropped_new_numbers": res.dropped.NewNumbers, "dropped_unknown_field": res.dropped.UnknownField},
		})
	})
	if err != nil || !written {
		return err
	}
	p.d.Metrics.SuggestionRun(ctx, final.AIStatus)
	for _, s := range res.items {
		p.d.Metrics.Suggestion(ctx, s.Source, s.Kind)
	}
	if final.AIStatus == domain.AIFailed {
		p.d.Logger.Warn("the AI part of a CV analysis failed", zap.String("run_id", final.ID.String()), zap.String("reason", final.AIError))
	}
	return nil
}

func (p *Processor) release(claimed domain.SuggestionRun) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := p.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		cur, err := tx.SuggestionRunForUpdate(ctx, claimed.OwnerID, claimed.ID)
		if err != nil {
			return err
		}
		if cur.AIStatus != domain.AIPending || !sameTime(cur.LeaseUntil, claimed.LeaseUntil) {
			return nil
		}
		cur.LeaseUntil = nil
		cur.Attempts--
		return tx.UpdateSuggestionRun(ctx, cur)
	})
	if err != nil {
		p.d.Logger.Warn("could not give back the claim of a CV analysis", zap.String("run_id", claimed.ID.String()), zap.Error(err))
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
