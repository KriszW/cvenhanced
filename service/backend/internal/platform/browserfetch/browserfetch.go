// Package browserfetch is the backend's client of the browser fetcher sidecar (D-25, A-10): it asks
// the sidecar to render a URL in a fresh headless browser and returns the final HTML and status.
// Source adapters take the Fetcher interface; tests use browserfetchtest.Fake.
//
// The sidecar is optional at runtime: when it is down or not configured, Render returns an error
// that matches ErrUnavailable, and nothing at startup depends on it.
//
// Adapters keep the polite-client rules themselves (robots.txt per D-24, their own pacing and
// backoff); the sidecar adds a per-host minimum delay and a concurrency cap on top.
package browserfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"
)

const instrumentationName = "github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"

// Resource is a kind of sub-request the sidecar can drop to save time and bandwidth.
type Resource string

// Resource values name the sub-request kinds the sidecar can drop to save time and bandwidth.
const (
	ResourceImage      Resource = "image"
	ResourceFont       Resource = "font"
	ResourceMedia      Resource = "media"
	ResourceStylesheet Resource = "stylesheet"
)

// Limits of the sidecar (service/browser/src/validate.ts).
const (
	DefaultTimeout = 30 * time.Second
	MaxTimeout     = 60 * time.Second
	MaxScrollTimes = 20
)

// Request says what to render and how long to wait.
type Request struct {
	// URL is the absolute http(s) address. Local and private addresses are refused.
	URL string
	// WaitForSelector, when set, waits until a matching element is in the page; Page.SelectorFound
	// says whether it appeared in time (a missing one is not an error: block pages lack it).
	WaitForSelector string
	// WaitForNetworkIdle waits until the page made no requests for 500 ms (bounded by Timeout).
	WaitForNetworkIdle bool
	// Timeout is the sidecar's budget for the render (default 30 s, at most 60 s). The call itself
	// may wait longer in the sidecar's queue; the caller's context bounds the whole call.
	Timeout time.Duration
	// ScrollTimes scrolls to the bottom that many times, ScrollDelay apart (default 500 ms), for
	// pages that load more items on scroll.
	ScrollTimes int
	ScrollDelay time.Duration
	// BlockResources drops these sub-requests.
	BlockResources []Resource
}

// Page is a rendered page.
type Page struct {
	// Status is the HTTP status of the main document (0 when the browser saw none).
	Status int
	// FinalURL is where the page ended after redirects.
	FinalURL string
	// HTML is the serialised DOM after rendering.
	HTML string
	// SelectorFound is set when the request named a selector.
	SelectorFound *bool
	Timings       Timings
}

// Timings of one render, as the sidecar measured them.
type Timings struct {
	Queue, Navigation, Render, Total time.Duration
}

// Fetcher renders pages through a headless browser.
type Fetcher interface {
	Render(ctx context.Context, req Request) (Page, error)
}

// Errors Render returns; match them with errors.Is. Every error is an *Error.
var (
	// ErrUnavailable: the sidecar is not configured, not reachable, or busy. Try again later.
	ErrUnavailable = errors.New("browser fetcher unavailable")
	// ErrTimeout: the render or the call ran out of time.
	ErrTimeout = errors.New("browser render timed out")
	// ErrBlocked: the site refused (HTTP 403, 429, 999) or answered with a block, captcha or
	// sign-in page (Error.Code says which). The Page is returned with it. Back off; never retry
	// hard.
	ErrBlocked = errors.New("blocked by the site")
	// ErrInvalid: the request was refused before rendering (bad URL, private address, limits).
	ErrInvalid = errors.New("invalid browser render request")
	// ErrFailed: the navigation failed (DNS, TLS, connection) or the page was too large.
	ErrFailed = errors.New("browser render failed")
)

// Error says what went wrong for which host. It never carries the URL's path or the page.
type Error struct {
	// Kind is one of the Err* values above.
	Kind error
	// Host is the target URL's host.
	Host string
	// Status is the page's HTTP status, when there was one.
	Status int
	// Reason is a short explanation (the sidecar's message, or why the page counts as blocked).
	Reason string
	// Code says how a blocked page refused (Block): http_403, http_429, http_999, login_wall,
	// challenge, captcha or block_page. Empty for other errors.
	Code string
}

func (e *Error) Error() string {
	s := fmt.Sprintf("%s: %s", e.Kind, e.Host)
	if e.Status != 0 {
		s += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Reason != "" {
		s += ": " + e.Reason
	}
	return s
}

func (e *Error) Unwrap() error { return e.Kind }

// Result is the metric label for an outcome: ok, blocked, timeout, unavailable, invalid, failed.
func Result(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrBlocked):
		return "blocked"
	case errors.Is(err, ErrTimeout):
		return "timeout"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	default:
		return "failed"
	}
}

// QueueAllowance is how much longer than the render's Timeout a call may take, for the time it
// waits in the sidecar's queue and for the per-host delay.
const QueueAllowance = 90 * time.Second

// maxResponseBytes bounds the sidecar's answer: its 8 MiB page cap plus JSON escaping.
const maxResponseBytes = 32 << 20

// Client is the HTTP implementation of Fetcher.
type Client struct {
	base     string
	http     *http.Client
	tracer   trace.Tracer
	renders  metric.Int64Counter
	duration metric.Float64Histogram
}

var _ Fetcher = (*Client)(nil)

// New returns a client of the sidecar at baseURL (e.g. http://browser:3000). An empty baseURL
// gives a client whose every call fails with ErrUnavailable. httpClient may be nil.
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	meter := otel.Meter(instrumentationName)
	renders, _ := meter.Int64Counter(telemetry.MetricName("browser_renders"),
		metric.WithDescription("Pages rendered through the browser fetcher, by target host and result"))
	duration, _ := meter.Float64Histogram(telemetry.MetricName("browser_render_duration"), metric.WithUnit("s"),
		metric.WithDescription("Browser fetcher calls, queue included, by target host and result"))
	return &Client{
		base:     strings.TrimRight(baseURL, "/"),
		http:     httpClient,
		tracer:   otel.Tracer(instrumentationName),
		renders:  renders,
		duration: duration,
	}
}

// Module provides the Fetcher to the modules (composition root).
func Module(baseURL string) fx.Option {
	return fx.Provide(func() Fetcher { return New(baseURL, nil) })
}

type renderBody struct {
	URL            string     `json:"url"`
	TimeoutMs      int64      `json:"timeoutMs,omitempty"`
	WaitFor        *waitFor   `json:"waitFor,omitempty"`
	Scroll         *scroll    `json:"scroll,omitempty"`
	BlockResources []Resource `json:"blockResources,omitempty"`
}

type waitFor struct {
	Selector    string `json:"selector,omitempty"`
	NetworkIdle bool   `json:"networkIdle,omitempty"`
}

type scroll struct {
	Times   int   `json:"times"`
	DelayMs int64 `json:"delayMs,omitempty"`
}

type renderAnswer struct {
	Status        int    `json:"status"`
	FinalURL      string `json:"finalUrl"`
	HTML          string `json:"html"`
	SelectorFound *bool  `json:"selectorFound"`
	Timings       struct {
		QueueMs      int64 `json:"queueMs"`
		NavigationMs int64 `json:"navigationMs"`
		RenderMs     int64 `json:"renderMs"`
		TotalMs      int64 `json:"totalMs"`
	} `json:"timings"`
	Error   string `json:"error"`
	Message string `json:"message"`
}

// Render asks the sidecar to render req.URL.
func (c *Client) Render(ctx context.Context, req Request) (page Page, err error) {
	target, host, err := checkURL(req.URL)
	ctx, span := c.tracer.Start(ctx, "browserfetch.render", trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("url.domain", host)))
	start := time.Now()
	defer func() {
		result := Result(err)
		attrs := metric.WithAttributes(attribute.String("host", host), attribute.String("result", result))
		c.renders.Add(ctx, 1, attrs)
		c.duration.Record(ctx, time.Since(start).Seconds(), attrs)
		span.SetAttributes(attribute.String("browserfetch.result", result))
		if page.Status != 0 {
			span.SetAttributes(attribute.Int("http.response.status_code", page.Status))
		}
		if err != nil {
			span.SetStatus(codes.Error, result)
		}
		span.End()
	}()
	if err != nil {
		return Page{}, err
	}
	if c.base == "" {
		return Page{}, &Error{Kind: ErrUnavailable, Host: host, Reason: "no browser fetcher configured"}
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if timeout > MaxTimeout || req.ScrollTimes < 0 || req.ScrollTimes > MaxScrollTimes {
		return Page{}, &Error{Kind: ErrInvalid, Host: host, Reason: "timeout or scroll beyond the sidecar's limits"}
	}
	body := renderBody{URL: target, TimeoutMs: timeout.Milliseconds(), BlockResources: req.BlockResources}
	if req.WaitForSelector != "" || req.WaitForNetworkIdle {
		body.WaitFor = &waitFor{Selector: req.WaitForSelector, NetworkIdle: req.WaitForNetworkIdle}
	}
	if req.ScrollTimes > 0 {
		body.Scroll = &scroll{Times: req.ScrollTimes, DelayMs: req.ScrollDelay.Milliseconds()}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Page{}, &Error{Kind: ErrInvalid, Host: host, Reason: "request does not encode"}
	}

	ctx, cancel := context.WithTimeout(ctx, timeout+QueueAllowance)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/render", bytes.NewReader(payload))
	if err != nil {
		return Page{}, &Error{Kind: ErrUnavailable, Host: host, Reason: "bad browser fetcher address"}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return Page{}, &Error{Kind: ErrTimeout, Host: host, Reason: "call to the browser fetcher ran out of time"}
		}
		return Page{}, &Error{Kind: ErrUnavailable, Host: host, Reason: "browser fetcher not reachable"}
	}
	defer func() { _ = resp.Body.Close() }()

	var answer renderAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&answer); err != nil {
		if ctx.Err() != nil {
			return Page{}, &Error{Kind: ErrTimeout, Host: host, Reason: "call to the browser fetcher ran out of time"}
		}
		return Page{}, &Error{Kind: ErrUnavailable, Host: host, Reason: fmt.Sprintf("unreadable answer (HTTP %d)", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK {
		return Page{}, &Error{Kind: kindOf(resp.StatusCode, answer.Error), Host: host, Reason: answer.Message}
	}

	page = Page{
		Status:        answer.Status,
		FinalURL:      answer.FinalURL,
		HTML:          answer.HTML,
		SelectorFound: answer.SelectorFound,
		Timings: Timings{
			Queue:      time.Duration(answer.Timings.QueueMs) * time.Millisecond,
			Navigation: time.Duration(answer.Timings.NavigationMs) * time.Millisecond,
			Render:     time.Duration(answer.Timings.RenderMs) * time.Millisecond,
			Total:      time.Duration(answer.Timings.TotalMs) * time.Millisecond,
		},
	}
	if code, reason := Block(page); code != "" {
		return page, &Error{Kind: ErrBlocked, Host: host, Status: page.Status, Reason: reason, Code: code}
	}
	return page, nil
}

// kindOf maps the sidecar's error answers (service/browser/src/server.ts).
func kindOf(status int, code string) error {
	switch code {
	case "invalid_request", "forbidden_address", "payload_too_large", "unsupported_media_type":
		return ErrInvalid
	case "busy", "browser_unavailable":
		return ErrUnavailable
	case "timeout":
		return ErrTimeout
	case "navigation_failed", "page_too_large":
		return ErrFailed
	}
	if status >= 500 {
		return ErrUnavailable
	}
	return ErrFailed
}

func checkURL(raw string) (target, host string, err error) {
	u, perr := url.Parse(raw)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", &Error{Kind: ErrInvalid, Host: "invalid", Reason: "url must be an absolute http or https address"}
	}
	return u.String(), u.Hostname(), nil
}
