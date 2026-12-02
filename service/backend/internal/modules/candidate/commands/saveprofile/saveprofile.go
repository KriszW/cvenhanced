// Package saveprofile is the command behind PUT /api/v1/profile: replace the application profile
// (D-18). Money is an integer in the currency's minor unit. Audited as candidate.profile.save with
// the names of the changed fields only: the profile holds personal data (references of other
// people), which never reaches the audit log or a log line.
package saveprofile

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID uuid.UUID
	Profile contracts.ApplicationProfile
}

// Handler answers saveApplicationProfile.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time, m metrics.Metrics) *Handler {
	return &Handler{command: cqrs.Command("candidate.save_profile", func(ctx context.Context, in Input) (struct{}, error) {
		p := in.Profile
		domain.NormaliseProfile(&p)
		if errs := domain.ValidateProfile(&p); len(errs) > 0 {
			return struct{}{}, apierrors.Validation(errs...)
		}
		changed := false
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			now := domain.Now(clock)
			next := domain.Profile{OwnerID: in.OwnerID, Profile: p, CreatedAt: now, UpdatedAt: now}
			cur, err := tx.ProfileForUpdate(ctx, in.OwnerID)
			var fields []string
			switch {
			case err == nil:
				next.CreatedAt = cur.CreatedAt
				fields = domain.ChangedProfileFields(cur.Profile, p)
				if len(fields) == 0 {
					return nil
				}
			case errors.Is(err, store.ErrNotFound):
				fields = domain.ChangedProfileFields(contracts.ApplicationProfile{}, p)
			default:
				return err
			}
			if err := tx.UpsertProfile(ctx, next); err != nil {
				return err
			}
			changed = true
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionProfileSave, TargetType: store.TargetProfile, TargetID: in.OwnerID.String(),
				After: map[string]any{"changed_fields": fields},
			})
		})
		if err != nil {
			return struct{}{}, err
		}
		if changed {
			m.ProfileSaved(ctx)
		}
		return struct{}{}, nil
	})}
}

// Handle implements the saveApplicationProfile operation.
func (h *Handler) Handle(ctx context.Context, req api.SaveApplicationProfileRequestObject) (api.SaveApplicationProfileResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if req.Body == nil {
		return nil, apierrors.Validation(apierrors.FieldError{Location: "body", Reason: "a profile is required"})
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, Profile: *req.Body}); err != nil {
		return nil, err
	}
	return api.SaveApplicationProfile204Response{}, nil
}
