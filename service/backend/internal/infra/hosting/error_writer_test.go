package hosting

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/health"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx/httpxtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/go-chi/chi/v5"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
)

// tokens maps a bearer token to its session id.
type tokens map[string]string

func (t tokens) ValidateToken(token string) (*auth.TokenIdentity, error) {
	session, ok := t[token]
	if !ok {
		return nil, errors.New("invalid")
	}
	return &auth.TokenIdentity{Id: "user-1", Roles: []string{"member"}, SessionId: session}, nil
}

type sessions struct{}

func (sessions) ActiveRoles(_ context.Context, session, _ string) ([]string, bool, error) {
	switch session {
	case "ended":
		return nil, false, nil
	case "down":
		return nil, false, errors.New("database down")
	}
	return []string{"member"}, true, nil
}

const permAdmin auth.Permission = "admin.manage"

// newChain builds the base's real middleware chain and router around a few test routes.
func newChain(t *testing.T, ew httpx.ErrorWriter) http.Handler {
	t.Helper()
	auth.Register([]auth.Permission{permAdmin}, auth.RolePermissions{"admin": {permAdmin}})
	t.Cleanup(func() { auth.Register(nil, nil) })
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "test"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	validator := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/validator-panics" {
				panic("validator bug")
			}
			next.ServeHTTP(w, r)
		})
	}
	mws := middlewares.NewGlobalMiddlewares(middlewares.GlobalParams{
		Logger: zap.NewNop(), Telemetry: tel,
		TokenService: tokens{"good": "live", "ended": "ended", "down": "down"}, Sessions: sessions{},
		JwtConfig: &configuration.JwtConfig{SessionCookie: "session"}, APIValidator: validator, ErrorWriter: ew,
	})
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	routes := func(r chi.Router) {
		r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("handler bug") })
		r.With(middlewares.RequireLogin()).Get("/private", ok)
		r.With(middlewares.RequirePermission(permAdmin)).Get("/admin", ok)
		r.Post("/upload", ok)
	}
	return NewDefaultRouter(RouterParams{Middlewares: mws, Registrars: []RouteRegistrar{routes},
		Health: health.NewHandlers(health.Params{Logger: zap.NewNop()}), Telemetry: tel})
}

// With a registered writer no error path of the base writes the default shape.
func TestEveryBaseErrorGoesThroughTheRegisteredWriter(t *testing.T) {
	ew := &httpxtest.Writer{}
	handler := newChain(t, ew)
	tests := []struct {
		name, method, path, authorization string
		contentLength                     int64
		status                            int
		reason                            string
	}{
		{"router 404", "GET", "/nope", "", 0, 404, httpx.ReasonNotFound},
		{"router 405", "POST", "/healthz", "", 0, 405, httpx.ReasonMethodNotAllowed},
		{"handler panic", "GET", "/boom", "", 0, 500, httpx.ReasonInternal},
		{"middleware panic", "GET", "/validator-panics", "", 0, 500, httpx.ReasonInternal},
		{"body limit", "POST", "/upload", "", middlewares.DefaultBodyLimit + 1, 413, httpx.ReasonPayloadTooLarge},
		{"bad authorization header", "GET", "/private", "Basic abc", 0, 401, httpx.ReasonInvalidAuthorizationHeader},
		{"invalid token", "GET", "/private", "Bearer forged", 0, 401, httpx.ReasonInvalidToken},
		{"ended session", "GET", "/private", "Bearer ended", 0, 401, httpx.ReasonSessionEnded},
		{"session check down", "GET", "/private", "Bearer down", 0, 503, httpx.ReasonSessionCheckUnavailable},
		{"login required", "GET", "/private", "", 0, 401, httpx.ReasonLoginRequired},
		{"permission missing", "GET", "/admin", "Bearer good", 0, 403, httpx.ReasonPermissionMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("{}"))
			if tt.contentLength > 0 {
				req.ContentLength = tt.contentLength
			}
			if tt.authorization != "" {
				req.Header.Set("Authorization", tt.authorization)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			body := rec.Body.String()
			if rec.Code != tt.status || !strings.Contains(body, `"test_reason":"`+tt.reason+`"`) || strings.Contains(body, `"error"`) {
				t.Errorf("got %d %s, want %d from the registered writer with %s", rec.Code, body, tt.status, tt.reason)
			}
		})
	}
	if p, _ := ew.Last(); p.Details["permission"] != string(permAdmin) {
		t.Errorf("permission_missing details = %v", p.Details)
	}
}

// A panic outside the panic recovery middleware (in telemetry, say) still answers through the writer.
func TestPanicOutsideTheRecoveryMiddleware(t *testing.T) {
	ew := &httpxtest.Writer{}
	handler := middlewares.NewErrorWriterMiddleware(ew, zap.NewNop())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("telemetry bug")
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"test_reason":"internal"`) {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}

// Without a registered writer the base writes its default shape.
func TestDefaultWriterWithoutRegistration(t *testing.T) {
	rec := httptest.NewRecorder()
	newChain(t, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/nope", nil))
	if !strings.HasPrefix(rec.Body.String(), `{"error":{"code":"not_found","message":"Not found","trace_id":"`) {
		t.Errorf("got %s", rec.Body.String())
	}
}

func TestWithErrorWriterReplacesTheDefault(t *testing.T) {
	ew := &httpxtest.Writer{}
	var got httpx.ErrorWriter
	fxtest.New(t,
		fx.Provide(func() httpx.ErrorWriter { return httpx.DefaultErrorWriter }),
		WithErrorWriter(ew),
		fx.Populate(&got),
	).RequireStart().RequireStop()
	if got != ew {
		t.Errorf("got %T", got)
	}
}
