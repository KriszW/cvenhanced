package middlewares

import (
	"errors"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"go.uber.org/zap"
)

// NewGlobalErrorMiddleware turns a panic in a handler into a logged error and a 500 response,
// so one failing request never takes the server down.
func NewGlobalErrorMiddleware(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					if e, ok := err.(error); ok && errors.Is(e, http.ErrAbortHandler) {
						panic(err)
					}
					logging.FromContext(r.Context(), logger).Error("A panic occurred while handling the request",
						zap.Any("panic", err),
						zap.String("method", r.Method),
						zap.String("path", r.URL.Path),
						zap.StackSkip("stack", 2),
					)
					httpx.WriteError(w, r, httpx.Problem{Status: http.StatusInternalServerError, Reason: httpx.ReasonInternal, Message: "Internal server error"})
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}
