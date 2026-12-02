//go:build integration

package audit_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const traceIDHex = "4bf92f3577b34da6a3ce929d0e0e4736"

func newWriter(t *testing.T) (*audit.Writer, *observer.ObservedLogs) {
	t.Helper()
	info := telemetry.Info{Service: "test", Environment: "test", Version: "t"}
	tel, err := telemetry.New(context.Background(), info, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	core, logs := observer.New(zapcore.DebugLevel)
	return audit.NewWriter(info, zap.New(core), tel), logs
}

// requestContext looks like a real authenticated, traced request.
func requestContext() context.Context {
	ctx := auth.NewContext(context.Background(), auth.AuthState{LoggedIn: true, Identity: &auth.TokenIdentity{
		Id: "123456789", Roles: []string{"Member", "Trader"},
	}})
	ctx = telemetry.WithRequestInfo(ctx, &telemetry.RequestInfo{RequestID: "req-1", IP: "10.0.0.7", UserAgent: "test-agent"})
	traceID, _ := trace.TraceIDFromHex(traceIDHex)
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID}))
}

func TestRecordStoresEntryWithActorAndRequestDetails(t *testing.T) {
	db := dbtest.New(t)
	writer, logs := newWriter(t)

	err := database.InTx(requestContext(), db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		return writer.Record(ctx, tx, audit.Entry{
			Action: "orders.place", TargetType: "price_batch", TargetID: "42",
			After: map[string]int{"alu": 31500},
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	var actor, action, target, traceID, requestID, ip, userAgent, env, after string
	var roles []string
	err = db.Pool.QueryRow(context.Background(), `
		SELECT actor_id, actor_roles, action, target_id, trace_id, request_id, ip, user_agent, env, after::text
		FROM audit_log`).Scan(&actor, &roles, &action, &target, &traceID, &requestID, &ip, &userAgent, &env, &after)
	if err != nil {
		t.Fatal(err)
	}
	if actor != "123456789" || strings.Join(roles, ",") != "Member,Trader" || action != "orders.place" || target != "42" {
		t.Errorf("actor=%s roles=%v action=%s target=%s", actor, roles, action, target)
	}
	if traceID != traceIDHex || requestID != "req-1" || ip != "10.0.0.7" || userAgent != "test-agent" || env != "test" {
		t.Errorf("trace=%s request=%s ip=%s ua=%s env=%s", traceID, requestID, ip, userAgent, env)
	}
	if after != `{"alu": 31500}` {
		t.Errorf("after = %s", after)
	}

	events := logs.FilterMessage("audit").All()
	if len(events) != 1 || events[0].ContextMap()["audit"] != true || events[0].ContextMap()["trace_id"] != traceIDHex {
		t.Errorf("expected one correlated audit log event, got %v", events)
	}
}

func TestRecordStoresTheScope(t *testing.T) {
	db := dbtest.New(t)
	writer, _ := newWriter(t)
	err := database.InTx(requestContext(), db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := writer.Record(ctx, tx, audit.Entry{Action: "a", TargetType: "t", TargetID: "1", Scope: "org:x"}); err != nil {
			return err
		}
		return writer.Record(ctx, tx, audit.Entry{Action: "b", TargetType: "t", TargetID: "2"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var scoped, unscoped int
	if err := db.Pool.QueryRow(context.Background(),
		"SELECT count(*) FILTER (WHERE scope = 'org:x'), count(*) FILTER (WHERE scope IS NULL) FROM audit_log").Scan(&scoped, &unscoped); err != nil {
		t.Fatal(err)
	}
	if scoped != 1 || unscoped != 1 {
		t.Errorf("scoped %d, unscoped %d", scoped, unscoped)
	}
}

func TestRecordIsRolledBackWithTheCommand(t *testing.T) {
	db := dbtest.New(t)
	writer, logs := newWriter(t)

	failed := errors.New("command failed after auditing")
	err := database.InTx(requestContext(), db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := writer.Record(ctx, tx, audit.Entry{Action: "x", TargetType: "y", TargetID: "1"}); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("err = %v", err)
	}

	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM audit_log").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 || len(logs.FilterMessage("audit").All()) != 0 {
		t.Errorf("rolled-back command left %d rows / %d log events", n, len(logs.FilterMessage("audit").All()))
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	db := dbtest.New(t)
	writer, _ := newWriter(t)
	ctx := context.Background()

	if err := database.InTx(requestContext(), db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		return writer.Record(ctx, tx, audit.Entry{Action: "x", TargetType: "y", TargetID: "1"})
	}); err != nil {
		t.Fatal(err)
	}

	// The app role has no UPDATE/DELETE/TRUNCATE privilege.
	for _, stmt := range []string{"UPDATE audit_log SET action = 'tampered'", "DELETE FROM audit_log", "TRUNCATE audit_log"} {
		if _, err := db.Pool.Exec(ctx, stmt); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("app role %q: err = %v, want permission denied", stmt, err)
		}
	}

	// Even the owner is stopped by the trigger.
	owner := db.Owner(t)
	for _, stmt := range []string{"UPDATE audit_log SET action = 'tampered'", "DELETE FROM audit_log", "TRUNCATE audit_log"} {
		if _, err := owner.Exec(ctx, stmt); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("owner %q: err = %v, want append-only", stmt, err)
		}
	}
}
