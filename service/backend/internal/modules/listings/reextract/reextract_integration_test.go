//go:build integration

package reextract_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/reextract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

var t0 = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

// Stored listings are re-extracted in batches; the stored source data and the times stay, and a
// second run changes nothing.
func TestRunReextractsStoredListings(t *testing.T) {
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	if err := store.EnsureSources(ctx, db.Pool, []store.SourceDefault{{Key: "one", IntervalMinutes: 30}}, t0); err != nil {
		t.Fatal(err)
	}
	old := stored()
	old.Title, old.Company, old.TitleKey, old.CompanyKey = "Chef de projet Senior", "Acme", "chef de projet", "acme"
	old.PostedAt = t0.Add(-10 * 24 * time.Hour)
	fresh := old
	fresh.Title, fresh.TitleKey = "Chef de projet", "chef de projet 2"
	fresh.PostedAt = t0.Add(-time.Hour)
	clean := store.ListingFields{Title: "Platform Engineer", Company: "Acme", TitleKey: "platform engineer", CompanyKey: "acme",
		Description: "Kubernetes and Docker.", WorkMode: extract.Remote, Seniority: extract.SeniorityUnknown,
		EmploymentType: extract.EmploymentUnknown, Tech: []string{"Kubernetes", "Docker"}, PostedAt: t0.Add(-2 * time.Hour)}
	ids := map[string]uuid.UUID{"old": uuid.Must(uuid.NewV7()), "fresh": uuid.Must(uuid.NewV7()), "clean": uuid.Must(uuid.NewV7())}
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		for name, f := range map[string]store.ListingFields{"old": old, "fresh": fresh, "clean": clean} {
			if err := store.InsertListing(ctx, tx, ids[name], "one", f, t0, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// One listing per transaction: the batches carry on after each other.
	counts, err := reextract.Run(ctx, db.Pool, reextract.Options{Batch: 1}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Run("all", func(t *testing.T) {
		if counts.Read != 3 || counts.Changed != 2 || counts.Fields["tech"] != 2 || counts.Fields["salary"] != 2 {
			t.Errorf("counts %+v", counts)
		}
		got, err := store.GetListing(ctx, db.Pool, ids["old"], "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Tech, []string{"Kotlin"}) || got.Salary == nil || got.EmploymentType != extract.FullTime ||
			got.WorkMode != extract.Onsite || len(got.Cities) != 1 {
			t.Errorf("old listing %+v", got.ListingFields)
		}
		if got.Title != old.Title || got.Description != old.Description || got.TitleKey != old.TitleKey ||
			!got.PostedAt.Equal(old.PostedAt) || !got.DiscoveredAt.Equal(t0) {
			t.Error("source data or times changed")
		}
	})
	t.Run("again changes nothing", func(t *testing.T) {
		again, err := reextract.Run(ctx, db.Pool, reextract.Options{}, zap.NewNop())
		if err != nil {
			t.Fatal(err)
		}
		if again.Read != 3 || again.Changed != 0 {
			t.Errorf("second run %+v", again)
		}
	})
}

// --since reads only the listings posted within the window.
func TestRunSince(t *testing.T) {
	db := dbtest.New(t, listings.Migrations())
	ctx := context.Background()
	if err := store.EnsureSources(ctx, db.Pool, []store.SourceDefault{{Key: "one", IntervalMinutes: 30}}, t0); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ids := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		for i, age := range []time.Duration{time.Hour, 10 * 24 * time.Hour} {
			f := stored()
			f.Title, f.Company, f.TitleKey, f.CompanyKey = "Chef de projet", "Acme", "t"+ids[i].String(), "acme"
			f.PostedAt = now.Add(-age)
			if err := store.InsertListing(ctx, tx, ids[i], "one", f, now, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	counts, err := reextract.Run(ctx, db.Pool, reextract.Options{Since: now.Add(-72 * time.Hour)}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	if counts.Read != 1 || counts.Changed != 1 {
		t.Errorf("counts %+v", counts)
	}
	older, err := store.GetListing(ctx, db.Pool, ids[1], "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(older.Tech, "Chef") {
		t.Errorf("the listing outside the window was changed: %v", older.Tech)
	}
}
