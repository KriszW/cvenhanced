package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ListingExists says whether the listing exists.
func ListingExists(ctx context.Context, db DB, id uuid.UUID) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM listings.listing WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// LockMark reads the user's mark on an existing listing and locks it for the transaction (its row
// is made, unmarked, when there is none yet), so two changes at once do not lose one another.
func LockMark(ctx context.Context, tx pgx.Tx, user string, listing uuid.UUID) (Mark, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO listings.listing_state (user_id, listing_id) VALUES ($1, $2)
		ON CONFLICT (user_id, listing_id) DO NOTHING`, user, listing); err != nil {
		return Mark{}, fmt.Errorf("lock mark: %w", err)
	}
	var m Mark
	err := tx.QueryRow(ctx, `SELECT state, note, state_set_at, seen_at IS NOT NULL FROM listings.listing_state
		WHERE user_id = $1 AND listing_id = $2 FOR UPDATE`, user, listing).Scan(&m.State, &m.Note, &m.SetAt, &m.Seen)
	if err != nil {
		return Mark{}, fmt.Errorf("lock mark: %w", err)
	}
	return m, nil
}

// SaveMark stores the user's state, note and state time of a listing (locked with LockMark).
func SaveMark(ctx context.Context, tx pgx.Tx, user string, listing uuid.UUID, m Mark) error {
	var setAt *time.Time
	if m.SetAt != nil {
		t := utc(*m.SetAt)
		setAt = &t
	}
	_, err := tx.Exec(ctx, `UPDATE listings.listing_state SET state = $3, note = $4, state_set_at = $5
		WHERE user_id = $1 AND listing_id = $2`, user, listing, m.State, m.Note, setAt)
	return err
}

// MarkSeen marks the existing listings among ids seen by the user now; a listing seen before keeps
// its first time.
func MarkSeen(ctx context.Context, db DB, user string, ids []uuid.UUID, now time.Time) error {
	_, err := db.Exec(ctx, `INSERT INTO listings.listing_state (user_id, listing_id, seen_at)
		SELECT $1, l.id, $3 FROM listings.listing l WHERE l.id = ANY($2)
		ON CONFLICT (user_id, listing_id) DO UPDATE SET seen_at = COALESCE(listing_state.seen_at, EXCLUDED.seen_at)`,
		user, ids, utc(now))
	return err
}
