// Package createlisting is the command behind POST /api/v1/jobs/listings: save a listing the
// browser extension captured (ListingCapture). The owner's listing of the same page (canonical
// address, else address) is never saved twice: a new capture merges into it with the richer
// value of each field. Audited as jobs.listing.create, or jobs.listing.merge when a saved listing
// changed.
package createlisting

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Capture domain.RawCapture
}

// Output is the saved listing, its history, and whether it is new.
type Output struct {
	Listing domain.Listing
	History []domain.StatusChange
	Created bool
}

// Deps are the command's dependencies.
type Deps struct {
	Store   store.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
}

// Handler answers createListing.
type Handler struct {
	command cqrs.Handler[Input, Output]
	store   store.Store
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{store: d.Store, command: cqrs.Command("jobs.create_listing", func(ctx context.Context, in Input) (Output, error) {
		capture, err := domain.ParseCapture(in.Capture, "")
		if err != nil {
			return Output{}, apimap.Error(err)
		}
		var out Output
		// A capture of the same page saved at the same moment by another request makes the insert
		// a duplicate; the second attempt then finds that listing and merges into it.
		for attempt := 0; ; attempt++ {
			out, err = save(ctx, d, in.OwnerID, capture)
			if !errors.Is(err, store.ErrDuplicate) || attempt == 1 {
				break
			}
		}
		if err != nil {
			return Output{}, err
		}
		d.Metrics.Captured(ctx, out.Listing.Source, out.Created)
		return out, nil
	})}
}

func save(ctx context.Context, d Deps, ownerID uuid.UUID, c domain.Capture) (Output, error) {
	var out Output
	err := d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		now := domain.Now(d.Clock)
		keys := domain.AddressKeys(c.URL, c.CanonicalURL)
		existing, err := tx.FindByKeysForUpdate(ctx, ownerID, keys, domain.DedupeKey(c.URL, c.CanonicalURL), uuid.Nil)
		switch {
		case err == nil:
			merged, changed := domain.Merge(existing, c)
			out = Output{Listing: existing}
			if len(changed) == 0 {
				return nil
			}
			merged.UpdatedAt = now
			if err := tx.UpdateListing(ctx, merged); err != nil {
				return err
			}
			out.Listing = merged
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionListingMerge, TargetType: store.TargetListing, TargetID: merged.ID.String(),
				After: mergeRecord{Snapshot: merged.Snapshot(), ChangedFields: changed},
			})
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		l := domain.NewFromCapture(c, domain.Listing{ID: d.NewID(), OwnerID: ownerID, CreatedAt: now, UpdatedAt: now})
		if err := tx.InsertListing(ctx, l); err != nil {
			return err
		}
		first := domain.StatusChange{ID: d.NewID(), ListingID: l.ID, OwnerID: ownerID, To: l.Status, At: now, RecordedAt: now}
		if err := tx.InsertStatusChange(ctx, first); err != nil {
			return err
		}
		out = Output{Listing: l, History: []domain.StatusChange{first}, Created: true}
		return tx.Audit(ctx, audit.Entry{
			Action: store.ActionListingCreate, TargetType: store.TargetListing, TargetID: l.ID.String(), After: l.Snapshot(),
		})
	})
	return out, err
}

// mergeRecord is what the audit log records of a merge: the listing and the names of the fields
// the capture changed (never their text).
type mergeRecord struct {
	domain.Snapshot
	ChangedFields []string `json:"changed_fields"`
}

// Handle implements the createListing operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateListingRequestObject) (api.CreateListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, Capture: apimap.RawCapture(*req.Body)})
	if err != nil {
		return nil, err
	}
	history := out.History
	if !out.Created {
		if history, err = h.store.History(ctx, ownerID, out.Listing.ID); err != nil {
			return nil, err
		}
	}
	saved := api.ListingSaved{Created: out.Created, Listing: apimap.Listing(out.Listing, history)}
	if out.Created {
		return api.CreateListing201JSONResponse(saved), nil
	}
	return api.CreateListing200JSONResponse(saved), nil
}
