// Package getdeliverystatus is the query slice behind GET /api/v1/alerts/delivery-status: whether
// the Discord webhook is configured (never its value, D-15), the Discord deliveries pending, sent
// and failed, and the last attempt's time and result. Read-only. Guarded by alerts.read.
package getdeliverystatus

import (
	"context"
	"errors"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Handler implements the getAlertDeliveryStatus operation.
type Handler struct {
	query cqrs.Handler[struct{}, api.AlertDeliveryStatus]
}

// New builds the slice; configured reports whether the webhook file holds an address.
func New(pool *pgxpool.Pool, configured func() bool) Handler {
	return Handler{query: cqrs.Query("alerts.getdeliverystatus", func(ctx context.Context, _ struct{}) (api.AlertDeliveryStatus, error) {
		counts, err := store.DeliveryCounts(ctx, pool, notice.Type, notice.Channel)
		if err != nil {
			return api.AlertDeliveryStatus{}, err
		}
		out := api.AlertDeliveryStatus{WebhookConfigured: configured(), Pending: counts.Pending, Sent: counts.Sent, Failed: counts.Failed}
		at, result, err := store.LastAttempt(ctx, pool)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case err != nil:
			return api.AlertDeliveryStatus{}, err
		default:
			last := at.In(time.UTC)
			code := api.AlertSendResult(result)
			out.LastAttemptAt, out.LastResult = &last, &code
		}
		return out, nil
	})}
}

// GetAlertDeliveryStatus answers the operation.
func (h Handler) GetAlertDeliveryStatus(ctx context.Context, _ api.GetAlertDeliveryStatusRequestObject) (api.GetAlertDeliveryStatusResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	out, err := h.query(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.GetAlertDeliveryStatus200JSONResponse(out), nil
}
