// Package changestatus is the command behind POST /api/v1/jobs/listings/{id}/status: move a
// listing in the application tracker and record the move, with who made it (its origin), in its
// status history. Leaving archived needs restore (LISTING_ARCHIVED otherwise); the same status
// again changes nothing. Audited as jobs.listing.status.
package changestatus

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input. At nil means now; an empty Origin means manual.
type Input struct {
	OwnerID   uuid.UUID
	ListingID uuid.UUID
	Status    domain.Status
	At        *time.Time
	Restore   bool
	Origin    domain.StatusOrigin
}

// Deps are the command's dependencies.
type Deps struct {
	Store   store.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	// Kick wakes the reminder job (a moved listing may have a reminder due); nil: nothing to wake.
	Kick func()
}

// Handler answers changeListingStatus.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

type statusRecord struct {
	Status  domain.Status       `json:"status"`
	At      time.Time           `json:"at,omitzero"`
	Restore bool                `json:"restore,omitempty"`
	Origin  domain.StatusOrigin `json:"origin,omitempty"`
}

// New returns the handler.
func New(d Deps) *Handler {
	return &Handler{command: cqrs.Command("jobs.change_listing_status", func(ctx context.Context, in Input) (struct{}, error) {
		if !in.Status.Valid() {
			return struct{}{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/status", Reason: "is not a status"})
		}
		if in.Origin == "" {
			in.Origin = domain.OriginManual
		}
		if !in.Origin.Valid() {
			return struct{}{}, apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/origin", Reason: "is not an origin"})
		}
		var from domain.Status
		changed := false
		err := d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			l, err := tx.ListingForUpdate(ctx, in.OwnerID, in.ListingID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.ListingNotFound.Err()
			}
			if err != nil {
				return err
			}
			now := domain.Now(d.Clock)
			at := now
			if in.At != nil {
				at = in.At.UTC().Truncate(time.Microsecond)
			}
			moved, ok, err := domain.Transition(l, in.Status, at, now, in.Restore)
			switch {
			case errors.Is(err, domain.ErrArchived):
				return apierrors.ListingArchived.Err()
			case errors.Is(err, domain.ErrFutureTime):
				return apierrors.Validation(apierrors.FieldError{Location: "body", Field: "/at", Reason: "is in the future"})
			case err != nil:
				return err
			case !ok:
				return nil
			}
			from, changed = l.Status, true
			moved.UpdatedAt = now
			if err := tx.UpdateListing(ctx, moved); err != nil {
				return err
			}
			entry := domain.StatusChange{ID: d.NewID(), ListingID: l.ID, OwnerID: in.OwnerID, From: l.Status, To: in.Status, At: at, RecordedAt: now, Origin: in.Origin}
			if err := tx.InsertStatusChange(ctx, entry); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionListingStatus, TargetType: store.TargetListing, TargetID: l.ID.String(),
				Before: statusRecord{Status: l.Status},
				After:  statusRecord{Status: in.Status, At: at, Restore: in.Restore && l.Status == domain.StatusArchived, Origin: in.Origin},
			})
		})
		if err != nil {
			return struct{}{}, err
		}
		if changed {
			d.Metrics.StatusChanged(ctx, string(from), string(in.Status), string(in.Origin))
			if d.Kick != nil {
				d.Kick()
			}
		}
		return struct{}{}, nil
	})}
}

// Handle implements the changeListingStatus operation.
func (h *Handler) Handle(ctx context.Context, req api.ChangeListingStatusRequestObject) (api.ChangeListingStatusResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "is required"})
	}
	in := Input{OwnerID: ownerID, ListingID: req.Id, Status: domain.Status(req.Body.Status), At: req.Body.At}
	if req.Body.Restore != nil {
		in.Restore = *req.Body.Restore
	}
	if req.Body.Origin != nil {
		in.Origin = domain.StatusOrigin(*req.Body.Origin)
	}
	if _, err := h.command(ctx, in); err != nil {
		return nil, err
	}
	return api.ChangeListingStatus204Response{}, nil
}
