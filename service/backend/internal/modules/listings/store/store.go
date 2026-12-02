// Package store is the listings module's SQL (schema listings): sources and their runs, listings
// and postings, the search profile, and the read queries. Plain pgx; every function takes the
// pool or the caller's transaction.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DB is a pool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ErrNotFound indicates no such row exists.
var ErrNotFound = errors.New("not found")

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// utc returns t in UTC at the database's precision (microseconds).
func utc(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
