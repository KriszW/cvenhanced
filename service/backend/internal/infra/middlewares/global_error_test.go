package middlewares

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestGlobalErrorMiddlewareRecoversFromPanics(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	// A Fatal log would exit the test binary; fail loudly instead if it is ever used again.
	logger := zap.New(core, zap.WithFatalHook(zapcore.WriteThenPanic))

	panicking := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	rec := httptest.NewRecorder()
	NewGlobalErrorMiddleware(logger)(panicking).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}

	entries := logs.FilterMessage("A panic occurred while handling the request").All()
	if len(entries) != 1 {
		t.Fatalf("expected one panic log entry, got %d", len(entries))
	}
	if entries[0].Level != zapcore.ErrorLevel {
		t.Errorf("logged at %s, want error", entries[0].Level)
	}
	fields := entries[0].ContextMap()
	if fields["path"] != "/x" || fields["panic"] != "boom" {
		t.Errorf("unexpected fields %v", fields)
	}
}

func TestGlobalErrorMiddlewarePassesThroughNormalRequests(t *testing.T) {
	rec := httptest.NewRecorder()
	NewGlobalErrorMiddleware(zap.NewNop())(okHandler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}
