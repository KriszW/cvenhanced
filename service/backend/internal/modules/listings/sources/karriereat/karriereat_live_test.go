//go:build live

package karriereat_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/karriereat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// Real requests to the site: the searches of a one-role profile and the job pages of the jobs
// listed in the last 72 hours (opt-in: go test -tags live -run TestLive
// ./internal/modules/listings/sources/karriereat/). JH_LIVE_OUT=<folder> writes the postings'
// JSON-LD there.
func TestLive(t *testing.T) {
	a := karriereat.New()
	req := sourcestest.LiveRequest(a)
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
			_ = os.WriteFile(filepath.Join(dir, "karriereat-"+raw.ExternalID+".json"), raw.JSONLD, 0o600)
		}
		p, reason := intake.Prepare(raw)
		if reason != "" {
			t.Errorf("%s: %s", raw.ExternalID, reason)
			continue
		}
		if shown < 5 {
			shown++
			f := p.Fields
			t.Logf("%q at %q, %s, posted %s, mode %s, cities %v, countries %v, tech %v, %s, %s, salary %s (%s)",
				f.Title, f.Company, p.URL, p.PostedAt.Format(time.RFC3339), f.WorkMode, f.Cities, f.Countries,
				f.Tech, f.Seniority, f.EmploymentType, salary(f.Salary), f.SalaryText)
		}
	}
	t.Logf("%d postings fetched, %d within 72 hours, %d failures %v", len(res.Postings), fresh, len(res.Failures), res.Failures)
}

func salary(s *extract.Salary) string {
	if s == nil || s.Min == nil {
		return fmt.Sprint(s)
	}
	if s.Max == nil {
		return fmt.Sprintf("from %d %s/%s (minor units)", *s.Min, s.Currency, s.Period)
	}
	return fmt.Sprintf("%d-%d %s/%s (minor units)", *s.Min, *s.Max, s.Currency, s.Period)
}
