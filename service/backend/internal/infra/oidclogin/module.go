package oidclogin

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"go.uber.org/fx"
)

// Module opts a service in. The service provides a SessionStore and loads cfg's secrets first
// (cfg.LoadSecrets or cfg.SecretSpecs); the module provides the *Login, the auth.SessionChecker
// (so the service must not provide its own) and the routes under cfg.BasePath.
func Module(cfg Config) fx.Option {
	return fx.Options(
		fx.Supply(cfg),
		fx.Provide(
			New,
			func(l *Login) auth.SessionChecker { return l.SessionChecker() },
			hosting.AsRoutes(func(l *Login) hosting.RouteRegistrar { return l.Routes }),
		),
	)
}
