package middlewares

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func newTestTelemetry(t *testing.T) *telemetry.Telemetry {
	t.Helper()
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "test", Environment: "test", Version: "t1"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	return tel
}

// newTestRouter mirrors the production chain: telemetry outermost, then panic recovery.
func newTestRouter(tel *telemetry.Telemetry, logger *zap.Logger) *chi.Mux {
	r := chi.NewRouter()
	r.Use(NewTelemetryMiddleware(tel, logger), NewGlobalErrorMiddleware(logger))
	r.NotFound(httpx.NotFound)
	r.Get("/api/things/{id}", func(w http.ResponseWriter, r *http.Request) {
		telemetry.SetUserID(r.Context(), "user-42")
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/api/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	return r
}

func TestTelemetryMiddlewareLogsRouteStatusAndTraceIDs(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	router := newTestRouter(newTestTelemetry(t), zap.New(core))

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/things/7", nil))

	entries := logs.FilterMessage("request").All()
	if len(entries) != 1 {
		t.Fatalf("expected one access log line, got %d", len(entries))
	}
	f := entries[0].ContextMap()
	if f["route"] != "/api/things/{id}" || f["path"] != "/api/things/7" || f["status"] != int64(200) || f["method"] != "GET" {
		t.Errorf("unexpected fields %v", f)
	}
	if f["user_id"] != "user-42" {
		t.Errorf("user_id = %v, want user-42 (set by inner handler)", f["user_id"])
	}
	if len(f["trace_id"].(string)) != 32 || len(f["span_id"].(string)) != 16 {
		t.Errorf("missing trace/span ids: %v", f)
	}
}

// Share link tokens are access secrets: a {token} route logs its pattern, never the token.
func TestTelemetryMiddlewareNeverLogsTokenPaths(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	router := newTestRouter(newTestTelemetry(t), zap.New(core))
	router.Get("/api/links/{token}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/links/s3cr3t-token", nil))

	entries := logs.FilterMessage("request").All()
	if len(entries) != 1 {
		t.Fatalf("expected one access log line, got %d", len(entries))
	}
	if f := entries[0].ContextMap(); f["path"] != "/api/links/{token}" || strings.Contains(fmt.Sprint(f), "s3cr3t") {
		t.Errorf("token leaked into the log: %v", f)
	}
}

func TestTelemetryMiddlewareContinuesIncomingTrace(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	router := newTestRouter(newTestTelemetry(t), zap.New(core))

	req := httptest.NewRequest(http.MethodGet, "/api/things/1", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	router.ServeHTTP(httptest.NewRecorder(), req)

	if got := logs.All()[0].ContextMap()["trace_id"]; got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("trace_id = %v, want the incoming trace", got)
	}
}

func TestTelemetryMiddlewareLevelsAndPanics(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	router := newTestRouter(newTestTelemetry(t), zap.New(core))

	notFound := httptest.NewRecorder()
	router.ServeHTTP(notFound, httptest.NewRequest(http.MethodGet, "/nope", nil))
	boom := httptest.NewRecorder()
	router.ServeHTTP(boom, httptest.NewRequest(http.MethodGet, "/api/boom", nil))

	access := logs.FilterMessage("request").All()
	if len(access) != 2 {
		t.Fatalf("expected two access log lines, got %d", len(access))
	}
	if access[0].Level != zapcore.WarnLevel || access[0].ContextMap()["route"] != "unmatched" {
		t.Errorf("404: level=%s route=%v", access[0].Level, access[0].ContextMap()["route"])
	}
	if access[1].Level != zapcore.ErrorLevel || access[1].ContextMap()["status"] != int64(500) {
		t.Errorf("panic: level=%s status=%v", access[1].Level, access[1].ContextMap()["status"])
	}

	// The 500 body carries the same trace id as the logs.
	var body httpx.ErrorResponse
	if err := json.NewDecoder(boom.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != httpx.ReasonInternal || body.Error.TraceID != access[1].ContextMap()["trace_id"] {
		t.Errorf("error body %+v does not match log trace id %v", body.Error, access[1].ContextMap()["trace_id"])
	}
	panicLog := logs.FilterMessage("A panic occurred while handling the request").All()
	if len(panicLog) != 1 || panicLog[0].ContextMap()["trace_id"] != body.Error.TraceID {
		t.Error("panic log is missing or not correlated with the response trace id")
	}
}

func TestTelemetryMiddlewareRecordsMetrics(t *testing.T) {
	tel := newTestTelemetry(t)
	router := newTestRouter(tel, zap.NewNop())

	for range 3 {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/things/9", nil))
	}

	rec := httptest.NewRecorder()
	tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	metrics := string(body)

	want := `app_http_requests_total{method="GET",route="/api/things/{id}",status="200"} 3`
	if !strings.Contains(metrics, want) {
		t.Errorf("metrics missing %q", want)
	}
	if !strings.Contains(metrics, "app_http_request_duration_seconds_bucket") {
		t.Error("duration histogram missing")
	}
	if !strings.Contains(metrics, "go_goroutines") {
		t.Error("Go runtime metrics missing")
	}
}
