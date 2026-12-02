// Package metrics holds the candidate module's business metrics.
package metrics

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// Kinds of a main CV change (the label of cvenhanced_candidate_cv_saves_total).
const (
	KindEdit          = "edit"
	KindRestore       = "restore"
	KindPhotoUpload   = "photo_upload"
	KindPhotoRemove   = "photo_remove"
	KindImportReplace = "import_replace"
	KindImportMerge   = "import_merge"
	KindSuggestion    = "suggestion"
)

// Metrics are the candidate module's counters. Prometheus adds _total to counter names:
// cvenhanced_candidate_cv_saves_total{kind}, cvenhanced_candidate_profile_saves_total,
// cvenhanced_candidate_imports_total{format,outcome}, cvenhanced_candidate_import_flags_total{code},
// cvenhanced_candidate_import_files_deleted_total, cvenhanced_candidate_suggestion_runs_total{ai},
// cvenhanced_candidate_suggestions_total{source,kind} and
// cvenhanced_candidate_suggestion_decisions_total{decision}.
type Metrics struct {
	cvSaves      metric.Int64Counter
	profileSaves metric.Int64Counter
	imports      metric.Int64Counter
	importFlags  metric.Int64Counter
	filesDeleted metric.Int64Counter
	runs         metric.Int64Counter
	suggestions  metric.Int64Counter
	decisions    metric.Int64Counter
}

// New creates the counters on meter (nil: no-op).
func New(meter metric.Meter) Metrics {
	if meter == nil {
		meter = noop.NewMeterProvider().Meter("")
	}
	counter := func(name, description string) metric.Int64Counter {
		c, _ := meter.Int64Counter(telemetry.MetricName(name), metric.WithDescription(description))
		return c
	}
	return Metrics{
		cvSaves:      counter("candidate_cv_saves", "Changes of the main CV, by kind (edit, restore, photo_upload, photo_remove, import_replace, import_merge, suggestion)"),
		profileSaves: counter("candidate_profile_saves", "Saves of the application profile"),
		imports:      counter("candidate_imports", "CV imports by format and outcome (pending, ready, failed, unsupported, too_large, unreadable, no_text, not_configured)"),
		importFlags:  counter("candidate_import_flags", "Flags of CV import drafts, by code"),
		filesDeleted: counter("candidate_import_files_deleted", "Uploaded CV files deleted after their retention"),
		runs:         counter("candidate_suggestion_runs", "Analyses of the main CV, by the AI part's outcome (ready, failed, not_configured)"),
		suggestions:  counter("candidate_suggestions", "Improvement suggestions made, by source (ai, check) and kind"),
		decisions:    counter("candidate_suggestion_decisions", "Improvement suggestions accepted or dismissed"),
	}
}

// CVSaved counts a committed change of the main CV.
func (m Metrics) CVSaved(ctx context.Context, kind string) {
	m.cvSaves.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind)))
}

// ProfileSaved counts a committed save of the application profile.
func (m Metrics) ProfileSaved(ctx context.Context) { m.profileSaves.Add(ctx, 1) }

// Import counts an import's step: an upload refused or accepted, a draft ready or failed.
func (m Metrics) Import(ctx context.Context, format, outcome string) {
	m.imports.Add(ctx, 1, metric.WithAttributes(attribute.String("format", format), attribute.String("outcome", outcome)))
}

// ImportFlag counts one flag of a draft.
func (m Metrics) ImportFlag(ctx context.Context, code string) {
	m.importFlags.Add(ctx, 1, metric.WithAttributes(attribute.String("code", code)))
}

// ImportFileDeleted counts an uploaded file deleted after its retention.
func (m Metrics) ImportFileDeleted(ctx context.Context) { m.filesDeleted.Add(ctx, 1) }

// SuggestionRun counts a finished analysis by its AI part's outcome.
func (m Metrics) SuggestionRun(ctx context.Context, ai string) {
	m.runs.Add(ctx, 1, metric.WithAttributes(attribute.String("ai", ai)))
}

// Suggestion counts a suggestion made.
func (m Metrics) Suggestion(ctx context.Context, source, kind string) {
	m.suggestions.Add(ctx, 1, metric.WithAttributes(attribute.String("source", source), attribute.String("kind", kind)))
}

// SuggestionDecided counts a suggestion accepted or dismissed.
func (m Metrics) SuggestionDecided(ctx context.Context, decision string) {
	m.decisions.Add(ctx, 1, metric.WithAttributes(attribute.String("decision", decision)))
}
