// Package getfilter is the query slice behind GET /api/v1/alerts/filter: the alert filter with the
// search profile's terms it reads (D-26). Read-only. Guarded by alerts.read.
package getfilter

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/views"
)

// Reader reads the stored filter (store.GetFilter on the pool).
type Reader func(ctx context.Context) (filter.Filter, time.Time, error)

// Handler implements the getAlertFilter operation.
type Handler struct {
	query cqrs.Handler[struct{}, api.AlertFilter]
}

// New builds the slice.
func New(read Reader, profile func(ctx context.Context) ([]listing.Term, error), availableSkills func() []string) Handler {
	return Handler{query: cqrs.Query("alerts.getfilter", func(ctx context.Context, _ struct{}) (api.AlertFilter, error) {
		f, at, err := read(ctx)
		if err != nil {
			return api.AlertFilter{}, err
		}
		terms, err := profile(ctx)
		if err != nil {
			return api.AlertFilter{}, err
		}
		return views.Filter(f, at, terms, availableSkills()), nil
	})}
}

// GetAlertFilter answers the operation.
func (h Handler) GetAlertFilter(ctx context.Context, _ api.GetAlertFilterRequestObject) (api.GetAlertFilterResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	out, err := h.query(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.GetAlertFilter200JSONResponse(out), nil
}
