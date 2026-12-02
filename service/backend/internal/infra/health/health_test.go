package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) response {
	t.Helper()
	var body response
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestLiveness(t *testing.T) {
	rec := httptest.NewRecorder()
	NewHandlers(Params{Logger: zap.NewNop()}).Liveness(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK || decode(t, rec).Status != "ok" {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestReadinessAllChecksPass(t *testing.T) {
	h := NewHandlers(Params{Logger: zap.NewNop(), Checks: []Check{
		{Name: "database", Run: func(context.Context) error { return nil }},
	}})
	rec := httptest.NewRecorder()
	h.Readiness(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	body := decode(t, rec)
	if rec.Code != http.StatusOK || body.Status != "ok" || body.Checks["database"] != "ok" {
		t.Fatalf("status %d body %+v", rec.Code, body)
	}
}

func TestReadinessFailingCheckHidesDetails(t *testing.T) {
	h := NewHandlers(Params{Logger: zap.NewNop(), Checks: []Check{
		{Name: "database", Run: func(context.Context) error { return errors.New("dial tcp 10.0.0.5:5432: refused") }},
		{Name: "migrations", Run: func(context.Context) error { return nil }},
	}})
	rec := httptest.NewRecorder()
	h.Readiness(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Error("readiness response leaks internal error details")
	}
	body := decode(t, rec)
	if body.Checks["database"] != "failing" || body.Checks["migrations"] != "ok" {
		t.Errorf("checks %+v", body.Checks)
	}
}
