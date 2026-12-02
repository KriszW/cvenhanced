//go:build live

package arbeitnow_test

import (
	"context"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/arbeitnow"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// Real requests to the API, paging back 72 hours (opt-in: go test -tags live ./internal/modules/listings/sources/...).
func TestLive(t *testing.T) {
	a := arbeitnow.New()
	res, err := a.Fetch(context.Background(), sourcestest.LiveRequest(a))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Postings) == 0 {
		t.Fatal("no postings")
	}
	for _, p := range res.Postings {
		if p.ExternalID == "" || p.Title == "" || p.URL == "" || p.PostedAt == nil {
			t.Errorf("incomplete posting %s %q %s", p.ExternalID, p.Title, p.URL)
		}
	}
	t.Logf("%d postings, %d failures; newest %q at %v", len(res.Postings), len(res.Failures), res.Postings[0].Title, res.Postings[0].PostedAt)
}
