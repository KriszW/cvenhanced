// Package updatelisting is the command behind PATCH /api/v1/jobs/listings/{id}: the owner edits a
// listing's fields, notes or deadline. Changed fields (apart from notes and the deadline) are
// remembered as edited, so a later capture of the same page never overwrites them. A new address
// another listing has is refused (LISTING_ALREADY_SAVED). Audited as jobs.listing.update with the
// names of the changed fields, never their text.
package updatelisting

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/apimap"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
	Edit      domain.Edit
}

// Handler answers updateListing.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// updateRecord is what the audit log records of an edit.
type updateRecord struct {
	domain.Snapshot
	ChangedFields []string `json:"changed_fields"`
}

// New returns the handler. kick wakes the reminder job when the deadline changed (nil: nothing to
// wake), so a reminder the new deadline makes due comes at once.
func New(s store.Store, clock func() time.Time, kick func()) *Handler {
	return &Handler{command: cqrs.Command("jobs.update_listing", func(ctx context.Context, in Input) (struct{}, error) {
		deadlineChanged := false
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			deadlineChanged = false
			l, err := tx.ListingForUpdate(ctx, in.OwnerID, in.ListingID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.ListingNotFound.Err()
			}
			if err != nil {
				return err
			}
			edited, changed, err := domain.ApplyEdit(l, in.Edit)
			if err != nil {
				return apimap.Error(err)
			}
			if len(changed) == 0 {
				return nil
			}
			if edited.URL != l.URL {
				key := domain.AddressKey(edited.URL)
				other, err := tx.FindByKeysForUpdate(ctx, in.OwnerID, []string{key}, key, l.ID)
				if err == nil {
					return apierrors.ListingAlreadySaved.WithDetails(map[string]any{"listing_id": other.ID.String()})
				}
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			edited.UpdatedAt = domain.Now(clock)
			if err := tx.UpdateListing(ctx, edited); err != nil {
				return err
			}
			deadlineChanged = slices.Contains(changed, domain.FieldDeadline)
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionListingUpdate, TargetType: store.TargetListing, TargetID: l.ID.String(),
				After: updateRecord{Snapshot: edited.Snapshot(), ChangedFields: changed},
			})
		})
		if errors.Is(err, store.ErrDuplicate) {
			return struct{}{}, apierrors.ListingAlreadySaved.Err()
		}
		if err == nil && deadlineChanged && kick != nil {
			kick()
		}
		return struct{}{}, err
	})}
}

// Handle implements the updateListing operation.
func (h *Handler) Handle(ctx context.Context, req api.UpdateListingRequestObject) (api.UpdateListingResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	b := req.Body
	e := domain.Edit{
		Title: b.Title, Company: b.Company, Location: b.Location, EmploymentType: b.EmploymentType,
		WorkplaceType: (*string)(b.WorkplaceType), SalaryText: b.SalaryText, DescriptionText: b.DescriptionText,
		Requirements: b.Requirements, NiceToHave: b.NiceToHave, Responsibilities: b.Responsibilities, Benefits: b.Benefits,
		Language: b.Language, URL: b.Url, ApplyURL: b.ApplyUrl, Notes: b.Notes, Deadline: b.Deadline,
	}
	if b.ExtraInfo != nil {
		items := apimap.ExtraInfoIn(*b.ExtraInfo)
		e.ExtraInfo = &items
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, ListingID: req.Id, Edit: e}); err != nil {
		return nil, err
	}
	return api.UpdateListing204Response{}, nil
}
