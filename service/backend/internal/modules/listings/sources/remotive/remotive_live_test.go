//go:build live

package remotive_test

import (
	"context"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/remotive"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/sourcestest"
)

// One real request to the API (opt-in: go test -tags live ./internal/modules/listings/sources/...).
// Remotive asks for at most four requests a day: run it rarely.
func TestLive(t *testing.T) {
	a := remotive.New()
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
