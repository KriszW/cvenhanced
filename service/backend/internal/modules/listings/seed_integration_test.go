//go:build integration

package listings_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/feed"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
)

// The test stacks' seed file (infra/homelab/test/listings-seed.sql) fits the schema, is
// idempotent, and its listings are readable through the queries and the feed.
func TestTheSeedFileFitsTheSchema(t *testing.T) {
	sql, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "infra", "homelab", "test", "listings-seed.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	owner := db.Owner(t)
	for range 2 {
		if _, err := owner.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.ListListings(ctx, db.Pool, store.ListFilter{Since: time.Now().Add(-72 * time.Hour)}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 || rows[0].Title != "Senior Go Engineer" || len(rows[0].Postings) != 2 {
		t.Fatalf("%d listings (first %+v)", len(rows), rows[0])
	}
	page, err := feed.New(db.Pool, func(k string) string { return k }).DiscoveredAfter(ctx, "", 50)
	if err != nil || len(page.Items) != 6 || page.Items[0].Seed {
		t.Errorf("feed: %d items, %v", len(page.Items), err)
	}
}
