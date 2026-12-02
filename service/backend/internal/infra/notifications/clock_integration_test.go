//go:build integration

package notifications_test

import (
	"context"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
)

// With the base's default clock (what hosting.GetDefaultRegistrations injects into
// notifications.Module), every time the package writes is the time of the call. In v0.1.0 the
// clock returned the service's startup time forever.
func TestDefaultClockStampsRowsWhenWritten(t *testing.T) {
	var now func() time.Time
	app := fx.New(fx.NopLogger, hosting.GetDefaultRegistrations(configuration.Config{}, telemetry.Info{}, nil), fx.Populate(&now))
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	built := time.Now().Truncate(time.Microsecond) // Postgres keeps microseconds
	for !time.Now().Truncate(time.Microsecond).After(built) {
		// wait (without sleeping) until the clock has moved past the clock's construction
	}
	before := time.Now().Truncate(time.Microsecond)

	e := newEnvWithClock(t, notifications.DeliveryConfig{}, now)
	ctx := context.Background()
	ids := e.notify(t, lowBottle("alice"))
	e.run(t)
	err := database.InTx(ctx, e.db.Pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := e.inbox.MarkRead(ctx, tx, "alice", ids...); err != nil {
			return err
		}
		return e.inbox.SetPreference(ctx, tx, "alice", bottleLow, "push", true)
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{
		"SELECT read_at FROM notification",
		"SELECT finished_at FROM notification_delivery WHERE channel = 'email'",
		"SELECT updated_at FROM notification_preference",
	} {
		var at time.Time
		if err := e.db.Pool.QueryRow(ctx, q).Scan(&at); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if at.Before(before) {
			t.Errorf("%s = %v, before the calls at %v: the clock returns the time it was built", q, at, before)
		}
	}
}
