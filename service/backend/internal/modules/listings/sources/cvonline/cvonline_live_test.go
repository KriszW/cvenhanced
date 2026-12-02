//go:build live

package cvonline_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/cvonline"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// countingTransport counts the requests that reach the network.
type countingTransport struct{ n atomic.Int64 }

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}

// Real requests to the site, 10 s apart: the search of a one-role profile and the job pages of
// the jobs listed in the last 72 hours (opt-in: go test -tags live -run TestLive
// ./internal/modules/listings/sources/cvonline/). JH_LIVE_OUT=<folder> writes the postings'
// JSON-LD there.
func TestLive(t *testing.T) {
	a := cvonline.New()
	req := sourcestest.LiveRequest(a)
	transport := &countingTransport{}
	req.HTTP = sources.NewClient(sources.ClientOptions{Transport: transport}).For(a.Info())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, err := a.Fetch(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	fresh, shown := 0, 0
	for _, raw := range res.Postings {
		if raw.PostedAt == nil || raw.PostedAt.Before(req.Cutoff) {
			continue
		}
		fresh++
		if dir := os.Getenv("JH_LIVE_OUT"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "cvonline-"+raw.ExternalID+".json"), raw.JSONLD, 0o600)
		}
		p, reason := intake.Prepare(raw)
		if reason != "" {
			t.Errorf("%s: %s", raw.ExternalID, reason)
			continue
		}
		if shown < 5 {
			shown++
			f := p.Fields
			t.Logf("%q at %q, %s, posted %s, mode %s, cities %v, countries %v, tech %v, %s, %s",
				f.Title, f.Company, p.URL, p.PostedAt.Format(time.RFC3339), f.WorkMode, f.Cities, f.Countries,
				f.Tech, f.Seniority, f.EmploymentType)
		}
	}
	t.Logf("%d requests, %d postings fetched, %d within 72 hours, %d failures %v",
		transport.n.Load(), len(res.Postings), fresh, len(res.Failures), res.Failures)
}
