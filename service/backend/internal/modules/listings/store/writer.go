package store

import (
	"context"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Writer is what the module's commands need: one transaction per command, the audit record in it,
// and the clock.
type Writer struct {
	pool  *pgxpool.Pool
	audit *audit.Writer
	now   func() time.Time
}

// NewWriter returns the commands' writer on pool.
func NewWriter(pool *pgxpool.Pool, auditWriter *audit.Writer, now func() time.Time) Writer {
	return Writer{pool: pool, audit: auditWriter, now: now}
}

// Now is the current time in UTC at the database's precision.
func (w Writer) Now() time.Time { return utc(w.now()) }

// InTx runs fn in one transaction; audit records written with Record commit or roll back with it.
func (w Writer) InTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.InTx(ctx, w.pool, fn)
}

// Record writes the command's audit record in its transaction.
func (w Writer) Record(ctx context.Context, tx pgx.Tx, entry audit.Entry) error {
	return w.audit.Record(ctx, tx, entry)
}
