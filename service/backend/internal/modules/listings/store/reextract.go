package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// LockListingsAfter reads and locks for the transaction up to limit listings with an id after
// the given one (uuid.Nil: from the first), posted since then (zero: any time), in id order: one
// batch of the re-extraction.
func LockListingsAfter(ctx context.Context, tx pgx.Tx, after uuid.UUID, since time.Time, limit int) ([]Listing, error) {
	// Nobody's marks: the user "" has none.
	return collectListings(tx.Query(ctx, `SELECT `+selectListing(true)+` FROM `+fromListing(4)+`
		WHERE l.id > $1 AND l.posted_at >= $2 ORDER BY l.id LIMIT $3 FOR UPDATE OF l`, after, utc(since), limit, ""))
}

// UpdateDerived stores a listing's derived fields: those the extraction computes from its title,
// description, location and salary texts (work mode, places, remote scope, seniority, employment
// type, salary, technologies). The texts, the dedupe keys and the times stay.
func UpdateDerived(ctx context.Context, tx pgx.Tx, id uuid.UUID, f ListingFields) error {
	c, err := f.columns()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE listings.listing SET work_mode = $2, cities = $3, countries = $4, remote_scope = $5,
		seniority = $6, employment_type = $7, salary_min = $8, salary_max = $9, salary_currency = $10,
		salary_period = $11, tech = $12, required_languages = $13 WHERE id = $1`,
		id, c.workMode, c.cities, c.countries, c.scope, c.seniority, c.employment, c.salaryMin, c.salaryMax,
		c.salaryCurrency, c.salaryPeriod, c.tech, c.requiredLanguages)
	if err != nil {
		return fmt.Errorf("update derived fields: %w", err)
	}
	return nil
}
