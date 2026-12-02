// Package createreminders is the jobs module's reminder job (D-30): in the service's own process, it
// creates the deadline and follow-up reminders of the owners' listings that are due
// (domain.DueReminders), each one an in-app notification written with the shared base's Notify in
// the transaction that records the reminder (general rules §11: a rolled-back run notifies
// nobody). A notification carries a stable type and its parameters, never text.
//
// Safe to run twice and next to another instance or the previous release (general rules §7): a
// listing is claimed with FOR UPDATE SKIP LOCKED (a run never waits for another and skips what a
// command holds; the next run takes it), its listing and settings are read again under that lock,
// and a reminder is recorded at most once per listing, kind and due day (a unique key; INSERT … ON
// CONFLICT DO NOTHING). The notification's dedupe key is that same key, so the inbox never gets it
// twice either. Audited as jobs.reminder.create (no actor: the service made it).
package createreminders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// JobName names the job's spans, metrics (cvenhanced_job_runs_total, cvenhanced_job_duration_seconds)
// and log lines.
const JobName = "jobs.create_reminders"

// Deps are what the job needs.
type Deps struct {
	Store   store.Store
	Clock   func() time.Time
	NewID   func() uuid.UUID
	Metrics metrics.Metrics
	Logger  *zap.Logger
}

// Job is the reminder job.
type Job struct {
	d       Deps
	listing cqrs.Handler[input, []domain.Reminder]
	kick    chan struct{}
}

type input struct {
	Candidate store.ReminderCandidate
	Now       time.Time
}

// params are a reminder notification's facts (InboxNotificationParams in the API contract): the
// web app writes the text from them in the owner's language.
type params struct {
	ListingID string `json:"listing_id"`
	Title     string `json:"title"`
	Company   string `json:"company"`
	Deadline  string `json:"deadline,omitempty"`
	AppliedOn string `json:"applied_on,omitempty"`
	Days      int    `json:"days"`
}

// reminderRecord is what the audit log records of a reminder: ids, kind and days, no text.
type reminderRecord struct {
	OwnerID        string `json:"owner_id"`
	ListingID      string `json:"listing_id"`
	Kind           string `json:"kind"`
	DueOn          string `json:"due_on"`
	Days           int    `json:"days"`
	NotificationID string `json:"notification_id,omitempty"`
}

// New returns the job.
func New(d Deps) *Job {
	if d.Logger == nil {
		d.Logger = zap.NewNop()
	}
	j := &Job{d: d, kick: make(chan struct{}, 1)}
	j.listing = cqrs.Command(JobName, j.create)
	return j
}

// Kick asks the loop to run now rather than at its next tick (a command changed what is due).
func (j *Job) Kick() {
	select {
	case j.kick <- struct{}{}:
	default: // a run is asked for already
	}
}

// Loop runs the job after delay, then every interval and at once when kicked, until ctx ends. Each
// run is traced, counted and timed by the base's jobs package; a failed run is logged there and
// the next one tries again.
func (j *Job) Loop(ctx context.Context, interval, delay time.Duration) {
	job := jobs.Job{Name: JobName, Interval: interval, Delay: delay, Run: j.Run}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-j.kick:
		}
		_ = jobs.RunOnce(ctx, job, j.d.Logger)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(interval)
	}
}

// Run creates every reminder that is due now (one job run). A listing that fails does not stop
// the others; the errors are returned together.
func (j *Job) Run(ctx context.Context) error {
	now := domain.Now(j.d.Clock)
	// "Today" in any zone is at most a day before today in UTC: older deadlines have passed.
	candidates, err := j.d.Store.ReminderCandidates(ctx, domain.AddDays(domain.DateIn(now, time.UTC), -1))
	if err != nil {
		return err
	}
	settings := map[uuid.UUID]domain.ReminderSettings{}
	var errs []error
	for _, c := range candidates {
		if ctx.Err() != nil {
			break // stopping: the next start does the rest
		}
		s, ok := settings[c.OwnerID]
		if !ok {
			if s, _, err = j.d.Store.ReminderSettings(ctx, c.OwnerID); err != nil {
				errs = append(errs, err)
				continue
			}
			settings[c.OwnerID] = s
		}
		due, err := j.missing(ctx, c, s, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !due {
			continue
		}
		if _, err := j.listing(ctx, input{Candidate: c, Now: now}); err != nil && ctx.Err() == nil {
			errs = append(errs, fmt.Errorf("listing %s: %w", c.ListingID, err))
		}
	}
	return errors.Join(errs...)
}

// missing reports whether the candidate has a due reminder that was not created yet (read
// without a lock; the transaction checks again).
func (j *Job) missing(ctx context.Context, c store.ReminderCandidate, s domain.ReminderSettings, now time.Time) (bool, error) {
	loc, err := domain.LoadTimeZone(s.TimeZone)
	if err != nil {
		loc, _ = domain.LoadTimeZone(domain.DefaultTimeZone)
	}
	l := domain.Listing{ID: c.ListingID, OwnerID: c.OwnerID, Status: c.Status, Deadline: c.Deadline, AppliedAt: c.AppliedAt}
	for _, r := range domain.DueReminders(l, s, loc, now) {
		has, err := j.d.Store.HasReminder(ctx, c.ListingID, r.Kind, r.DueOn)
		if err != nil {
			return false, err
		}
		if !has {
			return true, nil
		}
	}
	return false, nil
}

// create makes the listing's due reminders in one transaction, under the listing's lock.
func (j *Job) create(ctx context.Context, in input) ([]domain.Reminder, error) {
	var created []domain.Reminder
	err := j.d.Store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		created = nil
		l, err := tx.ClaimListingForReminders(ctx, in.Candidate.OwnerID, in.Candidate.ListingID)
		if errors.Is(err, store.ErrNotFound) {
			return nil // another run or a command holds it (or it is gone): the next run looks again
		}
		if err != nil {
			return err
		}
		s, _, err := tx.ReminderSettings(ctx, l.OwnerID)
		if err != nil {
			return err
		}
		loc, err := domain.LoadTimeZone(s.TimeZone)
		if err != nil {
			j.d.Logger.Warn("reminder settings name an unknown time zone; using the default", zap.String("owner_id", l.OwnerID.String()))
			loc, _ = domain.LoadTimeZone(domain.DefaultTimeZone)
		}
		for _, due := range domain.DueReminders(l, s, loc, in.Now) {
			r := domain.Reminder{ID: j.d.NewID(), OwnerID: l.OwnerID, ListingID: l.ID, DueReminder: due, CreatedAt: in.Now}
			inserted, err := tx.InsertReminder(ctx, r)
			if err != nil {
				return err
			}
			if !inserted {
				continue
			}
			ids, err := tx.Notify(ctx, notification(l, due))
			if err != nil {
				return err
			}
			if len(ids) == 1 && ids[0] != uuid.Nil {
				r.NotificationID = ids[0]
				if err := tx.SetReminderNotification(ctx, r.ID, r.NotificationID); err != nil {
					return err
				}
			}
			record := reminderRecord{OwnerID: l.OwnerID.String(), ListingID: l.ID.String(), Kind: due.Kind,
				DueOn: due.DueOn.Format(time.DateOnly), Days: due.Days}
			if r.NotificationID != uuid.Nil {
				record.NotificationID = r.NotificationID.String()
			}
			if err := tx.Audit(ctx, audit.Entry{Action: store.ActionReminderCreate, TargetType: store.TargetReminder,
				TargetID: r.ID.String(), After: record}); err != nil {
				return err
			}
			created = append(created, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, r := range created {
		j.d.Metrics.ReminderCreated(ctx, r.Kind)
		j.d.Logger.Info("reminder created", zap.String("listing_id", r.ListingID.String()), zap.String("kind", r.Kind),
			zap.String("due_on", r.DueOn.Format(time.DateOnly)), zap.Int("days", r.Days))
	}
	return created, nil
}

// DedupeKey is the inbox's dedupe key of a reminder: the same key as the reminder's own.
func DedupeKey(listingID uuid.UUID, kind string, dueOn time.Time) string {
	return "jobs.reminder:" + listingID.String() + ":" + kind + ":" + dueOn.Format(time.DateOnly)
}

// notification is the inbox notification of a due reminder. The base needs a title; the stable
// type code stands in for it, as the web app writes every text itself (general rules §12).
func notification(l domain.Listing, due domain.DueReminder) notifications.Notification {
	p := params{ListingID: l.ID.String(), Title: l.Title, Company: l.Company, Days: due.Days}
	if due.Deadline != nil {
		p.Deadline = due.Deadline.Format(time.DateOnly)
	}
	if due.AppliedOn != nil {
		p.AppliedOn = due.AppliedOn.Format(time.DateOnly)
	}
	return notifications.Notification{
		UserID:    l.OwnerID.String(),
		Type:      due.NotificationType(),
		Title:     due.NotificationType(),
		Link:      "/jobs?listing=" + l.ID.String(),
		Data:      p,
		DedupeKey: DedupeKey(l.ID, due.Kind, due.DueOn),
	}
}
