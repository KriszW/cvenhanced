// Package access joins the identity module's middlewares to the base's global chain and guards
// every API route with the requirement its operation states in the contract (x-permission).
package access

import (
	"fmt"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apispec"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/go-chi/chi/v5"
)

// Middleware is one link of the chain.
type Middleware = func(http.Handler) http.Handler

// Hooks are the identity module's two middlewares around the base's authentication.
type Hooks struct {
	// BeforeAuthentication runs before the contract validator and the base's authentication. It
	// may answer at once (a refused token, a foreign Origin) and may remove an Authorization
	// header the base must not see (with login off the base refuses every bearer token).
	BeforeAuthentication Middleware
	// AfterAuthentication runs after the base's authentication, before the routes; it sets the
	// auth state when the request identified itself without the base.
	AfterAuthentication Middleware
}

// baseChain is the shape of middlewares.NewGlobalMiddlewares in internal/infra/middlewares,
// outermost first.
var baseChain = []string{"error writer", "telemetry", "panic recovery", "body limit", "contract validator", "authentication"}

// Chain inserts the hooks into the base's global chain: BeforeAuthentication just ahead of the
// contract validator, AfterAuthentication right after the authentication. It fails when the base's
// chain has another shape (a new base version), so an upgrade cannot quietly skip the hooks.
func Chain(base []Middleware, hooks Hooks) ([]Middleware, error) {
	if len(base) != len(baseChain) {
		return nil, fmt.Errorf("access: the base's middleware chain has %d links, expected %d (%v); review access.Chain", len(base), len(baseChain), baseChain)
	}
	if hooks.BeforeAuthentication == nil || hooks.AfterAuthentication == nil {
		return nil, fmt.Errorf("access: both identity hooks are required")
	}
	const validator = 4 // index of the contract validator in baseChain
	out := make([]Middleware, 0, len(base)+2)
	for i, mw := range base {
		if i == validator {
			out = append(out, hooks.BeforeAuthentication)
		}
		out = append(out, mw)
	}
	return append(out, hooks.AfterAuthentication), nil
}

// Guard is the middleware every module puts on its generated routes. It names the module on the
// request's log line and span, finds the operation by method and route pattern, and applies the
// guard for its x-permission. An operation that is not in the contract, or that claims public
// without being on the allow-list, is guarded as signed-in or stricter: mistakes fail closed.
func Guard(module string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			telemetry.SetTool(r.Context(), module)
			permissions.Guard(Requirement(r))(next).ServeHTTP(w, r)
		})
	}
}

// unknownOperation is a requirement nobody has.
const unknownOperation = "unknown.operation"

// Requirement is what the matched route's operation requires.
func Requirement(r *http.Request) string {
	pattern := ""
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		pattern = rctx.RoutePattern()
	}
	op, ok := apispec.Find(r.Method, pattern)
	if !ok || !permissions.Known(op.Permission) {
		return unknownOperation
	}
	if op.Permission == permissions.Public && !permissions.IsPublicOperation(op.ID) {
		return permissions.SignedIn
	}
	return op.Permission
}
