package middlewares

import (
	"net/http"
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"go.uber.org/fx"
)

// DefaultBodyLimit caps request bodies unless a module registers a larger limit for its paths.
const DefaultBodyLimit int64 = 1 << 20

// BodyLimit allows bodies up to Bytes for paths starting with Prefix (e.g. file uploads).
type BodyLimit struct {
	Prefix string
	Bytes  int64
}

// AsBodyLimit registers a BodyLimit in the fx "body_limits" group.
func AsBodyLimit(limit BodyLimit) fx.Option {
	return fx.Provide(fx.Annotate(func() BodyLimit { return limit }, fx.ResultTags(`group:"body_limits"`)))
}

// NewBodyLimitMiddleware rejects bodies over the limit with 413 before anything reads them: a
// declared Content-Length is checked up front, and reading past the limit fails.
func NewBodyLimitMiddleware(limits []BodyLimit) func(http.Handler) http.Handler {
	limitFor := func(path string) int64 {
		best, bestLen := DefaultBodyLimit, -1
		for _, l := range limits {
			if strings.HasPrefix(path, l.Prefix) && len(l.Prefix) > bestLen {
				best, bestLen = l.Bytes, len(l.Prefix)
			}
		}
		return best
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := limitFor(r.URL.Path)
			if r.ContentLength > limit {
				httpx.WriteError(w, r, httpx.Problem{Status: http.StatusRequestEntityTooLarge, Reason: httpx.ReasonPayloadTooLarge, Message: "Request body too large"})
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}
