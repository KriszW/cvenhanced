package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Search term kinds (D-26).
const (
	KindRole  = "role"
	KindSkill = "skill"
)

// Term is one search profile term.
type Term struct {
	Term string
	Kind string
}

// SearchTerms returns the profile's terms in order, and whether the profile was ever stored
// (seeded or saved): an empty saved profile is not seeded again.
func SearchTerms(ctx context.Context, db DB) ([]Term, bool, error) {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM listings.search_profile)`).Scan(&exists); err != nil {
		return nil, false, err
	}
	rows, err := db.Query(ctx, `SELECT term, kind FROM listings.search_term ORDER BY position`)
	if err != nil {
		return nil, false, err
	}
	terms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Term, error) {
		var t Term
		err := row.Scan(&t.Term, &t.Kind)
		return t, err
	})
	return terms, exists, err
}

// LockSearchProfile takes the profile's lock for the transaction, so saves and the startup seed
// never interleave, and reports whether the profile was stored before.
func LockSearchProfile(ctx context.Context, tx pgx.Tx) (existed bool, err error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('listings.search_profile', 0))`); err != nil {
		return false, err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM listings.search_profile WHERE id = 1)`).Scan(&existed); err != nil {
		return false, err
	}
	return existed, nil
}

// ReplaceSearchTerms stores the profile's terms, in order, replacing the previous ones.
func ReplaceSearchTerms(ctx context.Context, tx pgx.Tx, terms []Term, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM listings.search_term`); err != nil {
		return err
	}
	for i, t := range terms {
		if _, err := tx.Exec(ctx, `INSERT INTO listings.search_term (position, term, kind) VALUES ($1, $2, $3)`,
			i+1, t.Term, t.Kind); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO listings.search_profile (id, updated_at) VALUES (1, $1)
		ON CONFLICT (id) DO UPDATE SET updated_at = EXCLUDED.updated_at`, utc(now))
	return err
}
