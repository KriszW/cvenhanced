// Package aitest is the AI gateway's fake for tests: canned answers per task, simulated failures,
// and a record of every call, behind the real gateway (schema validation, the one retry of an
// invalid answer, retries of failures, catalogue errors), so a slice's tests see what production
// would do, without a key or a network.
//
//	fake := aitest.NewFake()
//	fake.On("tailoring.tailor", `{"summary": "…"}`)            // every call of the task
//	fake.Script("jobs.extract", aitest.RateLimited(0), aitest.Text(`{…}`)) // in order, last repeats
//	handler := tailor.New(fake)                                 // fake is an ai.Client
//	…
//	calls := fake.CallsFor("tailoring.tailor")                  // what was sent, per attempt
package aitest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
)

// Answer is one scripted reply to an attempt.
type Answer struct {
	text      string
	refused   bool
	truncated bool
	err       *ai.ProviderError
}

// Text answers with s (text, or JSON for a request with a schema).
func Text(s string) Answer { return Answer{text: s} }

// JSON answers with v as JSON (a string, []byte or json.RawMessage is taken as it is).
func JSON(v any) Answer {
	switch x := v.(type) {
	case string:
		return Answer{text: x}
	case []byte:
		return Answer{text: string(x)}
	case json.RawMessage:
		return Answer{text: string(x)}
	}
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("aitest.JSON: %v", err))
	}
	return Answer{text: string(data)}
}

// Refused simulates the model declining (AI_REFUSED).
func Refused() Answer { return Answer{refused: true} }

// Truncated simulates an answer cut at the output limit.
func Truncated(text string) Answer { return Answer{text: text, truncated: true} }

// RateLimited simulates a 429 (retried; AI_RATE_LIMITED when it persists). retryAfter is the wait
// the provider names (0 = none).
func RateLimited(retryAfter time.Duration) Answer {
	return failure(ai.ProviderError{Kind: ai.KindRateLimited, Status: 429, Code: "rate_limit_error", RetryAfter: retryAfter})
}

// ServerError simulates a 500 (retried; AI_PROVIDER_FAILED when it persists).
func ServerError() Answer {
	return failure(ai.ProviderError{Kind: ai.KindServer, Status: 500, Code: "server_error"})
}

// Timeout simulates an attempt that ran out of time (retried; AI_TIMEOUT when it persists).
func Timeout() Answer {
	return failure(ai.ProviderError{Kind: ai.KindTimeout, Code: "attempt_timeout"})
}

// KeyRejected simulates a 401 (AI_KEY_REJECTED, not retried).
func KeyRejected() Answer {
	return failure(ai.ProviderError{Kind: ai.KindKeyRejected, Status: 401, Code: "authentication_error"})
}

// QuotaExhausted simulates an account without credit (AI_QUOTA_EXHAUSTED, not retried).
func QuotaExhausted() Answer {
	return failure(ai.ProviderError{Kind: ai.KindQuota, Status: 429, Code: "insufficient_quota"})
}

// InputTooLarge simulates an input over the model's limit (AI_INPUT_TOO_LARGE, not retried).
func InputTooLarge() Answer {
	return failure(ai.ProviderError{Kind: ai.KindInputTooLarge, Status: 400, Code: "context_length_exceeded"})
}

// Failure simulates any provider failure.
func Failure(e ai.ProviderError) Answer { return failure(e) }

func failure(e ai.ProviderError) Answer { return Answer{err: &e} }

// Fake is an ai.Client over a scripted provider. It is safe for concurrent use.
type Fake struct {
	ai.Client
	provider *provider
}

// NewFake returns a configured fake ("fake" provider) with the gateway's default retries (2) and
// no waits between attempts.
func NewFake() *Fake {
	return NewFakeWith(ai.Options{MaxRetries: 2})
}

// NewFakeWith builds the fake with the given gateway options (pass a Logger, Meter or Tracer to
// check them); Sleep defaults to no wait.
func NewFakeWith(o ai.Options) *Fake {
	if o.Sleep == nil {
		o.Sleep = func(context.Context, time.Duration) error { return nil }
	}
	p := &provider{scripts: map[string][]Answer{}, next: map[string]int{}}
	return &Fake{Client: ai.NewGateway(p, o), provider: p}
}

// On scripts task's answers (text or JSON) in order; the last one repeats.
func (f *Fake) On(task string, answers ...string) *Fake {
	script := make([]Answer, 0, len(answers))
	for _, a := range answers {
		script = append(script, Text(a))
	}
	return f.Script(task, script...)
}

// Script sets task's answers, failures included, in order; the last one repeats. Without a script
// a task fails with AI_PROVIDER_FAILED.
func (f *Fake) Script(task string, answers ...Answer) *Fake {
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	f.provider.scripts[task] = slices.Clone(answers)
	f.provider.next[task] = 0
	return f
}

// Calls returns every attempt the gateway made, in order.
func (f *Fake) Calls() []ai.Call {
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	return slices.Clone(f.provider.calls)
}

// CallsFor returns the attempts of one task.
func (f *Fake) CallsFor(task string) []ai.Call {
	var out []ai.Call
	for _, c := range f.Calls() {
		if c.Task == task {
			out = append(out, c)
		}
	}
	return out
}

// Reset forgets the scripts and the calls.
func (f *Fake) Reset() {
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	f.provider.scripts = map[string][]Answer{}
	f.provider.next = map[string]int{}
	f.provider.calls = nil
}

type provider struct {
	mu      sync.Mutex
	scripts map[string][]Answer
	next    map[string]int
	calls   []ai.Call
}

func (p *provider) Name() string  { return "fake" }
func (p *provider) Model() string { return ai.FakeModel }

func (p *provider) Call(_ context.Context, call ai.Call) (ai.Reply, error) {
	p.mu.Lock()
	call.Messages = slices.Clone(call.Messages)
	p.calls = append(p.calls, call)
	script := p.scripts[call.Task]
	if len(script) == 0 {
		p.mu.Unlock()
		return ai.Reply{}, &ai.ProviderError{Kind: ai.KindBadRequest, Code: "no_canned_answer", Retry: ai.NoRetry()}
	}
	i := min(p.next[call.Task], len(script)-1)
	p.next[call.Task] = i + 1
	a := script[i]
	p.mu.Unlock()

	if a.err != nil {
		e := *a.err
		return ai.Reply{}, &e
	}
	input := len(call.System)
	for _, m := range call.Messages {
		input += len(m.Text)
	}
	return ai.Reply{
		Text: a.text, Model: ai.FakeModel, Refused: a.refused, Truncated: a.truncated,
		InputTokens: input/4 + 1, OutputTokens: len(a.text)/4 + 1,
	}, nil
}
