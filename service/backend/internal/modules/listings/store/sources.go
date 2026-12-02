package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run triggers and outcomes.
const (
	TriggerScheduled = "scheduled"
	TriggerManual    = "manual"

	OutcomeOK      = "ok"
	OutcomePartial = "partial"
	OutcomeFailed  = "failed"
	OutcomeBlocked = "blocked"
)

// Source is a source's stored settings and schedule.
type Source struct {
	Key             string
	Enabled         bool
	IntervalMinutes int
	NextRunAt       time.Time
	RunRequestedAt  *time.Time
	LeaseUntil      *time.Time
	BlockedRuns     int
	UpdatedAt       time.Time
}

const sourceColumns = `key, enabled, interval_minutes, next_run_at, run_requested_at, lease_until, blocked_runs, updated_at`

func scanSource(row pgx.Row) (Source, error) {
	var s Source
	err := row.Scan(&s.Key, &s.Enabled, &s.IntervalMinutes, &s.NextRunAt, &s.RunRequestedAt, &s.LeaseUntil, &s.BlockedRuns, &s.UpdatedAt)
	return s, notFound(err)
}

// SourceDefault is a registered adapter's row to insert when missing.
type SourceDefault struct {
	Key             string
	IntervalMinutes int
}

// EnsureSources inserts a row for every registered source that has none (enabled, its default
// interval, due now). Existing rows are left as they are.
func EnsureSources(ctx context.Context, db DB, defaults []SourceDefault, now time.Time) error {
	for _, d := range defaults {
		if _, err := db.Exec(ctx, `INSERT INTO listings.source (key, interval_minutes, next_run_at, created_at, updated_at)
			VALUES ($1, $2, $3, $3, $3) ON CONFLICT (key) DO NOTHING`, d.Key, d.IntervalMinutes, utc(now)); err != nil {
			return fmt.Errorf("ensure source %s: %w", d.Key, err)
		}
	}
	return nil
}

// GetSource reads one source.
func GetSource(ctx context.Context, db DB, key string) (Source, error) {
	return scanSource(db.QueryRow(ctx, `SELECT `+sourceColumns+` FROM listings.source WHERE key = $1`, key))
}

// LockSource reads one source and locks its row for the transaction.
func LockSource(ctx context.Context, tx pgx.Tx, key string) (Source, error) {
	return scanSource(tx.QueryRow(ctx, `SELECT `+sourceColumns+` FROM listings.source WHERE key = $1 FOR UPDATE`, key))
}

// UpdateSourceSettings stores a source's switch and interval. A changed interval moves the next
// scheduled run to the last run plus the new interval (or now, when that is past). Switching a
// source off drops its pending run request: it would otherwise run as soon as it is switched on
// again.
func UpdateSourceSettings(ctx context.Context, tx pgx.Tx, key string, enabled bool, intervalMinutes int, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE listings.source SET enabled = $2, interval_minutes = $3, updated_at = $4,
		next_run_at = CASE WHEN interval_minutes = $3 THEN next_run_at
			ELSE GREATEST($4, next_run_at + make_interval(mins => $3 - interval_minutes)) END,
		run_requested_at = CASE WHEN $2 THEN run_requested_at END
		WHERE key = $1`, key, enabled, intervalMinutes, utc(now))
	return err
}

// RequestRun marks a source to run at the next tick (kept when already requested).
func RequestRun(ctx context.Context, tx pgx.Tx, key string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE listings.source SET run_requested_at = COALESCE(run_requested_at, $2), updated_at = $2
		WHERE key = $1`, key, utc(now))
	return err
}

// Claim is a source run the scheduler took: its run row exists, its lease is held.
type Claim struct {
	RunID           uuid.UUID
	Key             string
	Trigger         string
	StartedAt       time.Time
	IntervalMinutes int
	BlockedRuns     int
}

// ClaimDue takes up to limit due sources among keys (enabled, not leased, and requested or past
// their next run), leases them until leaseUntil and records a started run for each, in one
// transaction. Rows another transaction holds are skipped (FOR UPDATE SKIP LOCKED), so two
// schedulers never claim one source.
func ClaimDue(ctx context.Context, pool *pgxpool.Pool, keys []string, now, leaseUntil time.Time, limit int,
	newID func() uuid.UUID) ([]Claim, error) {
	if limit <= 0 || len(keys) == 0 {
		return nil, nil
	}
	now, leaseUntil = utc(now), utc(leaseUntil)
	var claims []Claim
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT key, interval_minutes, blocked_runs, run_requested_at IS NOT NULL
			FROM listings.source
			WHERE enabled AND key = ANY($1) AND (lease_until IS NULL OR lease_until < $2)
				AND (run_requested_at IS NOT NULL OR next_run_at <= $2)
			ORDER BY run_requested_at NULLS LAST, next_run_at, key
			LIMIT $3
			FOR UPDATE SKIP LOCKED`, keys, now, limit)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c Claim
			var manual bool
			if err := rows.Scan(&c.Key, &c.IntervalMinutes, &c.BlockedRuns, &manual); err != nil {
				rows.Close()
				return err
			}
			c.Trigger = TriggerScheduled
			if manual {
				c.Trigger = TriggerManual
			}
			c.RunID, c.StartedAt = newID(), now
			claims = append(claims, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range claims {
			if _, err := tx.Exec(ctx, `UPDATE listings.source SET lease_until = $2, run_requested_at = NULL WHERE key = $1`,
				c.Key, leaseUntil); err != nil {
				return err
			}
			// A run still open now lost its lease (the process stopped mid-run): record it as failed.
			if _, err := tx.Exec(ctx, `UPDATE listings.scrape_run SET finished_at = $2, outcome = 'failed',
				error_code = 'abandoned' WHERE source_key = $1 AND finished_at IS NULL`, c.Key, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO listings.scrape_run (id, source_key, trigger, started_at) VALUES ($1, $2, $3, $4)`,
				c.RunID, c.Key, c.Trigger, c.StartedAt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("claim due sources: %w", err)
	}
	return claims, nil
}

// Counts are what a run did with the postings it fetched.
type Counts struct {
	Fetched     int // postings the source returned (and the ones it could not parse)
	Kept        int // new within 72 hours, or stored before and seen again (whatever their age)
	TooOld      int // new, but posted more than 72 hours before the run
	New         int // new listings
	Updated     int // postings seen before, updated
	Merged      int // new postings of a listing found on another source (D-20)
	ParseFailed int
}

// RunOutcome finishes a run.
type RunOutcome struct {
	RunID       uuid.UUID
	Key         string
	Outcome     string
	Counts      Counts
	ErrorCode   string
	FinishedAt  time.Time
	Duration    time.Duration
	NextRunAt   time.Time
	BlockedRuns int
}

// FinishRun records a run's outcome and releases the source's lease with its next run time.
func FinishRun(ctx context.Context, db DB, o RunOutcome) error {
	var code *string
	if o.ErrorCode != "" {
		code = &o.ErrorCode
	}
	c := o.Counts
	if _, err := db.Exec(ctx, `UPDATE listings.scrape_run SET finished_at = $2, outcome = $3, fetched = $4, kept = $5,
		too_old = $6, new_listings = $7, updated_postings = $8, merged_postings = $9, parse_failed = $10, error_code = $11,
		duration_ms = $12 WHERE id = $1`,
		o.RunID, utc(o.FinishedAt), o.Outcome, c.Fetched, c.Kept, c.TooOld, c.New, c.Updated, c.Merged, c.ParseFailed, code,
		o.Duration.Milliseconds()); err != nil {
		return fmt.Errorf("finish run: %w", err)
	}
	if _, err := db.Exec(ctx, `UPDATE listings.source SET lease_until = NULL, next_run_at = $2, blocked_runs = $3
		WHERE key = $1`, o.Key, utc(o.NextRunAt), o.BlockedRuns); err != nil {
		return fmt.Errorf("release source: %w", err)
	}
	return nil
}

// HasSucceeded reports whether the source had a successful run (ok or partial) before.
func HasSucceeded(ctx context.Context, db DB, key string) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM listings.scrape_run WHERE source_key = $1
		AND outcome IN ('ok', 'partial'))`, key).Scan(&ok)
	return ok, err
}

// SeenExternalIDs returns the external ids of the source's postings last seen since then.
func SeenExternalIDs(ctx context.Context, db DB, key string, since time.Time) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT external_id FROM listings.posting WHERE source_key = $1 AND last_seen_at >= $2`,
		key, utc(since))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Run is one stored run of a source.
type Run struct {
	ID         uuid.UUID
	SourceKey  string
	Trigger    string
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    *string
	Counts     Counts
	ErrorCode  *string
	DurationMS *int64
}

const runColumns = `id, source_key, trigger, started_at, finished_at, outcome, fetched, kept, too_old, new_listings,
	updated_postings, merged_postings, parse_failed, error_code, duration_ms`

func scanRun(row pgx.Row) (Run, error) {
	var r Run
	c := &r.Counts
	err := row.Scan(&r.ID, &r.SourceKey, &r.Trigger, &r.StartedAt, &r.FinishedAt, &r.Outcome, &c.Fetched, &c.Kept,
		&c.TooOld, &c.New, &c.Updated, &c.Merged, &c.ParseFailed, &r.ErrorCode, &r.DurationMS)
	return r, err
}

// RunKey is a run's place in its source's history (newest first).
type RunKey struct {
	StartedAt time.Time
	ID        uuid.UUID
}

// ListRuns returns up to limit runs of a source, newest first, after the key.
func ListRuns(ctx context.Context, db DB, key string, after *RunKey, limit int) ([]Run, error) {
	var rows pgx.Rows
	var err error
	if after == nil {
		rows, err = db.Query(ctx, `SELECT `+runColumns+` FROM listings.scrape_run WHERE source_key = $1
			ORDER BY started_at DESC, id DESC LIMIT $2`, key, limit)
	} else {
		rows, err = db.Query(ctx, `SELECT `+runColumns+` FROM listings.scrape_run WHERE source_key = $1
			AND (started_at, id) < ($3, $4) ORDER BY started_at DESC, id DESC LIMIT $2`, key, limit, utc(after.StartedAt), after.ID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SourceStatus is a source with its last finished run and its listings seen recently.
type SourceStatus struct {
	Source
	LastRun        *Run
	RecentListings int
}

// ListSourceStatus returns every stored source with its last finished run and the number of
// listings it showed that were posted since then.
func ListSourceStatus(ctx context.Context, db DB, since time.Time) ([]SourceStatus, error) {
	rows, err := db.Query(ctx, `SELECT `+sourceColumns+`,
		(SELECT count(DISTINCT p.listing_id) FROM listings.posting p JOIN listings.listing l ON l.id = p.listing_id
			WHERE p.source_key = s.key AND l.posted_at >= $1)
		FROM listings.source s ORDER BY key`, utc(since))
	if err != nil {
		return nil, err
	}
	var out []SourceStatus
	for rows.Next() {
		var st SourceStatus
		s := &st.Source
		if err := rows.Scan(&s.Key, &s.Enabled, &s.IntervalMinutes, &s.NextRunAt, &s.RunRequestedAt, &s.LeaseUntil,
			&s.BlockedRuns, &s.UpdatedAt, &st.RecentListings); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		r, err := scanRun(db.QueryRow(ctx, `SELECT `+runColumns+` FROM listings.scrape_run WHERE source_key = $1
			AND finished_at IS NOT NULL ORDER BY started_at DESC, id DESC LIMIT 1`, out[i].Key))
		switch {
		case err == nil:
			out[i].LastRun = &r
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	return out, nil
}
