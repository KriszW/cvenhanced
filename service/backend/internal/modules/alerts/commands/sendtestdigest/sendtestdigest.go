// Package sendtestdigest is the command slice behind POST /api/v1/alerts/test-digest: one digest of
// the latest matched listings (at most TestListings) to the Discord webhook right away, paced with
// the deliveries, whatever the delivery mode, and its result code as the answer (a failed send is
// an answer, not an error). Nothing is stored in the inbox and the next digest is not changed.
// Audited as alerts.test_digest.send with the result (never the address). Guarded by
// alerts.manage.
package sendtestdigest

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "alerts.test_digest.send"

// Timeout bounds the send, waiting for pacing slots included.
const Timeout = 45 * time.Second

// TestListings is how many of the latest matches the test digest shows.
const TestListings = 10

// Handler implements the sendAlertTestDigest operation.
type Handler struct {
	command cqrs.Handler[struct{}, string]
}

// New builds the slice; ownerID is the single-owner mailbox id written by alerts.match (falls back
// to the caller's id when empty in tests); send sends a test digest and returns its result code.
func New(w store.Writer, ownerID string, send func(ctx context.Context, d notice.Digest) string) Handler {
	return Handler{command: cqrs.Command("alerts.sendtestdigest", func(ctx context.Context, _ struct{}) (string, error) {
		user := auth.Current(ctx)
		if user == nil || user.Id == "" {
			return "", apierrors.LoginRequired.Err()
		}
		mailbox := ownerID
		if mailbox == "" {
			mailbox = user.Id
		}
		d, err := latest(ctx, w, mailbox)
		if err != nil {
			return "", err
		}
		sendCtx, cancel := context.WithTimeout(ctx, Timeout)
		result := send(sendCtx, d)
		cancel()
		err = w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "discord_webhook", TargetID: "1",
				After: map[string]string{"result": result}})
		})
		return result, err
	})}
}

// latest is the test digest: the newest matches of the alert inbox, oldest first.
func latest(ctx context.Context, w store.Writer, userID string) (notice.Digest, error) {
	d := notice.Digest{Listings: []notice.Snapshot{}}
	page, err := store.ListInbox(ctx, w.Pool, userID, notice.Type, uuid.Nil, TestListings)
	if err != nil {
		return notice.Digest{}, err
	}
	for _, it := range page.Items {
		var s notice.Snapshot
		if err := json.Unmarshal(it.Data, &s); err != nil {
			return notice.Digest{}, err
		}
		d.Listings = append(d.Listings, s)
	}
	slices.Reverse(d.Listings)
	return d, nil
}

// SendAlertTestDigest answers the operation.
func (h Handler) SendAlertTestDigest(ctx context.Context, _ api.SendAlertTestDigestRequestObject) (api.SendAlertTestDigestResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	result, err := h.command(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	return api.SendAlertTestDigest200JSONResponse(api.AlertTestMessageResult{Result: api.AlertSendResult(result)}), nil
}
