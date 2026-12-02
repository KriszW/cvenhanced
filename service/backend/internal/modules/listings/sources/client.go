package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// ProductToken is how the client names itself in its user agent and looks itself up in
// robots.txt files.
const ProductToken = "CVEnhanced"

// DefaultUserAgent identifies the client honestly: the app, that it is a personal tool, and
// where it comes from (D-08: adapters may override it where a site needs another one).
const DefaultUserAgent = ProductToken + "/1.0 (personal job alert tool; +https://github.com/KriszW/cvenhanced)"

// ClientOptions configures the polite client. Zero values take the defaults.
type ClientOptions struct {
	UserAgent string        // default DefaultUserAgent
	Timeout   time.Duration // per request, default 30 s
	// HostDelay is the minimum time between two requests to one host, default 2 s.
	HostDelay time.Duration
	// MaxRetries on 5xx answers and network errors, default 2 (so 3 attempts); negative: none.
	MaxRetries int
	// RetryBase is the first backoff, doubled per retry (with jitter), default 2 s.
	RetryBase time.Duration
	// MaxRetryAfter is the longest Retry-After the client waits for inside a run, default 60 s;
	// a longer one ends the request.
	MaxRetryAfter time.Duration
	// MaxBodyBytes caps a response body, default 10 MiB.
	MaxBodyBytes int64
	// RobotsTTL is how long a robots.txt stays cached, default 12 h.
	RobotsTTL time.Duration
	// Transport is the HTTP transport (tests: an httptest server's).
	Transport http.RoundTripper
	// Browser renders pages for Browse (D-25): the composition root's browserfetch.Fetcher; nil
	// when none is provided.
	Browser browserfetch.Fetcher
	// Now and Sleep are the clock (tests replace them).
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// Client is the one polite HTTP client of every adapter: timeouts, an honest user agent, a
// minimum delay per host, Retry-After honoured, bounded retries with backoff on 5xx, a response
// size cap, a span per outbound request, and the robots.txt check (cached per host) unless the
// adapter declares an exemption (D-24). Client.For scopes it to one adapter.
type Client struct {
	shared    *clientState
	policy    RobotsPolicy
	userAgent string
	hostDelay time.Duration
	source    string
}

type clientState struct {
	opts   ClientOptions
	http   *http.Client
	tracer trace.Tracer

	mu     sync.Mutex
	hosts  map[string]*hostState
	robots map[string]*robotsEntry
}

type hostState struct {
	mu   sync.Mutex // held while one request to the host is in flight
	next time.Time  // earliest start of the next request
}

type robotsEntry struct {
	rules   *robotsRules
	fetched time.Time
}

// NewClient builds the shared client. The scheduler scopes it per adapter with For.
func NewClient(o ClientOptions) *Client {
	if o.UserAgent == "" {
		o.UserAgent = DefaultUserAgent
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.HostDelay <= 0 {
		o.HostDelay = 2 * time.Second
	}
	if o.MaxRetries < 0 {
		o.MaxRetries = 0
	} else if o.MaxRetries == 0 {
		o.MaxRetries = 2
	}
	if o.RetryBase <= 0 {
		o.RetryBase = 2 * time.Second
	}
	if o.MaxRetryAfter <= 0 {
		o.MaxRetryAfter = 60 * time.Second
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = 10 << 20
	}
	if o.RobotsTTL <= 0 {
		o.RobotsTTL = 12 * time.Hour
	}
	if o.Transport == nil {
		o.Transport = http.DefaultTransport
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Sleep == nil {
		o.Sleep = sleep
	}
	s := &clientState{
		opts: o,
		// Redirects are followed (at most 10, the standard client's rule); the robots check
		// covers the first URL only.
		http:   &http.Client{Transport: o.Transport},
		tracer: otel.Tracer("github.com/KriszW/cvenhanced/listings/sources"),
		hosts:  map[string]*hostState{},
		robots: map[string]*robotsEntry{},
	}
	return &Client{shared: s, policy: ObeyRobots, userAgent: o.UserAgent, hostDelay: o.HostDelay}
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// For returns the client scoped to an adapter: its robots policy, user agent and host delay.
func (c *Client) For(info Info) *Client {
	scoped := *c
	scoped.policy = info.Robots
	scoped.source = info.Key
	if info.UserAgent != "" {
		scoped.userAgent = info.UserAgent
	}
	if info.HostDelay > 0 {
		scoped.hostDelay = info.HostDelay
	}
	return &scoped
}

// UserAgent is the user agent the client sends.
func (c *Client) UserAgent() string { return c.userAgent }

// Response is a fetched page or document.
type Response struct {
	URL    string // the final URL, after redirects
	Status int
	Header http.Header
	Body   []byte
}

// RequestOption changes an outgoing request (an Accept header, say).
type RequestOption func(*http.Request)

// WithHeader sets a request header.
func WithHeader(key, value string) RequestOption {
	return func(r *http.Request) { r.Header.Set(key, value) }
}

// Get fetches rawURL politely. A 2xx answer is returned; anything else is a classified *Error:
// 403 and 429 are blocked (no retry), other 4xx failed, 5xx and network errors are retried with
// backoff and end temporary. robots.txt is checked first unless the adapter is exempt.
func (c *Client) Get(ctx context.Context, rawURL string, opts ...RequestOption) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, Failed("bad_url", fmt.Errorf("not an http(s) URL: %q", rawURL))
	}
	if err := c.checkRobots(ctx, u); err != nil {
		return nil, err
	}
	s := c.shared
	var last *Error
	for attempt := 0; attempt <= s.opts.MaxRetries; attempt++ {
		res, retryAfter, err := c.once(ctx, u, attempt, opts)
		if err == nil {
			return res, nil
		}
		last = err
		if err.Kind != KindTemporary || ctx.Err() != nil || attempt == s.opts.MaxRetries {
			break
		}
		wait := s.opts.RetryBase << attempt
		wait += time.Duration(rand.Int64N(int64(wait)/2 + 1)) //nolint:gosec // jitter, not security
		if retryAfter > 0 {
			if retryAfter > s.opts.MaxRetryAfter {
				break
			}
			wait = max(wait, retryAfter)
		}
		if err := s.opts.Sleep(ctx, wait); err != nil {
			return nil, Classify(err)
		}
	}
	return nil, last
}

// once is one attempt: wait for the host's turn, send, read, classify.
func (c *Client) once(ctx context.Context, u *url.URL, attempt int, opts []RequestOption) (*Response, time.Duration, *Error) {
	s := c.shared
	release, err := c.waitTurn(ctx, u.Host)
	if err != nil {
		return nil, 0, Classify(err)
	}
	defer release()

	ctx, span := s.tracer.Start(ctx, "GET "+u.Host, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", http.MethodGet),
			attribute.String("server.address", u.Host),
			attribute.String("url.full", u.String()),
			attribute.String("cvenhanced.source", c.source),
			attribute.Int("http.request.resend_count", attempt),
		))
	defer span.End()

	reqCtx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, Failed("bad_url", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept-Language", "en,hu;q=0.8,de;q=0.7")
	for _, o := range opts {
		o(req)
	}
	res, err := s.http.Do(req)
	if err != nil {
		e := Classify(err)
		span.RecordError(err)
		span.SetStatus(codes.Error, e.Code)
		return nil, 0, e
	}
	defer func() { _ = res.Body.Close() }()
	span.SetAttributes(attribute.Int("http.response.status_code", res.StatusCode))

	body, err := io.ReadAll(io.LimitReader(res.Body, s.opts.MaxBodyBytes+1))
	if err != nil {
		e := Classify(err)
		span.SetStatus(codes.Error, e.Code)
		return nil, 0, e
	}
	if int64(len(body)) > s.opts.MaxBodyBytes {
		span.SetStatus(codes.Error, "too_large")
		return nil, 0, Failed("too_large", fmt.Errorf("body over %d bytes", s.opts.MaxBodyBytes))
	}
	retryAfter := parseRetryAfter(res.Header.Get("Retry-After"), s.opts.Now())
	code := "http_" + strconv.Itoa(res.StatusCode)
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return &Response{URL: res.Request.URL.String(), Status: res.StatusCode, Header: res.Header, Body: body}, 0, nil
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		span.SetStatus(codes.Error, code)
		return nil, 0, Blocked(code, retryAfter, fmt.Errorf("HTTP %d", res.StatusCode))
	case res.StatusCode >= 500:
		span.SetStatus(codes.Error, code)
		return nil, retryAfter, Temporary(code, fmt.Errorf("HTTP %d", res.StatusCode))
	default:
		span.SetStatus(codes.Error, code)
		return nil, 0, Failed(code, fmt.Errorf("HTTP %d", res.StatusCode))
	}
}

// waitTurn holds the host for one request: no two requests to a host at once, and at least the
// host delay between the start of one and the start of the next.
func (c *Client) waitTurn(ctx context.Context, host string) (func(), error) {
	s := c.shared
	s.mu.Lock()
	h := s.hosts[host]
	if h == nil {
		h = &hostState{}
		s.hosts[host] = h
	}
	s.mu.Unlock()

	locked := make(chan struct{})
	go func() { h.mu.Lock(); close(locked) }()
	select {
	case <-locked:
	case <-ctx.Done():
		go func() { <-locked; h.mu.Unlock() }()
		return nil, ctx.Err()
	}
	if wait := h.next.Sub(s.opts.Now()); wait > 0 {
		if err := s.opts.Sleep(ctx, wait); err != nil {
			h.mu.Unlock()
			return nil, err
		}
	}
	return func() {
		h.next = s.opts.Now().Add(c.hostDelay)
		h.mu.Unlock()
	}, nil
}

// parseRetryAfter reads a Retry-After header: seconds or an HTTP date. 0 when absent or bad.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

// Browse renders a page in the browser fetcher sidecar (D-25, browserfetch) with the same rules
// as Get: robots.txt (unless the adapter is exempt) and the per-host delay. Errors come classified:
// a block or captcha page is blocked (the page is not returned), an unavailable sidecar or a
// failed navigation temporary, a refused request failed. Without a browser it returns
// ErrNoBrowser (failed).
func (c *Client) Browse(ctx context.Context, req browserfetch.Request) (*Response, error) {
	s := c.shared
	if s.opts.Browser == nil {
		return nil, Failed("no_browser", ErrNoBrowser)
	}
	u, err := url.Parse(req.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, Failed("bad_url", fmt.Errorf("not an http(s) URL: %q", req.URL))
	}
	if err := c.checkRobots(ctx, u); err != nil {
		return nil, err
	}
	release, err := c.waitTurn(ctx, u.Host)
	if err != nil {
		return nil, Classify(err)
	}
	defer release()
	ctx, span := s.tracer.Start(ctx, "BROWSE "+u.Host, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("server.address", u.Host), attribute.String("url.full", u.String()),
			attribute.String("cvenhanced.source", c.source)))
	defer span.End()
	page, err := s.opts.Browser.Render(ctx, req)
	if err != nil {
		e := classifyBrowser(err, page.Status)
		span.SetStatus(codes.Error, e.Code)
		return nil, e
	}
	span.SetAttributes(attribute.Int("http.response.status_code", page.Status))
	return &Response{URL: page.FinalURL, Status: page.Status, Body: []byte(page.HTML)}, nil
}

func classifyBrowser(err error, status int) *Error {
	var be *browserfetch.Error
	if errors.As(err, &be) && be.Status != 0 {
		status = be.Status
	}
	switch {
	case errors.Is(err, browserfetch.ErrBlocked):
		// The block's own code (a refusing status, or what the page showed: login_wall,
		// challenge, captcha, block_page), never the 200 a sign-in wall answers with.
		code := "browser_blocked"
		switch {
		case be != nil && be.Code != "":
			code = be.Code
		case status != 0 && status != 200:
			code = "http_" + strconv.Itoa(status)
		}
		return Blocked(code, 0, err)
	case errors.Is(err, browserfetch.ErrTimeout):
		return Temporary("timeout", err)
	case errors.Is(err, browserfetch.ErrUnavailable):
		return Temporary("browser_unavailable", err)
	case errors.Is(err, browserfetch.ErrInvalid):
		return Failed("browser_invalid", err)
	case errors.Is(err, browserfetch.ErrFailed):
		return Temporary("browser_failed", err)
	}
	return Classify(err)
}

// checkRobots enforces robots.txt for ObeyRobots adapters.
func (c *Client) checkRobots(ctx context.Context, u *url.URL) error {
	if c.policy != ObeyRobots {
		return nil
	}
	rules, err := c.robotsFor(ctx, u)
	if err != nil {
		return err
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if !rules.allowed(path) {
		return Failed("robots_disallowed", fmt.Errorf("robots.txt of %s disallows %s", u.Host, path))
	}
	return nil
}

func (c *Client) robotsFor(ctx context.Context, u *url.URL) (*robotsRules, error) {
	s := c.shared
	key := u.Scheme + "://" + u.Host
	s.mu.Lock()
	entry := s.robots[key]
	s.mu.Unlock()
	if entry != nil && s.opts.Now().Sub(entry.fetched) < s.opts.RobotsTTL {
		return entry.rules, nil
	}
	robotsURL := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/robots.txt"}
	res, _, ferr := c.once(ctx, robotsURL, 0, nil)
	var rules *robotsRules
	switch {
	case ferr == nil:
		rules = parseRobots(string(res.Body), ProductToken)
	case ferr.Kind == KindFailed && strings.HasPrefix(ferr.Code, "http_4"):
		// No robots.txt (404, 410, other 4xx): no restrictions (RFC 9309 §2.3.1.3).
		rules = parseRobots("", ProductToken)
	case ferr.Kind == KindBlocked:
		return nil, ferr
	default:
		// Unreachable robots.txt (5xx, network): assume complete disallow for now (RFC 9309).
		return nil, Temporary("robots_unavailable", errors.Join(errors.New("robots.txt unreachable"), ferr))
	}
	s.mu.Lock()
	s.robots[key] = &robotsEntry{rules: rules, fetched: s.opts.Now()}
	s.mu.Unlock()
	return rules, nil
}
