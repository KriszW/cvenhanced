package telemetry

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/metric"
)

// Durations are recorded in seconds and sizes in bytes; the SDK's default buckets (0, 5, 10, …,
// 10000) suit neither, so every histogram gets buckets for its unit.
func TestHistogramBucketsFitTheUnit(t *testing.T) {
	tel, err := New(context.Background(), Info{Service: "test"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	meter := tel.Meter("test")
	duration, _ := meter.Float64Histogram("app_test_duration", metric.WithUnit("s"))
	size, _ := meter.Int64Histogram("app_test_size", metric.WithUnit("By"))
	duration.Record(context.Background(), 0.2)
	size.Record(context.Background(), 300_000)

	rec := httptest.NewRecorder()
	tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`app_test_duration_seconds_bucket{le="0.1"} 0`,
		`app_test_duration_seconds_bucket{le="0.25"} 1`,
		`app_test_size_bytes_bucket{le="262144"} 0`,
		`app_test_size_bytes_bucket{le="1.048576e+06"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}
