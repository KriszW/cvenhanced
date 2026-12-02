package oidclogin_test

import (
	"context"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin/oidclogintest"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// The module wires the login, the session checker and the routes from what the base provides.
func TestModuleWiring(t *testing.T) {
	signing := newPrivateKeyPEM(t)
	public, _ := oidclogin.PublicKeyPEM(signing)
	cfg := oidclogin.Config{IssuerURL: "https://id.example.com/realms/r", ClientID: "app", RedirectURL: "https://app.example/api/auth/callback",
		RequiredGroup: "users"}
	if err := cfg.LoadSecrets(func(key string) (string, bool) {
		return map[string]string{oidclogin.DefaultClientSecretKey: "s", oidclogin.DefaultSigningKeyKey: signing}[key], true
	}); err != nil {
		t.Fatal(err)
	}

	var checker auth.SessionChecker
	var routes []hosting.RouteRegistrar
	app := fx.New(fx.NopLogger,
		oidclogin.Module(cfg),
		fx.Provide(
			func() *configuration.JwtConfig {
				return &configuration.JwtConfig{PublicKey: public, Issuer: "app", Audience: "app", SessionCookie: "session"}
			},
			func() oidclogin.SessionStore { return oidclogintest.NewMemoryStore() },
			func() audit.Recorder { return func(context.Context, audit.Entry) error { return nil } },
			func() *zap.Logger { return zap.NewNop() },
			func() func() time.Time { return time.Now },
		),
		fx.Invoke(fx.Annotate(func(c auth.SessionChecker, r []hosting.RouteRegistrar) { checker, routes = c, r },
			fx.ParamTags(``, `group:"routes"`))),
	)
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	if checker == nil || len(routes) != 1 {
		t.Errorf("checker %v, %d route registrars", checker, len(routes))
	}
}
