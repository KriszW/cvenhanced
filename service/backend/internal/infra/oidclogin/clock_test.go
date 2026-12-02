package oidclogin_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/golang-jwt/jwt/v5"
	"go.uber.org/fx"
)

// defaultClock is the func() time.Time that hosting.GetDefaultRegistrations injects into
// oidclogin.Module in a service.
func defaultClock(t *testing.T) func() time.Time {
	t.Helper()
	var now func() time.Time
	app := fx.New(fx.NopLogger, hosting.GetDefaultRegistrations(configuration.Config{}, telemetry.Info{}, nil), fx.Populate(&now))
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	return now
}

// With the base's default clock, tokens and sessions carry the time of sign-in, not the time the
// service started. In v0.1.0 the clock returned the startup time forever: every access token
// expired AccessTokenTTL after startup, while the authentication middleware validates against
// the real time, so from then on a fresh sign-in answered 401.
func TestDefaultClockStampsTokensWhenIssued(t *testing.T) {
	now := defaultClock(t)
	started := time.Now()
	// The token's times have whole seconds: move into the next second, so a token stamped with the
	// startup time is told apart from one stamped at sign-in.
	time.Sleep(time.Until(started.Truncate(time.Second).Add(time.Second)) + 10*time.Millisecond)

	h := newHarnessWithClock(t, nil, now)
	signIn := time.Now().Truncate(time.Second)
	h.signIn(alice)

	var claims jwt.RegisteredClaims
	if _, _, err := jwt.NewParser().ParseUnverified(h.cookie("session"), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.IssuedAt == nil || claims.IssuedAt.Before(signIn) {
		t.Fatalf("access token issued at %v, sign-in at %v: the clock returns the startup time", claims.IssuedAt, signIn)
	}
	if got := claims.ExpiresAt.Sub(claims.IssuedAt.Time); got != 5*time.Minute {
		t.Errorf("token lives %v from its issue, want the default AccessTokenTTL 5m", got)
	}
	for _, s := range h.store.All() {
		if s.CreatedAt.Before(signIn) || s.LastRefreshedAt.Before(signIn) {
			t.Errorf("session created %v, refreshed %v, sign-in at %v", s.CreatedAt, s.LastRefreshedAt, signIn)
		}
	}
	// Validation (auth.JwtService) uses the real clock: the token is valid now.
	if resp := h.do("GET", "/api/dispensers"); resp.StatusCode != http.StatusOK {
		t.Errorf("protected route right after sign-in: status %d", resp.StatusCode)
	}
}
