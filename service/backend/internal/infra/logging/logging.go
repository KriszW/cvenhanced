// Package logging builds the process logger and enriches log lines with request context.
package logging

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// New returns a JSON logger tagged with service, environment and version.
func New(info telemetry.Info) (*zap.Logger, error) {
	config := zap.NewProductionConfig()
	config.EncoderConfig.TimeKey = "time"
	config.EncoderConfig.EncodeTime = zapcore.RFC3339NanoTimeEncoder
	config.Sampling = nil

	logger, err := config.Build()
	if err != nil {
		return nil, err
	}
	return logger.With(
		zap.String("service", info.Service),
		zap.String("env", info.Environment),
		zap.String("version", info.Version),
	), nil
}

// FromContext adds trace_id, span_id, user_id and tool from ctx to the logger.
func FromContext(ctx context.Context, logger *zap.Logger) *zap.Logger {
	return logger.With(ContextFields(ctx)...)
}

// ContextFields returns the request-scoped fields present in ctx.
func ContextFields(ctx context.Context) []zap.Field {
	var fields []zap.Field
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		fields = append(fields, zap.String("trace_id", sc.TraceID().String()), zap.String("span_id", sc.SpanID().String()))
	}
	if info := telemetry.RequestInfoFrom(ctx); info != nil {
		if info.UserID != "" {
			fields = append(fields, zap.String("user_id", info.UserID))
		}
		if info.Tool != "" {
			fields = append(fields, zap.String("tool", info.Tool))
		}
	}
	return fields
}
