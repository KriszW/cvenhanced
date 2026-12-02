package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// Neither the key nor the prompt nor the answer appears in an error, an API answer, a log line or
// a span, whatever the provider answers, also when its answer quotes them.
func TestNothingPrivateLeaks(t *testing.T) {
	const (
		system = "PRIVATE-SYSTEM instructions"
		input  = "PRIVATE-CV-TEXT of Alex Example"
		output = "PRIVATE-ANSWER-TEXT"
	)
	echo := `Incorrect API key provided: ` + testKey + ` for "` + input + `"`
	quoted, _ := json.Marshal(echo)
	scenarios := map[string][]reply{
		"401 quoting the key":   {{status: 401, body: `{"error":{"message":` + string(quoted) + `,"type":"authentication_error","code":"invalid_api_key"}}`}},
		"429 quoting the input": {{status: 429, header: map[string]string{"Retry-After": "1"}, body: `{"error":{"message":` + string(quoted) + `,"type":"rate_limit_error","status":"RESOURCE_EXHAUSTED"}}`}},
		"500 quoting both":      {{status: 500, body: `{"error":{"message":` + string(quoted) + `,"type":` + string(quoted) + `,"code":` + string(quoted) + `}}`}},
		"400 quoting both":      {{status: 400, body: `{"type":"error","error":{"type":` + string(quoted) + `,"message":` + string(quoted) + `,"details":{"error_code":` + string(quoted) + `}}}`}},
		"not JSON":              {{status: 200, body: "<html>" + echo + "</html>"}},
		"invalid answers":       nil, // filled per provider
		"redirect":              {{status: 307, header: map[string]string{"Location": "http://127.0.0.1:9/" + testKey}}},
		"hangs":                 {{hang: true}},
	}
	for _, provider := range providers {
		for name, replies := range scenarios {
			t.Run(provider+" "+name, func(t *testing.T) {
				if replies == nil {
					replies = []reply{{status: 200, body: answerFor(provider, `{"title": "`+output+`", "skills": 7}`)}}
				}
				srv := newStub(t, replies...)
				core, logs := observer.New(zap.DebugLevel)
				spans := tracetest.NewSpanRecorder()
				tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)).Tracer("test")
				cfg := aiConfig(srv.URL)
				cfg.Provider, cfg.MaxRetries, cfg.Timeout = provider, 1, 100*time.Millisecond
				client, err := New(Settings{Config: cfg, Keys: Keys{OpenAI: testKey, Anthropic: testKey, Gemini: testKey},
					Logger: zap.New(core), Tracer: tracer})
				if err != nil {
					t.Fatal(err)
				}
				o := Options{MaxRetries: 1, Timeout: 100 * time.Millisecond, Logger: zap.New(core), Tracer: tracer,
					Sleep: (&sleeps{}).sleep}
				client = NewGateway(client.(*gateway).provider, o)

				req := jobRequest()
				req.System, req.Input = system, input
				_, err = client.Generate(context.Background(), req)
				if err == nil {
					t.Fatal("no error")
				}
				if _, ok := Code(err); !ok {
					t.Fatalf("not a catalogue error: %v", err)
				}

				var seen strings.Builder
				fmt.Fprintf(&seen, "%v | %+v | %#v | %s\n", err, err, err, err.Error())
				rec := httptest.NewRecorder()
				r := httptest.NewRequest(http.MethodPost, "/api/v1/x", nil)
				apierrors.HandleResponseError(rec, r.WithContext(httpx.WithErrorWriter(r.Context(), apierrors.Writer)), err)
				seen.WriteString(rec.Body.String())
				for _, e := range logs.All() {
					fmt.Fprintf(&seen, "\n%s %v", e.Message, e.ContextMap())
				}
				for _, s := range spans.Ended() {
					fmt.Fprintf(&seen, "\n%s %s %v", s.Name(), s.Status().Description, s.Attributes())
					for _, ev := range s.Events() {
						fmt.Fprintf(&seen, " %s %v", ev.Name, ev.Attributes)
					}
				}
				for _, private := range []string{testKey, "THROWAWAY", "PRIVATE", "Alex Example"} {
					if strings.Contains(seen.String(), private) {
						t.Errorf("%q leaked:\n%s", private, seen.String())
					}
				}
			})
		}
	}
}
