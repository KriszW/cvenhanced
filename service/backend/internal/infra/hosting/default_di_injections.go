package hosting

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/health"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/middlewares"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/utils"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// GetDefaultRegistrations provides the base's shared services: database (pool + migrations), audit,
// telemetry, logging, JWT auth, the global middleware chain and the default router.
//
// validator checks /api requests against the service's OpenAPI spec (e.g. built with
// oapi-codegen's nethttp-middleware); nil skips contract validation. The service calls
// fx.Invoke(hosting.StartHTTPServer).
//
// Login is optional: without jwt.publicKey every request is anonymous and routes behind
// RequireLogin or RequirePermission answer 401. With a key the service must provide an
// auth.SessionChecker (oidclogin.Module does), else startup fails.
func GetDefaultRegistrations(config configuration.Config, info telemetry.Info, validator middlewares.APIValidator) fx.Option {
	if validator == nil {
		validator = func(next http.Handler) http.Handler { return next }
	}
	return fx.Options(database.Module, fx.Invoke(checkLoginWiring), fx.Provide(
		audit.NewWriter,
		audit.NewRecorder,

		func() *configuration.Config { return &config },
		func() *configuration.Manifest { return &config.Manifest },
		func() *configuration.JwtConfig { return &config.Manifest.Jwt },
		func() telemetry.Info { return info },

		newTelemetry,
		func() middlewares.APIValidator { return validator },
		logging.New,

		NewDefaultRouter,
		health.NewHandlers,

		auth.NewTokenProvider,
		auth.NewJwtService,

		middlewares.NewGlobalMiddlewares,
		func() httpx.ErrorWriter { return httpx.DefaultErrorWriter },

		utils.AddNewUuidGenerator,
		utils.AddRandomGenerator,
		utils.AddUtcNowTimeProvider,
		utils.AddUtcNoPointerwTimeProvider,
	))
}

// WithErrorWriter makes ew write every error response of the base (router 404 and 405, panics,
// body limit, authentication and permission failures, oidclogin) and of handlers that use
// httpx.WriteError. Add it to fx.New next to GetDefaultRegistrations. A writer that needs other
// dependencies is registered the same way with fx.Decorate(func(httpx.ErrorWriter, deps...) httpx.ErrorWriter).
func WithErrorWriter(ew httpx.ErrorWriter) fx.Option {
	return fx.Decorate(func(httpx.ErrorWriter) httpx.ErrorWriter { return ew })
}

// loginRequirement is supplied by WithLoginRequired.
type loginRequirement struct{ required bool }

// WithLoginRequired declares that the service must have login: startup fails when jwt.publicKey is
// empty, instead of running with every request anonymous. Services without it may run without
// login (the default).
func WithLoginRequired() fx.Option {
	return fx.Supply(loginRequirement{required: true})
}

type loginWiring struct {
	fx.In
	Jwt         *configuration.JwtConfig
	Tokens      auth.JwtService
	Sessions    auth.SessionChecker `optional:"true"`
	Requirement loginRequirement    `optional:"true"`
	Logger      *zap.Logger
}

// checkLoginWiring fails startup when login is configured without a session checker (tokens could
// not be checked against their session), and says so when login is off.
func checkLoginWiring(p loginWiring) error {
	if !auth.LoginConfigured(p.Tokens) {
		if p.Requirement.required {
			return errors.New("login is required (hosting.WithLoginRequired) but jwt.publicKey is empty")
		}
		p.Logger.Info("login not configured: all requests are anonymous")
		return nil
	}
	if p.Sessions == nil {
		return errors.New("jwt.publicKey is set but no auth.SessionChecker is provided (oidclogin.Module provides one)")
	}
	return nil
}

func newTelemetry(lc fx.Lifecycle, info telemetry.Info, logger *zap.Logger) (*telemetry.Telemetry, error) {
	tel, err := telemetry.New(context.Background(), info, os.LookupEnv)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{OnStop: func(ctx context.Context) error {
		if err := tel.Shutdown(ctx); err != nil {
			logger.Warn("telemetry shutdown", zap.Error(err))
		}
		return nil
	}})
	return tel, nil
}
