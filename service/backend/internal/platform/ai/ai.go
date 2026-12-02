// Package ai is the one AI gateway every feature uses (D-02): CV import and structuring,
// improvement suggestions, job extraction, tailoring, match analysis, cover letters and autofill
// drafts all call Client.Generate (or GenerateJSON) with a task name, instructions, the input and,
// for structured output, a JSON Schema the answer must follow.
//
// Providers: OpenAI (Responses API), Anthropic (Messages API) and Google Gemini (generateContent),
// over plain net/http, chosen by ai.provider ("" = the first of anthropic, openai, gemini whose key
// is present), and a fake with canned answers for tests and browser runs (package aitest, or
// ai.provider "fake" with a fixtures folder).
//
// With a schema, the provider's native structured output is used, the answer is validated against
// the schema here, and an invalid answer is asked for once more with the validation error before
// the call fails with AI_OUTPUT_INVALID. Rate limits, server errors, lost connections and timeouts
// are retried with jittered backoff that honours Retry-After. Every failure is a catalogue error
// (1100-1199) that a slice can return as it is.
//
// Privacy: the text a feature passes in (the CV, job listings, application questions: personal
// data) is sent to the configured provider. When no provider is configured, nothing is sent
// anywhere and every call answers AI_NOT_CONFIGURED. Prompts and answers are never logged and never
// put on spans, errors or metrics: those carry the task, provider, model, token counts, duration and
// outcome only. API keys travel only in the provider's authentication header, never in a URL, a
// log line, a span, an error or a metric.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Client is the AI gateway. It is safe for concurrent use.
type Client interface {
	// Generate sends one request to the configured provider and returns its answer.
	Generate(ctx context.Context, req Request) (Result, error)
	// Configured reports whether a provider is configured (an API key is present, or the fake).
	Configured() bool
	// ProviderName is "openai", "anthropic", "gemini" or "fake"; "" when not configured.
	ProviderName() string
}

// Role is who wrote a message.
type Role string

// The roles of a conversation.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn of a conversation.
type Message struct {
	Role Role
	Text string
}

// Request is one call.
type Request struct {
	// Task is a stable name for metrics, spans and logs: "<module>.<what>", lower case,
	// e.g. "tailoring.tailor". It also names the fake's fixture file.
	Task string
	// System is the instructions (system prompt).
	System string
	// Input is the last user message. It may be empty when Messages ends with a user message.
	Input string
	// Messages are earlier turns, oldest first, starting with a user message (optional).
	Messages []Message
	// Schema is an optional JSON Schema the answer must follow (see CheckSchema for the portable
	// subset every provider takes). With it, Result.JSON holds the validated answer.
	Schema json.RawMessage
	// MaxOutputTokens limits the answer (thinking tokens included); 0 = ai.maxOutputTokens.
	MaxOutputTokens int
	// Temperature is sent only to providers whose pinned API takes it (OpenAI and Gemini, never
	// Anthropic). Leave it nil: the default models refuse (OpenAI) or ignore (Gemini) it.
	Temperature *float64
}

// Result is the provider's answer.
type Result struct {
	// Text is the answer as the model wrote it.
	Text string
	// JSON is the answer when the request had a schema: valid JSON that matches it (compact).
	JSON json.RawMessage
	// Provider and Model name who answered.
	Provider string
	Model    string
	// InputTokens and OutputTokens are summed over every attempt the provider billed.
	InputTokens  int
	OutputTokens int
	// Truncated reports a text answer cut at the output limit (a structured answer is never
	// truncated: it fails with AI_OUTPUT_INVALID instead).
	Truncated bool
}

// GenerateJSON calls Generate with req (which needs a Schema) and unmarshals the validated answer
// into T.
func GenerateJSON[T any](ctx context.Context, c Client, req Request) (T, Result, error) {
	var out T
	if len(req.Schema) == 0 {
		return out, Result{}, errors.New("ai: GenerateJSON needs a schema")
	}
	res, err := c.Generate(ctx, req)
	if err != nil {
		return out, res, err
	}
	if err := json.Unmarshal(res.JSON, &out); err != nil {
		// The answer matches the schema, so the schema and T disagree: a programming error. The
		// json package's errors name types and fields, never values.
		return out, res, fmt.Errorf("ai: task %s: the answer matches the schema but not %T: %w", req.Task, out, err)
	}
	return out, res, nil
}
