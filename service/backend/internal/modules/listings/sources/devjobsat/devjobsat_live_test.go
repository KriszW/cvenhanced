//go:build live

package devjobsat_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/devjobsat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// Real requests to the site: the list pages of a small profile and the job pages of the jobs
// refreshed in the last 72 hours (opt-in: go test -tags live ./internal/modules/listings/sources/...).
func TestLive(t *testing.T) {
	a := devjobsat.New()
	req := sourcestest.LiveRequest(a)
	// The site has no backend-developer page; software-engineer is one of its profession pages.
	req.Profile.Roles = []string{"software engineer"}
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
