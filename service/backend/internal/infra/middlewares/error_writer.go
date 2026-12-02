package middlewares

import (
	"errors"
	"net/http"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"go.uber.org/zap"
)

// NewErrorWriterMiddleware is the outermost middleware: it puts the service's ErrorWriter in the
// request context, so every error the base or a handler writes through httpx.WriteError uses it.
// It also recovers a panic in a middleware outside NewGlobalErrorMiddleware (telemetry), answering
// 500 through the same writer when nothing was written yet.
func NewErrorWriterMiddleware(ew httpx.ErrorWriter, logger *zap.Logger) func(http.Handler) http.Handler {
	if ew == nil {
		ew = httpx.DefaultErrorWriter
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(httpx.WithErrorWriter(r.Context(), ew))
			tw := &headerTracker{ResponseWriter: w}
			defer func() {
				if err := recover(); err != nil {
					if e, ok := err.(error); ok && errors.Is(e, http.ErrAbortHandler) {
						panic(err)
					}
					logger.Error("A panic occurred outside the panic recovery middleware",
						zap.Any("panic", err),
						zap.String("method", r.Method),
						zap.String("path", r.URL.Path),
						zap.StackSkip("stack", 2),
					)
					if !tw.wrote {
						httpx.WriteError(w, r, httpx.Problem{Status: http.StatusInternalServerError, Reason: httpx.ReasonInternal, Message: "Internal server error"})
					}
				}
			}()
			next.ServeHTTP(tw, r)
		})
	}
}

// headerTracker records whether the response has started.
type headerTracker struct {
	http.ResponseWriter
	wrote bool
}

func (t *headerTracker) WriteHeader(status int) {
	t.wrote = true
	t.ResponseWriter.WriteHeader(status)
}

func (t *headerTracker) Write(b []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(b)
}

func (t *headerTracker) Flush() {
	t.wrote = true
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (t *headerTracker) Unwrap() http.ResponseWriter { return t.ResponseWriter }
