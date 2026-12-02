// Package metrics holds the tailoring module's business metrics.
package metrics

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics are the tailoring module's instruments. Prometheus adds _total to counter names:
// cvenhanced_tailoring_runs_total and so on.
type Metrics struct {
	// Runs counts finished tailoring runs by outcome: ready, failed, retry (a transient AI error,
	// run again later), released (the service stopped during the run).
	Runs metric.Int64Counter
	// Duration is how long a tailoring run took, by outcome.
	Duration metric.Float64Histogram
	// Reverted counts the AI changes the honesty check reverted (tailored CVs, cover letters and
	// interview preparations).
	Reverted metric.Int64Counter
	// CoverLetters counts finished cover letter runs by outcome (as Runs).
	CoverLetters metric.Int64Counter
	// InterviewPreps counts finished interview preparation runs by outcome (as Runs).
	InterviewPreps metric.Int64Counter
	// DroppedTalkingPoints counts the talking points the preparation's honesty check dropped.
	DroppedTalkingPoints metric.Int64Counter
}

// Outcomes of a run.
const (
	OutcomeReady    = "ready"
	OutcomeFailed   = "failed"
	OutcomeRetry    = "retry"
	OutcomeReleased = "released"
)

// New creates the instruments on meter.
func New(meter metric.Meter) Metrics {
	runs, _ := meter.Int64Counter(telemetry.MetricName("tailoring_runs"),
		metric.WithDescription("Tailoring runs of the background job, by outcome"))
	duration, _ := meter.Float64Histogram(telemetry.MetricName("tailoring_duration"), metric.WithUnit("s"),
		metric.WithDescription("Time a tailoring run took (reading, the AI call and the honesty check), by outcome"))
	reverted, _ := meter.Int64Counter(telemetry.MetricName("tailoring_honesty_reverted_changes"),
		metric.WithDescription("AI changes the honesty check reverted, by kind (cv, cover_letter or interview_prep)"))
	letters, _ := meter.Int64Counter(telemetry.MetricName("tailoring_cover_letters"),
		metric.WithDescription("Cover letter runs of the background job, by outcome"))
	preps, _ := meter.Int64Counter(telemetry.MetricName("tailoring_interview_preps"),
		metric.WithDescription("Interview preparation runs of the background job, by outcome"))
	dropped, _ := meter.Int64Counter(telemetry.MetricName("tailoring_interview_prep_dropped_talking_points"),
		metric.WithDescription("Talking points of AI interview preparations the honesty check dropped"))
	return Metrics{Runs: runs, Duration: duration, Reverted: reverted, CoverLetters: letters, InterviewPreps: preps, DroppedTalkingPoints: dropped}
}

// Run records one finished tailoring run.
func (m Metrics) Run(ctx context.Context, outcome string, took time.Duration) {
	attrs := metric.WithAttributes(attribute.String("outcome", outcome))
	m.Runs.Add(ctx, 1, attrs)
	m.Duration.Record(ctx, took.Seconds(), attrs)
}

// CoverLetter records one finished cover letter run.
func (m Metrics) CoverLetter(ctx context.Context, outcome string) {
	m.CoverLetters.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

// InterviewPrep records one finished interview preparation run and the talking points its honesty
// check dropped.
func (m Metrics) InterviewPrep(ctx context.Context, outcome string, droppedTalkingPoints int) {
	m.InterviewPreps.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
	if droppedTalkingPoints > 0 {
		m.DroppedTalkingPoints.Add(ctx, int64(droppedTalkingPoints))
	}
}

// RevertedChanges records the changes the honesty check reverted ("cv", "cover_letter" or
// "interview_prep").
func (m Metrics) RevertedChanges(ctx context.Context, kind string, n int) {
	if n > 0 {
		m.Reverted.Add(ctx, int64(n), metric.WithAttributes(attribute.String("kind", kind)))
	}
}
