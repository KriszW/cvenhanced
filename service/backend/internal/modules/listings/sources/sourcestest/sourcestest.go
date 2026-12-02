// Package sourcestest helps adapter tests: an HTTP server that answers with recorded fixtures,
// and requests with a polite client that does not wait.
package sourcestest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
)

// Serve answers each request whose path plus query ("/api?page=2") is a key of files with the
// file's content (from the test's testdata/), as JSON; anything else is 404. It counts requests.
func Serve(t *testing.T, files map[string]string) (*httptest.Server, *int) {
	t.Helper()
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		key := r.URL.Path
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		name, ok := files[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // a fixture of the test
		if err != nil {
			t.Errorf("fixture %s: %v", name, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &count
}

// Request is a run's request for adapter a with a client that never waits (no host delay, no
// retries) and the given cut-off.
func Request(a sources.Adapter, cutoff time.Time) sources.Request {
	client := sources.NewClient(sources.ClientOptions{
		HostDelay:  time.Nanosecond,
		MaxRetries: -1,
		Sleep:      func(context.Context, time.Duration) error { return nil },
	})
	return sources.Request{
		Profile:     sources.Profile{Roles: []string{"backend developer"}, Skills: []string{"Go"}},
		HomeCountry: "HU",
		Cutoff:      cutoff,
		HTTP:        client.For(a.Info()),
		Seen:        func(string) bool { return false },
	}
}

// LiveRequest is a run's request against the real source (live tests only): the real polite
// client, a 72-hour cut-off.
func LiveRequest(a sources.Adapter) sources.Request {
	return sources.Request{
		Profile:     sources.Profile{Roles: []string{"backend developer"}, Skills: []string{"Go"}},
		HomeCountry: "HU",
		Cutoff:      time.Now().Add(-72 * time.Hour),
		HTTP:        sources.NewClient(sources.ClientOptions{}).For(a.Info()),
		Seen:        func(string) bool { return false },
	}
}
