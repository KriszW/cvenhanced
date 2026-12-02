package audit

import (
	"context"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Recorder records a standalone audit event: a security-relevant action that changes no table of
// its own (login, logout, access denied). Commands that change data use Writer.Record in their
// own transaction instead.
type Recorder func(ctx context.Context, entry Entry) error

func NewRecorder(pool *pgxpool.Pool, writer *Writer) Recorder {
	return func(ctx context.Context, entry Entry) error {
		return database.InTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
			return writer.Record(ctx, tx, entry)
		})
	}
}
