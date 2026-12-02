//go:build live

package profession_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/profession"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
)

// Real renders through a browser fetcher sidecar at JH_BROWSER_URL (for instance the one
// service/browser/scripts/live-check.sh starts): the searches of a small profile and the job
// pages of the postings of the last 72 hours (opt-in: go test -tags live ./internal/modules/listings/sources/...).
func TestLive(t *testing.T) {
	base := os.Getenv("JH_BROWSER_URL")
	if base == "" {
		t.Skip("JH_BROWSER_URL is not set: no browser fetcher sidecar to render with")
	}
	a := profession.New()
	req := sources.Request{
		Profile:     sources.Profile{Roles: []string{"backend developer"}, Skills: []string{"Go"}},
		HomeCountry: "HU",
		Cutoff:      time.Now().Add(-72 * time.Hour),
		HTTP:        sources.NewClient(sources.ClientOptions{Browser: browserfetch.New(base, nil)}).For(a.Info()),
		Seen:        func(string) bool { return false },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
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
		p, reason := intake.Prepare(raw)
		if reason != "" {
			t.Errorf("%s: %s", raw.ExternalID, reason)
			continue
		}
		if shown < 3 {
			shown++
			f := p.Fields
			t.Logf("%q at %q, %s, posted %s, mode %s, cities %v, countries %v, remote %+v, tech %v, %s, %s, salary %s (%s)",
				f.Title, f.Company, p.URL, p.PostedAt.Format(time.RFC3339), f.WorkMode, f.Cities, f.Countries, f.RemoteScope,
				f.Tech, f.Seniority, f.EmploymentType, salary(f.Salary), f.SalaryText)
		}
	}
	t.Logf("%d postings fetched, %d within 72 hours, %d failures %v", len(res.Postings), fresh, len(res.Failures), res.Failures)
}

func salary(s *extract.Salary) string {
	if s == nil || s.Min == nil || s.Max == nil {
		return fmt.Sprint(s)
	}
	return fmt.Sprintf("%d-%d %s/%s (minor units)", *s.Min, *s.Max, s.Currency, s.Period)
}
