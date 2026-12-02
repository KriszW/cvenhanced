package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func TestReplace(t *testing.T) {
	s := storetest.New()
	ctx := context.Background()
	owner := newID()
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	replace := func(expected *int, name string) (store.Replaced, error) {
		var out store.Replaced
		err := s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			d := cvdoc.Sample()
			d.Basics.Name = name
			now = now.Add(time.Minute)
			var err error
			out, err = store.Replace(ctx, tx, store.Change{OwnerID: owner, Document: d, Expected: expected, Now: now, NewID: newID})
			return err
		})
		return out, err
	}
	zero, one, two := 0, 1, 2

	if _, err := replace(&one, "A"); !errors.As(err, new(store.ErrStale)) {
		t.Errorf("expecting 1 with none saved: %v", err)
	}
	r, err := replace(&zero, "A")
	if err != nil || r.CV.Revision != 1 || r.Previous != 0 || r.RevisionID != uuid.Nil {
		t.Fatalf("create %+v %v", r, err)
	}
	r, err = replace(&one, "B")
	if err != nil || r.CV.Revision != 2 || r.Previous != 1 || r.RevisionID == uuid.Nil {
		t.Fatalf("second %+v %v", r, err)
	}
	var stale store.ErrStale
	if _, err := replace(&one, "C"); !errors.As(err, &stale) || stale.Current != 2 {
		t.Errorf("stale: %v", err)
	}
	if r, err := replace(nil, "D"); err != nil || r.CV.Revision != 3 {
		t.Errorf("unchecked: %+v %v", r, err)
	}
	_ = two
	revs := s.Revisions()
	if len(revs) != 2 || revs[0].Document.Basics.Name != "A" || revs[1].Document.Basics.Name != "B" || !revs[0].ReplacedAt.After(revs[0].SavedAt) {
		t.Errorf("revisions %+v", revs)
	}
	cv, _ := s.MainCV(ctx, owner)
	if cv.Document.Basics.Name != "D" || cv.Revision != 3 {
		t.Errorf("current %+v", cv)
	}
	// A failed transaction leaves nothing behind.
	_ = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		_, _ = store.Replace(ctx, tx, store.Change{OwnerID: owner, Document: cvdoc.Sample(), Now: now, NewID: newID})
		return errors.New("rolled back")
	})
	if cv, _ := s.MainCV(ctx, owner); cv.Revision != 3 || len(s.Revisions()) != 2 {
		t.Error("a rolled-back replace was kept")
	}
}
