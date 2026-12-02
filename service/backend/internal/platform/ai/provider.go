package ai

import (
	"context"
	"encoding/json"
)

// Provider is one vendor's API. Call makes a single attempt: the gateway does the retries, the
// schema validation, the telemetry and the logging. Tests and the fake plug in their own.
type Provider interface {
	// Name is the provider's name ("openai", "anthropic", "gemini", "fake").
	Name() string
	// Model is the configured model id.
	Model() string
	// Call sends one request. A failure is a *ProviderError (anything else counts as a lost
	// connection, or a timeout when ctx ran out).
	Call(ctx context.Context, call Call) (Reply, error)
}

// Call is one attempt, as the gateway hands it to a provider.
type Call struct {
	Task   string
	System string
	// Messages is the conversation: it starts and ends with a user message.
	Messages []Message
	// Schema is the provider's copy of the request's schema (portable; constraints the providers
	// do not take moved into descriptions), nil for a text answer.
	Schema json.RawMessage
	// SchemaName names the schema where a provider wants a name (^[a-zA-Z0-9_-]{1,64}$).
	SchemaName      string
	MaxOutputTokens int
	Temperature     *float64
}

// Reply is a provider's answer to one attempt.
type Reply struct {
	Text string
	// Model is the model that answered (as the provider names it), "" = the configured one.
	Model        string
	InputTokens  int
	OutputTokens int
	// Truncated: the answer stopped at the output limit.
	Truncated bool
	// Refused: the model or the provider's safety system declined to answer.
	Refused bool
}
