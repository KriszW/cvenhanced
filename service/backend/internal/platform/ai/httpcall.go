package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// maxAnswerBytes bounds what is read from a provider (an answer of 128k tokens is well below it).
const maxAnswerBytes = 8 << 20

// NewHTTPClient is the client the providers use: every attempt gets a client span on tracer (nil =
// the global provider's; method, host, path, status, never a header, a query or a body), and
// redirects are not followed, so an API key in a header is never sent to another host. Deadlines
// come from the request's context.
func NewHTTPClient(tracer trace.Tracer) *http.Client {
	if tracer == nil {
		tracer = otel.Tracer(InstrumentationName)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	return &http.Client{
		Transport: tracingTransport{next: transport, tracer: tracer},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

type tracingTransport struct {
	next   http.RoundTripper
	tracer trace.Tracer
}

func (t tracingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, span := t.tracer.Start(r.Context(), "ai "+r.Method+" "+r.URL.Path,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", r.Method), attribute.String("server.address", r.URL.Host),
			attribute.String("url.path", r.URL.Path)))
	defer span.End()
	resp, err := t.next.RoundTrip(r.WithContext(ctx))
	if err != nil {
		span.SetStatus(codes.Error, "request failed")
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= 400 {
		span.SetStatus(codes.Error, resp.Status)
	}
	return resp, nil
}

// errorParser turns a provider's error answer into a ProviderError; it starts from the generic
// classification by status (base) and may refine it from the body.
type errorParser func(base *ProviderError, body []byte) *ProviderError

// postJSON sends body as JSON and decodes a 2xx answer into out. Failures are *ProviderError; their
// texts never hold the URL, a header or a body.
func postJSON(ctx context.Context, client *http.Client, url string, header http.Header, body, out any, parse errorParser) error {
	data, err := json.Marshal(body)
	if err != nil {
		return &ProviderError{Kind: KindBadRequest, Code: "request_encoding"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return &ProviderError{Kind: KindBadRequest, Code: "request_url"}
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil || isTimeout(err) {
			return &ProviderError{Kind: KindTimeout, Code: "attempt_timeout"}
		}
		return &ProviderError{Kind: KindConnection, Code: "connection"}
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return &ProviderError{Kind: KindTimeout, Code: "attempt_timeout"}
		}
		return &ProviderError{Kind: KindConnection, Code: "connection_lost", Status: resp.StatusCode}
	}
	if len(answer) > maxAnswerBytes {
		return &ProviderError{Kind: KindServer, Code: "answer_too_large", Status: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		base := classifyStatus(resp.StatusCode, resp.Header, time.Now())
		if parse != nil {
			return parse(base, answer)
		}
		return base
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return &ProviderError{Kind: KindServer, Code: "unreadable_answer", Status: resp.StatusCode}
	}
	return nil
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// classifyStatus is the generic reading of an error status; each provider refines it.
func classifyStatus(status int, h http.Header, now time.Time) *ProviderError {
	e := &ProviderError{Status: status, RetryAfter: retryAfter(h, now), Retry: shouldRetry(h)}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		e.Kind = KindKeyRejected
	case status == http.StatusPaymentRequired:
		e.Kind = KindQuota
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		e.Kind = KindTimeout
	case status == http.StatusRequestEntityTooLarge:
		e.Kind = KindInputTooLarge
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == 529:
		e.Kind = KindRateLimited
	case status == http.StatusConflict || status >= 500:
		e.Kind = KindServer
	case status >= 300 && status < 400:
		e.Kind, e.Code = KindBadRequest, "unexpected_redirect"
	default:
		e.Kind = KindBadRequest
	}
	return e
}

// retryAfter reads retry-after-ms or Retry-After (seconds or an HTTP date).
func retryAfter(h http.Header, now time.Time) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After-Ms")); v != "" {
		if ms, err := strconv.ParseFloat(v, 64); err == nil && ms > 0 && ms < 1e9 {
			return time.Duration(ms * float64(time.Millisecond))
		}
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil {
		if s <= 0 || s > 1e6 {
			return 0
		}
		return time.Duration(s * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// shouldRetry reads x-should-retry (true/false), nil when absent.
func shouldRetry(h http.Header) *bool {
	switch strings.ToLower(strings.TrimSpace(h.Get("X-Should-Retry"))) {
	case "true":
		v := true
		return &v
	case "false":
		v := false
		return &v
	default:
		return nil
	}
}

// joinURL puts a path after a configured base URL (which may carry a path prefix).
func joinURL(base, path string) string {
	return strings.TrimSuffix(base, "/") + path
}
