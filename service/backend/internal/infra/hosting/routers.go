package hosting

import (
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/health"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/go-chi/chi/v5"
	"go.uber.org/fx"
)

// RouteRegistrar adds one module's routes. Each tool/module provides one via AsRoutes, so slices
// are registered where they live instead of in a central route file.
type RouteRegistrar func(r chi.Router)

// AsRoutes annotates a RouteRegistrar constructor for the fx "routes" group.
func AsRoutes(constructor any) any {
	return fx.Annotate(constructor, fx.ResultTags(`group:"routes"`))
}

type RouterParams struct {
	fx.In
	Middlewares []func(http.Handler) http.Handler
	Registrars  []RouteRegistrar `group:"routes"`
	Health      *health.Handlers
	Telemetry   *telemetry.Telemetry
}

// NewDefaultRouter applies the global middlewares, mounts the operational endpoints
// (/healthz, /readyz, /metrics — not exposed through the public proxy, which only forwards /api)
// and every module's routes.
func NewDefaultRouter(p RouterParams) http.Handler {
	r := chi.NewRouter()

	for _, mw := range p.Middlewares {
		r.Use(mw)
	}

	r.NotFound(httpx.NotFound)
	r.MethodNotAllowed(httpx.MethodNotAllowed)

	r.Get("/healthz", p.Health.Liveness)
	r.Get("/readyz", p.Health.Readiness)
	r.Method(http.MethodGet, "/metrics", p.Telemetry.MetricsHandler())

	for _, register := range p.Registrars {
		register(r)
	}
	return r
}
