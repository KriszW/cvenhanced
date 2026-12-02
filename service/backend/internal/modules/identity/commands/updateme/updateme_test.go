package updateme

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

func TestValidate(t *testing.T) {
	str := func(s string) *string { return &s }
	loc := func(l domain.Locale) *domain.Locale { return &l }
	tests := []struct {
		name   string
		in     Input
		stored string
		field  string
	}{
		{"name", Input{DisplayName: str("Alex")}, "Alex", ""},
		{"name is trimmed", Input{DisplayName: str("  Alex Example \t")}, "Alex Example", ""},
		{"accented name", Input{DisplayName: str("Árvíztűrő Tükörfúrógép")}, "Árvíztűrő Tükörfúrógép", ""},
		{"100 characters", Input{DisplayName: str(strings.Repeat("é", 100))}, strings.Repeat("é", 100), ""},
		{"locale only", Input{Locale: loc(domain.LocaleHU)}, "", ""},
		{"german locale", Input{Locale: loc(domain.LocaleDE)}, "", ""},
		{"blank name", Input{DisplayName: str("   ")}, "", "/display_name"},
		{"101 characters", Input{DisplayName: str(strings.Repeat("é", 101))}, "", "/display_name"},
		{"unknown locale", Input{Locale: loc("fr")}, "", "/locale"},
		{"nothing to change", Input{}, "", "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validate(tt.in)
			if tt.field == "" {
				if err != nil || got != tt.stored {
					t.Errorf("got %q %v", got, err)
				}
				return
			}
			var apiErr *apierrors.Error
			if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.ValidationFailed {
				t.Fatalf("got %v", err)
			}
			fields := apiErr.Details["errors"].([]apierrors.FieldError)
			if tt.field != "-" && fields[0].Field != tt.field {
				t.Errorf("field %+v", fields)
			}
		})
	}
}

func TestUpdateWritesTheOwnerAndItsAuditRecord(t *testing.T) {
	s := storetest.New()
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	owner := domain.Owner{ID: uuid.Must(uuid.NewV7()), Locale: domain.LocaleEN, CreatedAt: now, UpdatedAt: now}
	_ = s.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
		_, err := tx.InsertOwnerIfMissing(ctx, owner)
		return err
	})
	later := now.Add(time.Hour)
	h := New(s, func() time.Time { return later })
	name := "Alex"
	if _, err := h.command(context.Background(), Input{OwnerID: owner.ID, DisplayName: &name}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Owner(context.Background())
	if got.DisplayName != "Alex" || got.Locale != domain.LocaleEN || !got.UpdatedAt.Equal(later) || !got.CreatedAt.Equal(now) {
		t.Errorf("owner %+v", got)
	}
	audits := s.Audits()
	if len(audits) != 1 || audits[0].Action != store.ActionOwnerUpdate || audits[0].TargetID != owner.ID.String() {
		t.Errorf("audit %+v", audits)
	}

	// Another identity than the stored owner changes nothing.
	if _, err := h.command(context.Background(), Input{OwnerID: uuid.Must(uuid.NewV7()), DisplayName: &name}); err == nil {
		t.Error("a stranger updated the owner")
	}
	if len(s.Audits()) != 1 {
		t.Error("a refused update was audited")
	}
}
