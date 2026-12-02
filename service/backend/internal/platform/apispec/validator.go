package apispec

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// maxFieldErrors caps details.errors, so a huge bad body cannot make a huge answer.
const maxFieldErrors = 20

// NewValidator returns the contract validator the base runs on every request (the validator
// argument of hosting.GetDefaultRegistrations). An /api request whose method and path are in the
// contract is checked (parameters, body, content type); a mismatch answers VALIDATION_FAILED with
// the failing fields in details.errors, a body over the limit PAYLOAD_TOO_LARGE. Requests for an
// unknown path or method pass on, so the router answers 404 or 405. Security is not checked here:
// the route guards do that.
func NewValidator() (middlewares.APIValidator, error) {
	d, err := Load()
	if err != nil {
		return nil, err
	}
	// Servers name where the API is published; routing here only needs the paths.
	routed := &openapi3.T{OpenAPI: d.OpenAPI, Info: d.Info, Paths: d.Paths, Components: d.Components, Security: d.Security}
	router, err := gorillamux.NewRouter(routed)
	if err != nil {
		return nil, fmt.Errorf("route the API contract: %w", err)
	}
	options := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, MultiError: true}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, PathPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			route, params, err := router.FindRoute(r)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			input := &openapi3filter.RequestValidationInput{Request: r, PathParams: params, Route: route, Options: options}
			if err := openapi3filter.ValidateRequest(r.Context(), input); err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					httpx.WriteError(w, r, apierrors.PayloadTooLarge.Err().Problem())
					return
				}
				httpx.WriteError(w, r, apierrors.Validation(FieldErrors(err)...).Problem())
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// FieldErrors turns a kin-openapi validation error into the field errors of VALIDATION_FAILED.
// Only kin-openapi's reasons are used, never the value that was sent (it may be personal data).
func FieldErrors(err error) []apierrors.FieldError {
	var out []apierrors.FieldError
	add := func(location, field, reason string) {
		if len(out) < maxFieldErrors {
			out = append(out, apierrors.FieldError{Location: location, Field: field, Reason: reason})
		}
	}
	var walk func(err error, location, field string)
	walk = func(err error, location, field string) {
		switch e := err.(type) { //nolint:errorlint // the tree is walked one level at a time
		case openapi3.MultiError:
			for _, inner := range e {
				walk(inner, location, field)
			}
		case *openapi3filter.RequestError:
			location, field = "request", ""
			if e.Parameter != nil {
				location, field = e.Parameter.In, e.Parameter.Name
			} else if e.RequestBody != nil {
				location = "body"
			}
			var schema *openapi3.SchemaError
			if e.Err != nil && errors.As(e.Err, &schema) {
				walk(e.Err, location, field)
				return
			}
			add(location, field, requestReason(e))
		case *openapi3.SchemaError:
			if location == "body" {
				field = "/" + strings.Join(e.JSONPointer(), "/")
			}
			add(location, field, e.Reason)
		case *openapi3filter.ParseError:
			add(location, field, parseReason(e))
		default:
			var schema *openapi3.SchemaError
			if errors.As(err, &schema) {
				walk(schema, location, field)
				return
			}
			add(location, field, "invalid value")
		}
	}
	walk(err, "request", "")
	if len(out) == 0 {
		add("request", "", "invalid request")
	}
	return out
}

func requestReason(e *openapi3filter.RequestError) string {
	var parse *openapi3filter.ParseError
	switch {
	case errors.Is(e.Err, openapi3filter.ErrInvalidRequired):
		return openapi3filter.ErrInvalidRequired.Error()
	case errors.Is(e.Err, openapi3filter.ErrInvalidEmptyValue):
		return openapi3filter.ErrInvalidEmptyValue.Error()
	case e.Reason != "":
		return e.Reason
	case errors.As(e.Err, &parse):
		return parseReason(parse)
	}
	return "invalid value"
}

func parseReason(e *openapi3filter.ParseError) string {
	if e.Reason != "" {
		return e.Reason
	}
	return "cannot be parsed"
}
