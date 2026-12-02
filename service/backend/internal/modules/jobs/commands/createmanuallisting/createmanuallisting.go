// Package createmanuallisting is the command behind POST /api/v1/jobs/listings/manual: the web
// app's "Add listing". Saved with source and detection manual and status saved. An address one of
// the owner's listings already has is refused (LISTING_ALREADY_SAVED, with that listing's id).
// Audited as jobs.listing.create.
package createmanuallisting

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
	Listing domain.RawManual
}

// Output is the new listing and its first history entry.
type Output struct {
	Listing domain.Listing
	History []domain.StatusChange
}

// Deps are the command's dependencies.
type Deps struct {
	Store   store.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
}

// Handler answers createManualListing.
type Handler struct {
	command cqrs.Handler[Input, Output]
}

// AlreadySaved is LISTING_ALREADY_SAVED naming the listing that has the address.
func AlreadySaved(id uuid.UUID) error {
	return apierrors.ListingAlreadySaved.WithDetails(map[string]any{"listing_id": id.String()})
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("jobs.create_manual_listing", func(ctx context.Context, in Input) (Output, error) {
		m, err := domain.ParseManual(in.Listing)
		if err != nil {
			return Output{}, apimap.Error(err)
		}
		var out Output
		err = d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			now := domain.Now(d.Clock)
			if m.URL != "" {
				existing, err := tx.FindByKeysForUpdate(ctx, in.OwnerID, domain.AddressKeys(m.URL, ""), domain.DedupeKey(m.URL, ""), uuid.Nil)
				if err == nil {
					return AlreadySaved(existing.ID)
				}
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			l := domain.NewFromManual(m, domain.Listing{ID: d.NewID(), OwnerID: in.OwnerID, CreatedAt: now, UpdatedAt: now}, now)
			if err := tx.InsertListing(ctx, l); err != nil {
				return err
			}
			first := domain.StatusChange{ID: d.NewID(), ListingID: l.ID, OwnerID: in.OwnerID, To: l.Status, At: now, RecordedAt: now}
			if err := tx.InsertStatusChange(ctx, first); err != nil {
				return err
			}
			out = Output{Listing: l, History: []domain.StatusChange{first}}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionListingCreate, TargetType: store.TargetListing, TargetID: l.ID.String(), After: l.Snapshot(),
			})
		})
		if errors.Is(err, store.ErrDuplicate) {
			// Another request saved the address in the meantime.
			return Output{}, apierrors.ListingAlreadySaved.Err()
		}
		if err != nil {
			return Output{}, err
		}
		d.Metrics.Captured(ctx, domain.SourceManual, true)
		return out, nil
	})}
}

// Handle implements the createManualListing operation.
func (h *Handler) Handle(ctx context.Context, req api.CreateManualListingRequestObject) (api.CreateManualListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	b := req.Body
	raw := domain.RawManual{
		Title: b.Title, Company: b.Company, DescriptionText: b.DescriptionText, URL: b.Url,
		Location: b.Location, EmploymentType: b.EmploymentType, WorkplaceType: (*string)(b.WorkplaceType),
		SalaryText: b.SalaryText, Language: b.Language, ApplyURL: b.ApplyUrl,
		Requirements: apimap.Deref(b.Requirements), NiceToHave: apimap.Deref(b.NiceToHave),
		Responsibilities: apimap.Deref(b.Responsibilities), Benefits: apimap.Deref(b.Benefits),
		ExtraInfo: apimap.ExtraInfoIn(apimap.Deref(b.ExtraInfo)),
	}
	out, err := h.command(ctx, Input{OwnerID: ownerID, Listing: raw})
	if err != nil {
		return nil, err
	}
	return api.CreateManualListing201JSONResponse{Created: true, Listing: apimap.Listing(out.Listing, out.History)}, nil
}
