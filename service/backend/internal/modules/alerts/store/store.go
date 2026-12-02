// Package store is the alerts module's SQL: its own tables (schema alerts) and the reads of the
// base's notifications outbox it reports on. Plain pgx; every function takes the pool or the
// caller's transaction.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB is a pool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ErrNotFound indicates no such row exists.
var ErrNotFound = errors.New("not found")

// Writer is what the module's commands need: one transaction per command, the audit record in it,
// and the clock.
type Writer struct {
	Pool  *pgxpool.Pool
	audit *audit.Writer
	now   func() time.Time
}

// NewWriter returns the commands' writer on pool.
func NewWriter(pool *pgxpool.Pool, auditWriter *audit.Writer, now func() time.Time) Writer {
	return Writer{Pool: pool, audit: auditWriter, now: now}
}

// Now is the current time in UTC at the database's precision.
func (w Writer) Now() time.Time { return utc(w.now()) }

// InTx runs fn in one transaction; audit records written with Record commit or roll back with it.
func (w Writer) InTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return database.InTx(ctx, w.Pool, fn)
}

// Record writes the command's audit record in its transaction.
func (w Writer) Record(ctx context.Context, tx pgx.Tx, entry audit.Entry) error {
	return w.audit.Record(ctx, tx, entry)
}

func utc(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// ---- the filter ------------------------------------------------------------------------------

// GetFilter reads the filter and when it last changed (ErrNotFound before the first start).
func GetFilter(ctx context.Context, db DB) (filter.Filter, time.Time, error) {
	return readFilter(ctx, db, `SELECT rule, updated_at FROM alerts.filter WHERE id = 1`)
}

// LockFilter reads the filter under a row lock for a change in tx.
func LockFilter(ctx context.Context, tx pgx.Tx) (filter.Filter, time.Time, error) {
	return readFilter(ctx, tx, `SELECT rule, updated_at FROM alerts.filter WHERE id = 1 FOR UPDATE`)
}

func readFilter(ctx context.Context, db DB, sql string) (filter.Filter, time.Time, error) {
	var raw []byte
	var at time.Time
	if err := db.QueryRow(ctx, sql).Scan(&raw, &at); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return filter.Filter{}, time.Time{}, ErrNotFound
		}
		return filter.Filter{}, time.Time{}, err
	}
	var f filter.Filter
	if err := json.Unmarshal(raw, &f); err != nil {
		return filter.Filter{}, time.Time{}, fmt.Errorf("alerts.filter: %w", err)
	}
	if f.Skills == nil { // stored before explicit alert skills existed
		f.Skills = []string{}
	}
	if f.AllowedLanguages == nil { // stored before allowed languages existed
		f.AllowedLanguages = []string{}
	}
	if f.Delivery == (filter.Delivery{}) { // stored before the delivery setting existed
		f.Delivery = filter.DefaultDelivery()
	}
	return f, at.UTC(), nil
}

// SeedFilter stores f unless a filter exists (the first start).
func SeedFilter(ctx context.Context, db DB, f filter.Filter, now time.Time) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO alerts.filter (id, rule, updated_at) VALUES (1, $1, $2) ON CONFLICT (id) DO NOTHING`,
		raw, utc(now))
	return err
}

// SaveFilter replaces the filter.
func SaveFilter(ctx context.Context, tx pgx.Tx, f filter.Filter, now time.Time) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO alerts.filter (id, rule, updated_at) VALUES (1, $1, $2)
		ON CONFLICT (id) DO UPDATE SET rule = EXCLUDED.rule, updated_at = EXCLUDED.updated_at`, raw, utc(now))
	return err
}

// ---- the matching cursor ---------------------------------------------------------------------

// CursorExists reports whether matching has a position yet.
func CursorExists(ctx context.Context, db DB) (bool, error) {
	var exists bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM alerts.match_cursor WHERE id = 1)`).Scan(&exists)
	return exists, err
}

// InitCursor sets the first position unless one exists.
func InitCursor(ctx context.Context, db DB, position string, now time.Time) error {
	_, err := db.Exec(ctx, `INSERT INTO alerts.match_cursor (id, position, updated_at) VALUES (1, $1, $2)
		ON CONFLICT (id) DO NOTHING`, position, utc(now))
	return err
}

// ClaimCursor locks the position for this transaction. ok is false when another run holds it
// (SKIP LOCKED) or it does not exist yet: that run then has nothing to do.
func ClaimCursor(ctx context.Context, tx pgx.Tx) (position string, ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT position FROM alerts.match_cursor WHERE id = 1 FOR UPDATE SKIP LOCKED`).Scan(&position)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return position, err == nil, err
}

// SaveCursor moves the position, in the transaction that claimed it.
func SaveCursor(ctx context.Context, tx pgx.Tx, position string, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE alerts.match_cursor SET position = $1, updated_at = $2 WHERE id = 1`, position, utc(now))
	return err
}

// ---- Discord ---------------------------------------------------------------------------------

// RecordAttempt notes the last attempt to reach the webhook.
func RecordAttempt(ctx context.Context, db DB, at time.Time, result string) error {
	_, err := db.Exec(ctx, `INSERT INTO alerts.discord_attempt (id, attempted_at, result) VALUES (1, $1, $2)
		ON CONFLICT (id) DO UPDATE SET attempted_at = EXCLUDED.attempted_at, result = EXCLUDED.result
		WHERE alerts.discord_attempt.attempted_at <= EXCLUDED.attempted_at`, utc(at), result)
	return err
}

// LastAttempt is the last attempt (ErrNotFound before the first).
func LastAttempt(ctx context.Context, db DB) (time.Time, string, error) {
	var at time.Time
	var result string
	err := db.QueryRow(ctx, `SELECT attempted_at, result FROM alerts.discord_attempt WHERE id = 1`).Scan(&at, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, "", ErrNotFound
	}
	return at.UTC(), result, err
}

// Counts are deliveries by state.
type Counts struct {
	Pending, Sent, Failed int64
}

// DeliveryCounts counts the outbox rows of one notification type and channel (the base's
// notification_delivery table).
func DeliveryCounts(ctx context.Context, db DB, notificationType, channel string) (Counts, error) {
	var c Counts
	err := db.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE d.status = 'pending'),
			count(*) FILTER (WHERE d.status = 'sent'),
			count(*) FILTER (WHERE d.status = 'failed')
		FROM notification_delivery d JOIN notification n ON n.id = d.notification_id
		WHERE n.type = $1 AND d.channel = $2`, notificationType, channel).Scan(&c.Pending, &c.Sent, &c.Failed)
	return c, err
}

// Delivery is one outbox row as the inbox shows it.
type Delivery struct {
	Channel    string
	Status     string
	Attempts   int32
	LastError  string
	FinishedAt *time.Time
}

// Deliveries returns the outbox rows of the given notifications, by notification, in channel order.
func Deliveries(ctx context.Context, db DB, ids []uuid.UUID) (map[uuid.UUID][]Delivery, error) {
	out := map[uuid.UUID][]Delivery{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `SELECT notification_id, channel, status, attempts, coalesce(last_error, ''), finished_at
		FROM notification_delivery WHERE notification_id = ANY($1) ORDER BY notification_id, channel`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var d Delivery
		if err := rows.Scan(&id, &d.Channel, &d.Status, &d.Attempts, &d.LastError, &d.FinishedAt); err != nil {
			return nil, err
		}
		if d.FinishedAt != nil {
			t := d.FinishedAt.UTC()
			d.FinishedAt = &t
		}
		out[id] = append(out[id], d)
	}
	return out, rows.Err()
}

// ---- the digest ------------------------------------------------------------------------------

// DigestItem is a match waiting for the next digest: the snapshot as JSON.
type DigestItem struct {
	ListingID uuid.UUID
	MatchedAt time.Time
	Snapshot  json.RawMessage
}

// AddDigestItems queues matches for the next digest, in the matching transaction. A listing is
// queued once.
func AddDigestItems(ctx context.Context, tx pgx.Tx, items []DigestItem) error {
	for _, it := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO alerts.digest_item (listing_id, matched_at, snapshot) VALUES ($1, $2, $3)
			ON CONFLICT (listing_id) DO NOTHING`, it.ListingID, utc(it.MatchedAt), []byte(it.Snapshot)); err != nil {
			return err
		}
	}
	return nil
}

// TakeDigestItems removes and returns the matches queued at or before until, oldest first.
func TakeDigestItems(ctx context.Context, tx pgx.Tx, until time.Time) ([]DigestItem, error) {
	rows, err := tx.Query(ctx, `DELETE FROM alerts.digest_item WHERE matched_at <= $1
		RETURNING listing_id, matched_at, snapshot`, utc(until))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DigestItem
	for rows.Next() {
		var it DigestItem
		var raw []byte
		if err := rows.Scan(&it.ListingID, &it.MatchedAt, &raw); err != nil {
			return nil, err
		}
		it.MatchedAt, it.Snapshot = it.MatchedAt.UTC(), raw
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b DigestItem) int {
		if c := a.MatchedAt.Compare(b.MatchedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ListingID.String(), b.ListingID.String())
	})
	return out, nil
}

// DigestState is where the digest stands: the end of the last period it covered (a digest sent,
// or a scheduled time passed with nothing to send) and that period's local day.
type DigestState struct {
	LastUntil time.Time
	LastDay   string
}

// InitDigest gives the digest its first position (now: nothing before the first start is due).
func InitDigest(ctx context.Context, db DB, now time.Time) error {
	_, err := db.Exec(ctx, `INSERT INTO alerts.digest_cursor (id, last_until, last_day, updated_at) VALUES (1, $1, '', $1)
		ON CONFLICT (id) DO NOTHING`, utc(now))
	return err
}

// ClaimDigest locks the digest's position for this transaction; ok is false when another run
// holds it (SKIP LOCKED) or it does not exist yet.
func ClaimDigest(ctx context.Context, tx pgx.Tx) (s DigestState, ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT last_until, last_day FROM alerts.digest_cursor WHERE id = 1 FOR UPDATE SKIP LOCKED`).
		Scan(&s.LastUntil, &s.LastDay)
	if errors.Is(err, pgx.ErrNoRows) {
		return DigestState{}, false, nil
	}
	s.LastUntil = s.LastUntil.UTC()
	return s, err == nil, err
}

// SaveDigest moves the position, in the transaction that claimed it.
func SaveDigest(ctx context.Context, tx pgx.Tx, s DigestState, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE alerts.digest_cursor SET last_until = $1, last_day = $2, updated_at = $3 WHERE id = 1`,
		utc(s.LastUntil), s.LastDay, utc(now))
	return err
}

// ---- the alert inbox -------------------------------------------------------------------------

// InboxItem is a single matched-listing notification stored in the shared notification table.
type InboxItem struct {
	ID        uuid.UUID
	Link      string
	Data      json.RawMessage
	CreatedAt time.Time
	ReadAt    *time.Time
}

// InboxPage is one page of alert inbox items, newest first.
type InboxPage struct {
	Items []InboxItem
	Next  uuid.UUID
}

// ListInbox reads one page of notifications strictly of notifyType (alerts.listing_matched),
// isolated from other producers sharing the notification table (such as jobs reminders).
func ListInbox(ctx context.Context, db DB, userID, notifyType string, before uuid.UUID, limit int) (InboxPage, error) {
	if limit <= 0 {
		limit = 50
	}
	cursor := pgtype.UUID{}
	if before != uuid.Nil {
		cursor = pgtype.UUID{Bytes: before, Valid: true}
	}
	rows, err := db.Query(ctx, `SELECT id, link, data, created_at, read_at FROM notification
		WHERE user_id = $1 AND type = $2 AND ($3::uuid IS NULL OR id < $3::uuid)
		ORDER BY id DESC LIMIT $4`, userID, notifyType, cursor, limit+1)
	if err != nil {
		return InboxPage{}, fmt.Errorf("list alert inbox: %w", err)
	}
	defer rows.Close()
	page := InboxPage{Items: []InboxItem{}}
	for rows.Next() {
		var (
			it   InboxItem
			link pgtype.Text
			raw  []byte
		)
		if err := rows.Scan(&it.ID, &link, &raw, &it.CreatedAt, &it.ReadAt); err != nil {
			return InboxPage{}, fmt.Errorf("list alert inbox: %w", err)
		}
		it.Link, it.Data, it.CreatedAt = link.String, json.RawMessage(raw), it.CreatedAt.UTC()
		if it.ReadAt != nil {
			t := it.ReadAt.UTC()
			it.ReadAt = &t
		}
		page.Items = append(page.Items, it)
	}
	if err := rows.Err(); err != nil {
		return InboxPage{}, fmt.Errorf("list alert inbox: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.Next = page.Items[limit-1].ID
	}
	return page, nil
}

// UnreadInboxCount counts unread notifications strictly of notifyType.
func UnreadInboxCount(ctx context.Context, db DB, userID, notifyType string) (int64, error) {
	var n int64
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM notification
		WHERE user_id = $1 AND type = $2 AND read_at IS NULL`, userID, notifyType).Scan(&n); err != nil {
		return 0, fmt.Errorf("count unread alerts: %w", err)
	}
	return n, nil
}

// MarkInboxRead marks the given notification ids of notifyType read, leaving other notification types untouched.
func MarkInboxRead(ctx context.Context, tx pgx.Tx, userID, notifyType string, now time.Time, ids ...uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE notification SET read_at = $4
		WHERE id = ANY($1) AND user_id = $2 AND type = $3 AND read_at IS NULL`, ids, userID, notifyType, utc(now))
	if err != nil {
		return 0, fmt.Errorf("mark alerts read: %w", err)
	}
	return tag.RowsAffected(), nil
}

// MarkAllInboxRead marks all unread notifications strictly of notifyType read.
func MarkAllInboxRead(ctx context.Context, tx pgx.Tx, userID, notifyType string, now time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE notification SET read_at = $3
		WHERE user_id = $1 AND type = $2 AND read_at IS NULL`, userID, notifyType, utc(now))
	if err != nil {
		return 0, fmt.Errorf("mark all alerts read: %w", err)
	}
	return tag.RowsAffected(), nil
}
