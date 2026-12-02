//go:build live

package linkedin_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/linkedin"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
)

// logged logs what LinkedIn answered each plain request.
type logged struct{ t *testing.T }

func (l logged) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		l.t.Logf("plain %s: %v", r.URL, err)
		return res, err
	}
	l.t.Logf("plain %s: HTTP %d", r.URL, res.StatusCode)
	return res, nil
}

// recorder keeps every rendered page in a folder, for fixtures, and logs what the sidecar got.
type recorder struct {
	f   browserfetch.Fetcher
	dir string
	t   *testing.T
}

func (r recorder) Render(ctx context.Context, req browserfetch.Request) (browserfetch.Page, error) {
	page, err := r.f.Render(ctx, req)
	r.t.Logf("browser %s: HTTP %d, error %v", req.URL, page.Status, err)
	if r.dir != "" && page.HTML != "" {
		u, _ := url.Parse(req.URL)
		name := "job-" + path.Base(u.Path)
		if q := u.Query(); q.Get("keywords") != "" {
			name = "search-" + strings.ReplaceAll(strings.ToLower(q.Get("location")), " ", "-") + "-" + q.Get("start")
		}
		_ = os.MkdirAll(r.dir, 0o755)
		_ = os.WriteFile(filepath.Join(r.dir, name+".html"), []byte(page.HTML), 0o644)
	}
	return page, err
}

// One real run for one role, at most 4 requests (two searches, two job pages; opt-in, at most once
// a day). JH_LINKEDIN_FETCH is the fetch mode (default auto: plain HTTP, the sidecar once
// blocked); auto without JH_BROWSER_URL has no fallback, browser needs it:
//
//	[JH_LINKEDIN_FETCH=auto|http|browser] [JH_BROWSER_URL=http://127.0.0.1:<port>] [JH_LIVE_OUT=<folder>] go test -tags live -run TestLive ./internal/modules/listings/sources/linkedin/
func TestLive(t *testing.T) {
	mode, err := linkedin.ParseFetchMode(os.Getenv("JH_LINKEDIN_FETCH"))
	if err != nil {
		t.Fatal(err)
	}
	base := os.Getenv("JH_BROWSER_URL")
	if base == "" && mode == linkedin.FetchBrowser {
		t.Skip("JH_BROWSER_URL is not set")
	}
	a := linkedin.NewWith(linkedin.Options{Fetch: mode, MaxRequests: 4})
	opts := sources.ClientOptions{Transport: logged{t: t}}
	if base != "" {
		opts.Browser = recorder{f: browserfetch.New(base, nil), dir: os.Getenv("JH_LIVE_OUT"), t: t}
	}
	client := sources.NewClient(opts)
	req := sources.Request{
		Profile:     sources.Profile{Roles: []string{"backend developer"}},
		HomeCountry: "HU",
		Cutoff:      time.Now().Add(-72 * time.Hour),
		HTTP:        client.For(a.Info()),
		Seen:        func(string) bool { return false },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	start := time.Now()
	res, err := a.Fetch(ctx, req)
	t.Logf("took %s, error %v", time.Since(start).Round(time.Second), err)
	if err != nil && len(res.Postings) == 0 {
		t.Fatal(err)
	}
	fresh := 0
	for i, p := range res.Postings {
		if p.PostedAt != nil && !p.PostedAt.Before(req.Cutoff) {
			fresh++
		}
		if i < 3 {
			desc := extract.Text(p.Description, true)
			t.Logf("%s | %s | %s | posted %v | %s/%s | mode %s | tech %v | %s", p.Company, p.Title, p.LocationText, p.PostedAt,
				p.Seniority, p.EmploymentType, extract.DetectWorkMode(p.WorkMode, p.Title, p.LocationText, desc),
				extract.TechStack(p.Tags, p.Title, desc), p.URL)
		}
	}
	t.Logf("%d postings with job pages, %d within 72 h, %d failures", len(res.Postings), fresh, len(res.Failures))
}
