// Package requestrun is the command slice behind POST /api/v1/sources/{key}/runs: ask for a run
// of a source at the scheduler's next tick. One transaction with its audit record
// (listings.source.run_request); asking again before it ran changes nothing. A source switched off
// does not run (SOURCE_DISABLED). Guarded by sources.manage.
package requestrun

import (
	"context"
	"errors"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/views"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "listings.source.run_request"

// Handler implements the requestSourceRun operation.
type Handler struct {
	command cqrs.Handler[string, struct{}]
}

// New builds the slice on w.
func New(w store.Writer, cat views.Catalog) Handler {
	return Handler{command: cqrs.Command("listings.requestrun", func(ctx context.Context, key string) (struct{}, error) {
		if _, ok := cat.Info(key); !ok {
			return struct{}{}, apierrors.SourceNotFound.Err()
		}
		return struct{}{}, w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			current, err := store.LockSource(ctx, tx, key)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.SourceNotFound.Err()
			}
			if err != nil {
				return err
			}
			if !current.Enabled {
				return apierrors.SourceDisabled.Err()
			}
			if current.RunRequestedAt != nil {
				return nil
			}
			now := w.Now()
			if err := store.RequestRun(ctx, tx, key, now); err != nil {
				return err
			}
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "source", TargetID: key,
				After: map[string]any{"requested_at": now}})
		})
	})}
}

// RequestSourceRun answers the operation.
func (h Handler) RequestSourceRun(ctx context.Context, req api.RequestSourceRunRequestObject) (api.RequestSourceRunResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	if _, err := h.command(ctx, req.Key); err != nil {
		return nil, err
	}
	return api.RequestSourceRun202Response{}, nil
}
