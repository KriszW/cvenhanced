// Package bootstrap creates the owner on startup when there is none (a command, audited as
// identity.owner.create). Running it twice, or in two instances at once, leaves one owner.
package bootstrap

import (
	"context"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/google/uuid"
)

// EnsureOwner returns the owner, creating it first when it does not exist.
func EnsureOwner(ctx context.Context, s store.Store, clock func() time.Time, newID func() uuid.UUID) (domain.Owner, error) {
	run := cqrs.Command("identity.bootstrap_owner", func(ctx context.Context, _ struct{}) (domain.Owner, error) {
		now := domain.Now(clock)
		candidate := domain.Owner{ID: newID(), Locale: domain.DefaultLocale, CreatedAt: now, UpdatedAt: now}
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			created, err := tx.InsertOwnerIfMissing(ctx, candidate)
			if err != nil || !created {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionOwnerCreate, TargetType: store.TargetOwner, TargetID: candidate.ID.String(),
				After: candidate.Snapshot(),
			})
		})
		if err != nil {
			return domain.Owner{}, fmt.Errorf("create the owner: %w", err)
		}
		owner, err := s.Owner(ctx)
		if err != nil {
			return domain.Owner{}, fmt.Errorf("read the owner: %w", err)
		}
		return owner, nil
	})
	return run(ctx, struct{}{})
}
