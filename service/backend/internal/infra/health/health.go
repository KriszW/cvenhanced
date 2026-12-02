// Package health serves liveness (/healthz) and readiness (/readyz) probes.
package health

import (
	"context"
	"net/http"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// Check is one readiness condition (e.g. "database reachable").
type Check struct {
	Name string
	Run  func(ctx context.Context) error
}

// AsCheck registers a readiness check provider in the fx "readiness" group.
func AsCheck(constructor any) any {
	return fx.Annotate(constructor, fx.ResultTags(`group:"readiness"`))
}

type Params struct {
	fx.In
	Checks []Check `group:"readiness"`
	Logger *zap.Logger
}

type Handlers struct {
	checks  []Check
	logger  *zap.Logger
	timeout time.Duration
}

func NewHandlers(p Params) *Handlers {
	return &Handlers{checks: p.Checks, logger: p.Logger, timeout: 2 * time.Second}
}

type response struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

// Liveness: the process is up and serving HTTP.
func (h *Handlers) Liveness(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, response{Status: "ok"})
}

// Readiness: every check passes. Failure details are logged, not returned.
func (h *Handlers) Readiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	result := response{Status: "ok", Checks: map[string]string{}}
	status := http.StatusOK
	for _, check := range h.checks {
		if err := check.Run(ctx); err != nil {
			h.logger.Warn("readiness check failed", zap.String("check", check.Name), zap.Error(err))
			result.Checks[check.Name] = "failing"
			result.Status = "unavailable"
			status = http.StatusServiceUnavailable
			continue
		}
		result.Checks[check.Name] = "ok"
	}
	httpx.WriteJSON(w, status, result)
}
