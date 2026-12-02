package createtoken

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/identity/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
)

func newHandler(s *storetest.Memory) *Handler {
	return New(Deps{
		Store: s, Clock: func() time.Time { return time.Date(2026, 11, 28, 9, 0, 0, 999, time.UTC) },
		NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) }, Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		err   bool
	}{
		{"name", "laptop", "laptop", false},
		{"trimmed", "  Chrome on my laptop ", "Chrome on my laptop", false},
		{"100 characters", strings.Repeat("ő", 100), strings.Repeat("ő", 100), false},
		{"blank", " \t ", "", true},
		{"101 characters", strings.Repeat("ő", 101), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := storetest.New()
			owner := uuid.Must(uuid.NewV7())
			out, err := newHandler(s).command(context.Background(), Input{OwnerID: owner, Name: tt.input})
			if tt.err {
				var apiErr *apierrors.Error
				if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.ValidationFailed || len(s.Tokens()) != 0 || len(s.Audits()) != 0 {
					t.Fatalf("got %v, %d tokens", err, len(s.Tokens()))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			stored := s.Tokens()
			if len(stored) != 1 || stored[0].Name != tt.want || stored[0].OwnerID != owner || stored[0].RevokedAt != nil {
				t.Fatalf("stored %+v", stored)
			}
			secret := out.Plaintext.Reveal()
			if stored[0].Hash != domain.HashToken(secret) || stored[0].DisplayPrefix != secret[4:12] || stored[0].CreatedAt.Nanosecond() != 0 {
				t.Errorf("stored %+v for %s", stored[0], secret)
			}
			audits := s.Audits()
			after, _ := json.Marshal(audits[0].After)
			if len(audits) != 1 || audits[0].TargetID != stored[0].ID.String() || bytes.Contains(after, []byte(secret[4:])) || bytes.Contains(after, []byte(stored[0].Hash)) {
				t.Errorf("audit %+v %s", audits, after)
			}
		})
	}
}

func TestNothingIsStoredWhenTheTransactionFails(t *testing.T) {
	s := storetest.New()
	s.FailWith(errors.New("down"))
	if _, err := newHandler(s).command(context.Background(), Input{OwnerID: uuid.Must(uuid.NewV7()), Name: "x"}); err == nil {
		t.Fatal("expected an error")
	}
	s.FailWith(nil)
	if len(s.Tokens()) != 0 || len(s.Audits()) != 0 {
		t.Error("a failed command left data")
	}
}
