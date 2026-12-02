// Package jobs runs background jobs inside the app process (no separate worker services). Each run
// is traced, counted and timed; a failed run is logged once and retried at the next interval.
package jobs

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"

// Job runs Run every Interval, the first time right after startup (after Delay).
type Job struct {
	Name     string // "<area>.<job>", e.g. "uploads.sweepblobs"
	Interval time.Duration
	Delay    time.Duration
	Run      func(ctx context.Context) error
}

// AsJob annotates a Job constructor for the fx "jobs" group.
func AsJob(constructor any) any {
	return fx.Annotate(constructor, fx.ResultTags(`group:"jobs"`))
}

type runnerParams struct {
	fx.In
	Lifecycle fx.Lifecycle
	Logger    *zap.Logger
	Jobs      []Job `group:"jobs"`
}

// Module starts every registered job with the app and stops them on shutdown.
var Module = fx.Invoke(func(p runnerParams) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	p.Lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error {
			for _, job := range p.Jobs {
				if job.Run == nil || job.Interval <= 0 {
					continue
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					Loop(ctx, job, p.Logger)
				}()
			}
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			done := make(chan struct{})
			go func() { wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-stopCtx.Done():
			}
			return nil
		},
	})
})

// Loop runs job until ctx is cancelled.
func Loop(ctx context.Context, job Job, logger *zap.Logger) {
	timer := time.NewTimer(job.Delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		_ = RunOnce(ctx, job, logger)
		timer.Reset(job.Interval)
	}
}

// RunOnce runs the job one time with telemetry; it returns the job's error.
func RunOnce(ctx context.Context, job Job, logger *zap.Logger) error {
	meter := otel.Meter(instrumentationName)
	runs, _ := meter.Int64Counter(telemetry.MetricName("job_runs"), metric.WithDescription("Background job runs, by job and result"))
	duration, _ := meter.Float64Histogram(telemetry.MetricName("job_duration"), metric.WithUnit("s"))

	ctx, span := otel.Tracer(instrumentationName).Start(ctx, "job "+job.Name,
		trace.WithNewRoot(), trace.WithAttributes(attribute.String("job", job.Name)))
	defer span.End()

	start := time.Now()
	err := job.Run(ctx)
	result := "ok"
	if err != nil && ctx.Err() == nil {
		result = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		logging.FromContext(ctx, logger).Error("job failed", zap.String("job", job.Name), zap.Error(err))
	}
	attrs := metric.WithAttributes(attribute.String("job", job.Name), attribute.String("result", result))
	runs.Add(ctx, 1, attrs)
	duration.Record(ctx, time.Since(start).Seconds(), attrs)
	return err
}
