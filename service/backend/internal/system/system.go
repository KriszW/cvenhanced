// Package system serves the service's own endpoints (tag `system`): GET /api/v1/info. It is not a
// domain module; it may import the platform packages only.
package system

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/system/api"
	"github.com/go-chi/chi/v5"
	"go.uber.org/fx"
)

// Name is the log "tool" of the system endpoints.
const Name = "system"

// Build identifies the binary (set with -ldflags at build time).
type Build struct {
	Version string
	Commit  string
}

// Info is what GET /api/v1/info answers. Fields are only ever added.
type Info struct {
	Build        Build
	Env          string
	LoginEnabled bool
	OwnerMode    bool
	// AIConfigured and AIProvider say whether, and to which provider, AI features send their text
	// (AIProvider "" while none is configured).
	AIConfigured bool
	AIProvider   string
}

type handler struct{ info Info }

var _ api.StrictServerInterface = handler{}

// GetInfo implements the getInfo operation (public).
func (h handler) GetInfo(context.Context, api.GetInfoRequestObject) (api.GetInfoResponseObject, error) {
	var provider *string
	if h.info.AIProvider != "" {
		p := h.info.AIProvider
		provider = &p
	}
	return api.GetInfo200JSONResponse{
		Name:         config.ServiceName,
		Version:      h.info.Build.Version,
		Commit:       h.info.Build.Commit,
		Env:          h.info.Env,
		LoginEnabled: h.info.LoginEnabled,
		OwnerMode:    h.info.OwnerMode,
		AiConfigured: h.info.AIConfigured,
		AiProvider:   provider,
	}, nil
}

// Routes mounts the system endpoints.
func Routes(info Info) hosting.RouteRegistrar {
	strict := api.NewStrictHandlerWithOptions(handler{info: info}, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	return func(r chi.Router) {
		api.HandlerWithOptions(strict, api.ChiServerOptions{
			BaseRouter:       r,
			Middlewares:      []api.MiddlewareFunc{access.Guard(Name)},
			ErrorHandlerFunc: apierrors.HandleRequestError,
		})
	}
}

// Module serves the system endpoints; it needs Build, config.Config and the AI gateway supplied.
var Module = fx.Module(Name,
	fx.Provide(hosting.AsRoutes(func(build Build, cfg config.Config, tokens auth.JwtService, gateway ai.Client) hosting.RouteRegistrar {
		return Routes(Info{
			Build:        build,
			Env:          cfg.Env,
			LoginEnabled: auth.LoginConfigured(tokens),
			OwnerMode:    cfg.Identity.LocalOwner,
			AIConfigured: gateway.Configured(),
			AIProvider:   gateway.ProviderName(),
		})
	})),
)
