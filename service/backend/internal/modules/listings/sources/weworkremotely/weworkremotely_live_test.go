//go:build live

package weworkremotely_test

import (
	"context"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/weworkremotely"
)

// One real run: four feed requests (opt-in: go test -tags live ./internal/modules/listings/sources/...).
func TestLive(t *testing.T) {
	a := weworkremotely.New()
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
				t.Logf("%s | %s | %s | %v | scope %+v | %s", p.Company, p.Title, p.EmploymentType, p.PostedAt,
					extract.RemoteScope(p.RemoteText), p.URL)
			}
		}
	}
	t.Logf("%d postings, %d within 72 h, %d failures", len(res.Postings), fresh, len(res.Failures))
}
