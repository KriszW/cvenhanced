//go:build integration

package alerts_test

import (
	"context"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database/dbtest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts"
)

// The module's migrations create its schema with its own version table, and the restricted app
// role may use the schema but not create in it.
func TestMigrationsCreateTheSchema(t *testing.T) {
	db := dbtest.New(t, alerts.Migrations())
	ctx := context.Background()
	owner := db.Owner(t)

	var version int64
	if err := owner.QueryRow(ctx, "SELECT max(version_id) FROM goose_alerts").Scan(&version); err != nil {
		t.Fatalf("version table goose_alerts: %v", err)
	}
	if version < 1 {
		t.Errorf("goose_alerts at version %d, want at least 1", version)
	}

	var usage, create bool
	if err := owner.QueryRow(ctx,
		"SELECT has_schema_privilege('app_runtime', 'alerts', 'USAGE'), has_schema_privilege('app_runtime', 'alerts', 'CREATE')",
	).Scan(&usage, &create); err != nil {
		t.Fatal(err)
	}
	if !usage || create {
		t.Errorf("app_runtime on schema alerts: USAGE %v (want true), CREATE %v (want false)", usage, create)
	}
}
