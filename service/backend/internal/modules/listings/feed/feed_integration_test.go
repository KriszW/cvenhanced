//go:build integration

package feed_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/feed"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/intake"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/profile"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var t0 = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func setup(t *testing.T) (*dbtest.DB, *feed.Feed) {
	t.Helper()
	db := dbtest.New(t, listings.Migrations())
	if err := store.EnsureSources(context.Background(), db.Pool, []store.SourceDefault{{Key: "one", IntervalMinutes: 30},
		{Key: "two", IntervalMinutes: 30}}, t0); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"one": "Source One", "two": "Source Two"}
	return db, feed.New(db.Pool, func(k string) string { return names[k] })
}

func prepared(t *testing.T, raw sources.RawPosting) intake.Prepared {
	t.Helper()
	p, reason := intake.Prepare(raw)
	if reason != "" {
		t.Fatal(reason)
	}
	return p
}

func raw(id, title string) sources.RawPosting {
	posted := t0.Add(-time.Hour)
	return sources.RawPosting{ExternalID: id, URL: "https://jobs.example/" + id, Title: title, Company: "Acme " + id,
		PostedAt: &posted, LocationText: "Sopron, Hungary", Description: "Go and Kubernetes", SalaryText: "€60k–80k"}
}

// write runs one intake transaction the way the scheduler does: the listings, then the feed
// clock as the last statement.
func write(ctx context.Context, tx pgx.Tx, source string, seed bool, postings ...intake.Prepared) error {
	_, ids, err := intake.Write(ctx, tx, intake.Run{Source: source, StartedAt: t0, Seed: seed}, postings, newID)
	if err != nil {
		return err
	}
	return store.AssignFeedSeq(ctx, tx, ids)
}

func titles(p feed.Page) []string {
	var out []string
	for _, it := range p.Items {
		out = append(out, it.Title)
	}
	return out
}

// A listing whose transaction started (and was discovered) first but commits last is still
// delivered: the feed's positions follow commit order, so a reader that already moved past the
// other listing does not skip it.
func TestTheFeedNeverSkipsALateCommit(t *testing.T) {
	db, f := setup(t)
	ctx := context.Background()

	slow, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slow.Rollback(ctx) }()
	// The slow run inserts its listing first ...
	if _, ids, err := intake.Write(ctx, slow, intake.Run{Source: "one", StartedAt: t0}, []intake.Prepared{prepared(t, raw("s1", "Slow Job"))}, newID); err != nil || len(ids) != 1 {
		t.Fatalf("slow write: %v %v", ids, err)
	} else {
		// ... a quick run inserts and commits meanwhile ...
		quick, err := db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := write(ctx, quick, "two", false, prepared(t, raw("q1", "Quick Job"))); err != nil {
			t.Fatal(err)
		}
		if err := quick.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		// ... and the reader moves past the quick one.
		page, err := f.DiscoveredAfter(ctx, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(page); len(got) != 1 || got[0] != "Quick Job" {
			t.Fatalf("first read %v, want [Quick Job]", got)
		}
		cursor := page.Cursor
		// The slow run takes its feed position last and commits.
		if err := store.AssignFeedSeq(ctx, slow, ids); err != nil {
			t.Fatal(err)
		}
		if err := slow.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		page, err = f.DiscoveredAfter(ctx, cursor, 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(page); len(got) != 1 || got[0] != "Slow Job" {
			t.Errorf("second read %v, want [Slow Job]: a late commit was skipped", got)
		}
	}
}

// While one intake transaction holds the feed clock, another waits for it, so positions are
// handed out in commit order.
func TestTheFeedClockFollowsCommitOrder(t *testing.T) {
	db, f := setup(t)
	ctx := context.Background()
	first, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := write(ctx, first, "one", false, prepared(t, raw("a", "First"))); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		second, err := db.Pool.Begin(ctx)
		if err != nil {
			done <- err
			return
		}
		if err := write(ctx, second, "two", false, prepared(t, raw("b", "Second"))); err != nil {
			_ = second.Rollback(ctx)
			done <- err
			return
		}
		done <- second.Commit(ctx)
	}()
	select {
	case err := <-done:
		t.Fatalf("the second transaction finished while the first held the clock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if page, _ := f.DiscoveredAfter(ctx, "", 10); len(page.Items) != 0 {
		t.Fatalf("uncommitted listings visible: %v", titles(page))
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	page, err := f.DiscoveredAfter(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(page); len(got) != 2 || got[0] != "First" || got[1] != "Second" {
		t.Errorf("order %v, want [First Second]", got)
	}
}

func TestFeedItemsAndPaging(t *testing.T) {
	db, f := setup(t)
	ctx := context.Background()
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	remote := raw("r", "Remote Go Engineer")
	remote.RemoteText, remote.WorkMode = "EMEA", "remote"
	if err := write(ctx, tx, "one", true, prepared(t, raw("x", "Seeded Job")), prepared(t, remote)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, _ = db.Pool.Begin(ctx)
	if err := write(ctx, tx, "two", false, prepared(t, raw("y", "New Job"))); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	page, err := f.DiscoveredAfter(ctx, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || !page.Items[0].Seed || !page.Items[1].Seed {
		t.Fatalf("first page %v (seed flags %v %v)", titles(page), page.Items[0].Seed, page.Items[1].Seed)
	}
	var r feed.Item
	for _, it := range page.Items {
		if it.Title == "Remote Go Engineer" {
			r = it
		}
	}
	if r.WorkMode != "remote" || r.RemoteScope.Kind != geo.ScopeRegions || !geo.ScopeAllows(r.RemoteScope, "HU") ||
		len(r.Sources) != 1 || r.Sources[0].Name != "Source One" || r.Sources[0].URL != "https://jobs.example/r" ||
		r.Salary == nil || *r.Salary.Min != 6_000_000 || r.Salary.Currency != "EUR" || len(r.Tech) == 0 || r.Tech[0] != "Go" ||
		len(r.Cities) != 1 || r.Cities[0].Name != "Sopron" || r.Cities[0].Point == nil || r.PostedAt.IsZero() || r.Company != "Acme r" {
		t.Errorf("item %+v", r)
	}
	next, err := f.DiscoveredAfter(ctx, page.Cursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(next); len(got) != 1 || got[0] != "New Job" || next.Items[0].Seed {
		t.Errorf("second page %v", got)
	}
	empty, err := f.DiscoveredAfter(ctx, next.Cursor, 2)
	if err != nil || len(empty.Items) != 0 || empty.Cursor != next.Cursor {
		t.Errorf("past the end: %v %q %v", titles(empty), empty.Cursor, err)
	}
	if _, err := f.DiscoveredAfter(ctx, "not-a-cursor", 2); !errors.Is(err, feed.ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
}

func TestSearchProfileContract(t *testing.T) {
	db, f := setup(t)
	ctx := context.Background()
	if err := profile.Seed(ctx, db.Pool, []string{"golang", "backend developer", "Golang", " "}, t0); err != nil {
		t.Fatal(err)
	}
	terms, err := f.SearchProfile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []feed.Term{{Term: "golang", Kind: "skill"}, {Term: "backend developer", Kind: "role"}}
	if len(terms) != len(want) || terms[0] != want[0] || terms[1] != want[1] {
		t.Errorf("terms %v, want %v", terms, want)
	}
	// A stored profile is never seeded again, even an empty one the user saved.
	tx, _ := db.Pool.Begin(ctx)
	if err := store.ReplaceSearchTerms(ctx, tx, nil, t0); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := profile.Seed(ctx, db.Pool, []string{"golang"}, t0); err != nil {
		t.Fatal(err)
	}
	if terms, _ := f.SearchProfile(ctx); len(terms) != 0 {
		t.Errorf("an empty saved profile was seeded again: %v", terms)
	}
}
