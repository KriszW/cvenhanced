package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// testKey is a throwaway key; tests check that it never leaves through anything but the header.
const testKey = "sk-test-THROWAWAY-KEY-0123456789"

// seen is one request a stub provider received.
type seen struct {
	Method, Path, RawQuery string
	Header                 http.Header
	Body                   map[string]any
}

// reply is one scripted answer of a stub provider.
type reply struct {
	status int
	header map[string]string
	body   string
	// hang waits until the client gives up (an attempt timeout).
	hang bool
}

// stubServer answers with the replies in order (the last one repeats) and records every request.
type stubServer struct {
	*httptest.Server
	mu      sync.Mutex
	replies []reply
	seen    []seen
}

func newStub(t *testing.T, replies ...reply) *stubServer {
	t.Helper()
	s := &stubServer{replies: replies}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		s.mu.Lock()
		s.seen = append(s.seen, seen{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
		rp := s.replies[min(len(s.seen), len(s.replies))-1]
		s.mu.Unlock()
		if rp.hang {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		for k, v := range rp.header {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rp.status)
		_, _ = io.WriteString(w, rp.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *stubServer) requests() []seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]seen(nil), s.seen...)
}

// sleeps records the gateway's waits instead of waiting.
type sleeps struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (s *sleeps) sleep(_ context.Context, d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waits = append(s.waits, d)
	return nil
}

func (s *sleeps) all() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.waits...)
}

// providerFor builds each real provider against base.
func providerFor(name, base string) Provider {
	client := NewHTTPClient(nil)
	switch name {
	case "openai":
		return newOpenAI(base, "gpt-test", testKey, client)
	case "anthropic":
		return newAnthropic(base, "claude-test", testKey, client)
	default:
		return newGemini(base, "gemini-test", testKey, client)
	}
}

// testOptions has no waits, short attempts and the default retries.
func testOptions(s *sleeps) Options {
	return Options{MaxRetries: 2, Timeout: 2 * time.Second, Sleep: s.sleep, Jitter: func(d time.Duration) time.Duration { return d / 2 }}
}

func path(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[k]
	}
	return cur
}
