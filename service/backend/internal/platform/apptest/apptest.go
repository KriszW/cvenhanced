// Package apptest builds the service's real HTTP chain for in-process handler tests: the base's
// global middlewares (login off), the error catalogue's writer, the contract validator, the
// identity hooks and the given routes. Only tests import it.
package apptest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/health"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apispec"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"go.uber.org/zap"
)

// Options configure Handler.
type Options struct {
	// Hooks are the identity module's middlewares; nil leaves every request anonymous.
	Hooks *access.Hooks
	// Routes are the modules' route registrars.
	Routes []hosting.RouteRegistrar
	// Logger receives the chain's logs (zap.NewNop when nil); pass an observer to check them.
	Logger *zap.Logger
	// BodyLimits are the modules' larger body limits (middlewares.AsBodyLimit in production).
	BodyLimits []middlewares.BodyLimit
}

// Handler returns the chain with the routes, as production builds it.
func Handler(t testing.TB, o Options) http.Handler {
	t.Helper()
	permissions.Register()
	logger := o.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	validator, err := apispec.NewValidator()
	if err != nil {
		t.Fatal(err)
	}
	jwtConfig := &configuration.JwtConfig{}
	tokens, err := auth.NewJwtService(jwtConfig)
	if err != nil {
		t.Fatal(err)
	}
	chain := middlewares.NewGlobalMiddlewares(middlewares.GlobalParams{
		Logger: logger, Telemetry: tel, TokenService: tokens, JwtConfig: jwtConfig,
		APIValidator: validator, ErrorWriter: apierrors.Writer, BodyLimits: o.BodyLimits,
	})
	hooks := access.Hooks{BeforeAuthentication: passThrough, AfterAuthentication: passThrough}
	if o.Hooks != nil {
		hooks = *o.Hooks
	}
	chain, err = access.Chain(chain, hooks)
	if err != nil {
		t.Fatal(err)
	}
	return hosting.NewDefaultRouter(hosting.RouterParams{
		Middlewares: chain,
		Registrars:  o.Routes,
		Health:      health.NewHandlers(health.Params{Logger: logger}),
		Telemetry:   tel,
	})
}

func passThrough(next http.Handler) http.Handler { return next }

// Request is one test request.
type Request struct {
	Method string
	Path   string
	// Body is sent as JSON (a string or []byte is sent as is).
	Body    any
	Headers map[string]string
}

// Do sends r through h.
func Do(t testing.TB, h http.Handler, r Request) *httptest.ResponseRecorder {
	t.Helper()
	return DoWith(t, h, r, nil)
}

// DoWith sends r through h after edit changed the built request (nil: no change).
func DoWith(t testing.TB, h http.Handler, r Request, edit func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	switch b := r.Body.(type) {
	case nil:
	case string:
		body = bytes.NewBufferString(b)
	case []byte:
		body = bytes.NewBuffer(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewBuffer(data)
	}
	req := httptest.NewRequestWithContext(context.Background(), r.Method, r.Path, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	if edit != nil {
		edit(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Decode reads a JSON answer into v.
func Decode(t testing.TB, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %d answer %q: %v", rec.Code, rec.Body.String(), err)
	}
}

// ExpectError checks that rec is the catalogue error want in the agreed shape, with a trace id.
func ExpectError(t testing.TB, rec *httptest.ResponseRecorder, want apierrors.Entry) apierrors.Body {
	t.Helper()
	var body apierrors.Body
	Decode(t, rec, &body)
	if rec.Code != want.HTTP || body.StatusCode != want.Code || body.StatusName != want.Name {
		t.Fatalf("got %d %s, want %d %s (%d)", rec.Code, rec.Body.String(), want.HTTP, want.Name, want.Code)
	}
	if body.TraceID == "" || body.Message == "" {
		t.Fatalf("error without trace_id or message: %s", rec.Body.String())
	}
	return body
}
