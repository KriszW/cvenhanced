// Package browserfetchtest has a fake browserfetch.Fetcher for adapter tests: it answers from
// recorded pages (testdata) and records what was asked.
package browserfetchtest

import (
	"context"
	"net/url"
	"os"
	"sync"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
)

// Fake answers Render from Pages or Errors by exact URL; an unknown URL fails with
// browserfetch.ErrFailed. Safe for concurrent use.
type Fake struct {
	mu       sync.Mutex
	pages    map[string]browserfetch.Page
	errs     map[string]error
	requests []browserfetch.Request
}

var _ browserfetch.Fetcher = (*Fake)(nil)

// New returns an empty Fake.
func New() *Fake {
	return &Fake{pages: map[string]browserfetch.Page{}, errs: map[string]error{}}
}

// Page makes Render(rawURL) return page (FinalURL defaults to rawURL, Status to 200). Like the
// real client, a page that counts as blocked (browserfetch.Block) comes with ErrBlocked and its code.
func (f *Fake) Page(rawURL string, page browserfetch.Page) *Fake {
	if page.FinalURL == "" {
		page.FinalURL = rawURL
	}
	if page.Status == 0 {
		page.Status = 200
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages[rawURL] = page
	return f
}

// File makes Render(rawURL) return the HTML in path (a recorded page under testdata/), status 200.
func (f *Fake) File(t testing.TB, rawURL, path string) *Fake {
	t.Helper()
	html, err := os.ReadFile(path) //nolint:gosec // test helper reads recorded fixtures under testdata/
	if err != nil {
		t.Fatalf("browserfetchtest: %v", err)
	}
	return f.Page(rawURL, browserfetch.Page{HTML: string(html)})
}

// Error makes Render(rawURL) fail with err (e.g. a *browserfetch.Error with Kind ErrUnavailable).
func (f *Fake) Error(rawURL string, err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[rawURL] = err
	return f
}

// Requests returns every request Render received, in order.
func (f *Fake) Requests() []browserfetch.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]browserfetch.Request(nil), f.requests...)
}

// Render implements browserfetch.Fetcher.
func (f *Fake) Render(ctx context.Context, req browserfetch.Request) (browserfetch.Page, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	page, hasPage := f.pages[req.URL]
	err := f.errs[req.URL]
	f.mu.Unlock()

	host := ""
	if u, perr := url.Parse(req.URL); perr == nil {
		host = u.Hostname()
	}
	if cerr := ctx.Err(); cerr != nil {
		return browserfetch.Page{}, &browserfetch.Error{Kind: browserfetch.ErrTimeout, Host: host, Reason: cerr.Error()}
	}
	if err != nil {
		return browserfetch.Page{}, err
	}
	if !hasPage {
		return browserfetch.Page{}, &browserfetch.Error{Kind: browserfetch.ErrFailed, Host: host, Reason: "no fake page for this URL"}
	}
	if code, reason := browserfetch.Block(page); code != "" {
		return page, &browserfetch.Error{Kind: browserfetch.ErrBlocked, Host: host, Status: page.Status, Reason: reason, Code: code}
	}
	return page, nil
}
