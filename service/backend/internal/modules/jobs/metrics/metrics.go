// Package metrics holds the jobs module's business metrics.
package metrics

import (
	"context"
	"errors"
	"strconv"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics are the jobs module's counters. Prometheus adds _total to counter names:
// cvenhanced_jobs_listings_captured_total and so on.
type Metrics struct {
	// ListingsCaptured counts listings saved by createListing and createManualListing, by source
	// (a site key or manual) and created ("true": a new listing, "false": a capture merged into a
	// saved one).
	ListingsCaptured metric.Int64Counter
	// Extractions counts AI extractions (extractListing and refineListing) by outcome: ok,
	// dropped (ok, but items the text does not contain were left out), not_configured, failed.
	Extractions metric.Int64Counter
	// ItemsDropped counts list items and extra facts the extraction check left out.
	ItemsDropped metric.Int64Counter
	// StatusChanges counts tracker moves by the status before and after and by who made them
	// (origin: manual, extension_auto, extension_manual).
	StatusChanges metric.Int64Counter
	// RemindersCreated counts reminders the reminder job created (each one an inbox
	// notification), by kind: deadline, follow_up.
	RemindersCreated metric.Int64Counter
}

// New creates the counters on meter.
func New(meter metric.Meter) Metrics {
	captured, _ := meter.Int64Counter(telemetry.MetricName("jobs_listings_captured"),
		metric.WithDescription("Job listings saved, by source and whether a new listing was created"))
	extractions, _ := meter.Int64Counter(telemetry.MetricName("jobs_extractions"),
		metric.WithDescription("AI extractions of job listings, by outcome"))
	dropped, _ := meter.Int64Counter(telemetry.MetricName("jobs_extraction_items_dropped"),
		metric.WithDescription("Items an AI extraction gave that the listing text does not contain"))
	changes, _ := meter.Int64Counter(telemetry.MetricName("jobs_status_changes"),
		metric.WithDescription("Application tracker moves, by status before and after"))
	reminders, _ := meter.Int64Counter(telemetry.MetricName("jobs_reminders_created"),
		metric.WithDescription("Reminders of job listings created in the inbox, by kind"))
	return Metrics{ListingsCaptured: captured, Extractions: extractions, ItemsDropped: dropped, StatusChanges: changes, RemindersCreated: reminders}
}

// ReminderCreated counts one reminder.
func (m Metrics) ReminderCreated(ctx context.Context, kind string) {
	m.RemindersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind)))
}

// Captured counts one saved listing.
func (m Metrics) Captured(ctx context.Context, source string, created bool) {
	m.ListingsCaptured.Add(ctx, 1, metric.WithAttributes(attribute.String("source", source), attribute.String("created", strconv.FormatBool(created))))
}

// Extraction outcomes.
const (
	OutcomeOK            = "ok"
	OutcomeDropped       = "dropped"
	OutcomeNotConfigured = "not_configured"
	OutcomeFailed        = "failed"
)

// Extracted counts one extraction and the items it dropped.
func (m Metrics) Extracted(ctx context.Context, outcome string, dropped int) {
	m.Extractions.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
	if dropped > 0 {
		m.ItemsDropped.Add(ctx, int64(dropped))
	}
}

// SuccessOutcome is ok, or dropped when the check left anything out.
func SuccessOutcome(dropped int) string {
	if dropped > 0 {
		return OutcomeDropped
	}
	return OutcomeOK
}

// FailureOutcome is not_configured for AI_NOT_CONFIGURED, failed for every other error.
func FailureOutcome(err error) string {
	var apiErr *apierrors.Error
	if errors.As(err, &apiErr) && apiErr.Entry.Code == apierrors.AINotConfigured.Code {
		return OutcomeNotConfigured
	}
	return OutcomeFailed
}

// StatusChanged counts one tracker move, with who made it (manual, extension_auto, extension_manual).
func (m Metrics) StatusChanged(ctx context.Context, from, to, origin string) {
	m.StatusChanges.Add(ctx, 1, metric.WithAttributes(attribute.String("from", from), attribute.String("to", to), attribute.String("origin", origin)))
}
