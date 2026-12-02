//go:build integration

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/createreminders"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/metrics"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/store"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
)

// reminderJob is a reminder job on the env's store whose clock the test sets.
func (e *pgEnv) reminderJob(now *time.Time) *createreminders.Job {
	return createreminders.New(createreminders.Deps{
		Store: e.store, Clock: func() time.Time { return *now }, NewID: func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		Metrics: metrics.New(noop.NewMeterProvider().Meter("")),
	})
}

// listing saves a manual listing through the API and gives it a deadline and a status.
func (e *pgEnv) listing(t *testing.T, title, deadline, status, at string) uuid.UUID {
	t.Helper()
	code, raw := e.do(t, "POST", "/api/v1/jobs/listings/manual", map[string]string{"title": title, "company": "Example Kft.", "description_text": "A fictional listing."})
	if code != 201 {
		t.Fatalf("save: %d %s", code, raw)
	}
	var saved struct {
		Listing struct {
			ID uuid.UUID `json:"id"`
		} `json:"listing"`
	}
	_ = json.Unmarshal([]byte(raw), &saved)
	path := "/api/v1/jobs/listings/" + saved.Listing.ID.String()
	if deadline != "" {
		if code, raw := e.do(t, "PATCH", path, map[string]string{"deadline": deadline}); code != 204 {
			t.Fatalf("deadline: %d %s", code, raw)
		}
	}
	if status != "" {
		body := map[string]string{"status": status}
		if at != "" {
			body["at"] = at
		}
		if code, raw := e.do(t, "POST", path+"/status", body); code != 204 {
			t.Fatalf("status: %d %s", code, raw)
		}
	}
	return saved.Listing.ID
}

func run(t *testing.T, j *createreminders.Job) {
	t.Helper()
	if err := j.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The job run twice, and three times at once, creates one notification per due reminder: the
// listing is claimed with SKIP LOCKED and the reminder's key is unique. Each reminder is recorded
// with its notification and audited in the same transaction.
func TestTheReminderJobOnPostgresRunsTwiceAndConcurrently(t *testing.T) {
	e := newPG(t)
	ids := map[uuid.UUID]bool{}
	for range 5 {
		ids[e.listing(t, "Due tomorrow", "2026-12-15", "", "")] = true
	}
	e.listing(t, "Archived", "2026-12-15", "archived", "")
	e.listing(t, "Withdrawn", "2026-12-15", "withdrawn", "")
	e.listing(t, "Rejected", "2026-12-15", "rejected", "")
	e.listing(t, "Far away", "2027-02-01", "", "")

	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	jobs := []*createreminders.Job{e.reminderJob(&now), e.reminderJob(&now), e.reminderJob(&now)}
	var wg sync.WaitGroup
	errs := make([]error, len(jobs))
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = j.Run(context.Background())
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	run(t, jobs[0])
	// Some runs may have skipped a listing another one held; one more run finds nothing left.
	run(t, jobs[1])

	if n := e.count(t, `SELECT count(*) FROM notification`); n != 5 {
		t.Fatalf("%d notifications, want 5", n)
	}
	if n := e.count(t, `SELECT count(*) FROM jobs.reminder r JOIN notification n ON n.id = r.notification_id
		WHERE n.type = 'jobs.reminder.deadline' AND n.title = n.type AND n.body = '' AND n.user_id = $1
		AND n.link = '/jobs?listing=' || r.listing_id AND n.dedupe_key = 'jobs.reminder:' || r.listing_id || ':deadline:2026-12-14'
		AND n.data->>'days' = '1' AND n.data->>'deadline' = '2026-12-15' AND r.due_on = '2026-12-14'`, owner.String()); n != 5 {
		t.Errorf("%d reminders recorded with their notification", n)
	}
	rows, err := e.db.Pool.Query(context.Background(), `SELECT DISTINCT data->>'listing_id' FROM notification`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil || !ids[id] {
			t.Errorf("a notification for %s", id)
		}
	}
	rows.Close()
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'jobs.reminder.create' AND actor_id IS NULL
		AND target_type = 'jobs.reminder' AND after->>'kind' = 'deadline' AND after->>'notification_id' IS NOT NULL`); n != 5 {
		t.Errorf("%d audit records", n)
	}
	if n := e.count(t, `SELECT count(*) FROM notification_delivery`); n != 0 {
		t.Errorf("%d outbox rows: there is no external channel", n)
	}
}

// A deadline edit may create a reminder for the new date, never one for a day that had one.
func TestDeadlineEditsOnPostgres(t *testing.T) {
	e := newPG(t)
	id := e.listing(t, "Moving deadline", "2026-12-15", "", "")
	path := "/api/v1/jobs/listings/" + id.String()
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	j := e.reminderJob(&now)
	steps := []struct {
		day, deadline string
		total         int
	}{
		{"2026-12-12", "", 1},           // three days before the 15th
		{"2026-12-13", "", 1},           // still the three-day one
		{"2026-12-13", "2026-12-20", 1}, // moved: nothing due yet
		{"2026-12-17", "", 2},           // three days before the 20th
		{"2026-12-17", "2026-12-18", 2}, // moved: the one-day reminder of the 18th falls on the 17th, which had one
		{"2026-12-18", "", 3},           // on the day
		{"2026-12-19", "", 3},           // passed
	}
	for i, s := range steps {
		if s.deadline != "" {
			if code, raw := e.do(t, "PATCH", path, map[string]string{"deadline": s.deadline}); code != 204 {
				t.Fatalf("step %d: %d %s", i, code, raw)
			}
		}
		d, _ := time.Parse(time.DateOnly, s.day)
		now = d.Add(9 * time.Hour)
		run(t, j)
		run(t, j)
		if n := e.count(t, `SELECT count(*) FROM notification`); n != s.total {
			t.Fatalf("step %d (%s): %d notifications, want %d", i, s.day, n, s.total)
		}
	}
	if n := e.count(t, `SELECT count(DISTINCT due_on) FROM jobs.reminder WHERE listing_id = $1`, id); n != 3 {
		t.Errorf("%d distinct due days", n)
	}
}

// A follow-up comes after the configured days while the listing is applied; the owner's time
// zone decides the day of applying.
func TestFollowUpOnPostgres(t *testing.T) {
	e := newPG(t)
	e.listing(t, "Applied", "", "applied", "2026-11-20T23:30:00Z") // 00:30 on the 21st in Budapest
	now := time.Date(2026, 11, 27, 22, 0, 0, 0, time.UTC)          // 23:00 on the 27th
	j := e.reminderJob(&now)
	run(t, j)
	if n := e.count(t, `SELECT count(*) FROM notification`); n != 0 {
		t.Fatalf("%d notifications before the seventh day", n)
	}
	now = time.Date(2026, 11, 27, 23, 30, 0, 0, time.UTC) // 00:30 on the 28th
	run(t, j)
	run(t, j)
	if n := e.count(t, `SELECT count(*) FROM notification WHERE type = 'jobs.reminder.follow_up' AND data->>'applied_on' = '2026-11-21' AND data->>'days' = '7'`); n != 1 {
		t.Errorf("%d follow-ups", n)
	}
}

// A listing another transaction holds (a command editing it, another run) is skipped, not waited
// for; the next run takes it.
func TestALockedListingIsSkipped(t *testing.T) {
	e := newPG(t)
	id := e.listing(t, "Locked", "2026-12-15", "", "")
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	j := e.reminderJob(&now)

	ctx := context.Background()
	tx, err := e.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM jobs.listing WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- j.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run waited for the locked listing")
	}
	if n := e.count(t, `SELECT count(*) FROM notification`); n != 0 {
		t.Errorf("%d notifications while locked", n)
	}
	_ = tx.Rollback(ctx)
	run(t, j)
	if n := e.count(t, `SELECT count(*) FROM notification`); n != 1 {
		t.Errorf("%d notifications after the lock", n)
	}
}

// Notify writes in the command's transaction: a rolled-back command leaves no notification (and no
// audit record), a committed one leaves both.
func TestNotifyIsPartOfTheTransaction(t *testing.T) {
	e := newPG(t)
	note := notifications.Notification{UserID: owner.String(), Type: "jobs.reminder.deadline", Title: "jobs.reminder.deadline", Link: "/jobs"}
	command := func(fail bool) error {
		return e.store.InTx(context.Background(), func(ctx context.Context, tx store.Tx) error {
			if _, err := tx.Notify(ctx, note); err != nil {
				return err
			}
			if err := tx.Audit(ctx, audit.Entry{Action: "jobs.test", TargetType: "jobs.test", TargetID: "1"}); err != nil {
				return err
			}
			if fail {
				return errors.New("the command fails after notifying")
			}
			return nil
		})
	}
	if err := command(true); err == nil {
		t.Fatal("expected the failure")
	}
	if n := e.count(t, `SELECT count(*) FROM notification`) + e.count(t, `SELECT count(*) FROM audit_log`); n != 0 {
		t.Fatalf("a rolled-back command left %d rows", n)
	}
	if err := command(false); err != nil {
		t.Fatal(err)
	}
	if e.count(t, `SELECT count(*) FROM notification`) != 1 || e.count(t, `SELECT count(*) FROM audit_log`) != 1 {
		t.Error("a committed command left no notification")
	}
}

// The settings on PostgreSQL: saved, read back, audited; reminders and settings cannot be deleted
// by the app role.
func TestReminderSettingsOnPostgres(t *testing.T) {
	e := newPG(t)
	body := map[string]any{"enabled": true, "deadline_days_before": []int{0, 2}, "follow_up_after_days": 14, "time_zone": "Asia/Kathmandu"}
	if code, raw := e.do(t, "PUT", "/api/v1/jobs/reminder-settings", body); code != 204 {
		t.Fatalf("save: %d %s", code, raw)
	}
	code, raw := e.do(t, "GET", "/api/v1/jobs/reminder-settings", nil)
	if code != 200 || strings.TrimSpace(raw) != `{"deadline_days_before":[2,0],"enabled":true,"follow_up_after_days":14,"time_zone":"Asia/Kathmandu"}` {
		t.Errorf("read back: %d %s", code, raw)
	}
	body["follow_up_after_days"] = nil
	if code, raw := e.do(t, "PUT", "/api/v1/jobs/reminder-settings", body); code != 204 {
		t.Fatalf("save again: %d %s", code, raw)
	}
	if _, raw := e.do(t, "GET", "/api/v1/jobs/reminder-settings", nil); !strings.Contains(raw, `"follow_up_after_days":null`) {
		t.Errorf("follow-up off: %s", raw)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action = 'jobs.reminder_settings.update' AND actor_id = $1 AND target_id = $1`, owner.String()); n != 2 {
		t.Errorf("%d audit records", n)
	}
	for _, table := range []string{"jobs.reminder", "jobs.reminder_settings"} {
		if _, err := e.db.Pool.Exec(context.Background(), `DELETE FROM `+table); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("the app role deleted from %s: %v", table, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM jobs.reminder_settings WHERE owner_id = $1 AND time_zone = 'Asia/Kathmandu'
		AND deadline_days_before = '{2,0}' AND follow_up_after_days IS NULL`, owner); n != 1 {
		t.Errorf("%d stored settings rows", n)
	}
}
