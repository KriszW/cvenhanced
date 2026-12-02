package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Gemini: generateContent (POST /v1beta/models/{model}:generateContent),
// https://ai.google.dev/api/generate-content. Structured output: generationConfig.responseMimeType
// application/json with responseJsonSchema (JSON Schema). The key goes in "x-goog-api-key", never
// in the URL.
const geminiPathPrefix = "/v1beta/models/"

type gemini struct {
	baseURL, model, key string
	client              *http.Client
}

func newGemini(baseURL, model, key string, client *http.Client) *gemini {
	return &gemini{baseURL: baseURL, model: model, key: key, client: client}
}

func (p *gemini) Name() string  { return "gemini" }
func (p *gemini) Model() string { return p.model }

type geminiPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent         `json:"systemInstruction,omitempty"`
	Contents          []geminiContent        `json:"contents"`
	GenerationConfig  geminiGenerationConfig `json:"generationConfig"`
}

type geminiGenerationConfig struct {
	MaxOutputTokens    int             `json:"maxOutputTokens,omitempty"`
	Temperature        *float64        `json:"temperature,omitempty"`
	ResponseMimeType   string          `json:"responseMimeType,omitempty"`
	ResponseJSONSchema json.RawMessage `json:"responseJsonSchema,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

// Finish reasons that mean the answer was blocked.
var geminiBlocked = map[string]bool{
	"SAFETY": true, "RECITATION": true, "LANGUAGE": true, "BLOCKLIST": true, "PROHIBITED_CONTENT": true,
	"SPII": true, "IMAGE_SAFETY": true, "IMAGE_PROHIBITED_CONTENT": true,
}

func (p *gemini) Call(ctx context.Context, call Call) (Reply, error) {
	body := geminiRequest{GenerationConfig: geminiGenerationConfig{MaxOutputTokens: call.MaxOutputTokens, Temperature: call.Temperature}}
	if call.System != "" {
		body.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: call.System}}}
	}
	for _, m := range call.Messages {
		role := "user"
		if m.Role == RoleAssistant {
			role = "model"
		}
		body.Contents = append(body.Contents, geminiContent{Role: role, Parts: []geminiPart{{Text: m.Text}}})
	}
	if call.Schema != nil {
		body.GenerationConfig.ResponseMimeType = "application/json"
		body.GenerationConfig.ResponseJSONSchema = call.Schema
	}
	header := http.Header{}
	header.Set("X-Goog-Api-Key", p.key)

	endpoint := joinURL(p.baseURL, geminiPathPrefix+url.PathEscape(p.model)+":generateContent")
	var resp geminiResponse
	if err := postJSON(ctx, p.client, endpoint, header, body, &resp, parseGeminiError); err != nil {
		return Reply{}, err
	}
	reply := Reply{
		Model:        resp.ModelVersion,
		InputTokens:  resp.UsageMetadata.PromptTokenCount,
		OutputTokens: resp.UsageMetadata.CandidatesTokenCount + resp.UsageMetadata.ThoughtsTokenCount,
	}
	if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" {
		reply.Refused = true
		return reply, nil
	}
	if len(resp.Candidates) == 0 {
		return reply, nil // empty: the gateway asks once more, then fails
	}
	c := resp.Candidates[0]
	var text strings.Builder
	for _, part := range c.Content.Parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	reply.Text = text.String()
	switch {
	case geminiBlocked[c.FinishReason]:
		reply.Refused = true
	case c.FinishReason == "MAX_TOKENS":
		reply.Truncated = true
	case c.FinishReason == "PUP_LIMITED_DISABLED":
		return reply, &ProviderError{Kind: KindKeyRejected, Code: c.FinishReason}
	}
	return reply, nil
}

// parseGeminiError refines the status from {"error": {"code": …, "status": …, "details": […]}}:
// google.rpc.ErrorInfo names a rejected key, google.rpc.RetryInfo the wait.
func parseGeminiError(base *ProviderError, body []byte) *ProviderError {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Type       string `json:"@type"`
				Reason     string `json:"reason"`
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	base.Code = safeCode(e.Error.Status)
	keyInvalid := false
	for _, d := range e.Error.Details {
		switch {
		case strings.HasSuffix(d.Type, "google.rpc.ErrorInfo") && strings.HasPrefix(d.Reason, "API_KEY_"):
			keyInvalid = true
			if reason := safeCode(d.Reason); reason != "" {
				base.Code += " " + reason
			}
		case strings.HasSuffix(d.Type, "google.rpc.RetryInfo") && base.RetryAfter == 0:
			if delay, err := time.ParseDuration(d.RetryDelay); err == nil && delay > 0 {
				base.RetryAfter = delay
			}
		}
	}
	message := strings.ToLower(e.Error.Message)
	switch {
	case keyInvalid, e.Error.Status == "UNAUTHENTICATED", e.Error.Status == "PERMISSION_DENIED":
		base.Kind = KindKeyRejected
	case e.Error.Status == "INVALID_ARGUMENT" && strings.Contains(message, "exceeds the maximum number of tokens"):
		base.Kind = KindInputTooLarge
	case e.Error.Status == "RESOURCE_EXHAUSTED", e.Error.Status == "UNAVAILABLE":
		base.Kind = KindRateLimited
	case e.Error.Status == "DEADLINE_EXCEEDED":
		base.Kind = KindTimeout
	case e.Error.Status == "INTERNAL":
		base.Kind = KindServer
	}
	return base
}
