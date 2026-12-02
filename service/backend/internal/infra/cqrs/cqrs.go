// Package cqrs wraps command and query handlers with tracing and metrics, so every slice gets
// telemetry without writing it. Commands change state; queries only read.
package cqrs

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"

// Handler is a command or query handler.
type Handler[In, Out any] func(ctx context.Context, in In) (Out, error)

// Command wraps a state-changing handler. name is "<tool>.<slice>", e.g. "orders.place".
func Command[In, Out any](name string, h Handler[In, Out]) Handler[In, Out] {
	return wrap("command", "commands", "command_duration", name, h)
}

// Query wraps a read-only handler.
func Query[In, Out any](name string, h Handler[In, Out]) Handler[In, Out] {
	return wrap("query", "queries", "query_duration", name, h)
}

func wrap[In, Out any](kind, countName, durationName, name string, h Handler[In, Out]) Handler[In, Out] {
	// Instruments come from the global providers installed by platform/telemetry (the global
	// delegates until then). They are created here, once, never per call: queries also run inside
	// observable-gauge callbacks, and creating an instrument during a collection deadlocks the SDK.
	meter := otel.Meter(instrumentationName)
	total, _ := meter.Int64Counter(telemetry.MetricName(countName), metric.WithDescription("Handled "+kind+" handlers, by name and result"))
	duration, _ := meter.Float64Histogram(telemetry.MetricName(durationName), metric.WithUnit("s"))

	return func(ctx context.Context, in In) (Out, error) {
		ctx, span := otel.Tracer(instrumentationName).Start(ctx, kind+" "+name)
		defer span.End()

		start := time.Now()
		out, err := h(ctx, in)

		result := "ok"
		if err != nil {
			result = "error"
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		attrs := metric.WithAttributes(attribute.String("name", name), attribute.String("result", result))
		total.Add(ctx, 1, attrs)
		duration.Record(ctx, time.Since(start).Seconds(), attrs)
		return out, err
	}
}
