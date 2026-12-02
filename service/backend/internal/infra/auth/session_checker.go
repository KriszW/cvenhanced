package auth

import "context"

// SessionChecker tells whether the session behind a valid access token is still live, and which
// roles it has now. The service implements it; the session row is the source of truth, so a
// revocation or a role change applies to the very next request.
type SessionChecker interface {
	// ActiveRoles returns the session's current roles. active is false when the session has ended
	// or doesn't belong to the user. An error means the check could not run.
	ActiveRoles(ctx context.Context, sessionID, userID string) (roles []string, active bool, err error)
}
