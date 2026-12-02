// Package app is the composition root: the only package that imports the modules. It puts the
// shared base, the platform layer, the system endpoints and every module into one fx application.
package app

import (
	"net/http"
	"slices"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	basejobs "github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/oidclogin"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/tailoring"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apispec"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/system"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Settings are what main hands the app.
type Settings struct {
	Config config.Config
	Build  system.Build
	// DatabaseURL overrides Config.DatabaseURL() (tests use a throwaway database).
	DatabaseURL string
	// SecretSource names where the secrets came from, for the startup log (no values).
	SecretSource configuration.Source
}

// Options is the whole application except the HTTP listener (main adds
// fx.Invoke(hosting.StartHTTPServer); tests take the http.Handler instead).
func Options(s Settings) (fx.Option, error) {
	validator, err := apispec.NewValidator()
	if err != nil {
		return nil, err
	}
	if err := config.ApplyLogin(&s.Config); err != nil {
		return nil, err
	}
	databaseURL := s.DatabaseURL
	if databaseURL == "" {
		databaseURL = s.Config.DatabaseURL()
	}
	info := telemetry.Info{Service: config.ServiceName, Environment: s.Config.Env, Version: s.Build.Version}

	notifyOpts := alerts.NotificationOptions()
	notifyOpts.Types = append(slices.Clone(jobs.NotificationTypes), notifyOpts.Types...)

	return fx.Options(
		fx.WithLogger(func(l *zap.Logger) fxevent.Logger {
			logger := &fxevent.ZapLogger{Logger: l}
			logger.UseLogLevel(zapcore.DebugLevel)
			return logger
		}),

		// The shared base: database and migrations, audit, telemetry, logging, auth, the global
		// middleware chain and the router. Every error leaves through the catalogue's writer.
		hosting.GetDefaultRegistrations(s.Config.Base(databaseURL), info, validator),
		oidcOption(s.Config),
		apierrors.Module(),
		fx.Supply(s.Config, ListingsConfig(s.Config), AlertsConfig(s.Config), s.Build, s.SecretSource),
		fx.Decorate(withIdentityHooks),
		fx.Invoke(logStartup),

		// Platform modules that serve the feature modules (internal/platform/...): the AI gateway
		// (D-02), CV rendering (D-22), Playwright browser sidecar, and the base's blob store.
		ai.Module,
		cvdoc.Module,
		browserfetch.Module(s.Config.BrowserURL),
		blobstore.Module,

		system.Module,
		identity.Module,
		candidate.Module,
		jobs.Module,
		contractAdapters,
		tailoring.Module,
		autofill.Module,
		listings.Module,
		fx.Provide(FeedContract, AlertsOwner),
		alerts.Module,

		// Shared notifications inbox & delivery outbox: jobs reminders (inbox only) and job alerts
		// (inbox + optional Discord webhook), plus shared background job runner for scrapers,
		// retention, matching, daily digests, and Discord deliveries.
		notifications.Module(notifyOpts),
		basejobs.Module,
		inbox.Module,
	), nil
}

// withIdentityHooks puts the identity module's hooks around the base's authentication.
func withIdentityHooks(base []func(http.Handler) http.Handler, hooks access.Hooks) ([]func(http.Handler) http.Handler, error) {
	return access.Chain(base, hooks)
}

func oidcOption(cfg config.Config) fx.Option {
	if !cfg.Login.Enabled {
		return fx.Options()
	}
	oidcCfg := cfg.Login.OIDC(cfg.Secrets.OIDCClientSecret, cfg.Secrets.SessionSigningKey)
	return fx.Options(
		hosting.WithLoginRequired(),
		oidclogin.Module(oidcCfg),
		fx.Invoke(func(logger *zap.Logger) {
			logger.Info("OIDC sign-in wired",
				zap.String("issuer_url", oidcCfg.IssuerURL),
				zap.String("client_id", oidcCfg.ClientID),
				zap.Int("role_mappings", len(oidcCfg.RoleMappings)))
		}),
	)
}

func logStartup(logger *zap.Logger, cfg config.Config, source configuration.Source, build system.Build) {
	logger.Info("cvenhanced starting",
		zap.String("commit", build.Commit),
		zap.String("secrets_provider", source.Provider),
		zap.Strings("secret_keys", cfg.SecretKeys()),
		zap.Bool("login_enabled", cfg.Login.Enabled),
		zap.Int("port", cfg.HTTP.Port),
	)
	if cfg.Identity.LocalOwner {
		logger.Warn("local-owner mode is on: requests from the allowed origins, or without an Origin header, act as the owner; bind the stack to localhost only",
			zap.Strings("allowed_origins", cfg.Identity.AllowedOrigins))
	}
}
