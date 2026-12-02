package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const reminderSettingsQuery = `SELECT enabled, deadline_days_before, follow_up_after_days, time_zone
	FROM jobs.reminder_settings WHERE owner_id = $1`

func readReminderSettings(ctx context.Context, q rowQuerier, ownerID uuid.UUID, lock bool) (domain.ReminderSettings, bool, error) {
	var (
		s        domain.ReminderSettings
		days     []int32
		followUp *int32
	)
	sql := reminderSettingsQuery
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, ownerID).Scan(&s.Enabled, &days, &followUp, &s.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DefaultReminderSettings(), false, nil
	}
	if err != nil {
		return domain.ReminderSettings{}, false, fmt.Errorf("read reminder settings: %w", err)
	}
	s.DeadlineDaysBefore = make([]int, 0, len(days))
	for _, d := range days {
		s.DeadlineDaysBefore = append(s.DeadlineDaysBefore, int(d))
	}
	if followUp != nil {
		n := int(*followUp)
		s.FollowUpAfterDays = &n
	}
	return s, true, nil
}

// ReminderSettings implements Store.
func (s *Postgres) ReminderSettings(ctx context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	return readReminderSettings(ctx, s.pool, ownerID, false)
}

// ReminderCandidates implements Store.
func (s *Postgres) ReminderCandidates(ctx context.Context, deadlineFrom time.Time) ([]ReminderCandidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT owner_id, id, status, deadline, applied_at FROM jobs.listing
		WHERE (status = 'saved' AND deadline >= $1::date) OR (status = 'applied' AND applied_at IS NOT NULL)
		ORDER BY id`, deadlineFrom.UTC().Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("list reminder candidates: %w", err)
	}
	defer rows.Close()
	var out []ReminderCandidate
	for rows.Next() {
		var (
			c      ReminderCandidate
			status string
		)
		if err := rows.Scan(&c.OwnerID, &c.ListingID, &status, &c.Deadline, &c.AppliedAt); err != nil {
			return nil, fmt.Errorf("list reminder candidates: %w", err)
		}
		c.Status, c.Deadline, c.AppliedAt = domain.Status(status), utc(c.Deadline), utc(c.AppliedAt)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list reminder candidates: %w", err)
	}
	return out, nil
}

// HasReminder implements Store.
func (s *Postgres) HasReminder(ctx context.Context, listingID uuid.UUID, kind string, dueOn time.Time) (bool, error) {
	var found bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs.reminder WHERE listing_id = $1 AND kind = $2 AND due_on = $3::date)`,
		listingID, kind, dueOn.UTC().Format(time.DateOnly)).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("look up reminder: %w", err)
	}
	return found, nil
}

func (t pgTx) ReminderSettings(ctx context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	return readReminderSettings(ctx, t.tx, ownerID, false)
}

func (t pgTx) ReminderSettingsForUpdate(ctx context.Context, ownerID uuid.UUID) (domain.ReminderSettings, bool, error) {
	return readReminderSettings(ctx, t.tx, ownerID, true)
}

func (t pgTx) SaveReminderSettings(ctx context.Context, ownerID uuid.UUID, s domain.ReminderSettings, now time.Time) error {
	days := make([]int32, 0, len(s.DeadlineDaysBefore))
	for _, d := range s.DeadlineDaysBefore {
		days = append(days, int32(d)) //nolint:gosec // 0-30, checked by domain.CheckReminderSettings
	}
	var followUp *int32
	if s.FollowUpAfterDays != nil {
		n := int32(*s.FollowUpAfterDays) //nolint:gosec // 1-60, checked by domain.CheckReminderSettings
		followUp = &n
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO jobs.reminder_settings
		(owner_id, enabled, deadline_days_before, follow_up_after_days, time_zone, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		ON CONFLICT (owner_id) DO UPDATE SET enabled = excluded.enabled, deadline_days_before = excluded.deadline_days_before,
			follow_up_after_days = excluded.follow_up_after_days, time_zone = excluded.time_zone, updated_at = excluded.updated_at`,
		ownerID, s.Enabled, days, followUp, s.TimeZone, now)
	if err != nil {
		return fmt.Errorf("save reminder settings: %w", err)
	}
	return nil
}

func (t pgTx) ClaimListingForReminders(ctx context.Context, ownerID, id uuid.UUID) (domain.Listing, error) {
	return scanListing(t.tx.QueryRow(ctx, `SELECT `+listingColumns+` FROM jobs.listing WHERE id = $1 AND owner_id = $2
		FOR UPDATE SKIP LOCKED`, id, ownerID))
}

func dateOrNil(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.DateOnly)
	return &s
}

func (t pgTx) InsertReminder(ctx context.Context, r domain.Reminder) (bool, error) {
	var id uuid.UUID
	err := t.tx.QueryRow(ctx, `INSERT INTO jobs.reminder
		(id, owner_id, listing_id, kind, due_on, days, deadline, applied_on, created_at)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7::date, $8::date, $9)
		ON CONFLICT (listing_id, kind, due_on) DO NOTHING RETURNING id`,
		r.ID, r.OwnerID, r.ListingID, r.Kind, r.DueOn.UTC().Format(time.DateOnly), r.Days,
		dateOrNil(r.Deadline), dateOrNil(r.AppliedOn), r.CreatedAt).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert reminder: %w", err)
	}
	return true, nil
}

func (t pgTx) SetReminderNotification(ctx context.Context, reminderID, notificationID uuid.UUID) error {
	if _, err := t.tx.Exec(ctx, `UPDATE jobs.reminder SET notification_id = $2 WHERE id = $1`, reminderID, notificationID); err != nil {
		return fmt.Errorf("record the reminder's notification: %w", err)
	}
	return nil
}

func (t pgTx) Notify(ctx context.Context, notes ...notifications.Notification) ([]uuid.UUID, error) {
	if t.notifier == nil {
		return nil, errors.New("jobs store: no notifier wired")
	}
	return t.notifier.Notify(ctx, t.tx, notes...)
}
