// Package updatesource is the command slice behind PATCH /api/v1/sources/{key}: switch a source
// on or off and change its interval, never below the minimum its terms allow (D-13, D-24).
// Switching a source off drops its pending run request. One transaction with its audit record
// (listings.source.update, before and after); the same values again change and audit nothing.
// Guarded by sources.manage.
package updatesource

import (
	"context"
	"errors"
	"time"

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
const Action = "listings.source.update"

type input struct {
	key  string
	body api.SourceUpdate
}

// Settings is what the audit record shows before and after. Switching a source off also drops its
// pending run request.
type Settings struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"interval_minutes"`
	RunRequested    bool `json:"run_requested"`
}

// Handler implements the updateSource operation.
type Handler struct {
	command cqrs.Handler[input, struct{}]
}

// New builds the slice on w.
func New(w store.Writer, cat views.Catalog) Handler {
	return Handler{command: cqrs.Command("listings.updatesource", func(ctx context.Context, in input) (struct{}, error) {
		info, ok := cat.Info(in.key)
		if !ok {
			return struct{}{}, apierrors.SourceNotFound.Err()
		}
		minMinutes := int(info.MinInterval / time.Minute)
		if in.body.IntervalMinutes != nil && int(*in.body.IntervalMinutes) < minMinutes {
			return struct{}{}, apierrors.SourceIntervalTooShort.WithDetails(map[string]any{
				"field": "interval_minutes",
				"min":   minMinutes,
			})
		}
		return struct{}{}, w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			current, err := store.LockSource(ctx, tx, in.key)
			if errors.Is(err, store.ErrNotFound) {
				return apierrors.SourceNotFound.Err()
			}
			if err != nil {
				return err
			}
			before := Settings{Enabled: current.Enabled, IntervalMinutes: current.IntervalMinutes, RunRequested: current.RunRequestedAt != nil}
			after := before
			if in.body.Enabled != nil {
				after.Enabled = *in.body.Enabled
			}
			if in.body.IntervalMinutes != nil {
				after.IntervalMinutes = int(*in.body.IntervalMinutes)
			}
			after.RunRequested = before.RunRequested && after.Enabled
			if after == before {
				return nil
			}
			if err := store.UpdateSourceSettings(ctx, tx, in.key, after.Enabled, after.IntervalMinutes, w.Now()); err != nil {
				return err
			}
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "source", TargetID: in.key, Before: before, After: after})
		})
	})}
}

// UpdateSource answers the operation.
func (h Handler) UpdateSource(ctx context.Context, req api.UpdateSourceRequestObject) (api.UpdateSourceResponseObject, error) {
	telemetry.SetTool(ctx, "listings")
	if _, err := h.command(ctx, input{key: req.Key, body: *req.Body}); err != nil {
		return nil, err
	}
	return api.UpdateSource204Response{}, nil
}
