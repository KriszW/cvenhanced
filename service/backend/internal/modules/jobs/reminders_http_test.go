package jobs_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/commands/createreminders"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/jobs/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/google/uuid"
)

const settingsPath = "/api/v1/jobs/reminder-settings"

// listingWith saves a manual listing and gives it a deadline (YYYY-MM-DD, "" for none) and a
// status other than saved when asked.
func (e *env) listingWith(title, deadline string, status domain.Status) uuid.UUID {
	e.t.Helper()
	code, raw := e.do("POST", "/api/v1/jobs/listings/manual", map[string]string{"title": title, "company": "Example Kft.", "description_text": "A fictional listing."})
	if code != 201 {
		e.t.Fatalf("save: %d %s", code, raw)
	}
	var saved api.ListingSaved
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		e.t.Fatal(err)
	}
	path := "/api/v1/jobs/listings/" + saved.Listing.Id.String()
	if deadline != "" {
		if code, raw := e.do("PATCH", path, map[string]string{"deadline": deadline}); code != 204 {
			e.t.Fatalf("deadline: %d %s", code, raw)
		}
	}
	if status != "" && status != domain.StatusSaved {
		if code, raw := e.do("POST", path+"/status", map[string]string{"status": string(status)}); code != 204 {
			e.t.Fatalf("status: %d %s", code, raw)
		}
	}
	return saved.Listing.Id
}

func (e *env) runReminders() {
	e.t.Helper()
	if err := e.wiring.Reminders.Run(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) settings() api.ReminderSettings {
	e.t.Helper()
	code, raw := e.do("GET", settingsPath, nil)
	if code != 200 {
		e.t.Fatalf("settings: %d %s", code, raw)
	}
	var s api.ReminderSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func TestReminderSettings(t *testing.T) {
	e := newEnv(t)
	got := e.settings()
	if !got.Enabled || len(got.DeadlineDaysBefore) != 3 || got.DeadlineDaysBefore[0] != 3 || got.DeadlineDaysBefore[2] != 0 ||
		got.FollowUpAfterDays == nil || *got.FollowUpAfterDays != 7 || got.TimeZone != "Europe/Budapest" {
		t.Errorf("defaults %+v", got)
	}

	body := map[string]any{"enabled": true, "deadline_days_before": []int{0, 5}, "follow_up_after_days": nil, "time_zone": "America/New_York"}
	if code, raw := e.do("PUT", settingsPath, body); code != 204 {
		t.Fatalf("save: %d %s", code, raw)
	}
	got = e.settings()
	if !got.Enabled || len(got.DeadlineDaysBefore) != 2 || got.DeadlineDaysBefore[0] != 5 || got.DeadlineDaysBefore[1] != 0 ||
		got.FollowUpAfterDays != nil || got.TimeZone != "America/New_York" {
		t.Errorf("saved %+v", got)
	}
	// The same settings again change nothing: no second audit record.
	if code, raw := e.do("PUT", settingsPath, body); code != 204 {
		t.Fatalf("save again: %d %s", code, raw)
	}
	audits := e.store.Audits()
	if len(audits) != 1 || audits[0].Action != "jobs.reminder_settings.update" || audits[0].TargetID != owner.String() || audits[0].ActorID != owner.String() {
		t.Fatalf("audit %+v", audits)
	}
	before, _ := json.Marshal(audits[0].Before)
	after, _ := json.Marshal(audits[0].After)
	if !strings.Contains(string(before), `"default":true`) || !strings.Contains(string(before), `"time_zone":"Europe/Budapest"`) ||
		!strings.Contains(string(after), `"deadline_days_before":[5,0]`) || !strings.Contains(string(after), `"follow_up_after_days":null`) {
		t.Errorf("audit before %s after %s", before, after)
	}

	// Another owner has their own settings.
	if code, raw := e.do("GET", settingsPath, nil, ownerHeader, otherOwner.String()); code != 200 || !strings.Contains(raw, `"Europe/Budapest"`) {
		t.Errorf("other owner: %d %s", code, raw)
	}
}

func TestReminderSettingsAreChecked(t *testing.T) {
	e := newEnv(t)
	valid := func() map[string]any {
		return map[string]any{"enabled": true, "deadline_days_before": []int{3, 1}, "follow_up_after_days": 7, "time_zone": "Europe/Budapest"}
	}
	tests := []struct {
		name   string
		change func(map[string]any)
		field  string
	}{
		{"an unknown zone", func(b map[string]any) { b["time_zone"] = "Mars/Olympus_Mons" }, "/time_zone"},
		{"the server's zone", func(b map[string]any) { b["time_zone"] = "Local" }, "/time_zone"},
		{"a zone that is a path", func(b map[string]any) { b["time_zone"] = "../etc/passwd" }, "/time_zone"},
		{"four days", func(b map[string]any) { b["deadline_days_before"] = []int{4, 3, 2, 1} }, "/deadline_days_before"},
		{"31 days", func(b map[string]any) { b["deadline_days_before"] = []int{31} }, "/deadline_days_before/0"},
		{"a repeated day", func(b map[string]any) { b["deadline_days_before"] = []int{1, 1} }, "/deadline_days_before"},
		{"a follow-up after 0 days", func(b map[string]any) { b["follow_up_after_days"] = 0 }, "/follow_up_after_days"},
		{"a follow-up after 61 days", func(b map[string]any) { b["follow_up_after_days"] = 61 }, "/follow_up_after_days"},
		{"no zone", func(b map[string]any) { delete(b, "time_zone") }, "/time_zone"},
		{"an unknown field", func(b map[string]any) { b["email"] = true }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := valid()
			tt.change(b)
			code, raw := e.do("PUT", settingsPath, b)
			expectError(t, code, raw, apierrors.ValidationFailed)
			if tt.field != "" && !strings.Contains(raw, `"field":"`+tt.field) {
				t.Errorf("no error on %s: %s", tt.field, raw)
			}
		})
	}
	if len(e.store.Audits()) != 0 {
		t.Error("a refused save was audited")
	}
}

// The job creates a due reminder once, as an inbox notification with a stable type and its
// parameters (no text); a second run, or a run on the next tick, adds nothing.
func TestTheReminderJobNotifiesOnce(t *testing.T) {
	e := newEnv(t)
	// The test clock starts at 2026-11-28 09:00 UTC (10:00 in Budapest): the deadline is tomorrow.
	id := e.listingWith("Platform Engineer", "2026-11-29", "")
	e.listingWith("No deadline", "", "")
	e.listingWith("Far away", "2027-03-01", "")
	e.runReminders()
	e.runReminders()

	notes := e.store.Notifications()
	if len(notes) != 1 {
		t.Fatalf("%d notifications: %+v", len(notes), notes)
	}
	n := notes[0]
	data, _ := json.Marshal(n.Data)
	if n.Type != "jobs.reminder.deadline" || n.Title != n.Type || n.Body != "" || n.UserID != owner.String() ||
		n.Link != "/jobs?listing="+id.String() || n.DedupeKey != createreminders.DedupeKey(id, "deadline", time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("notification %+v", n)
	}
	want := `{"listing_id":"` + id.String() + `","title":"Platform Engineer","company":"Example Kft.","deadline":"2026-11-29","days":1}`
	if string(data) != want {
		t.Errorf("parameters %s, want %s", data, want)
	}
	reminders := e.store.Reminders()
	if len(reminders) != 1 || reminders[0].NotificationID != n.ID || reminders[0].Kind != "deadline" || reminders[0].Days != 1 {
		t.Errorf("reminders %+v", reminders)
	}
	var created []string
	for _, a := range e.store.Audits() {
		if a.Action == "jobs.reminder.create" {
			created = append(created, a.TargetID)
			if a.ActorID != "" {
				t.Errorf("the job audited with actor %q", a.ActorID)
			}
		}
	}
	if len(created) != 1 || created[0] != reminders[0].ID.String() {
		t.Errorf("audited %v", created)
	}
	if got := e.counter("cvenhanced_jobs_reminders_created", "kind", "deadline"); got != 1 {
		t.Errorf("metric %d", got)
	}
}

// Archived, withdrawn and rejected listings (and the others past saved) get no deadline reminder;
// switched-off reminders give none at all.
func TestNoRemindersForClosedListingsOrWhenOff(t *testing.T) {
	e := newEnv(t)
	for _, status := range []domain.Status{domain.StatusArchived, domain.StatusWithdrawn, domain.StatusRejected, domain.StatusInterviewing, domain.StatusOffer} {
		e.listingWith("Closed "+string(status), "2026-11-29", status)
	}
	e.runReminders()
	if n := len(e.store.Notifications()); n != 0 {
		t.Fatalf("%d notifications for closed listings", n)
	}

	off := map[string]any{"enabled": false, "deadline_days_before": []int{3, 1, 0}, "follow_up_after_days": 7, "time_zone": "Europe/Budapest"}
	if code, raw := e.do("PUT", settingsPath, off); code != 204 {
		t.Fatalf("switch off: %d %s", code, raw)
	}
	e.listingWith("Open", "2026-11-29", "")
	e.runReminders()
	if n := len(e.store.Notifications()); n != 0 {
		t.Fatalf("%d notifications while switched off", n)
	}
	off["enabled"] = true
	if code, raw := e.do("PUT", settingsPath, off); code != 204 {
		t.Fatalf("switch on: %d %s", code, raw)
	}
	e.runReminders()
	if n := len(e.store.Notifications()); n != 1 {
		t.Errorf("%d notifications after switching on", n)
	}
}

// A follow-up comes N days after applying while the listing is still applied.
func TestFollowUpReminder(t *testing.T) {
	e := newEnv(t)
	id := e.listingWith("Applied a week ago", "", "")
	at := e.now.Add(-8 * 24 * time.Hour).Format(time.RFC3339)
	if code, raw := e.do("POST", "/api/v1/jobs/listings/"+id.String()+"/status", map[string]string{"status": "applied", "at": at}); code != 204 {
		t.Fatalf("applied: %d %s", code, raw)
	}
	e.listingWith("Applied today", "", domain.StatusApplied)
	e.runReminders()
	notes := e.store.Notifications()
	if len(notes) != 1 || notes[0].Type != "jobs.reminder.follow_up" {
		t.Fatalf("notifications %+v", notes)
	}
	data, _ := json.Marshal(notes[0].Data)
	if !strings.Contains(string(data), `"applied_on":"2026-11-20"`) || !strings.Contains(string(data), `"days":8`) {
		t.Errorf("parameters %s", data)
	}
}

// A listing the extension marked as applied by itself (A-09) gets its follow-up like any other: the
// origin of the move changes nothing for the reminders, and the move wakes the job.
func TestAnAutomaticallyAppliedListingGetsItsFollowUp(t *testing.T) {
	e := newEnv(t)
	id := e.listingWith("Sent from the extension", "", "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.wiring.Reminders.Loop(ctx, time.Hour, time.Hour)
	}()
	defer func() {
		cancel()
		<-done
	}()
	at := e.now.Add(-7*24*time.Hour - time.Hour).Format(time.RFC3339)
	body := map[string]string{"status": "applied", "at": at, "origin": "extension_auto"}
	if code, raw := e.do("POST", "/api/v1/jobs/listings/"+id.String()+"/status", body); code != 204 {
		t.Fatalf("applied: %d %s", code, raw)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(e.store.Notifications()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the automatic mark did not wake the reminder job")
		}
		time.Sleep(10 * time.Millisecond)
	}
	notes := e.store.Notifications()
	if len(notes) != 1 || notes[0].Type != "jobs.reminder.follow_up" {
		t.Fatalf("notifications %+v", notes)
	}
}

// Changing the deadline, a status or the settings wakes the job, so a reminder they make due comes
// at once rather than at the next tick.
func TestCommandsWakeTheReminderJob(t *testing.T) {
	e := newEnv(t)
	id := e.listingWith("Wake me", "", "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.wiring.Reminders.Loop(ctx, time.Hour, time.Hour)
	}()
	defer func() {
		cancel()
		<-done
	}()
	if code, raw := e.do("PATCH", "/api/v1/jobs/listings/"+id.String(), map[string]string{"deadline": "2026-11-29"}); code != 204 {
		t.Fatalf("deadline: %d %s", code, raw)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(e.store.Notifications()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the deadline change did not wake the reminder job")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
