package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch/browserfetchtest"
)

// fakeClock is the client's clock in tests: Sleep advances it instead of waiting.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sleeps = append(f.sleeps, d)
	f.now = f.now.Add(d)
	return nil
}

type site struct {
	*httptest.Server
	robots     atomic.Int32
	hits       atomic.Int32
	lastUA     atomic.Value
	robotsBody string
	robotsCode int
	handler    func(w http.ResponseWriter, r *http.Request, n int32)
}

func newSite(t *testing.T, robotsCode int, robotsBody string, handler func(w http.ResponseWriter, r *http.Request, n int32)) *site {
	s := &site{robotsBody: robotsBody, robotsCode: robotsCode, handler: handler}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.lastUA.Store(r.UserAgent())
		if r.URL.Path == "/robots.txt" {
			s.robots.Add(1)
			w.WriteHeader(s.robotsCode)
			_, _ = w.Write([]byte(s.robotsBody))
			return
		}
		s.handler(w, r, s.hits.Add(1))
	}))
	t.Cleanup(s.Close)
	return s
}

func newTestClient(clock *fakeClock, o ClientOptions) *Client {
	o.Now, o.Sleep = clock.Now, clock.Sleep
	return NewClient(o)
}

func ok(w http.ResponseWriter, _ *http.Request, _ int32) { _, _ = w.Write([]byte("hello")) }

func kindOf(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v is not classified", err)
	}
	return e
}

func TestUserAgentIsHonestAndAdaptersMayOverride(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", ok)
	c := newTestClient(clock, ClientOptions{})
	if _, err := c.Get(context.Background(), s.URL+"/a"); err != nil {
		t.Fatal(err)
	}
	if ua := s.lastUA.Load().(string); !strings.HasPrefix(ua, "CVEnhanced/") {
		t.Errorf("user agent %q does not name the app", ua)
	}
	custom := c.For(Info{Key: "x", UserAgent: "Mozilla/5.0 (compatible; CVEnhanced)"})
	if _, err := custom.Get(context.Background(), s.URL+"/b"); err != nil {
		t.Fatal(err)
	}
	if ua := s.lastUA.Load().(string); ua != "Mozilla/5.0 (compatible; CVEnhanced)" {
		t.Errorf("override ignored: %q", ua)
	}
}

func TestRobotsTxtIsObeyedAndCached(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 200, "User-agent: *\nDisallow: /private\nAllow: /private/open\n", ok)
	c := newTestClient(clock, ClientOptions{}).For(Info{Key: "html", Robots: ObeyRobots})
	ctx := context.Background()
	if _, err := c.Get(ctx, s.URL+"/jobs"); err != nil {
		t.Fatalf("allowed path refused: %v", err)
	}
	_, err := c.Get(ctx, s.URL+"/private/x")
	if e := kindOf(t, err); e.Kind != KindFailed || e.Code != "robots_disallowed" {
		t.Errorf("disallowed path: %v", err)
	}
	if _, err := c.Get(ctx, s.URL+"/private/open/1"); err != nil {
		t.Errorf("the longer Allow lost: %v", err)
	}
	if n := s.robots.Load(); n != 1 {
		t.Errorf("robots.txt fetched %d times, want once (cached)", n)
	}
	if n := s.hits.Load(); n != 2 {
		t.Errorf("%d page requests, want 2 (the disallowed one never sent)", n)
	}
	clock.now = clock.now.Add(13 * time.Hour)
	if _, err := c.Get(ctx, s.URL+"/jobs"); err != nil {
		t.Fatal(err)
	}
	if n := s.robots.Load(); n != 2 {
		t.Errorf("robots.txt fetched %d times after the cache expired, want 2", n)
	}
}

func TestDocumentedAPIsSkipRobotsTxt(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 200, "User-agent: *\nDisallow: /api/\n", ok)
	c := newTestClient(clock, ClientOptions{}).For(Info{Key: "api", Robots: DocumentedAPI})
	if _, err := c.Get(context.Background(), s.URL+"/api/jobs"); err != nil {
		t.Fatalf("documented API refused: %v", err)
	}
	if n := s.robots.Load(); n != 0 {
		t.Errorf("robots.txt fetched %d times for an exempt adapter", n)
	}
}

func TestRobotsTxtMissingOrUnreachable(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	missing := newSite(t, 404, "", ok)
	c := newTestClient(clock, ClientOptions{MaxRetries: -1})
	if _, err := c.Get(context.Background(), missing.URL+"/x"); err != nil {
		t.Errorf("no robots.txt should allow: %v", err)
	}
	broken := newSite(t, 503, "", ok)
	_, err := c.Get(context.Background(), broken.URL+"/x")
	if e := kindOf(t, err); e.Kind != KindTemporary || e.Code != "robots_unavailable" {
		t.Errorf("unreachable robots.txt: %v", err)
	}
	if broken.hits.Load() != 0 {
		t.Error("a page was fetched although robots.txt was unreachable")
	}
}

func TestBlockedAnswersAreNotRetried(t *testing.T) {
	for _, tt := range []struct {
		status     int
		retryAfter string
		want       time.Duration
	}{
		{http.StatusTooManyRequests, "120", 120 * time.Second},
		{http.StatusForbidden, "", 0},
	} {
		clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
		s := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, _ int32) {
			if tt.retryAfter != "" {
				w.Header().Set("Retry-After", tt.retryAfter)
			}
			w.WriteHeader(tt.status)
		})
		c := newTestClient(clock, ClientOptions{})
		_, err := c.Get(context.Background(), s.URL+"/x")
		e := kindOf(t, err)
		if e.Kind != KindBlocked || e.RetryAfter != tt.want || e.Code != "http_"+strconv.Itoa(tt.status) {
			t.Errorf("HTTP %d: %+v", tt.status, e)
		}
		if n := s.hits.Load(); n != 1 {
			t.Errorf("HTTP %d: %d requests, want 1", tt.status, n)
		}
	}
}

func TestServerErrorsAreRetriedWithBackoff(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, n int32) {
		if n == 1 {
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestClient(clock, ClientOptions{RetryBase: time.Second, HostDelay: time.Millisecond})
	res, err := c.Get(context.Background(), s.URL+"/x")
	if err != nil || string(res.Body) != "ok" {
		t.Fatalf("got %v, %v", res, err)
	}
	waited := false
	for _, d := range clock.sleeps {
		if d >= 5*time.Second {
			waited = true
		}
	}
	if !waited {
		t.Errorf("Retry-After 5 s not honoured: slept %v", clock.sleeps)
	}

	clock2 := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	down := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, _ int32) { w.WriteHeader(500) })
	_, err = newTestClient(clock2, ClientOptions{MaxRetries: 2}).Get(context.Background(), down.URL+"/x")
	if e := kindOf(t, err); e.Kind != KindTemporary || e.Code != "http_500" {
		t.Errorf("got %+v", e)
	}
	if n := down.hits.Load(); n != 3 {
		t.Errorf("%d attempts, want 3", n)
	}
}

func TestLongRetryAfterEndsTheRequest(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, _ int32) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	_, err := newTestClient(clock, ClientOptions{}).Get(context.Background(), s.URL+"/x")
	if e := kindOf(t, err); e.Kind != KindTemporary {
		t.Errorf("got %+v", e)
	}
	if n := s.hits.Load(); n != 1 {
		t.Errorf("%d attempts; a Retry-After of an hour is not waited for inside a run", n)
	}
}

func TestOtherClientErrorsFail(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, _ int32) { w.WriteHeader(http.StatusNotFound) })
	_, err := newTestClient(clock, ClientOptions{}).Get(context.Background(), s.URL+"/gone")
	if e := kindOf(t, err); e.Kind != KindFailed || e.Code != "http_404" {
		t.Errorf("got %+v", e)
	}
	if n := s.hits.Load(); n != 1 {
		t.Errorf("%d attempts, want 1", n)
	}
}

func TestResponseSizeIsCapped(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", func(w http.ResponseWriter, _ *http.Request, _ int32) {
		_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
	})
	_, err := newTestClient(clock, ClientOptions{MaxBodyBytes: 1024}).Get(context.Background(), s.URL+"/big")
	if e := kindOf(t, err); e.Kind != KindFailed || e.Code != "too_large" {
		t.Errorf("got %+v", e)
	}
}

func TestHostDelayBetweenRequests(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 404, "", ok)
	c := newTestClient(clock, ClientOptions{}).For(Info{Key: "slow", Robots: DocumentedAPI, HostDelay: 5 * time.Second})
	for range 3 {
		if _, err := c.Get(context.Background(), s.URL+"/x"); err != nil {
			t.Fatal(err)
		}
	}
	var total time.Duration
	for _, d := range clock.sleeps {
		total += d
	}
	if total < 10*time.Second {
		t.Errorf("three requests waited %v in total, want at least two host delays (10 s)", total)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Duration{
		"":                              0,
		"30":                            30 * time.Second,
		"-1":                            0,
		"Sat, 28 Nov 2026 10:02:00 GMT": 2 * time.Minute,
		"Sat, 28 Nov 2026 09:00:00 GMT": 0,
		"soon":                          0,
	} {
		if got := parseRetryAfter(v, now); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestBrowse(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1_800_000_000, 0)}
	s := newSite(t, 200, "User-agent: *\nDisallow: /secret\n", ok)
	if _, err := newTestClient(clock, ClientOptions{}).Browse(context.Background(), browserfetch.Request{URL: s.URL + "/x"}); !errors.Is(err, ErrNoBrowser) {
		t.Errorf("without a browser: %v", err)
	}
	b := browserfetchtest.New().
		Page(s.URL+"/jobs", browserfetch.Page{HTML: "<html>rendered</html>"}).
		Error(s.URL+"/blocked", &browserfetch.Error{Kind: browserfetch.ErrBlocked, Status: 429}).
		Error(s.URL+"/down", &browserfetch.Error{Kind: browserfetch.ErrUnavailable}).
		Page(s.URL+"/wall", browserfetch.Page{FinalURL: s.URL + "/authwall?trk=guest", HTML: "<title>Sign in</title>"})
	c := newTestClient(clock, ClientOptions{Browser: b})
	res, err := c.Browse(context.Background(), browserfetch.Request{URL: s.URL + "/jobs"})
	if err != nil || !strings.Contains(string(res.Body), "rendered") || res.Status != 200 {
		t.Fatalf("got %v, %v", res, err)
	}
	if _, err := c.Browse(context.Background(), browserfetch.Request{URL: s.URL + "/secret"}); kindOf(t, err).Code != "robots_disallowed" {
		t.Errorf("robots.txt not applied to the browser: %v", err)
	}
	if e := kindOf(t, func() error {
		_, err := c.Browse(context.Background(), browserfetch.Request{URL: s.URL + "/blocked"})
		return err
	}()); e.Kind != KindBlocked || e.Code != "http_429" {
		t.Errorf("blocked page: %+v", e)
	}
	// A sign-in wall answers 200: the code says what it was, not the status.
	if e := kindOf(t, func() error {
		_, err := c.Browse(context.Background(), browserfetch.Request{URL: s.URL + "/wall"})
		return err
	}()); e.Kind != KindBlocked || e.Code != browserfetch.BlockLoginWall {
		t.Errorf("sign-in wall: %+v", e)
	}
	if e := kindOf(t, func() error {
		_, err := c.Browse(context.Background(), browserfetch.Request{URL: s.URL + "/down"})
		return err
	}()); e.Kind != KindTemporary {
		t.Errorf("sidecar down: %+v", e)
	}
	if n := len(b.Requests()); n != 4 {
		t.Errorf("browser called %d times, want 4 (never for a disallowed page)", n)
	}
}
func TestParseRobots(t *testing.T) {
	body := `
# comment
User-agent: Googlebot
Disallow: /

User-agent: cvenhanced
User-agent: otherbot
Disallow: /search
Allow: /search/about$

User-agent: *
Disallow: /api/
Disallow: /*?sort=
`
	mine := parseRobots(body, ProductToken)
	for path, want := range map[string]bool{
		"/":              true,
		"/api/jobs":      true, // our own group has no /api/ rule
		"/search":        false,
		"/search/x":      false,
		"/search/about":  true,
		"/search/about2": false,
		"/robots.txt":    true,
	} {
		if got := mine.allowed(path); got != want {
			t.Errorf("our group: allowed(%q) = %v, want %v", path, got, want)
		}
	}
	star := parseRobots(body, "SomeoneElse")
	for path, want := range map[string]bool{
		"/jobs":         true,
		"/api/jobs":     false,
		"/jobs?sort=a":  false,
		"/jobs?page=2":  true,
		"/search/about": true,
	} {
		if got := star.allowed(path); got != want {
			t.Errorf("* group: allowed(%q) = %v, want %v", path, got, want)
		}
	}
	if !parseRobots("User-agent: *\nDisallow:\n", ProductToken).allowed("/anything") {
		t.Error("an empty Disallow allows everything")
	}
}

func TestMatchRobots(t *testing.T) {
	for _, tt := range []struct {
		pattern, path string
		want          bool
	}{
		{"/fish", "/fish.html", true},
		{"/fish", "/Fish", false},
		{"/fish*.php", "/fish/salmon.php", true},
		{"/*.php$", "/index.php", true},
		{"/*.php$", "/index.php?x", false},
		{"/fish$", "/fish", true},
		{"/fish$", "/fishes", false},
		{"/*search=", "/jobs?search=go", true},
	} {
		if got := matchRobots(tt.pattern, tt.path); got != tt.want {
			t.Errorf("matchRobots(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

func TestClassify(t *testing.T) {
	if e := Classify(context.DeadlineExceeded); e.Code != "timeout" || e.Kind != KindTemporary {
		t.Errorf("deadline: %+v", e)
	}
	b := Blocked("captcha", 0, nil)
	if Classify(b) != b {
		t.Error("a classified error was changed")
	}
	if e := Classify(errors.New("boom")); e.Code != "internal" {
		t.Errorf("unknown: %+v", e)
	}
}
