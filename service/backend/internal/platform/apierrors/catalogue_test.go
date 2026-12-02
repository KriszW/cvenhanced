package apierrors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"go.opentelemetry.io/otel/trace"
)

// The committed service/api/error-catalogue.json is what `go generate ./...` writes now.
func TestCatalogueFileIsCurrent(t *testing.T) {
	want, err := JSON()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "..", "..", "..", "api", "error-catalogue.json")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the catalogue: run `go generate ./...` in service/backend and commit it", path)
	}
}

func TestEveryEntrySitsInItsRange(t *testing.T) {
	for _, e := range All() {
		r, ok := RangeOf(e.Code)
		if !ok {
			t.Errorf("%d %s is outside every range", e.Code, e.Name)
			continue
		}
		// Platform: 1001-1099 specific errors, otherwise 1000 + the HTTP status (generic outcomes).
		if r.Area == "platform" && (e.Code < 1001 || e.Code > 1099) && e.Code != 1000+e.HTTP {
			t.Errorf("%d %s: generic platform codes are 1000 + the HTTP status (%d)", e.Code, e.Name, 1000+e.HTTP)
		}
	}
}

// Every reason the shared base writes has a catalogue entry with the same HTTP status, so no base
// error falls back to a generic code by accident.
func TestEveryBaseReasonHasAnEntry(t *testing.T) {
	for _, spec := range httpx.Reasons() {
		e, ok := ForReason(spec.Reason)
		if !ok {
			// Generic reasons without their own name map by status.
			e = ForStatus(spec.Status)
			if e.HTTP != spec.Status {
				t.Errorf("reason %s (%d) has no entry", spec.Reason, spec.Status)
			}
			continue
		}
		if e.HTTP != spec.Status {
			t.Errorf("reason %s: catalogue answers %d, the base %d", spec.Reason, e.HTTP, spec.Status)
		}
	}
}

func TestWriteProblem(t *testing.T) {
	tests := []struct {
		name    string
		problem httpx.Problem
		status  int
		code    int
		details bool
	}{
		{"base reason", httpx.Problem{Status: 401, Reason: httpx.ReasonLoginRequired, Message: "Login is required"}, 401, LoginRequired.Code, false},
		{"generic reason", httpx.Problem{Status: 404, Reason: httpx.ReasonNotFound}, 404, NotFound.Code, false},
		{"unknown reason falls back to its status", httpx.Problem{Status: 409, Reason: "something_else"}, 409, Conflict.Code, false},
		{"unknown status falls back to internal", httpx.Problem{Status: 418, Reason: "teapot"}, 500, Internal.Code, false},
		{"details are kept", httpx.Problem{Status: 403, Reason: httpx.ReasonPermissionMissing, Details: map[string]any{"permission": "x.y"}}, 403, PermissionMissing.Code, true},
		{"module entry", TokenNotFound.Err().Problem(), 404, TokenNotFound.Code, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteProblem(rec, tracedRequest(), tt.problem)
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.status || int(body["status_code"].(float64)) != tt.code {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
			e := mustCode(t, tt.code)
			if body["status_name"] != e.Name || body["message"] != e.Message || body["trace_id"] != "0102030405060708090a0b0c0d0e0f10" {
				t.Errorf("shape: %s", rec.Body.String())
			}
			if _, has := body["details"]; has != tt.details {
				t.Errorf("details present = %v: %s", has, rec.Body.String())
			}
		})
	}
}

func TestHandleResponseError(t *testing.T) {
	t.Run("catalogue error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleResponseError(rec, tracedRequest(), Validation(FieldError{Location: "body", Field: "/name", Reason: "must not be blank"}))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"VALIDATION_FAILED"`) || !strings.Contains(rec.Body.String(), `"/name"`) {
			t.Errorf("got %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("unexpected error never leaks", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleResponseError(rec, tracedRequest(), errors.New("password=hunter2 connection refused"))
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "hunter2") || !strings.Contains(rec.Body.String(), `"INTERNAL"`) {
			t.Errorf("got %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("body over the limit", func(t *testing.T) {
		rec := httptest.NewRecorder()
		HandleRequestError(rec, tracedRequest(), &http.MaxBytesError{Limit: 1})
		if rec.Code != 413 || !strings.Contains(rec.Body.String(), `"PAYLOAD_TOO_LARGE"`) {
			t.Errorf("got %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestRangeOfPrefersTheNarrowestRange(t *testing.T) {
	tests := map[int]string{
		1001: "platform", 1150: "ai", 1250: "cvdoc", 1404: "platform",
		2001: "identity", 6999: "autofill", 7001: "inbox", 8001: "listings", 9001: "alerts",
	}
	for code, area := range tests {
		if r, ok := RangeOf(code); !ok || r.Area != area {
			t.Errorf("RangeOf(%d) = %v, want %s", code, r, area)
		}
	}
	if _, ok := RangeOf(10000); ok {
		t.Error("10000 has no range")
	}
}

func mustCode(t *testing.T, code int) Entry {
	t.Helper()
	for _, e := range All() {
		if e.Code == code {
			return e
		}
	}
	t.Fatalf("no entry %d", code)
	return Entry{}
}

func tracedRequest() *http.Request {
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		SpanID:     trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
		TraceFlags: trace.FlagsSampled,
	})
	ctx := httpx.WithErrorWriter(trace.ContextWithSpanContext(context.Background(), sc), Writer)
	return httptest.NewRequest(http.MethodGet, "/api/v1/x", nil).WithContext(ctx)
}
