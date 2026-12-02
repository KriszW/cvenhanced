package listings

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/reextract"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// ReextractCounts are what a re-extraction did (reextract.Counts).
type ReextractCounts = reextract.Counts

// Reextract recomputes the derived fields of the listings posted since then (zero: all) with the
// current extraction rules, batch listings per transaction (0: the default). It never writes the
// stored source data; running it twice changes nothing the second time (README.md).
func Reextract(ctx context.Context, pool *pgxpool.Pool, since time.Time, batch int, logger *zap.Logger) (ReextractCounts, error) {
	return reextract.Run(ctx, pool, reextract.Options{Since: since, Batch: batch}, logger.Named("listings"))
}
