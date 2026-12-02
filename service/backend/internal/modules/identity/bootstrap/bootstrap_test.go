package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/google/uuid"
)

func TestEnsureOwnerTwiceKeepsOneOwner(t *testing.T) {
	s := storetest.New()
	clock := func() time.Time { return time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) }
	newID := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	first, err := EnsureOwner(context.Background(), s, clock, newID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Locale != domain.LocaleEN || first.DisplayName != "" || first.ID == uuid.Nil {
		t.Errorf("new owner %+v", first)
	}
	second, err := EnsureOwner(context.Background(), s, clock, newID)
	if err != nil || second.ID != first.ID {
		t.Fatalf("second bootstrap: %+v %v", second, err)
	}
	audits := s.Audits()
	if len(audits) != 1 || audits[0].Action != store.ActionOwnerCreate || audits[0].TargetID != first.ID.String() {
		t.Errorf("audit %+v", audits)
	}
}

func TestEnsureOwnerFailsWhenTheStoreIsDown(t *testing.T) {
	s := storetest.New()
	s.FailWith(errors.New("down"))
	if _, err := EnsureOwner(context.Background(), s, time.Now, uuid.New); err == nil {
		t.Error("startup must fail without the owner")
	}
}
