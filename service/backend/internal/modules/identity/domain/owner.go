// Package domain holds the identity module's plain types and rules: the owner, personal access
// tokens (format, hashing, display prefix) and how a request was identified. No SQL, no HTTP.
package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Locale is the owner's interface language.
type Locale string

// The languages the interface ships in (D-12).
const (
	LocaleEN Locale = "en"
	LocaleHU Locale = "hu"
	LocaleDE Locale = "de"
)

// DefaultLocale is the language of a new owner.
const DefaultLocale = LocaleEN

// Valid reports whether l is a shipped language.
func (l Locale) Valid() bool { return l == LocaleEN || l == LocaleHU || l == LocaleDE }

// MaxDisplayNameLength is the longest display name, in characters.
const MaxDisplayNameLength = 100

// Owner is the single user (D-19). Every record of the other modules will carry its id.
type Owner struct {
	ID          uuid.UUID
	DisplayName string
	Locale      Locale
	// LocaleSaved is whether the owner ever chose Locale (a new owner has the default).
	LocaleSaved bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// OwnerSnapshot is what the audit log records of the owner.
type OwnerSnapshot struct {
	DisplayName string `json:"display_name"`
	Locale      Locale `json:"locale"`
	LocaleSaved bool   `json:"locale_saved"`
}

// Snapshot returns the audited fields.
func (o Owner) Snapshot() OwnerSnapshot {
	return OwnerSnapshot{DisplayName: o.DisplayName, Locale: o.Locale, LocaleSaved: o.LocaleSaved}
}

// AuthMethod is how a request was identified.
type AuthMethod string

// The ways a request acts as the owner.
const (
	AuthOwnerMode AuthMethod = "owner_mode"
	AuthToken     AuthMethod = "token"
	AuthSession   AuthMethod = "session"
)

type authMethodKey struct{}

// WithAuthMethod records how the request was identified.
func WithAuthMethod(ctx context.Context, m AuthMethod) context.Context {
	return context.WithValue(ctx, authMethodKey{}, m)
}

// AuthMethodFrom returns how the request was identified by the identity module, if it was.
func AuthMethodFrom(ctx context.Context) (AuthMethod, bool) {
	m, ok := ctx.Value(authMethodKey{}).(AuthMethod)
	return m, ok
}

// Now is the clock rounded to what PostgreSQL stores (microseconds), so a value written and read
// back is equal to the one answered.
func Now(clock func() time.Time) time.Time {
	return clock().UTC().Truncate(time.Microsecond)
}
