package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

const skillsSchema = `{"type":"object","properties":{"skills":{"type":"array","items":{"type":"string"},"maxItems":3}},"required":["skills"],"additionalProperties":false}`

type skills struct {
	Skills []string `json:"skills"`
}

func skillsRequest() ai.Request {
	return ai.Request{Task: "candidate.skills", System: "List the skills.", Input: "Alex Example knows Go and SQL.", Schema: json.RawMessage(skillsSchema)}
}

// observed is a fake whose logs, metrics and spans the test can read.
type observed struct {
	fake   *aitest.Fake
	logs   *observer.ObservedLogs
	reader *sdkmetric.ManualReader
	spans  *tracetest.SpanRecorder
}

func newObserved(o ai.Options) observed {
	telemetry.SetMetricPrefix("cvenhanced")
	core, logs := observer.New(zap.DebugLevel)
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewSpanRecorder()
	o.Logger = zap.New(core)
	o.Meter = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
	o.Tracer = sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("test")
	return observed{fake: aitest.NewFakeWith(o), logs: logs, reader: reader, spans: spans}
}

// sums returns the counter's values by "label=value,…" (labels sorted by the SDK).
func (o observed) sums(t *testing.T, name string) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := o.reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				var labels []string
				for _, kv := range dp.Attributes.ToSlice() {
					labels = append(labels, string(kv.Key)+"="+kv.Value.AsString())
				}
				out[strings.Join(labels, ",")] += dp.Value
			}
		}
	}
	return out
}

func TestGenerateJSONWithTheFake(t *testing.T) {
	fake := aitest.NewFake().On("candidate.skills", `{"skills": ["Go", "SQL"]}`)
	got, res, err := ai.GenerateJSON[skills](context.Background(), fake, skillsRequest())
	if err != nil || strings.Join(got.Skills, ",") != "Go,SQL" {
		t.Fatalf("got %+v %v", got, err)
	}
	if res.Provider != "fake" || res.Model != "fake" || res.InputTokens == 0 || res.OutputTokens == 0 || string(res.JSON) != `{"skills":["Go","SQL"]}` {
		t.Errorf("result %+v", res)
	}
	if !fake.Configured() || fake.ProviderName() != "fake" {
		t.Error("the fake is a configured provider")
	}
	calls := fake.CallsFor("candidate.skills")
	if len(calls) != 1 || calls[0].System != "List the skills." || calls[0].Messages[0].Text != "Alex Example knows Go and SQL." ||
		calls[0].SchemaName != "candidate_skills" || calls[0].MaxOutputTokens != ai.DefaultMaxOutputTokens || !strings.Contains(string(calls[0].Schema), "maxItems: 3") {
		t.Errorf("calls %+v", calls)
	}
}

func TestTheFakesScripts(t *testing.T) {
	fake := aitest.NewFake().
		Script("candidate.skills", aitest.RateLimited(0), aitest.JSON(skills{Skills: []string{"Go"}}), aitest.JSON(`{"skills": ["SQL"]}`))
	first, _, err := ai.GenerateJSON[skills](context.Background(), fake, skillsRequest())
	if err != nil || first.Skills[0] != "Go" || len(fake.Calls()) != 2 {
		t.Fatalf("a rate limit is retried: %+v %v, %d calls", first, err, len(fake.Calls()))
	}
	for range 2 {
		next, _, err := ai.GenerateJSON[skills](context.Background(), fake, skillsRequest())
		if err != nil || next.Skills[0] != "SQL" {
			t.Fatalf("the last answer repeats: %+v %v", next, err)
		}
	}

	_, err = fake.Generate(context.Background(), ai.Request{Task: "jobs.unscripted", Input: "x"})
	if code, _ := ai.Code(err); code != apierrors.AIProviderFailed || len(fake.CallsFor("jobs.unscripted")) != 1 {
		t.Errorf("an unscripted task: %v", err)
	}
	fake.Reset()
	if len(fake.Calls()) != 0 {
		t.Error("Reset keeps calls")
	}
}

// Every simulated failure answers its catalogue entry through the API's error writer.
func TestFailuresAnswerThroughTheCatalogue(t *testing.T) {
	tests := []struct {
		answer  aitest.Answer
		want    apierrors.Entry
		status  int
		calls   int
		details string
	}{
		{aitest.RateLimited(3 * time.Second), apierrors.AIRateLimited, 503, 3, `"retry_after_seconds":3`},
		{aitest.ServerError(), apierrors.AIProviderFailed, 502, 3, ""},
		{aitest.Timeout(), apierrors.AITimeout, 504, 3, ""},
		{aitest.KeyRejected(), apierrors.AIKeyRejected, 502, 1, ""},
		{aitest.QuotaExhausted(), apierrors.AIQuotaExhausted, 502, 1, ""},
		{aitest.InputTooLarge(), apierrors.AIInputTooLarge, 413, 1, ""},
		{aitest.Refused(), apierrors.AIRefused, 422, 1, ""},
		{aitest.Truncated(`{"skills": [`), apierrors.AIOutputInvalid, 502, 1, ""},
		{aitest.Text(`{"skills": "Go"}`), apierrors.AIOutputInvalid, 502, 2, ""},
		{aitest.Failure(ai.ProviderError{Kind: ai.KindServer, Status: 500, Retry: ai.NoRetry()}), apierrors.AIProviderFailed, 502, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.want.Name, func(t *testing.T) {
			fake := aitest.NewFake().Script("candidate.skills", tt.answer)
			_, err := fake.Generate(context.Background(), skillsRequest())
			if code, _ := ai.Code(err); code != tt.want || len(fake.Calls()) != tt.calls {
				t.Fatalf("got %v after %d calls", err, len(fake.Calls()))
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/x", nil)
			req = req.WithContext(httpx.WithErrorWriter(req.Context(), apierrors.Writer))
			apierrors.HandleResponseError(rec, req, err)
			var body apierrors.Body
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.status || body.StatusCode != tt.want.Code || body.StatusName != tt.want.Name {
				t.Errorf("answered %d %s", rec.Code, rec.Body.String())
			}
			if tt.details != "" && !strings.Contains(rec.Body.String(), tt.details) {
				t.Errorf("details missing: %s", rec.Body.String())
			}
		})
	}
}

func TestNotConfigured(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	client := ai.NotConfigured(ai.Options{Logger: zap.New(core)})
	if client.Configured() || client.ProviderName() != "" {
		t.Error("configured")
	}
	_, err := client.Generate(context.Background(), skillsRequest())
	var apiErr *apierrors.Error
	if code, _ := ai.Code(err); code != apierrors.AINotConfigured || !errors.As(err, &apiErr) || apiErr.Entry.HTTP != 503 {
		t.Fatalf("got %v", err)
	}
	entries := logs.FilterMessage("ai call").All()
	if len(entries) != 1 || entries[0].ContextMap()["outcome"] != "not_configured" || entries[0].ContextMap()["provider"] != "none" {
		t.Errorf("log %v", entries)
	}
}

// Programming errors are not catalogue errors: they answer INTERNAL and are logged at the edge.
func TestInvalidRequests(t *testing.T) {
	fake := aitest.NewFake().On("candidate.skills", `{"skills": []}`)
	tests := map[string]ai.Request{
		"no task":              {Input: "x"},
		"upper-case task":      {Task: "Candidate.Skills", Input: "x"},
		"task with a slash":    {Task: "../etc/passwd", Input: "x"},
		"no input":             {Task: "candidate.skills"},
		"blank message":        {Task: "candidate.skills", Messages: []ai.Message{{Role: ai.RoleUser, Text: " "}}},
		"unknown role":         {Task: "candidate.skills", Messages: []ai.Message{{Role: "system", Text: "x"}}, Input: "y"},
		"starts as assistant":  {Task: "candidate.skills", Messages: []ai.Message{{Role: ai.RoleAssistant, Text: "x"}}, Input: "y"},
		"ends as assistant":    {Task: "candidate.skills", Messages: []ai.Message{{Role: ai.RoleUser, Text: "x"}, {Role: ai.RoleAssistant, Text: "y"}}},
		"negative max tokens":  {Task: "candidate.skills", Input: "x", MaxOutputTokens: -1},
		"non-portable schema":  {Task: "candidate.skills", Input: "x", Schema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"}}}`)},
		"schema is not a JSON": {Task: "candidate.skills", Input: "x", Schema: json.RawMessage(`{`)},
	}
	for name, req := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := fake.Generate(context.Background(), req)
			var apiErr *apierrors.Error
			if err == nil || errors.As(err, &apiErr) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if n := len(fake.Calls()); n != 0 {
		t.Errorf("%d invalid requests reached the provider", n)
	}

	if _, _, err := ai.GenerateJSON[skills](context.Background(), fake, ai.Request{Task: "candidate.skills", Input: "x"}); err == nil {
		t.Error("GenerateJSON without a schema")
	}
	type wrong struct {
		Skills int `json:"skills"`
	}
	_, _, err := ai.GenerateJSON[wrong](context.Background(), fake, skillsRequest())
	var apiErr *apierrors.Error
	if err == nil || errors.As(err, &apiErr) || strings.Contains(err.Error(), "Alex") {
		t.Errorf("a type that does not fit the schema: %v", err)
	}
}

func TestInputTooLarge(t *testing.T) {
	fake := aitest.NewFakeWith(ai.Options{MaxInputChars: 20}).On("candidate.skills", `{"skills": []}`)
	req := skillsRequest()
	req.System = "" // the input alone is 30 characters
	_, err := fake.Generate(context.Background(), req)
	var aiErr *ai.Error
	if !errors.As(err, &aiErr) || aiErr.Entry != apierrors.AIInputTooLarge || aiErr.Cause != "30 characters, the limit is 20" || len(fake.Calls()) != 0 {
		t.Fatalf("got %v after %d calls", err, len(fake.Calls()))
	}
}

// One log line, the metrics and a span per call; none holds the prompt or the answer.
func TestTelemetryOfACall(t *testing.T) {
	o := newObserved(ai.Options{MaxRetries: 2})
	o.fake.Script("candidate.skills", aitest.Text(`{"skills": "PRIVATE-ANSWER"}`), aitest.Text(`{"skills": ["Go"]}`))
	o.fake.Script("jobs.extract", aitest.KeyRejected())
	if _, err := o.fake.Generate(context.Background(), skillsRequest()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.fake.Generate(context.Background(), ai.Request{Task: "jobs.extract", Input: "PRIVATE-LISTING"}); err == nil {
		t.Fatal("no error")
	}

	requests := o.sums(t, "cvenhanced_ai_requests")
	if requests["outcome=ok,provider=fake,task=candidate.skills"] != 1 || requests["outcome=key_rejected,provider=fake,task=jobs.extract"] != 1 || len(requests) != 2 {
		t.Errorf("requests %v", requests)
	}
	tokens := o.sums(t, "cvenhanced_ai_tokens")
	if tokens["direction=input,provider=fake"] <= 0 || tokens["direction=output,provider=fake"] <= 0 {
		t.Errorf("tokens %v", tokens)
	}

	lines := o.logs.FilterMessage("ai call").All()
	if len(lines) != 2 {
		t.Fatalf("%d log lines", len(lines))
	}
	ok := lines[0].ContextMap()
	if ok["task"] != "candidate.skills" || ok["provider"] != "fake" || ok["model"] != "fake" || ok["outcome"] != "ok" ||
		ok["attempts"] != int64(2) || ok["input_tokens"].(int64) <= 0 || lines[0].Level != zap.InfoLevel {
		t.Errorf("log %v", ok)
	}
	failed := lines[1].ContextMap()
	if failed["outcome"] != "key_rejected" || failed["cause"] != "http 401 authentication_error" || lines[1].Level != zap.WarnLevel {
		t.Errorf("log %v", failed)
	}

	spans := o.spans.Ended()
	if len(spans) != 2 || spans[0].Name() != "ai candidate.skills" {
		t.Fatalf("spans %v", spans)
	}
	attrs := map[string]string{}
	for _, kv := range spans[0].Attributes() {
		attrs[string(kv.Key)] = kv.Value.String()
	}
	if attrs["ai.task"] != "candidate.skills" || attrs["gen_ai.provider.name"] != "fake" || attrs["gen_ai.request.model"] != "fake" ||
		attrs["gen_ai.usage.input_tokens"] == "0" || attrs["ai.attempts"] != "2" || attrs["ai.outcome"] != "ok" {
		t.Errorf("span attributes %v", attrs)
	}

	for _, entry := range o.logs.All() {
		text := entry.Message
		for k, v := range entry.ContextMap() {
			text += " " + k + "=" + strings.TrimSpace(strings.ReplaceAll(toString(v), "\n", " "))
		}
		for _, private := range []string{"PRIVATE", "Alex Example", "List the skills"} {
			if strings.Contains(text, private) {
				t.Errorf("a log line holds %q: %s", private, text)
			}
		}
	}
	for _, s := range spans {
		for _, kv := range s.Attributes() {
			if strings.Contains(kv.Value.String(), "PRIVATE") || strings.Contains(kv.Value.String(), "Alex") {
				t.Errorf("span attribute %s holds input or output", kv.Key)
			}
		}
	}
}

// The Prometheus names the README and dashboards use.
func TestPrometheusNames(t *testing.T) {
	telemetry.SetMetricPrefix("cvenhanced")
	tel, err := telemetry.New(context.Background(), telemetry.Info{Service: "cvenhanced-test", Environment: "test"},
		func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	fake := aitest.NewFakeWith(ai.Options{Meter: tel.Meter(ai.InstrumentationName)}).On("candidate.skills", `{"skills": []}`)
	if _, err := fake.Generate(context.Background(), skillsRequest()); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	tel.MetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, want := range []string{
		`cvenhanced_ai_requests_total{outcome="ok",provider="fake",task="candidate.skills"} 1`,
		`cvenhanced_ai_request_duration_seconds_count{outcome="ok",provider="fake",task="candidate.skills"} 1`,
		`cvenhanced_ai_tokens_total{direction="input",provider="fake"}`,
		`cvenhanced_ai_tokens_total{direction="output",provider="fake"}`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("/metrics has no %s", want)
		}
	}
}

func toString(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
