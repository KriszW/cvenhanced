package cqrs

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
)

func TestHandlersAreCountedByNameAndResult(t *testing.T) {
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "test"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}

	ok := Command("orders.place", func(_ context.Context, n int) (int, error) { return n * 2, nil })
	failing := Query("orders.history", func(context.Context, int) (int, error) { return 0, errors.New("boom") })

	if got, err := ok(context.Background(), 21); got != 42 || err != nil {
		t.Fatalf("ok() = %d, %v", got, err)
	}
	if _, err := failing(context.Background(), 1); err == nil {
		t.Fatal("expected the wrapped error")
	}

	rec := httptest.NewRecorder()
	tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	for _, want := range []string{
		`app_commands_total{name="orders.place",result="ok"} 1`,
		`app_queries_total{name="orders.history",result="error"} 1`,
		`app_command_duration_seconds_count{name="orders.place",result="ok"} 1`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}

// Observable gauges (e.g. a gauge reading the sessions table) call queries during a metrics collection.
// Creating an instrument there deadlocks the OpenTelemetry SDK, so /metrics must still answer.
func TestQueryCanRunInsideAGaugeCallback(t *testing.T) {
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "test"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	count := Query("account.activesessions", func(context.Context, struct{}) (int64, error) { return 3, nil })
	_, err = otel.Meter("test").Int64ObservableGauge("app_test_gauge",
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			n, err := count(ctx, struct{}{})
			o.Observe(n)
			return err
		}))
	if err != nil {
		t.Fatal(err)
	}

	for scrape := 1; scrape <= 2; scrape++ {
		done := make(chan string, 1)
		go func() {
			rec := httptest.NewRecorder()
			tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
			done <- rec.Body.String()
		}()
		select {
		case body := <-done:
			if !strings.Contains(body, "app_test_gauge 3") {
				t.Errorf("scrape %d: gauge missing", scrape)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("scrape %d: /metrics did not answer (deadlock)", scrape)
		}
	}
}
