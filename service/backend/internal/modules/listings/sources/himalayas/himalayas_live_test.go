//go:build live

package himalayas_test

import (
	"context"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/himalayas"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// One real run for one role, a page or two (opt-in: go test -tags live ./internal/modules/listings/sources/...).
func TestLive(t *testing.T) {
	a := himalayas.New()
	req := sourcestest.LiveRequest(a)
	res, err := a.Fetch(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) == 0 {
		t.Fatal("no postings")
	}
	fresh := 0
	for _, p := range res.Postings {
		if p.ExternalID == "" || p.Title == "" || p.URL == "" || p.PostedAt == nil {
			t.Errorf("incomplete posting %s %q %s", p.ExternalID, p.Title, p.URL)
			continue
		}
		if !p.PostedAt.Before(req.Cutoff) {
			fresh++
			if fresh <= 3 {
				t.Logf("%s | %s | %s | %s | %v | salary %+v | scope %+v | %s", p.Company, p.Title, p.Seniority, p.EmploymentType,
					p.PostedAt, p.Salary, extract.RemoteScope(p.RemoteText).Kind, p.URL)
			}
		}
	}
	t.Logf("%d postings, %d within 72 h, %d failures", len(res.Postings), fresh, len(res.Failures))
}
