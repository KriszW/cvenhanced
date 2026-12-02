// Package permissions names what an API operation requires (its x-permission in the contract) and
// turns that into the base's route guards. Every operation acts on the owner's own data, so most
// need only a signed-in identity; permission names are added here when an operation needs one, so
// the identity module and the feature modules can both import them.
package permissions

import (
	"net/http"
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
)

// Requirements an operation can state in x-permission besides a permission name.
const (
	// Public needs no identity. Only operations on PublicOperations may use it.
	Public = "public"
	// SignedIn needs an identity of the owner: local-owner mode or a personal access token.
	SignedIn = "signed-in"
)

// RoleOwner is the app role of the single owner; it is granted every permission.
const RoleOwner = "owner"

// All lists every permission name, in a stable order. None is needed yet.
var All = []auth.Permission{}

// PublicOperations is the allow-list of operations (by operationId) that may be public.
var PublicOperations = []string{
	"getInfo",
}

// Register hands the permissions and the role mapping to the base. Call it once in main.
func Register() {
	auth.Register(All, auth.RolePermissions{RoleOwner: append(slices.Clone(All), auth.PermAuditView)})
}

// Known reports whether requirement is public, signed-in or a registered permission.
func Known(requirement string) bool {
	return requirement == Public || requirement == SignedIn || slices.Contains(All, auth.Permission(requirement))
}

// IsPublicOperation reports whether the operation is on the allow-list.
func IsPublicOperation(operationID string) bool {
	return slices.Contains(PublicOperations, operationID)
}

// Guard is the route guard for a requirement: nothing for public, a signed-in identity for
// signed-in, else the permission (401 when anonymous, 403 when signed in without it). An unknown
// requirement is treated as a permission nobody has, so a mistake fails closed.
func Guard(requirement string) func(http.Handler) http.Handler {
	switch requirement {
	case Public:
		return func(next http.Handler) http.Handler { return next }
	case SignedIn:
		return middlewares.RequireLogin()
	default:
		return middlewares.RequirePermission(auth.Permission(requirement))
	}
}
