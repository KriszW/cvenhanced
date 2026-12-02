package apierrors

import (
	"errors"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"go.uber.org/fx"
)

// Body is the shape of every error answer (the Error schema of the contract).
type Body struct {
	StatusCode int            `json:"status_code"`
	StatusName string         `json:"status_name"`
	TraceID    string         `json:"trace_id"`
	Message    string         `json:"message"`
	Details    map[string]any `json:"details,omitempty"`
}

// WriteProblem writes p in the agreed shape: the catalogue entry of its reason (or, for a reason
// the catalogue does not know, the generic entry of its status), the request's trace id and the
// problem's details. The message is always the catalogue's.
func WriteProblem(w http.ResponseWriter, r *http.Request, p httpx.Problem) {
	entry, ok := ForReason(p.Reason)
	if !ok {
		entry = ForStatus(p.Status)
	}
	body := Body{
		StatusCode: entry.Code,
		StatusName: entry.Name,
		TraceID:    httpx.TraceID(r),
		Message:    entry.Message,
	}
	if len(p.Details) > 0 {
		body.Details = p.Details
	}
	httpx.WriteJSON(w, entry.HTTP, body)
}

// Writer is the service's error writer.
var Writer httpx.ErrorWriter = httpx.ErrorWriterFunc(WriteProblem)

// Module makes Writer answer every error the base and the handlers write.
func Module() fx.Option { return hosting.WithErrorWriter(Writer) }

// Error is an expected failure a handler returns: one catalogue entry and optional details.
type Error struct {
	Entry   Entry
	Details map[string]any
}

func (e *Error) Error() string { return e.Entry.Name }

// Problem is the error as the base's httpx writes it.
func (e *Error) Problem() httpx.Problem {
	return httpx.Problem{Status: e.Entry.HTTP, Reason: e.Entry.Reason(), Message: e.Entry.Message, Details: e.Details}
}

// Err returns the entry as an error without details.
func (e Entry) Err() *Error { return &Error{Entry: e} }

// WithDetails returns the entry as an error with details (never secrets or personal data).
func (e Entry) WithDetails(details map[string]any) *Error { return &Error{Entry: e, Details: details} }

// FieldError is one reason a request does not match the API, in VALIDATION_FAILED's
// details.errors. It never carries the value that was sent.
type FieldError struct {
	// Location is body, query, path, header or request.
	Location string `json:"location"`
	// Field is the parameter name, or a JSON pointer into the body ("/name"); empty for the whole.
	Field  string `json:"field,omitempty"`
	Reason string `json:"reason"`
}

// Validation is VALIDATION_FAILED with the given field errors.
func Validation(errs ...FieldError) *Error {
	return ValidationFailed.WithDetails(map[string]any{"errors": errs})
}

// HandleResponseError answers an error a strict handler returned: a catalogue *Error as itself,
// anything else as INTERNAL. The cause of an unexpected error is logged once on the access log
// line, never sent.
func HandleResponseError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		httpx.WriteError(w, r, apiErr.Problem())
		return
	}
	httpx.InternalError(w, r, err)
}

// HandleRequestError answers a request the generated code could not decode (body or parameter).
// The contract validator normally refuses such requests first.
func HandleRequestError(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		httpx.WriteError(w, r, PayloadTooLarge.Err().Problem())
		return
	}
	httpx.WriteError(w, r, Validation(FieldError{Location: "request", Reason: "the request could not be decoded"}).Problem())
}
