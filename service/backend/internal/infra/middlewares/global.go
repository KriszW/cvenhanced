package middlewares

import (
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// APIValidator checks /api requests against the OpenAPI contract.
type APIValidator func(http.Handler) http.Handler

type GlobalParams struct {
	fx.In
	Logger       *zap.Logger
	Telemetry    *telemetry.Telemetry
	TokenService auth.JwtService
	Sessions     auth.SessionChecker `optional:"true"` // nil without login
	JwtConfig    *configuration.JwtConfig
	APIValidator APIValidator
	BodyLimits   []BodyLimit `group:"body_limits"`
	ErrorWriter  httpx.ErrorWriter
}

// NewGlobalMiddlewares returns the middleware chain applied to every request, outermost first.
// The error writer comes first so that nothing, not even telemetry, can write an error before it
// is in the context; the body limit runs before the contract validator, which reads request bodies.
func NewGlobalMiddlewares(p GlobalParams) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		NewErrorWriterMiddleware(p.ErrorWriter, p.Logger),
		NewTelemetryMiddleware(p.Telemetry, p.Logger),
		NewGlobalErrorMiddleware(p.Logger),
		NewBodyLimitMiddleware(p.BodyLimits),
		p.APIValidator,
		NewAuthenticationMiddleware(p.Logger, p.TokenService, p.Sessions, p.JwtConfig.SessionCookie),
	}
}
