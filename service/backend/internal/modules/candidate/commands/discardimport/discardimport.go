// Package discardimport is the command behind POST /api/v1/cv/imports/{id}/discard: an import the
// owner will not apply is retired as discarded (kept, never deleted). A pending one is discarded
// too; the worker's result is then ignored. Audited as candidate.cv.import.discard.
package discardimport

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

// Input is the command's input.
type Input struct {
	OwnerID  uuid.UUID
	ImportID uuid.UUID
}

// Handler answers discardCvImport.
type Handler struct {
	command cqrs.Handler[Input, struct{}]
}

// New returns the handler.
func New(s store.Store, clock func() time.Time) *Handler {
	return &Handler{command: cqrs.Command("candidate.discard_import", func(ctx context.Context, in Input) (struct{}, error) {
		return struct{}{}, s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			imp, err := tx.ImportForUpdate(ctx, in.OwnerID, in.ImportID)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.CvImportNotFound.Err()
			}
			if err != nil {
				return err
			}
			if imp.Status == domain.ImportApplied || imp.Status == domain.ImportDiscarded {
				return apierrors.CvImportClosed.WithDetails(map[string]any{"status": string(imp.Status)})
			}
			before := imp.Status
			now := domain.Now(clock)
			imp.Status, imp.DiscardedAt, imp.LeaseUntil = domain.ImportDiscarded, &now, nil
			if err := tx.UpdateImport(ctx, imp); err != nil {
				return err
			}
			return tx.Audit(ctx, audit.Entry{
				Action: store.ActionImportDiscard, TargetType: store.TargetImport, TargetID: imp.ID.String(),
				Before: map[string]any{"status": string(before)},
				After:  map[string]any{"status": string(imp.Status)},
			})
		})
	})}
}

// Handle implements the discardCvImport operation.
func (h *Handler) Handle(ctx context.Context, req api.DiscardCvImportRequestObject) (api.DiscardCvImportResponseObject, error) {
	ownerID, ok := domain.OwnerIDFrom(ctx)
	if !ok {
		return nil, apierrors.LoginRequired.Err()
	}
	if _, err := h.command(ctx, Input{OwnerID: ownerID, ImportID: req.Id}); err != nil {
		return nil, err
	}
	return api.DiscardCvImport204Response{}, nil
}
