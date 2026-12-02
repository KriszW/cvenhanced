package auth

import (
	"slices"
	"strings"
	"sync"
)

// Permission is what routes, slices and the frontend check. Never check role names directly.
type Permission string

// PermAuditView lets a user read the audit log. The base defines it because the audit package is
// part of the base; every other permission belongs to the service.
const PermAuditView Permission = "audit.view"

// RoleAdmin is the conventional app role that gets every registered permission.
const RoleAdmin = "admin"

// RolePermissions maps app roles (lower case) to the permissions they grant. The identity
// provider's roles are mapped onto app role names by the service's config.
type RolePermissions map[string][]Permission

var (
	mu              sync.RWMutex
	allPermissions  []Permission
	rolePermissions = RolePermissions{}
)

// Register sets the service's permissions and role mapping. Call it once at startup, before
// serving requests. all lists every permission in a stable order; RoleAdmin gets all of them
// unless roles names it explicitly. PermAuditView is added when missing.
func Register(all []Permission, roles RolePermissions) {
	mu.Lock()
	defer mu.Unlock()
	allPermissions = slices.Clone(all)
	if !slices.Contains(allPermissions, PermAuditView) {
		allPermissions = append(allPermissions, PermAuditView)
	}
	rolePermissions = RolePermissions{}
	for role, perms := range roles {
		rolePermissions[strings.ToLower(role)] = slices.Clone(perms)
	}
	if _, ok := rolePermissions[RoleAdmin]; !ok {
		rolePermissions[RoleAdmin] = slices.Clone(allPermissions)
	}
}

// AllPermissions returns every registered permission, in registration order.
func AllPermissions() []Permission {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Clone(allPermissions)
}

// PermissionsFor resolves the permissions of a set of app roles (case-insensitive; unknown roles
// grant nothing). Resolved per request, so changing the mapping takes effect without new tokens.
func PermissionsFor(roles []string) []Permission {
	mu.RLock()
	defer mu.RUnlock()
	var granted []Permission
	for _, permission := range allPermissions {
		for _, role := range roles {
			if slices.Contains(rolePermissions[strings.ToLower(role)], permission) {
				granted = append(granted, permission)
				break
			}
		}
	}
	return granted
}

// HasPermission reports whether the identity's roles grant p.
func (identity *TokenIdentity) HasPermission(p Permission) bool {
	if identity == nil {
		return false
	}
	return slices.Contains(PermissionsFor(identity.Roles), p)
}

// SetRolePermissionsForTest grants role exactly perms (registering any unknown ones) until the
// returned restore func runs. Only for tests; never call it from app code.
func SetRolePermissionsForTest(role string, perms ...Permission) (restore func()) {
	mu.Lock()
	defer mu.Unlock()
	role = strings.ToLower(role)
	previousAll := slices.Clone(allPermissions)
	previous, had := rolePermissions[role]
	for _, p := range perms {
		if !slices.Contains(allPermissions, p) {
			allPermissions = append(allPermissions, p)
		}
	}
	rolePermissions[role] = perms
	return func() {
		mu.Lock()
		defer mu.Unlock()
		allPermissions = previousAll
		if had {
			rolePermissions[role] = previous
		} else {
			delete(rolePermissions, role)
		}
	}
}
