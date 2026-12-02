package access

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/go-chi/chi/v5"
)

// mark returns a middleware that appends name to the trail, so the order of a chain shows.
func mark(trail *[]string, name string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*trail = append(*trail, name)
			next.ServeHTTP(w, r)
		})
	}
}

func TestChainPutsTheHooksAroundAuthentication(t *testing.T) {
	var trail []string
	var base []Middleware
	for _, name := range baseChain {
		base = append(base, mark(&trail, name))
	}
	chain, err := Chain(base, Hooks{BeforeAuthentication: mark(&trail, "before"), AfterAuthentication: mark(&trail, "after")})
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for i := len(chain) - 1; i >= 0; i-- {
		h = chain[i](h)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	want := "error writer,telemetry,panic recovery,body limit,before,contract validator,authentication,after"
	if got := strings.Join(trail, ","); got != want {
		t.Errorf("order %s", got)
	}
}

func TestChainRefusesAnotherBaseShape(t *testing.T) {
	noop := func(next http.Handler) http.Handler { return next }
	hooks := Hooks{BeforeAuthentication: noop, AfterAuthentication: noop}
	if _, err := Chain([]Middleware{noop, noop}, hooks); err == nil {
		t.Error("a chain of another length must fail startup")
	}
	if _, err := Chain(make([]Middleware, len(baseChain)), Hooks{}); err == nil {
		t.Error("missing hooks must fail startup")
	}
}

func TestGuardFollowsTheContract(t *testing.T) {
	permissions.Register()
	owner := &auth.TokenIdentity{Id: "owner", Roles: []string{permissions.RoleOwner}}
	r := chi.NewRouter()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	r.With(Guard("test")).Get("/api/v1/info", ok)
	r.With(Guard("test")).Get("/api/v1/me", ok)
	r.With(Guard("test")).Get("/api/v1/not-in-the-contract", ok)

	tests := []struct {
		name   string
		path   string
		as     *auth.TokenIdentity
		status int
	}{
		{"public, anonymous", "/api/v1/info", nil, 204},
		{"signed-in, anonymous", "/api/v1/me", nil, 401},
		{"signed-in, owner", "/api/v1/me", owner, 204},
		{"not in the contract, anonymous", "/api/v1/not-in-the-contract", nil, 401},
		{"not in the contract, owner", "/api/v1/not-in-the-contract", owner, 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.path, nil)
			ctx := httpx.WithErrorWriter(req.Context(), apierrors.Writer)
			if tt.as != nil {
				ctx = auth.NewContext(ctx, auth.AuthState{LoggedIn: true, Identity: tt.as})
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req.WithContext(ctx))
			if rec.Code != tt.status {
				t.Errorf("got %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
