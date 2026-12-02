// Package httpx holds the JSON response conventions shared by every endpoint.
//
// Every error response the base produces (router 404 and 405, panic recovery, body limit,
// authentication and permission failures, oidclogin) goes through one ErrorWriter as a Problem
// with a stable Reason. A service replaces how errors are written with hosting.WithErrorWriter;
// without it, DefaultErrorWriter writes {"error":{"code","message","trace_id"}}.
package httpx

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel/trace"
)

// Problem is one error response before it is written.
type Problem struct {
	// Status is the HTTP status.
	Status int
	// Reason is a stable machine-readable name (one of Reasons() for errors the base writes; a
	// service may use its own). A consumer maps it to its own error catalogue.
	Reason string
	// Message is an English text for developers; clients should localise from Reason.
	Message string
	// Details are optional structured facts (e.g. "permission" for permission_missing). Never
	// secrets or personal data. DefaultErrorWriter does not write them.
	Details map[string]any
}

// ErrorWriter writes an error response. It receives the request, so it can read the trace id
// (TraceID) and negotiate the content type.
type ErrorWriter interface {
	WriteError(w http.ResponseWriter, r *http.Request, p Problem)
}

// ErrorWriterFunc adapts a function to ErrorWriter.
type ErrorWriterFunc func(w http.ResponseWriter, r *http.Request, p Problem)

func (f ErrorWriterFunc) WriteError(w http.ResponseWriter, r *http.Request, p Problem) { f(w, r, p) }

// ErrorResponse is the default error shape of the API.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// TraceID lets a user report an error that can be found in logs and traces.
	TraceID string `json:"trace_id,omitempty"`
}

// DefaultErrorWriter writes ErrorResponse with Code = the reason's generic code (CodeFor), the
// message and the trace id.
var DefaultErrorWriter ErrorWriter = ErrorWriterFunc(func(w http.ResponseWriter, r *http.Request, p Problem) {
	WriteJSON(w, p.Status, ErrorResponse{Error: ErrorDetail{
		Code:    CodeFor(p.Reason),
		Message: p.Message,
		TraceID: TraceID(r),
	}})
})

type writerKey struct{}

// WithErrorWriter returns ctx carrying ew; the base's outermost middleware does this for every
// request, so code running inside the middleware chain needs no ErrorWriter of its own.
func WithErrorWriter(ctx context.Context, ew ErrorWriter) context.Context {
	return context.WithValue(ctx, writerKey{}, ew)
}

// ErrorWriterFrom returns the request's ErrorWriter, DefaultErrorWriter outside the chain.
func ErrorWriterFrom(ctx context.Context) ErrorWriter {
	if ew, ok := ctx.Value(writerKey{}).(ErrorWriter); ok && ew != nil {
		return ew
	}
	return DefaultErrorWriter
}

// WriteError writes p with the request's ErrorWriter. Handlers use it for every error response,
// including the service's own reasons.
func WriteError(w http.ResponseWriter, r *http.Request, p Problem) {
	ErrorWriterFrom(r.Context()).WriteError(w, r, p)
}

// WriteJSON writes v as a JSON response.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// TraceID returns the id of the request's trace (the server span the telemetry middleware
// starts, continuing an incoming traceparent), or "" when the request is not traced.
func TraceID(r *http.Request) string {
	sc := trace.SpanContextFromContext(r.Context())
	if !sc.HasTraceID() {
		return ""
	}
	return sc.TraceID().String()
}

// InternalError answers 500 for an unexpected error. The error itself is logged once, on the
// request's access log line, and never sent to the client.
func InternalError(w http.ResponseWriter, r *http.Request, err error) {
	telemetry.SetError(r.Context(), err)
	WriteError(w, r, Problem{Status: http.StatusInternalServerError, Reason: ReasonInternal, Message: "Internal server error"})
}

// NotFound and MethodNotAllowed replace the router's plain-text defaults.
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, Problem{Status: http.StatusNotFound, Reason: ReasonNotFound, Message: "Not found"})
}

func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, Problem{Status: http.StatusMethodNotAllowed, Reason: ReasonMethodNotAllowed, Message: "Method not allowed"})
}
