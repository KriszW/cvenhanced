package store

import (
	"context"
	"fmt"
	"time"
)

// TrimDescriptions drops the description of at most limit listings last seen before cutoff that
// still have one, and marks them description_trimmed (retention, D-29). Every other field and the
// row stay. It returns how many it trimmed; running it again trims nothing more.
func TrimDescriptions(ctx context.Context, db DB, cutoff time.Time, limit int) (int64, error) {
	tag, err := db.Exec(ctx, `UPDATE listings.listing SET description = '', description_trimmed = true
		WHERE id IN (SELECT id FROM listings.listing WHERE last_seen_at < $1 AND description <> ''
			ORDER BY last_seen_at LIMIT $2 FOR UPDATE SKIP LOCKED)`, utc(cutoff), limit)
	if err != nil {
		return 0, fmt.Errorf("trim descriptions: %w", err)
	}
	return tag.RowsAffected(), nil
}
