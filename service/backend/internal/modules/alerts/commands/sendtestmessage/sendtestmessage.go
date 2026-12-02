// Package sendtestmessage is the command slice behind POST /api/v1/alerts/test-message: one test
// message to the Discord webhook right away, paced with the deliveries, and its result code as the
// answer (a failed send is an answer, not an error). Audited as alerts.test_message.send with the
// result (never the address). Guarded by alerts.manage.
package sendtestmessage

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "alerts.test_message.send"

// Timeout bounds the send, waiting for a pacing slot included.
const Timeout = 30 * time.Second

// Handler implements the sendAlertTestMessage operation.
type Handler struct {
	command cqrs.Handler[struct{}, string]
}

// New builds the slice; send sends the test message and returns its result code.
func New(w store.Writer, send func(ctx context.Context) string) Handler {
	return Handler{command: cqrs.Command("alerts.sendtestmessage", func(ctx context.Context, _ struct{}) (string, error) {
		sendCtx, cancel := context.WithTimeout(ctx, Timeout)
		result := send(sendCtx)
		cancel()
		err := w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "discord_webhook", TargetID: "1",
				After: map[string]string{"result": result}})
		})
		return result, err
	})}
}

// SendAlertTestMessage answers the operation.
func (h Handler) SendAlertTestMessage(ctx context.Context, _ api.SendAlertTestMessageRequestObject) (api.SendAlertTestMessageResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	result, err := h.command(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.SendAlertTestMessage200JSONResponse(api.AlertTestMessageResult{Result: api.AlertSendResult(result)}), nil
}
