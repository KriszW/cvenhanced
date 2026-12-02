package middlewares

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/infra/http"

// NewTelemetryMiddleware traces every request (continuing an incoming traceparent), records RED
// metrics per route and writes one structured access log line. Must be the outermost middleware.
func NewTelemetryMiddleware(tel *telemetry.Telemetry, logger *zap.Logger) func(http.Handler) http.Handler {
	tracer := tel.Tracer(instrumentationName)
	meter := tel.Meter(instrumentationName)
	requests, _ := meter.Int64Counter(telemetry.MetricName("http_requests"),
		metric.WithDescription("HTTP requests handled, by method, route and status"))
	duration, _ := meter.Float64Histogram(telemetry.MetricName("http_request_duration"),
		metric.WithDescription("HTTP request duration"), metric.WithUnit("s"))
	propagator := otel.GetTextMapPropagator()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			ctx, span := tracer.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(attribute.String("http.request.method", r.Method)))
			defer span.End()

			info := &telemetry.RequestInfo{
				RequestID: requestID(r, span),
				IP:        clientIP(r),
				UserAgent: r.UserAgent(),
			}
			w.Header().Set("X-Request-ID", info.RequestID)
			ctx = telemetry.WithRequestInfo(ctx, info)
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(recorder, r.WithContext(ctx))

			// chi fills the route pattern while routing, after this middleware started.
			route := "unmatched"
			if rctx := chi.RouteContext(r.Context()); rctx != nil && rctx.RoutePattern() != "" {
				route = rctx.RoutePattern()
			}
			elapsed := time.Since(start)
			path := loggedPath(r.URL.Path, route)

			span.SetName(r.Method + " " + route)
			span.SetAttributes(attribute.String("url.path", path), attribute.String("http.route", route), attribute.Int("http.response.status_code", recorder.status))
			if info.UserID != "" {
				span.SetAttributes(attribute.String("enduser.id", info.UserID))
			}
			if recorder.status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(recorder.status))
			}
			if info.Err != nil {
				span.RecordError(info.Err)
			}

			attrs := metric.WithAttributes(
				attribute.String("method", r.Method),
				attribute.String("route", route),
				attribute.String("status", strconv.Itoa(recorder.status)),
			)
			requests.Add(ctx, 1, attrs)
			duration.Record(ctx, elapsed.Seconds(), attrs)

			fields := append(logging.ContextFields(ctx),
				zap.String("method", r.Method),
				zap.String("route", route),
				zap.String("path", path),
				zap.Int("status", recorder.status),
				zap.Duration("duration", elapsed),
			)
			if info.Err != nil {
				fields = append(fields, zap.Error(info.Err))
			}
			switch {
			case recorder.status >= 500:
				logger.Error("request", fields...)
			case recorder.status >= 400:
				logger.Warn("request", fields...)
			default:
				logger.Info("request", fields...)
			}
		})
	}
}

// loggedPath is the path written to logs and spans. Routes with a {token} parameter (e.g. SMS
// share links) carry an access secret in the path, so their pattern is logged instead.
func loggedPath(path, route string) string {
	if strings.Contains(route, "{token}") {
		return route
	}
	return path
}

// requestID keeps the proxy's X-Request-ID, or falls back to the span id.
func requestID(r *http.Request, span trace.Span) string {
	if id := r.Header.Get("X-Request-ID"); id != "" && len(id) <= 128 {
		return id
	}
	return span.SpanContext().SpanID().String()
}

// clientIP is the TCP peer. Behind the nginx proxy that is the proxy itself; the real client IP
// (CF-Connecting-IP, trusted only from the tunnel) will come from the proxy's header once it exists.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
