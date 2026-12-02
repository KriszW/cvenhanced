package app

import (
	"context"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/logging"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/system"
)

// Reextract is `server reextract`: it recomputes the derived fields of the stored discovered
// listings posted within the window (0: all) with the current extraction rules, outside the
// serving process. It needs the schema migrated and logs counts only.
func Reextract(ctx context.Context, cfg config.Config, build system.Build, within time.Duration, batch int) error {
	logger, err := logging.New(telemetry.Info{Service: config.ServiceName, Environment: cfg.Env, Version: build.Version})
	if err != nil {
		return err
	}
	defer func() { _ = logger.Sync() }()
	pool, err := database.NewPool(ctx, cfg.DatabaseURL())
	if err != nil {
		return err
	}
	defer pool.Close()
	var since time.Time
	if within > 0 {
		since = time.Now().UTC().Add(-within)
	}
	if _, err := listings.Reextract(ctx, pool, since, batch, logger); err != nil {
		return fmt.Errorf("reextract: %w", err)
	}
	return nil
}
