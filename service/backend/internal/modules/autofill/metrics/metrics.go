// Package metrics holds the autofill module's business metrics.
package metrics

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/autofill/domain"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics are the autofill module's instruments. Prometheus adds _total to counter names:
// cvenhanced_autofill_plans_total and so on.
type Metrics struct {
	// Plans counts fill plans by whether the AI drafted (ai: used, not_needed, not_configured,
	// failed).
	Plans metric.Int64Counter
	// Fills counts the fields of plans by where their value came from (source; none = skipped).
	Fills metric.Int64Counter
	// SensitiveSkipped counts sensitive questions left alone (D-17).
	SensitiveSkipped metric.Int64Counter
	// AnswersLearned counts the answers "Save answers" sent, by outcome: created, updated,
	// unchanged, dropped_sensitive, dropped_profile, dropped_empty.
	AnswersLearned metric.Int64Counter
}

// New creates the instruments on meter.
func New(meter metric.Meter) Metrics {
	plans, _ := meter.Int64Counter(telemetry.MetricName("autofill_plans"),
		metric.WithDescription("Fill plans made for application forms, by AI status"))
	fills, _ := meter.Int64Counter(telemetry.MetricName("autofill_fills"),
		metric.WithDescription("Form fields planned, by the source of their value (none: skipped)"))
	sensitive, _ := meter.Int64Counter(telemetry.MetricName("autofill_sensitive_skipped"),
		metric.WithDescription("Sensitive questions left for the owner (never filled)"))
	learned, _ := meter.Int64Counter(telemetry.MetricName("autofill_answers_learned"),
		metric.WithDescription("Answers sent by the extension's Save answers, by outcome"))
	return Metrics{Plans: plans, Fills: fills, SensitiveSkipped: sensitive, AnswersLearned: learned}
}

// Plan records one stored plan.
func (m Metrics) Plan(ctx context.Context, p domain.Plan) {
	m.Plans.Add(ctx, 1, metric.WithAttributes(attribute.String("ai", string(p.AIStatus))))
	counts := map[domain.Source]int64{}
	sensitive := int64(0)
	for _, f := range p.Fills {
		src := f.Source
		if f.Action == domain.ActionSkip {
			src = domain.SourceNone
		}
		counts[src]++
		if f.Sensitive {
			sensitive++
		}
	}
	for src, n := range counts {
		m.Fills.Add(ctx, n, metric.WithAttributes(attribute.String("source", string(src))))
	}
	if sensitive > 0 {
		m.SensitiveSkipped.Add(ctx, sensitive)
	}
}

// Learned records the outcomes of one "Save answers".
func (m Metrics) Learned(ctx context.Context, outcomes map[string]int) {
	for outcome, n := range outcomes {
		if n > 0 {
			m.AnswersLearned.Add(ctx, int64(n), metric.WithAttributes(attribute.String("outcome", outcome)))
		}
	}
}
