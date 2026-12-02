// Package metrics holds the identity module's business metrics.
package metrics

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel/metric"
)

// Metrics are the identity module's counters. Prometheus adds _total to counter names:
// cvenhanced_identity_tokens_created_total and so on.
type Metrics struct {
	// TokensCreated counts personal access tokens created.
	TokensCreated metric.Int64Counter
	// TokensRevoked counts personal access tokens revoked.
	TokensRevoked metric.Int64Counter
	// RequestsRefused counts requests the identity hooks refused, by reason
	// (token_malformed, token_unknown, token_revoked, origin_not_allowed).
	RequestsRefused metric.Int64Counter
}

// New creates the counters on meter.
func New(meter metric.Meter) Metrics {
	created, _ := meter.Int64Counter(telemetry.MetricName("identity_tokens_created"),
		metric.WithDescription("Personal access tokens created"))
	revoked, _ := meter.Int64Counter(telemetry.MetricName("identity_tokens_revoked"),
		metric.WithDescription("Personal access tokens revoked"))
	refused, _ := meter.Int64Counter(telemetry.MetricName("identity_requests_refused"),
		metric.WithDescription("Requests refused by the identity checks, by reason"))
	return Metrics{TokensCreated: created, TokensRevoked: revoked, RequestsRefused: refused}
}
