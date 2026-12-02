package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func tracedRequest() *http.Request {
	tid, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	sid, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid})
	r := httptest.NewRequest("GET", "/x", nil)
	return r.WithContext(trace.ContextWithSpanContext(r.Context(), sc))
}

// The default shape is unchanged from before writers were replaceable: a specific reason is
// written as its generic code, details are not written.
func TestDefaultWriterShape(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, tracedRequest(), Problem{Status: 403, Reason: ReasonPermissionMissing, Message: "Missing permission: x",
		Details: map[string]any{"permission": "x"}})
	want := `{"error":{"code":"forbidden","message":"Missing permission: x","trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"}}` + "\n"
	if rec.Code != 403 || rec.Body.String() != want || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("got %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	NotFound(rec, httptest.NewRequest("GET", "/x", nil))
	if want := `{"error":{"code":"not_found","message":"Not found"}}` + "\n"; rec.Body.String() != want {
		t.Errorf("untraced 404 = %q", rec.Body.String())
	}
}

func TestWriteErrorUsesTheContextWriter(t *testing.T) {
	var got Problem
	ew := ErrorWriterFunc(func(w http.ResponseWriter, _ *http.Request, p Problem) { got = p; w.WriteHeader(p.Status) })
	r := httptest.NewRequest("GET", "/x", nil)
	r = r.WithContext(WithErrorWriter(context.Background(), ew))
	rec := httptest.NewRecorder()
	MethodNotAllowed(rec, r)
	if got.Reason != ReasonMethodNotAllowed || rec.Code != 405 || rec.Body.Len() != 0 {
		t.Errorf("got %+v, %d %q", got, rec.Code, rec.Body.String())
	}
}

func TestReasonList(t *testing.T) {
	seen := map[string]bool{}
	generic := map[string]int{}
	for _, s := range Reasons() {
		if seen[s.Reason] {
			t.Errorf("duplicate reason %s", s.Reason)
		}
		seen[s.Reason] = true
		if s.Reason == s.Code {
			generic[s.Code] = s.Status
		}
	}
	for _, s := range Reasons() {
		if status, ok := generic[s.Code]; !ok || status != s.Status {
			t.Errorf("%s: code %s is not the generic reason of status %d", s.Reason, s.Code, s.Status)
		}
	}
	if CodeFor(ReasonInvalidToken) != ReasonUnauthorized || CodeFor("service_specific") != "service_specific" {
		t.Error("CodeFor")
	}
}
