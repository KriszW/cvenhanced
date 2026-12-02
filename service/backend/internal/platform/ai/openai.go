package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// OpenAI: the Responses API (POST /v1/responses), https://developers.openai.com/api/reference/resources/responses/methods/create.
// Structured output: text.format {type: json_schema, name, schema, strict: true}. The key goes in
// "Authorization: Bearer". store is false: OpenAI keeps no copy of the CV for later retrieval.
const openAIPath = "/v1/responses"

type openAI struct {
	baseURL, model, key string
	client              *http.Client
}

func newOpenAI(baseURL, model, key string, client *http.Client) *openAI {
	return &openAI{baseURL: baseURL, model: model, key: key, client: client}
}

func (p *openAI) Name() string  { return "openai" }
func (p *openAI) Model() string { return p.model }

type openAIRequest struct {
	Model           string          `json:"model"`
	Instructions    string          `json:"instructions,omitempty"`
	Input           []openAIMessage `json:"input"`
	MaxOutputTokens int             `json:"max_output_tokens,omitempty"`
	Temperature     *float64        `json:"temperature,omitempty"`
	Store           bool            `json:"store"`
	Text            *openAIText     `json:"text,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIText struct {
	Format openAIFormat `json:"format"`
}

type openAIFormat struct {
	Type   string          `json:"type"`
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict"`
}

type openAIResponse struct {
	Status string `json:"status"`
	Model  string `json:"model"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Refusal string `json:"refusal"`
		} `json:"content"`
	} `json:"output"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
	Usage *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func (p *openAI) Call(ctx context.Context, call Call) (Reply, error) {
	body := openAIRequest{
		Model:           p.model,
		Instructions:    call.System,
		MaxOutputTokens: call.MaxOutputTokens,
		Temperature:     call.Temperature,
		Store:           false,
	}
	for _, m := range call.Messages {
		body.Input = append(body.Input, openAIMessage{Role: string(m.Role), Content: m.Text})
	}
	if call.Schema != nil {
		// Portable schemas (CheckSchema) meet strict mode's rules: closed objects, all required.
		body.Text = &openAIText{Format: openAIFormat{Type: "json_schema", Name: call.SchemaName, Schema: call.Schema, Strict: true}}
	}
	header := http.Header{}
	header.Set("Authorization", "Bearer "+p.key)

	var resp openAIResponse
	if err := postJSON(ctx, p.client, joinURL(p.baseURL, openAIPath), header, body, &resp, parseOpenAIError); err != nil {
		return Reply{}, err
	}

	reply := Reply{Model: resp.Model}
	if resp.Usage != nil {
		reply.InputTokens, reply.OutputTokens = resp.Usage.InputTokens, resp.Usage.OutputTokens
	}
	var text strings.Builder
	for _, item := range resp.Output {
		if item.Type != "message" {
			continue // reasoning and other items
		}
		for _, c := range item.Content {
			switch c.Type {
			case "output_text":
				text.WriteString(c.Text)
			case "refusal":
				reply.Refused = true
			}
		}
	}
	reply.Text = text.String()

	switch resp.Status {
	case "completed":
	case "incomplete":
		if resp.IncompleteDetails != nil && resp.IncompleteDetails.Reason == "content_filter" {
			reply.Refused = true
		} else {
			reply.Truncated = true
		}
	case "failed":
		code := ""
		if resp.Error != nil {
			code = resp.Error.Code
		}
		switch code {
		case "rate_limit_exceeded":
			return reply, &ProviderError{Kind: KindRateLimited, Code: code}
		case "server_error", "vector_store_timeout":
			return reply, &ProviderError{Kind: KindServer, Code: code}
		case "invalid_prompt":
			reply.Refused = true
			return reply, nil
		default:
			return reply, &ProviderError{Kind: KindBadRequest, Code: safeCode(code)}
		}
	default:
		return reply, &ProviderError{Kind: KindServer, Code: "status_" + safeCode(resp.Status)}
	}
	return reply, nil
}

// parseOpenAIError refines the status from {"error": {"type": …, "code": …}}.
func parseOpenAIError(base *ProviderError, body []byte) *ProviderError {
	var e struct {
		Error struct {
			Type string `json:"type"`
			Code any    `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	code, _ := e.Error.Code.(string)
	base.Code = safeCode(code)
	if base.Code == "" {
		base.Code = safeCode(e.Error.Type)
	}
	switch code {
	case "context_length_exceeded", "string_above_max_length":
		base.Kind = KindInputTooLarge
	case "insufficient_quota", "billing_hard_limit_reached":
		base.Kind = KindQuota
	case "invalid_api_key":
		base.Kind = KindKeyRejected
	}
	return base
}
