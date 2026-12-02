// Package audit records state-changing and security-relevant actions in the append-only
// audit_log table, inside the caller's transaction, and emits them as log events once committed.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	auditstore "github.com/KriszW/cvenhanced/service/backend/internal/infra/audit/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// Entry describes one audited action. Before/After are JSON-encoded snapshots (nil if not applicable).
type Entry struct {
	Action     string // e.g. "orders.place"
	TargetType string // e.g. "commodity_price_batch"
	TargetID   string
	Before     any
	After      any
	// Scope groups records one audience may read, e.g. "org:<org-id>". Empty for most.
	Scope string
}

type Writer struct {
	env      string
	logger   *zap.Logger
	recorded metric.Int64Counter
}

func NewWriter(info telemetry.Info, logger *zap.Logger, tel *telemetry.Telemetry) *Writer {
	counter, _ := tel.Meter("github.com/KriszW/cvenhanced/service/backend/internal/infra/audit").Int64Counter(telemetry.MetricName("audit_events"),
		metric.WithDescription("Audit events committed, by action"))
	return &Writer{env: info.Environment, logger: logger, recorded: counter}
}

// Record inserts the entry using db, which must be the command's transaction. The actor, trace and
// request details come from ctx. The audit log event is emitted only after the transaction commits.
func (w *Writer) Record(ctx context.Context, db auditstore.DBTX, entry Entry) error {
	before, err := encode(entry.Before)
	if err != nil {
		return fmt.Errorf("audit %s: encode before: %w", entry.Action, err)
	}
	after, err := encode(entry.After)
	if err != nil {
		return fmt.Errorf("audit %s: encode after: %w", entry.Action, err)
	}

	params := auditstore.InsertAuditEntryParams{
		ActorRoles: []string{},
		Action:     entry.Action,
		TargetType: entry.TargetType,
		TargetID:   entry.TargetID,
		Before:     before,
		After:      after,
		Env:        w.env,
		Scope:      text(entry.Scope),
	}
	if state, ok := auth.FromContext(ctx); ok && state.Identity != nil {
		params.ActorID = text(state.Identity.Id)
		if state.Identity.Roles != nil {
			params.ActorRoles = state.Identity.Roles
		}
	}
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		params.TraceID = text(sc.TraceID().String())
	}
	if info := telemetry.RequestInfoFrom(ctx); info != nil {
		params.RequestID = text(info.RequestID)
		params.Ip = text(info.IP)
		params.UserAgent = text(info.UserAgent)
	}

	row, err := auditstore.New(db).InsertAuditEntry(ctx, params)
	if err != nil {
		return fmt.Errorf("audit %s: insert: %w", entry.Action, err)
	}

	database.AfterCommit(ctx, func() {
		w.recorded.Add(ctx, 1, metric.WithAttributes(attribute.String("action", entry.Action)))
		logging.FromContext(ctx, w.logger).Info("audit",
			zap.Bool("audit", true),
			zap.Int64("audit_id", row.ID),
			zap.String("action", entry.Action),
			zap.String("target_type", entry.TargetType),
			zap.String("target_id", entry.TargetID),
			zap.String("actor_id", params.ActorID.String),
		)
	})
	return nil
}

func encode(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

func text(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
