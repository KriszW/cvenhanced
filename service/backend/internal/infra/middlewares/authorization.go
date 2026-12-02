package middlewares

import (
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
)

// RequireLogin rejects anonymous requests with 401.
func RequireLogin() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := currentIdentity(r); !ok {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonLoginRequired, Message: "Login is required"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequirePermission rejects anonymous requests with 401 and logged-in users without the
// permission with 403.
func RequirePermission(permission auth.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, ok := currentIdentity(r)
			if !ok {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusUnauthorized, Reason: httpx.ReasonLoginRequired, Message: "Login is required"})
				return
			}
			if !identity.HasPermission(permission) {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusForbidden, Reason: httpx.ReasonPermissionMissing, Message: "Missing permission: " + string(permission), Details: map[string]any{"permission": string(permission)}})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func currentIdentity(r *http.Request) (*auth.TokenIdentity, bool) {
	state, ok := auth.FromContext(r.Context())
	if !ok || !state.LoggedIn || state.Identity == nil {
		return nil, false
	}
	return state.Identity, true
}
