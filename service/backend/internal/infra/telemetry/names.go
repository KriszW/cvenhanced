package telemetry

import (
	"regexp"
	"sync"
)

var (
	prefixMu     sync.RWMutex
	metricPrefix = "app"
	validPrefix  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// SetMetricPrefix sets the prefix of every metric the base creates (default "app", so
// "app_http_requests"). Call it once in main, before the fx app starts; business metrics should use
// MetricName too, so the service has one prefix. Panics on a prefix Prometheus would reject.
func SetMetricPrefix(prefix string) {
	if !validPrefix.MatchString(prefix) {
		panic("telemetry: invalid metric prefix " + prefix)
	}
	prefixMu.Lock()
	defer prefixMu.Unlock()
	metricPrefix = prefix
}

// MetricName returns "<prefix>_<name>", e.g. MetricName("http_requests") = "app_http_requests".
func MetricName(name string) string {
	prefixMu.RLock()
	defer prefixMu.RUnlock()
	return metricPrefix + "_" + name
}
