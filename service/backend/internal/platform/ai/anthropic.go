package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
)

// Anthropic: the Messages API (POST /v1/messages) at API version 2026-10-21,
// https://platform.claude.com/docs/en/api/messages. Structured output: output_config.format
// {type: json_schema, schema}. The key goes in "x-api-key". Version 2026-10-21 removed temperature,
// so it is never sent.
const (
	anthropicPath    = "/v1/messages"
	anthropicVersion = "2026-10-21"
	// anthropicStructuredEffort balances speed and quality on adaptive-thinking models such as
	// claude-sonnet-5-5 (which default to "high" and spend thinking tokens out of max_tokens).
	anthropicStructuredEffort = "medium"
)

type anthropic struct {
	baseURL, model, key string
	client              *http.Client
	// unconstrained remembers schemas Anthropic rejected for exceeding its compiled-grammar size
	// cap, so later calls go straight to prompt-enforced JSON (validated locally by the gateway).
	unconstrained sync.Map // string(schema) -> struct{}
}

func newAnthropic(baseURL, model, key string, client *http.Client) *anthropic {
	return &anthropic{baseURL: baseURL, model: model, key: key, client: client}
}

func (p *anthropic) Name() string  { return "anthropic" }
func (p *anthropic) Model() string { return p.model }

type anthropicRequest struct {
	Model        string                 `json:"model"`
	MaxTokens    int                    `json:"max_tokens"`
	System       string                 `json:"system,omitempty"`
	Messages     []anthropicMessage     `json:"messages"`
	OutputConfig *anthropicOutputConfig `json:"output_config,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicOutputConfig struct {
	Format *anthropicFormat `json:"format,omitempty"`
	Effort string           `json:"effort,omitempty"`
}

type anthropicFormat struct {
	Type   string          `json:"type"`
	Schema json.RawMessage `json:"schema"`
}

type anthropicResponse struct {
	Model   string `json:"model"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StopReason string `json:"stop_reason"`
	Usage      struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

func (p *anthropic) Call(ctx context.Context, call Call) (Reply, error) {
	if call.Schema == nil {
		return p.send(ctx, p.buildRequest(call, false))
	}
	schemaKey := string(call.Schema)
	if _, skipFormat := p.unconstrained.Load(schemaKey); !skipFormat {
		reply, err := p.send(ctx, p.buildRequest(call, true))
		if err == nil || !isAnthropicGrammarTooLarge(err) {
			return reply, err
		}
		p.unconstrained.Store(schemaKey, struct{}{})
	}
	return p.send(ctx, p.buildRequest(call, false))
}

func (p *anthropic) buildRequest(call Call, useFormat bool) anthropicRequest {
	body := anthropicRequest{Model: p.model, MaxTokens: call.MaxOutputTokens, System: call.System}
	for _, m := range call.Messages {
		body.Messages = append(body.Messages, anthropicMessage{Role: string(m.Role), Content: m.Text})
	}
	if call.Schema != nil {
		cfg := &anthropicOutputConfig{Effort: anthropicStructuredEffort}
		if useFormat {
			cfg.Format = &anthropicFormat{Type: "json_schema", Schema: call.Schema}
		} else {
			body.System = appendSchemaPrompt(body.System, call.Schema)
		}
		body.OutputConfig = cfg
	}
	return body
}

func appendSchemaPrompt(system string, schema json.RawMessage) string {
	instruction := "Return ONLY a single valid JSON object matching this JSON Schema (no markdown code fences, no commentary before or after):\n" + string(schema)
	if strings.TrimSpace(system) == "" {
		return instruction
	}
	return system + "\n\n" + instruction
}

func (p *anthropic) send(ctx context.Context, body anthropicRequest) (Reply, error) {
	header := http.Header{}
	header.Set("X-Api-Key", p.key)
	header.Set("Anthropic-Version", anthropicVersion)

	var resp anthropicResponse
	if err := postJSON(ctx, p.client, joinURL(p.baseURL, anthropicPath), header, body, &resp, parseAnthropicError); err != nil {
		return Reply{}, err
	}
	reply := Reply{
		Model:        resp.Model,
		InputTokens:  resp.Usage.InputTokens + resp.Usage.CacheCreationInputTokens + resp.Usage.CacheReadInputTokens,
		OutputTokens: resp.Usage.OutputTokens,
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if block.Type == "text" { // thinking and other blocks are skipped
			text.WriteString(block.Text)
		}
	}
	reply.Text = text.String()
	switch resp.StopReason {
	case "refusal":
		reply.Refused = true
	case "max_tokens", "model_context_window_exceeded":
		reply.Truncated = true
	}
	return reply, nil
}

func isAnthropicGrammarTooLarge(err error) bool {
	var perr *ProviderError
	return errors.As(err, &perr) && perr.Status == http.StatusBadRequest && strings.Contains(perr.Code, "grammar_too_large")
}

func isGrammarTooLargeMessage(message string) bool {
	return strings.Contains(message, "compiled grammar is too large") ||
		strings.Contains(message, "schema is too complex")
}

// parseAnthropicError refines the status from {"type": "error", "error": {"type": …, "message": …,
// "details": {"error_code": …}}}. The message is only matched, never kept.
func parseAnthropicError(base *ProviderError, body []byte) *ProviderError {
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	base.Code = safeCode(e.Error.Type)
	if code := safeCode(e.Error.Details.ErrorCode); code != "" {
		base.Code += " " + code
	}
	message := strings.ToLower(e.Error.Message)
	switch {
	case e.Error.Details.ErrorCode == "enforced_spend_limit_reached", e.Error.Type == "billing_error":
		base.Kind = KindQuota
	case e.Error.Type == "authentication_error", e.Error.Type == "permission_error":
		base.Kind = KindKeyRejected
	case e.Error.Type == "request_too_large", strings.Contains(message, "prompt is too long"):
		base.Kind = KindInputTooLarge
	case e.Error.Type == "invalid_request_error" && (strings.Contains(message, "spend limit") || strings.Contains(message, "credit balance")):
		base.Kind = KindQuota
	case e.Error.Type == "invalid_request_error" && isGrammarTooLargeMessage(message):
		base.Code = strings.TrimSpace(base.Code + " grammar_too_large")
	case e.Error.Type == "overloaded_error", e.Error.Type == "rate_limit_error":
		base.Kind = KindRateLimited
	case e.Error.Type == "timeout_error":
		base.Kind = KindTimeout
	case e.Error.Type == "api_error":
		base.Kind = KindServer
	}
	return base
}
