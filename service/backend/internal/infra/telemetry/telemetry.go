// Package telemetry sets up OpenTelemetry tracing and metrics for the process.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// EnvOTLPEndpoint enables trace export when set (standard OpenTelemetry variable).
const EnvOTLPEndpoint = "OTEL_EXPORTER_OTLP_ENDPOINT"

// Info identifies this process in every log line, span and metric.
type Info struct {
	Service     string
	Environment string
	Version     string
}

type Telemetry struct {
	Info           Info
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	registry       *prometheus.Registry
	shutdown       []func(context.Context) error
}

// New builds the tracer and meter providers and installs them globally.
// Spans are always created (so every request has a trace id); they are exported only when
// OTEL_EXPORTER_OTLP_ENDPOINT is set.
func New(ctx context.Context, info Info, lookupEnv func(string) (string, bool)) (*Telemetry, error) {
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		attribute.String("service.name", info.Service),
		attribute.String("service.version", info.Version),
		attribute.String("deployment.environment.name", info.Environment),
	))
	if err != nil {
		return nil, fmt.Errorf("telemetry resource: %w", err)
	}

	t := &Telemetry{Info: info, registry: prometheus.NewRegistry()}

	traceOptions := []sdktrace.TracerProviderOption{sdktrace.WithResource(res), sdktrace.WithSampler(sdktrace.AlwaysSample())}
	if endpoint, ok := lookupEnv(EnvOTLPEndpoint); ok && strings.TrimSpace(endpoint) != "" {
		exporter, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("otlp trace exporter: %w", err)
		}
		traceOptions = append(traceOptions, sdktrace.WithBatcher(exporter))
	}
	tracerProvider := sdktrace.NewTracerProvider(traceOptions...)
	t.TracerProvider = tracerProvider
	t.shutdown = append(t.shutdown, tracerProvider.Shutdown)

	t.registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	promExporter, err := otelprom.New(otelprom.WithRegisterer(t.registry), otelprom.WithoutScopeInfo())
	if err != nil {
		return nil, fmt.Errorf("prometheus exporter: %w", err)
	}
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(promExporter),
		sdkmetric.WithView(histogramBuckets))
	t.MeterProvider = meterProvider
	t.shutdown = append(t.shutdown, meterProvider.Shutdown)

	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	return t, nil
}

var (
	// Request, query, job and outbound-call durations: 5 ms to 30 s.
	secondsBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}
	// Sizes (uploads, archives, browser-side log files): 1 KiB to 256 MiB in steps of 4.
	bytesBuckets = []float64{1 << 10, 1 << 12, 1 << 14, 1 << 16, 1 << 18, 1 << 20, 1 << 22, 1 << 24, 1 << 26, 1 << 28}
)

// histogramBuckets gives every histogram buckets for its unit. The SDK's default (0, 5, 10, …,
// 10000) is meant for milliseconds and would put every duration in seconds into one bucket.
func histogramBuckets(instrument sdkmetric.Instrument) (sdkmetric.Stream, bool) {
	if instrument.Kind != sdkmetric.InstrumentKindHistogram {
		return sdkmetric.Stream{}, false
	}
	var bounds []float64
	switch instrument.Unit {
	case "s":
		bounds = secondsBuckets
	case "By":
		bounds = bytesBuckets
	default:
		return sdkmetric.Stream{}, false
	}
	return sdkmetric.Stream{
		Name:        instrument.Name,
		Description: instrument.Description,
		Unit:        instrument.Unit,
		Aggregation: sdkmetric.AggregationExplicitBucketHistogram{Boundaries: bounds},
	}, true
}

// MetricsHandler serves the Prometheus scrape endpoint.
func (t *Telemetry) MetricsHandler() http.Handler {
	return promhttp.HandlerFor(t.registry, promhttp.HandlerOpts{})
}

// Tracer and Meter return instruments scoped to a component name.
func (t *Telemetry) Tracer(name string) trace.Tracer { return t.TracerProvider.Tracer(name) }
func (t *Telemetry) Meter(name string) metric.Meter  { return t.MeterProvider.Meter(name) }

// Shutdown flushes pending spans and metrics.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error
	for _, fn := range t.shutdown {
		errs = append(errs, fn(ctx))
	}
	return errors.Join(errs...)
}
