package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Realistic answers, shaped as the providers' API references show them (November 2026).
const (
	jobJSON = `{\"title\":\"Backend developer\",\"skills\":[\"Go\",\"SQL\"],\"remote\":true,\"level\":\"senior\"}`

	openAIAnswer = `{"id":"resp_0123","object":"response","created_at":1795858800,"status":"completed","model":"gpt-test-2026-10-01",
  "output":[{"id":"rs_1","type":"reasoning","summary":[]},
    {"id":"msg_1","type":"message","status":"completed","role":"assistant","phase":"final_answer",
     "content":[{"type":"output_text","annotations":[],"logprobs":[],"text":"` + jobJSON + `"}]}],
  "incomplete_details":null,"error":null,
  "usage":{"input_tokens":812,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"output_tokens":95,"output_tokens_details":{"reasoning_tokens":64},"total_tokens":907}}`

	anthropicAnswer = `{"id":"msg_01","type":"message","role":"assistant","model":"claude-test",
  "content":[{"type":"thinking","thinking":"The listing asks for Go.","signature":"c2ln"},{"type":"text","text":"` + jobJSON + `"}],
  "stop_reason":"end_turn","stop_sequence":null,"stop_details":null,
  "usage":{"input_tokens":700,"cache_creation_input_tokens":0,"cache_read_input_tokens":100,"output_tokens":120}}`

	geminiAnswer = `{"candidates":[{"content":{"parts":[{"text":"Looking at the listing","thought":true},{"text":"` + jobJSON + `"}],"role":"model"},
    "finishReason":"STOP","index":0}],
  "usageMetadata":{"promptTokenCount":650,"candidatesTokenCount":80,"thoughtsTokenCount":200,"totalTokenCount":930},
  "modelVersion":"gemini-test-001","responseId":"r1"}`
)

func answerFor(provider, text string) string {
	quoted, _ := json.Marshal(text)
	q := string(quoted)
	switch provider {
	case "openai":
		return `{"status":"completed","model":"gpt-test","output":[{"type":"message","content":[{"type":"output_text","text":` + q + `}]}],"usage":{"input_tokens":10,"output_tokens":5}}`
	case "anthropic":
		return `{"model":"claude-test","content":[{"type":"text","text":` + q + `}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`
	default:
		return `{"candidates":[{"content":{"parts":[{"text":` + q + `}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5},"modelVersion":"gemini-test"}`
	}
}

var providers = []string{"openai", "anthropic", "gemini"}

type job struct {
	Title  string   `json:"title"`
	Skills []string `json:"skills"`
	Remote *bool    `json:"remote"`
	Level  *string  `json:"level"`
}

func jobRequest() Request {
	return Request{Task: "jobs.extract", System: "Extract the job listing.", Input: "Backend developer, Go and SQL, remote.", Schema: json.RawMessage(jobSchema)}
}

func TestStructuredOutputRequestShapeAndAnswer(t *testing.T) {
	tests := []struct {
		provider, answer, path, model string
		in, out                       int
		check                         func(t *testing.T, r seen)
	}{
		{"openai", openAIAnswer, "/v1/responses", "gpt-test-2026-10-01", 812, 95, func(t *testing.T, r seen) {
			if r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("X-Api-Key") != "" || r.Header.Get("X-Goog-Api-Key") != "" {
				t.Errorf("auth headers %v", r.Header)
			}
			b := r.Body
			if b["model"] != "gpt-test" || b["instructions"] != "Extract the job listing." || b["store"] != false ||
				b["max_output_tokens"] != float64(DefaultMaxOutputTokens) {
				t.Errorf("body %v", b)
			}
			if _, has := b["temperature"]; has {
				t.Error("temperature sent while unset")
			}
			input := b["input"].([]any)
			if len(input) != 1 || input[0].(map[string]any)["role"] != "user" || input[0].(map[string]any)["content"] != "Backend developer, Go and SQL, remote." {
				t.Errorf("input %v", input)
			}
			format := path(b, "text", "format").(map[string]any)
			if format["type"] != "json_schema" || format["name"] != "jobs_extract" || format["strict"] != true ||
				path(format, "schema", "additionalProperties") != false || path(format, "schema", "properties", "title", "maxLength") != nil {
				t.Errorf("text.format %v", format)
			}
		}},
		{"anthropic", anthropicAnswer, "/v1/messages", "claude-test", 800, 120, func(t *testing.T, r seen) {
			if r.Header.Get("X-Api-Key") != testKey || r.Header.Get("Anthropic-Version") != "2026-10-21" || r.Header.Get("Authorization") != "" {
				t.Errorf("auth headers %v", r.Header)
			}
			b := r.Body
			if b["model"] != "claude-test" || b["system"] != "Extract the job listing." || b["max_tokens"] != float64(DefaultMaxOutputTokens) {
				t.Errorf("body %v", b)
			}
			messages := b["messages"].([]any)
			if len(messages) != 1 || messages[0].(map[string]any)["role"] != "user" {
				t.Errorf("messages %v", messages)
			}
			format := path(b, "output_config", "format").(map[string]any)
			if format["type"] != "json_schema" || path(format, "schema", "type") != "object" || path(format, "schema", "properties", "skills", "maxItems") != nil ||
				path(b, "output_config", "effort") != anthropicStructuredEffort {
				t.Errorf("output_config %v", b["output_config"])
			}
			if _, has := b["tools"]; has {
				t.Error("structured output uses output_config, not a tool")
			}
		}},
		{"gemini", geminiAnswer, "/v1beta/models/gemini-test:generateContent", "gemini-test-001", 650, 280, func(t *testing.T, r seen) {
			if r.Header.Get("X-Goog-Api-Key") != testKey || r.Header.Get("Authorization") != "" || r.RawQuery != "" {
				t.Errorf("auth: headers %v, query %q (the key never goes into the URL)", r.Header, r.RawQuery)
			}
			b := r.Body
			if path(b, "systemInstruction", "parts").([]any)[0].(map[string]any)["text"] != "Extract the job listing." {
				t.Errorf("systemInstruction %v", b["systemInstruction"])
			}
			contents := b["contents"].([]any)
			if len(contents) != 1 || contents[0].(map[string]any)["role"] != "user" {
				t.Errorf("contents %v", contents)
			}
			config := b["generationConfig"].(map[string]any)
			if config["responseMimeType"] != "application/json" || config["maxOutputTokens"] != float64(DefaultMaxOutputTokens) ||
				path(config, "responseJsonSchema", "required") == nil || path(config, "responseJsonSchema", "$schema") != nil {
				t.Errorf("generationConfig %v", config)
			}
			if _, has := config["temperature"]; has {
				t.Error("temperature sent while unset")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			srv := newStub(t, reply{status: 200, body: tt.answer})
			client := NewGateway(providerFor(tt.provider, srv.URL), testOptions(&sleeps{}))
			got, res, err := GenerateJSON[job](context.Background(), client, jobRequest())
			if err != nil {
				t.Fatal(err)
			}
			if got.Title != "Backend developer" || len(got.Skills) != 2 || got.Remote == nil || !*got.Remote || *got.Level != "senior" {
				t.Errorf("answer %+v", got)
			}
			if res.Provider != tt.provider || res.Model != tt.model || res.InputTokens != tt.in || res.OutputTokens != tt.out ||
				!json.Valid(res.JSON) || res.Truncated {
				t.Errorf("result %+v", res)
			}
			requests := srv.requests()
			if len(requests) != 1 || requests[0].Method != http.MethodPost || requests[0].Path != tt.path ||
				!strings.HasPrefix(requests[0].Header.Get("Content-Type"), "application/json") {
				t.Fatalf("requests %+v", requests)
			}
			tt.check(t, requests[0])
		})
	}
}

// Text answers, earlier turns in each provider's roles, and temperature where the pinned API
// takes it.
func TestTextAnswersAndConversations(t *testing.T) {
	temperature := 0.3
	req := Request{
		Task:   "tailoring.letter",
		System: "Write a short cover letter.",
		Messages: []Message{
			{Role: RoleUser, Text: "Draft one."},
			{Role: RoleAssistant, Text: "Dear team, …"},
		},
		Input:           "Shorter, please.",
		MaxOutputTokens: 500,
		Temperature:     &temperature,
	}
	for _, provider := range providers {
		t.Run(provider, func(t *testing.T) {
			srv := newStub(t, reply{status: 200, body: answerFor(provider, "Dear team, I apply.")})
			res, err := NewGateway(providerFor(provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != "Dear team, I apply." || res.JSON != nil || res.InputTokens != 10 || res.OutputTokens != 5 {
				t.Errorf("result %+v", res)
			}
			b := srv.requests()[0].Body
			var roles []string
			var temp, max any
			switch provider {
			case "openai":
				for _, m := range b["input"].([]any) {
					roles = append(roles, m.(map[string]any)["role"].(string))
				}
				temp, max = b["temperature"], b["max_output_tokens"]
				if _, has := b["text"]; has {
					t.Error("a text answer asks for no format")
				}
			case "anthropic":
				for _, m := range b["messages"].([]any) {
					roles = append(roles, m.(map[string]any)["role"].(string))
				}
				temp, max = b["temperature"], b["max_tokens"]
				if _, has := b["output_config"]; has {
					t.Error("a text answer asks for no format")
				}
			default:
				for _, m := range b["contents"].([]any) {
					roles = append(roles, m.(map[string]any)["role"].(string))
				}
				temp, max = path(b, "generationConfig", "temperature"), path(b, "generationConfig", "maxOutputTokens")
				if path(b, "generationConfig", "responseMimeType") != nil {
					t.Error("a text answer asks for no format")
				}
			}
			wantRoles := "user assistant user"
			wantTemp := any(0.3)
			if provider == "gemini" {
				wantRoles = "user model user"
			}
			if provider == "anthropic" {
				wantTemp = nil // API version 2026-10-21 refuses it
			}
			if strings.Join(roles, " ") != wantRoles || temp != wantTemp || max != float64(500) {
				t.Errorf("roles %v, temperature %v, max %v", roles, temp, max)
			}
		})
	}
}

// Each provider's error answers map to the catalogue, retried where that can help and with the
// wait the provider names.
func TestProviderErrors(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		status   int
		header   map[string]string
		body     string
		want     apierrors.Entry
		attempts int
		waits    []time.Duration
		retryAft int
	}{
		{"openai 429 with Retry-After", "openai", 429, map[string]string{"Retry-After": "2"},
			`{"error":{"message":"Rate limit reached","type":"requests","param":null,"code":"rate_limit_exceeded"}}`,
			apierrors.AIRateLimited, 3, []time.Duration{2 * time.Second, 2 * time.Second}, 2},
		{"openai 429 with retry-after-ms", "openai", 429, map[string]string{"Retry-After-Ms": "1500"},
			`{"error":{"message":"Rate limit reached","type":"requests","code":"rate_limit_exceeded"}}`,
			apierrors.AIRateLimited, 3, []time.Duration{1500 * time.Millisecond, 1500 * time.Millisecond}, 2},
		{"openai quota", "openai", 429, nil,
			`{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","code":"insufficient_quota"}}`,
			apierrors.AIQuotaExhausted, 1, nil, 0},
		{"openai bad key", "openai", 401, nil,
			`{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`,
			apierrors.AIKeyRejected, 1, nil, 0},
		{"openai context length", "openai", 400, nil,
			`{"error":{"message":"Your input exceeds the context window","type":"invalid_request_error","param":"input","code":"context_length_exceeded"}}`,
			apierrors.AIInputTooLarge, 1, nil, 0},
		{"openai unknown model", "openai", 404, nil,
			`{"error":{"message":"The model does not exist","type":"invalid_request_error","code":"model_not_found"}}`,
			apierrors.AIProviderFailed, 1, nil, 0},
		{"openai 500 backs off", "openai", 500, nil, `{"error":{"message":"server","type":"server_error","code":null}}`,
			apierrors.AIProviderFailed, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"openai failed response", "openai", 200, nil,
			`{"status":"failed","model":"gpt-test","output":[],"error":{"code":"server_error","message":"x"}}`,
			apierrors.AIProviderFailed, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"anthropic overloaded", "anthropic", 529, nil,
			`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"},"request_id":"req_1"}`,
			apierrors.AIRateLimited, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"anthropic 500 backs off", "anthropic", 500, nil,
			`{"type":"error","error":{"type":"api_error","message":"Internal server error"},"request_id":"req_3"}`,
			apierrors.AIProviderFailed, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"anthropic bad key", "anthropic", 401, nil,
			`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`,
			apierrors.AIKeyRejected, 1, nil, 0},
		{"anthropic spend cap", "anthropic", 429, nil,
			`{"type":"error","error":{"type":"rate_limit_error","message":"You have reached your API usage limits","details":{"error_code":"enforced_spend_limit_reached"}},"request_id":"req_2"}`,
			apierrors.AIQuotaExhausted, 1, nil, 0},
		{"anthropic billing", "anthropic", 402, nil,
			`{"type":"error","error":{"type":"billing_error","message":"Payment issue"}}`,
			apierrors.AIQuotaExhausted, 1, nil, 0},
		{"anthropic prompt too long", "anthropic", 400, nil,
			`{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 1200000 tokens > 1000000 maximum"}}`,
			apierrors.AIInputTooLarge, 1, nil, 0},
		{"anthropic x-should-retry false", "anthropic", 500, map[string]string{"X-Should-Retry": "false"},
			`{"type":"error","error":{"type":"api_error","message":"Internal server error"}}`,
			apierrors.AIProviderFailed, 1, nil, 0},
		{"anthropic timeout_error", "anthropic", 504, nil,
			`{"type":"error","error":{"type":"timeout_error","message":"Request timed out"}}`,
			apierrors.AITimeout, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"anthropic Retry-After too long", "anthropic", 429, map[string]string{"Retry-After": "120"},
			`{"type":"error","error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your per-minute rate limit"}}`,
			apierrors.AIRateLimited, 1, nil, 120},
		{"gemini resource exhausted with RetryInfo", "gemini", 429, nil,
			`{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED",
			  "details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"3s"}]}}`,
			apierrors.AIRateLimited, 3, []time.Duration{3 * time.Second, 3 * time.Second}, 3},
		{"gemini bad key", "gemini", 400, nil,
			`{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT",
			  "details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID","domain":"googleapis.com"}]}}`,
			apierrors.AIKeyRejected, 1, nil, 0},
		{"gemini too many tokens", "gemini", 400, nil,
			`{"error":{"code":400,"message":"The input token count (1200000) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`,
			apierrors.AIInputTooLarge, 1, nil, 0},
		{"gemini overloaded", "gemini", 503, nil,
			`{"error":{"code":503,"message":"The model is overloaded. Please try again later.","status":"UNAVAILABLE"}}`,
			apierrors.AIRateLimited, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"gemini 500 backs off", "gemini", 500, nil,
			`{"error":{"code":500,"message":"An internal error has occurred.","status":"INTERNAL"}}`,
			apierrors.AIProviderFailed, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
		{"gemini permission denied", "gemini", 403, nil,
			`{"error":{"code":403,"message":"Method doesn't allow unregistered callers.","status":"PERMISSION_DENIED"}}`,
			apierrors.AIKeyRejected, 1, nil, 0},
		{"gemini unreadable answer", "gemini", 200, nil, `<html>proxy error</html>`,
			apierrors.AIProviderFailed, 3, []time.Duration{375 * time.Millisecond, 750 * time.Millisecond}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newStub(t, reply{status: tt.status, header: tt.header, body: tt.body})
			s := &sleeps{}
			_, err := NewGateway(providerFor(tt.provider, srv.URL), testOptions(s)).Generate(context.Background(), jobRequest())
			var aiErr *Error
			if !errors.As(err, &aiErr) || aiErr.Entry != tt.want {
				t.Fatalf("got %v, want %s", err, tt.want.Name)
			}
			if n := len(srv.requests()); n != tt.attempts {
				t.Errorf("%d attempts, want %d", n, tt.attempts)
			}
			if got := s.all(); len(got) != len(tt.waits) || (len(got) > 0 && (got[0] != tt.waits[0] || got[len(got)-1] != tt.waits[len(tt.waits)-1])) {
				t.Errorf("waits %v, want %v", got, tt.waits)
			}
			var apiErr *apierrors.Error
			if !errors.As(err, &apiErr) || apiErr.Entry != tt.want {
				t.Fatalf("errors.As does not find the catalogue error: %v", err)
			}
			if got, _ := apiErr.Details["retry_after_seconds"].(int); got != tt.retryAft {
				t.Errorf("retry_after_seconds %v, want %d", apiErr.Details, tt.retryAft)
			}
		})
	}
}

// A 429 that clears: the call succeeds on the next attempt and bills only the answered attempt.
func TestARateLimitThatClears(t *testing.T) {
	srv := newStub(t,
		reply{status: 429, header: map[string]string{"Retry-After": "1"}, body: `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`},
		reply{status: 200, body: anthropicAnswer})
	s := &sleeps{}
	res, err := NewGateway(providerFor("anthropic", srv.URL), testOptions(s)).Generate(context.Background(), jobRequest())
	if err != nil || res.OutputTokens != 120 || len(srv.requests()) != 2 || len(s.all()) != 1 || s.all()[0] != time.Second {
		t.Fatalf("got %+v %v, %d requests, waits %v", res, err, len(srv.requests()), s.all())
	}
}

func TestRefusalsAndTruncation(t *testing.T) {
	tests := []struct {
		name, provider, body string
		schema               bool
		want                 apierrors.Entry
		truncated            bool
	}{
		{"openai refusal", "openai", `{"status":"completed","model":"gpt-test","output":[{"type":"message","content":[{"type":"refusal","refusal":"I can't help with that."}]}],"usage":{"input_tokens":5,"output_tokens":7}}`, true, apierrors.AIRefused, false},
		{"openai content filter", "openai", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[],"usage":{"input_tokens":5,"output_tokens":0}}`, false, apierrors.AIRefused, false},
		{"openai invalid prompt", "openai", `{"status":"failed","output":[],"error":{"code":"invalid_prompt","message":"x"}}`, false, apierrors.AIRefused, false},
		{"openai structured answer at the limit", "openai", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","content":[{"type":"output_text","text":"{\"title\":\"Back"}]}]}`, true, apierrors.AIOutputInvalid, false},
		{"openai text answer at the limit", "openai", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","content":[{"type":"output_text","text":"Dear team, I"}]}]}`, false, apierrors.Entry{}, true},
		{"anthropic refusal", "anthropic", `{"model":"claude-test","content":[],"stop_reason":"refusal","stop_details":{"category":"cyber"},"usage":{"input_tokens":5,"output_tokens":1}}`, true, apierrors.AIRefused, false},
		{"anthropic max_tokens", "anthropic", `{"model":"claude-test","content":[{"type":"text","text":"{\"title\":"}],"stop_reason":"max_tokens","usage":{"input_tokens":5,"output_tokens":16}}`, true, apierrors.AIOutputInvalid, false},
		{"anthropic text at the limit", "anthropic", `{"model":"claude-test","content":[{"type":"text","text":"Dear team"}],"stop_reason":"max_tokens","usage":{"input_tokens":5,"output_tokens":16}}`, false, apierrors.Entry{}, true},
		{"gemini safety", "gemini", `{"candidates":[{"content":{"parts":[],"role":"model"},"finishReason":"SAFETY"}],"usageMetadata":{"promptTokenCount":5}}`, true, apierrors.AIRefused, false},
		{"gemini blocked prompt", "gemini", `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"},"usageMetadata":{"promptTokenCount":5}}`, false, apierrors.AIRefused, false},
		{"gemini max tokens", "gemini", `{"candidates":[{"content":{"parts":[{"text":"{\"ti"}],"role":"model"},"finishReason":"MAX_TOKENS"}]}`, true, apierrors.AIOutputInvalid, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newStub(t, reply{status: 200, body: tt.body})
			req := jobRequest()
			if !tt.schema {
				req.Schema = nil
			}
			res, err := NewGateway(providerFor(tt.provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), req)
			if tt.truncated {
				if err != nil || !res.Truncated || res.Text == "" {
					t.Fatalf("got %+v %v", res, err)
				}
				return
			}
			if code, _ := Code(err); code != tt.want {
				t.Fatalf("got %v, want %s", err, tt.want.Name)
			}
			if n := len(srv.requests()); n != 1 {
				t.Errorf("%d attempts: asking again cannot help", n)
			}
		})
	}
}

// An answer that does not match the schema is asked for once more, with what was wrong; a second
// miss fails with AI_OUTPUT_INVALID.
func TestAnInvalidAnswerIsAskedForOnce(t *testing.T) {
	for _, provider := range providers {
		t.Run(provider, func(t *testing.T) {
			bad := answerFor(provider, `{"title": 42, "skills": [], "remote": true, "level": null}`)
			good := answerFor(provider, `{"title": "Developer", "skills": [], "remote": false, "level": null}`)
			srv := newStub(t, reply{status: 200, body: bad}, reply{status: 200, body: good})
			res, err := NewGateway(providerFor(provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), jobRequest())
			if err != nil || string(res.JSON) != `{"title":"Developer","skills":[],"remote":false,"level":null}` || res.InputTokens != 20 {
				t.Fatalf("got %+v %v", res, err)
			}
			requests := srv.requests()
			if len(requests) != 2 {
				t.Fatalf("%d requests", len(requests))
			}
			second, _ := json.Marshal(requests[1].Body)
			for _, want := range []string{`{\"title\": 42`, "did not match the required JSON schema", "/title"} {
				if !strings.Contains(string(second), want) {
					t.Errorf("the second request lacks %q: %s", want, second)
				}
			}

			srv = newStub(t, reply{status: 200, body: bad})
			_, err = NewGateway(providerFor(provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), jobRequest())
			var aiErr *Error
			if !errors.As(err, &aiErr) || aiErr.Entry != apierrors.AIOutputInvalid || aiErr.Cause != "schema: /title type" || len(srv.requests()) != 2 {
				t.Fatalf("got %v after %d requests", err, len(srv.requests()))
			}
		})
	}
}

func TestEmptyAnswers(t *testing.T) {
	for _, provider := range providers {
		t.Run(provider, func(t *testing.T) {
			srv := newStub(t, reply{status: 200, body: answerFor(provider, "  ")})
			req := jobRequest()
			req.Schema = nil
			_, err := NewGateway(providerFor(provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), req)
			var aiErr *Error
			if !errors.As(err, &aiErr) || aiErr.Entry != apierrors.AIOutputInvalid || aiErr.Cause != "empty answer" || len(srv.requests()) != 2 {
				t.Fatalf("got %v after %d requests", err, len(srv.requests()))
			}
			// The second try does not echo an empty assistant turn (Anthropic refuses empty text
			// blocks): the conversation gets one more user turn.
			second := srv.requests()[1].Body
			turns := map[string]string{"openai": "input", "anthropic": "messages", "gemini": "contents"}[provider]
			list := second[turns].([]any)
			if len(list) != 2 || list[1].(map[string]any)["role"] != "user" {
				t.Errorf("second try %v", list)
			}
		})
	}
	// With a schema an empty answer is just as invalid.
	srv := newStub(t, reply{status: 200, body: answerFor("gemini", "")})
	_, err := NewGateway(providerFor("gemini", srv.URL), testOptions(&sleeps{})).Generate(context.Background(), jobRequest())
	if code, _ := Code(err); code != apierrors.AIOutputInvalid || len(srv.requests()) != 2 {
		t.Fatalf("got %v after %d requests", err, len(srv.requests()))
	}
}

// An attempt that hangs is cut at ai.timeout and retried; the call then fails with AI_TIMEOUT.
func TestAttemptTimeout(t *testing.T) {
	for _, provider := range providers {
		t.Run(provider, func(t *testing.T) {
			srv := newStub(t, reply{hang: true})
			o := testOptions(&sleeps{})
			o.Timeout, o.MaxRetries = 50*time.Millisecond, 1
			start := time.Now()
			_, err := NewGateway(providerFor(provider, srv.URL), o).Generate(context.Background(), jobRequest())
			if code, _ := Code(err); code != apierrors.AITimeout || len(srv.requests()) != 2 {
				t.Fatalf("got %v after %d requests", err, len(srv.requests()))
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("took %v", elapsed)
			}
		})
	}
}

// The caller's deadline ends the call (no retry beyond it).
func TestTheCallersDeadline(t *testing.T) {
	srv := newStub(t, reply{hang: true})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := NewGateway(providerFor("gemini", srv.URL), testOptions(&sleeps{})).Generate(ctx, jobRequest())
	if code, _ := Code(err); code != apierrors.AITimeout || len(srv.requests()) != 1 {
		t.Fatalf("got %v after %d requests", err, len(srv.requests()))
	}
}

// A redirect is not followed: the key in the header never reaches another host.
func TestRedirectsAreNotFollowed(t *testing.T) {
	elsewhere := newStub(t, reply{status: 200, body: openAIAnswer})
	srv := newStub(t, reply{status: http.StatusTemporaryRedirect, header: map[string]string{"Location": elsewhere.URL + "/v1/responses"}})
	for _, provider := range providers {
		_, err := NewGateway(providerFor(provider, srv.URL), testOptions(&sleeps{})).Generate(context.Background(), jobRequest())
		if code, _ := Code(err); code != apierrors.AIProviderFailed {
			t.Errorf("%s: got %v", provider, err)
		}
	}
	if n := len(elsewhere.requests()); n != 0 {
		t.Errorf("the redirect target got %d requests", n)
	}
}

// Base URLs may carry a path prefix (a proxy in front of the provider).
func TestABaseURLWithAPrefix(t *testing.T) {
	srv := newStub(t, reply{status: 200, body: geminiAnswer})
	if _, err := NewGateway(providerFor("gemini", srv.URL+"/proxy/"), testOptions(&sleeps{})).Generate(context.Background(), jobRequest()); err != nil {
		t.Fatal(err)
	}
	if got := srv.requests()[0].Path; got != "/proxy/v1beta/models/gemini-test:generateContent" {
		t.Errorf("path %s", got)
	}
}

func TestRetryAfterParsing(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	for value, want := range map[string]time.Duration{
		"":                              0,
		"3":                             3 * time.Second,
		"0.5":                           500 * time.Millisecond,
		"-1":                            0,
		"soon":                          0,
		"Sat, 28 Nov 2026 09:00:10 GMT": 10 * time.Second,
		"Sat, 28 Nov 2026 08:59:00 GMT": 0,
	} {
		h := http.Header{}
		if value != "" {
			h.Set("Retry-After", value)
		}
		if got := retryAfter(h, now); got != want {
			t.Errorf("Retry-After %q: %v, want %v", value, got, want)
		}
	}
	h := http.Header{}
	h.Set("Retry-After", "9")
	h.Set("Retry-After-Ms", "250")
	if got := retryAfter(h, now); got != 250*time.Millisecond {
		t.Errorf("retry-after-ms wins: %v", got)
	}
}

// When Anthropic rejects a large structured-output schema because its compiled grammar exceeds
// Anthropic's server-side cap, the provider falls back to prompt-enforced JSON (still validated
// locally by the gateway) and caches that schema so later calls skip the failing 400 round-trip.
func TestAnthropicGrammarTooLargeFallback(t *testing.T) {
	grammarTooLarge := `{"type":"error","error":{"type":"invalid_request_error","message":"The compiled grammar is too large, which would cause performance issues. Simplify your tool schemas or reduce the number of strict tools."},"request_id":"req_grammar"}`
	validJSON := `{"title":"Backend developer","skills":["Go","SQL"],"remote":true,"level":"senior"}`
	fencedJSON := "```json\n" + validJSON + "\n```"
	otherAnswer := `{"ok":"yes"}`

	srv := newStub(t,
		reply{status: http.StatusBadRequest, body: grammarTooLarge},
		reply{status: http.StatusOK, body: answerFor("anthropic", validJSON)},
		reply{status: http.StatusOK, body: answerFor("anthropic", fencedJSON)},
		reply{status: http.StatusOK, body: answerFor("anthropic", otherAnswer)},
	)
	gw := NewGateway(providerFor("anthropic", srv.URL), testOptions(&sleeps{}))

	// First call: tries output_config.format, gets 400 grammar-too-large, falls back immediately.
	got, _, err := GenerateJSON[job](context.Background(), gw, jobRequest())
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	if got.Title != "Backend developer" || len(got.Skills) != 2 {
		t.Fatalf("unexpected answer: %+v", got)
	}
	reqs := srv.requests()
	if len(reqs) != 2 {
		t.Fatalf("want 2 HTTP requests (strict + fallback), got %d", len(reqs))
	}
	if path(reqs[0].Body, "output_config", "format", "type") != "json_schema" ||
		path(reqs[0].Body, "output_config", "effort") != anthropicStructuredEffort {
		t.Fatalf("first request output_config = %v", reqs[0].Body["output_config"])
	}
	if path(reqs[1].Body, "output_config", "format") != nil ||
		path(reqs[1].Body, "output_config", "effort") != anthropicStructuredEffort {
		t.Fatalf("fallback request output_config = %v", reqs[1].Body["output_config"])
	}
	if sys, _ := reqs[1].Body["system"].(string); !strings.Contains(sys, "JSON Schema") || !strings.Contains(sys, `"title"`) {
		t.Fatalf("fallback system prompt missing schema: %q", sys)
	}

	// Second call with the same schema: skips output_config.format directly (1 HTTP request).
	got2, _, err := GenerateJSON[job](context.Background(), gw, jobRequest())
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if got2.Title != "Backend developer" {
		t.Fatalf("unexpected second answer: %+v", got2)
	}
	reqs = srv.requests()
	if len(reqs) != 3 {
		t.Fatalf("want 3 HTTP requests total (cached skip), got %d", len(reqs))
	}
	if path(reqs[2].Body, "output_config", "format") != nil {
		t.Fatalf("cached fallback should omit output_config.format: %v", reqs[2].Body["output_config"])
	}

	// Call with a different (smaller) schema still sends output_config.format first.
	otherSchema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["ok"],"properties":{"ok":{"type":"string"}}}`)
	if _, err := gw.Generate(context.Background(), Request{Task: "jobs.tiny", Input: "hi", Schema: otherSchema}); err != nil {
		t.Fatalf("small schema call failed: %v", err)
	}
	reqs = srv.requests()
	if len(reqs) != 4 || path(reqs[3].Body, "output_config", "format", "type") != "json_schema" {
		t.Fatalf("small schema should still use output_config.format: len=%d, output_config=%v", len(reqs), reqs[len(reqs)-1].Body["output_config"])
	}
}
