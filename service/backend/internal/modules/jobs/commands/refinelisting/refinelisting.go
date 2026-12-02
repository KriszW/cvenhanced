// Package refinelisting is the command behind POST /api/v1/jobs/listings/{id}/refine: run the AI
// extraction on a saved listing's description and update its sections (a section the AI found
// replaces the stored one), add new extra facts and fill empty fields. Items the description does
// not contain are dropped and counted. The AI is asked outside the transaction, so no row stays
// locked while it answers; the answer is then applied to the listing as it is at that moment.
// Audited as jobs.listing.refine.
package refinelisting

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/extraction"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
}

// Output is what changed and what was dropped.
type Output struct {
	Changed []string
	Dropped extraction.Dropped
}

// Deps are the command's dependencies.
type Deps struct {
	Store   store.Store
	AI      ai.Client
	Clock   func() time.Time
	Metrics metrics.Metrics
}

// Handler answers refineListing.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

type refineRecord struct {
	domain.Snapshot
	ChangedFields []string `json:"changed_fields"`
	Dropped       int      `json:"dropped"`
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("jobs.refine_listing", func(ctx context.Context, in Input) (Output, error) {
		l, err := d.Store.Listing(ctx, in.OwnerID, in.ListingID)
		if errors.Is(err, store.ErrNotFound) {
			return Output{}, apierrors.ListingNotFound.Err()
		}
		if err != nil {
			return Output{}, err
		}
		if l.DescriptionText == "" {
			return Output{}, apierrors.ListingTextMissing.Err()
		}
		res, err := extraction.Extract(ctx, d.AI, extraction.Input{
			URL: l.URL, PageTitle: l.Title, PageText: l.DescriptionText, Partial: &l.Content,
		})
		if err != nil {
			d.Metrics.Extracted(ctx, metrics.FailureOutcome(err), 0)
			return Output{}, err
		}
		out := Output{Dropped: res.Dropped}
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			current, err := tx.ListingForUpdate(ctx, in.OwnerID, in.ListingID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.ListingNotFound.Err()
			}
			if err != nil {
				return err
			}
			refined, changed := extraction.OverListing(res, current)
			out.Changed = changed
			if len(changed) == 0 {
				return nil
			}
			refined.UpdatedAt = domain.Now(d.Clock)
			if err := tx.UpdateListing(ctx, refined); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionListingRefine, TargetType: store.TargetListing, TargetID: current.ID.String(),
				After: refineRecord{Snapshot: refined.Snapshot(), ChangedFields: changed, Dropped: res.Dropped.Total()},
			})
		})
		if err != nil {
			return Output{}, err
		}
		d.Metrics.Extracted(ctx, metrics.SuccessOutcome(res.Dropped.Total()+len(res.Dropped.Fields)), res.Dropped.Total())
		return out, nil
	})}
}

// Handle implements the refineListing operation.
func (h *Handler) Handle(ctx context.Context, req api.RefineListingRequestObject) (api.RefineListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, ListingID: req.Id})
	if err != nil {
		return nil, err
	}
	changed := out.Changed
	if changed == nil {
		changed = []string{}
	}
	return api.RefineListing200JSONResponse{ChangedFields: changed, Dropped: apimap.Dropped(out.Dropped)}, nil
}
