package revoketoken

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
)

func TestRevoke(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	owner, stranger := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	earlier := now.Add(-time.Hour)
	active := domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: owner, Name: "a", Hash: "h1", DisplayPrefix: "abcdefgh", CreatedAt: earlier}
	revoked := domain.Token{ID: uuid.Must(uuid.NewV7()), OwnerID: owner, Name: "r", Hash: "h2", DisplayPrefix: "abcdefgh", CreatedAt: earlier, RevokedAt: &earlier}
	tests := []struct {
		name    string
		owner   uuid.UUID
		token   uuid.UUID
		err     *apierrors.Entry
		revoked bool
	}{
		{"active token", owner, active.ID, nil, true},
		{"revoked token again", owner, revoked.ID, nil, false},
		{"unknown token", owner, uuid.Must(uuid.NewV7()), &apierrors.TokenNotFound, false},
		{"someone else's token", stranger, active.ID, &apierrors.TokenNotFound, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := storetest.New()
			_ = s.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
				_ = tx.InsertToken(ctx, active)
				return tx.InsertToken(ctx, revoked)
			})
			h := New(s, func() time.Time { return now }, metrics.New(noop.NewMeterProvider().Meter("")))
			out, err := h.command(context.Background(), Input{OwnerID: tt.owner, TokenID: tt.token})
			if tt.err != nil {
				var apiErr *apierrors.Error
				if !errors.As(err, &apiErr) || apiErr.Entry != *tt.err {
					t.Fatalf("got %v", err)
				}
			} else if err != nil || out.Revoked != tt.revoked {
				t.Fatalf("got %+v %v", out, err)
			}
			audits := s.Audits()
			if tt.revoked != (len(audits) == 1) {
				t.Errorf("audit %+v", audits)
			}
			for _, tok := range s.Tokens() {
				switch tok.ID {
				case active.ID:
					if tt.revoked != (tok.RevokedAt != nil && tok.RevokedAt.Equal(now)) {
						t.Errorf("active token now %+v", tok)
					}
				case revoked.ID:
					if !tok.RevokedAt.Equal(earlier) {
						t.Errorf("a revoked token's time changed: %v", tok.RevokedAt)
					}
				}
			}
		})
	}
}
