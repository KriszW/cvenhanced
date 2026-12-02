package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := LoadTimeZone(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return loc
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func instant(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func intp(n int) *int { return &n }

// "Today" is the owner's calendar date, also across summer-time changes and in zones far from UTC.
func TestDateIn(t *testing.T) {
	tests := []struct {
		zone, at, want string
	}{
		{"Europe/Budapest", "2026-03-28T22:59:00Z", "2026-03-28"}, // 23:59 CET
		{"Europe/Budapest", "2026-03-28T23:30:00Z", "2026-03-29"}, // 00:30 CET, the night summer time starts
		{"Europe/Budapest", "2026-03-29T21:59:00Z", "2026-03-29"}, // 23:59 CEST
		{"Europe/Budapest", "2026-03-29T22:30:00Z", "2026-03-30"}, // 00:30 CEST
		{"Europe/Budapest", "2026-10-24T22:30:00Z", "2026-10-25"}, // 00:30 CEST, the night summer time ends
		{"Europe/Budapest", "2026-10-25T22:30:00Z", "2026-10-25"}, // 23:30 CET
		{"Europe/Budapest", "2026-10-25T23:30:00Z", "2026-10-26"}, // 00:30 CET
		{"America/New_York", "2026-11-28T03:00:00Z", "2026-11-27"},
		{"America/New_York", "2026-03-08T06:30:00Z", "2026-03-08"}, // 01:30 EST, before the spring jump
		{"Pacific/Kiritimati", "2026-11-28T10:00:00Z", "2026-11-29"},
		{"Asia/Kathmandu", "2026-11-28T18:14:00Z", "2026-11-28"}, // 23:59 (+05:45)
		{"Asia/Kathmandu", "2026-11-28T18:15:00Z", "2026-11-29"},
		{"UTC", "2026-12-31T23:59:59Z", "2026-12-31"},
	}
	for _, tt := range tests {
		if got := DateIn(instant(tt.at), zone(t, tt.zone)).Format(time.DateOnly); got != tt.want {
			t.Errorf("%s at %s: %s, want %s", tt.zone, tt.at, got, tt.want)
		}
	}
}

func TestCalendarDays(t *testing.T) {
	tests := []struct {
		from string
		n    int
		want string
	}{
		{"2026-03-28", 2, "2026-03-30"}, // across the summer-time change: still two days
		{"2026-10-24", 3, "2026-10-27"},
		{"2026-12-30", 3, "2027-01-02"},
		{"2028-02-28", 1, "2028-02-29"},
		{"2026-03-01", -1, "2026-02-28"},
	}
	for _, tt := range tests {
		got := AddDays(day(tt.from), tt.n)
		if got.Format(time.DateOnly) != tt.want || DaysBetween(day(tt.from), got) != tt.n {
			t.Errorf("%s %+d = %s (%d days), want %s", tt.from, tt.n, got.Format(time.DateOnly), DaysBetween(day(tt.from), got), tt.want)
		}
	}
}

func saved(deadline string) Listing {
	d := day(deadline)
	return Listing{Status: StatusSaved, Deadline: &d}
}

func dueKeys(rs []DueReminder) string {
	var keys []string
	for _, r := range rs {
		keys = append(keys, fmt.Sprintf("%s@%s/%d", r.Kind, r.DueOn.Format(time.DateOnly), r.Days))
	}
	return strings.Join(keys, ",")
}

// A saved listing's deadline reminder: the nearest configured day that has come, with the days
// really left; nothing before the first one or after the deadline.
func TestDeadlineReminders(t *testing.T) {
	budapest := zone(t, "Europe/Budapest")
	defaults := DefaultReminderSettings()
	tests := []struct {
		name     string
		listing  Listing
		settings ReminderSettings
		now      string
		want     string
	}{
		{"too early", saved("2026-12-15"), defaults, "2026-12-11T09:00:00Z", ""},
		{"three days before", saved("2026-12-15"), defaults, "2026-12-12T09:00:00Z", "deadline@2026-12-12/3"},
		{"two days before: still the three-day one", saved("2026-12-15"), defaults, "2026-12-13T09:00:00Z", "deadline@2026-12-12/2"},
		{"the day before", saved("2026-12-15"), defaults, "2026-12-14T09:00:00Z", "deadline@2026-12-14/1"},
		{"on the day", saved("2026-12-15"), defaults, "2026-12-15T22:30:00Z", "deadline@2026-12-15/0"},
		{"passed", saved("2026-12-15"), defaults, "2026-12-15T23:30:00Z", ""}, // 00:30 on the 16th in Budapest
		{"the day before, in the owner's zone", saved("2026-12-15"), defaults, "2026-12-13T23:30:00Z", "deadline@2026-12-14/1"},
		{"only the days chosen", saved("2026-12-15"), ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{7}, TimeZone: "UTC"}, "2026-12-15T09:00:00Z", "deadline@2026-12-08/0"},
		{"no deadline days", saved("2026-12-15"), ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{}, TimeZone: "UTC"}, "2026-12-15T09:00:00Z", ""},
		{"switched off", saved("2026-12-15"), ReminderSettings{Enabled: false, DeadlineDaysBefore: []int{3, 1, 0}, TimeZone: "UTC"}, "2026-12-14T09:00:00Z", ""},
		{"no deadline", Listing{Status: StatusSaved}, defaults, "2026-12-14T09:00:00Z", ""},
		// The night summer time starts: the date in Budapest is already the 29th.
		{"across the spring change", saved("2026-03-30"), defaults, "2026-03-28T23:30:00Z", "deadline@2026-03-29/1"},
		{"across the autumn change", saved("2026-10-26"), defaults, "2026-10-25T23:30:00Z", "deadline@2026-10-26/0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dueKeys(DueReminders(tt.listing, tt.settings, budapest, instant(tt.now))); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	// The owner's zone decides: in New York the same moment is still the 28th of March.
	if got := dueKeys(DueReminders(saved("2026-03-30"), defaults, zone(t, "America/New_York"), instant("2026-03-28T23:30:00Z"))); got != "deadline@2026-03-27/2" {
		t.Errorf("New York: %q", got)
	}
}

// Only saved listings get deadline reminders and only applied ones follow-ups: archived,
// withdrawn, rejected, interviewing and offer listings get none.
func TestRemindersByStatus(t *testing.T) {
	budapest := zone(t, "Europe/Budapest")
	deadline := day("2026-12-15")
	applied := instant("2026-12-01T10:00:00Z")
	now := instant("2026-12-14T09:00:00Z")
	for _, status := range Statuses {
		l := Listing{Status: status, Deadline: &deadline, AppliedAt: &applied}
		got := dueKeys(DueReminders(l, DefaultReminderSettings(), budapest, now))
		want := map[Status]string{StatusSaved: "deadline@2026-12-14/1", StatusApplied: "follow_up@2026-12-08/13"}[status]
		if got != want {
			t.Errorf("%s: %q, want %q", status, got, want)
		}
	}
}

func TestFollowUpReminders(t *testing.T) {
	budapest := zone(t, "Europe/Budapest")
	appliedAt := func(s string) Listing {
		at := instant(s)
		return Listing{Status: StatusApplied, AppliedAt: &at}
	}
	tests := []struct {
		name     string
		listing  Listing
		followUp *int
		now      string
		want     string
	}{
		{"not yet", appliedAt("2026-11-20T10:00:00Z"), intp(7), "2026-11-26T22:00:00Z", ""},
		{"on the day", appliedAt("2026-11-20T10:00:00Z"), intp(7), "2026-11-26T23:30:00Z", "follow_up@2026-11-27/7"},
		{"later: once, the same day key", appliedAt("2026-11-20T10:00:00Z"), intp(7), "2026-12-30T09:00:00Z", "follow_up@2026-11-27/40"},
		// Applied at 00:30 in Budapest (23:30 UTC the day before): the day of applying is Budapest's.
		{"the day of applying is the owner's", appliedAt("2026-11-20T23:30:00Z"), intp(1), "2026-11-21T23:30:00Z", "follow_up@2026-11-22/1"},
		{"across the autumn change", appliedAt("2026-10-24T22:30:00Z"), intp(1), "2026-10-25T23:30:00Z", "follow_up@2026-10-26/1"},
		{"no follow-up", appliedAt("2026-11-20T10:00:00Z"), nil, "2026-12-30T09:00:00Z", ""},
		{"no time of applying", Listing{Status: StatusApplied}, intp(7), "2026-12-30T09:00:00Z", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultReminderSettings()
			s.FollowUpAfterDays = tt.followUp
			if got := dueKeys(DueReminders(tt.listing, s, budapest, instant(tt.now))); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// keysOver runs the reminder rules once a day at 09:00 UTC from from to to and returns the
// distinct (kind, due day) keys in the order they first came: what the job would create.
func keysOver(t *testing.T, from, to string, listing func(day time.Time) Listing, settings func(day time.Time) ReminderSettings) []string {
	t.Helper()
	budapest := zone(t, "Europe/Budapest")
	var keys []string
	for d := day(from); !d.After(day(to)); d = AddDays(d, 1) {
		for _, r := range DueReminders(listing(d), settings(d), budapest, d.Add(9*time.Hour)) {
			key := r.Kind + "@" + r.DueOn.Format(time.DateOnly)
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	return keys
}

// Idempotency: one reminder per listing, kind and due day. A run every day creates three for a
// deadline (3 and 1 days before, on the day), never more; a changed deadline may create new ones
// for the new date but never repeats one.
func TestReminderKeys(t *testing.T) {
	defaults := func(time.Time) ReminderSettings { return DefaultReminderSettings() }
	fixed := func(time.Time) Listing { return saved("2026-12-15") }
	if got := keysOver(t, "2026-12-01", "2026-12-20", fixed, defaults); !slices.Equal(got, []string{"deadline@2026-12-12", "deadline@2026-12-14", "deadline@2026-12-15"}) {
		t.Errorf("a fixed deadline: %v", got)
	}

	// Moved from the 15th to the 20th on the 13th (after the three-day reminder came).
	later := func(d time.Time) Listing {
		if d.Before(day("2026-12-13")) {
			return saved("2026-12-15")
		}
		return saved("2026-12-20")
	}
	if got := keysOver(t, "2026-12-01", "2026-12-25", later, defaults); !slices.Equal(got, []string{"deadline@2026-12-12", "deadline@2026-12-17", "deadline@2026-12-19", "deadline@2026-12-20"}) {
		t.Errorf("a later deadline: %v", got)
	}

	// Moved from the 15th to the 17th on the 14th: the new date's three-day reminder falls on the
	// 14th, the day of the old date's one-day reminder, so that day has one reminder, not two.
	twoLater := func(d time.Time) Listing {
		if d.Before(day("2026-12-14")) {
			return saved("2026-12-15")
		}
		return saved("2026-12-17")
	}
	if got := keysOver(t, "2026-12-01", "2026-12-20", twoLater, defaults); !slices.Equal(got, []string{"deadline@2026-12-12", "deadline@2026-12-14", "deadline@2026-12-16", "deadline@2026-12-17"}) {
		t.Errorf("a deadline two days later: %v", got)
	}

	// Archived on the 13th: nothing after.
	archived := func(d time.Time) Listing {
		l := saved("2026-12-15")
		if !d.Before(day("2026-12-13")) {
			l.Status = StatusArchived
		}
		return l
	}
	if got := keysOver(t, "2026-12-01", "2026-12-20", archived, defaults); !slices.Equal(got, []string{"deadline@2026-12-12"}) {
		t.Errorf("archived: %v", got)
	}
}

func TestCheckReminderSettings(t *testing.T) {
	ok := []struct {
		name string
		in   ReminderSettings
		want ReminderSettings
	}{
		{"defaults", DefaultReminderSettings(), DefaultReminderSettings()},
		{"sorted largest first", ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{0, 30, 2}, FollowUpAfterDays: intp(60), TimeZone: "America/New_York"},
			ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{30, 2, 0}, FollowUpAfterDays: intp(60), TimeZone: "America/New_York"}},
		{"nothing", ReminderSettings{Enabled: false, TimeZone: "UTC"}, ReminderSettings{Enabled: false, DeadlineDaysBefore: []int{}, TimeZone: "UTC"}},
		{"a zone with a sign", ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{1}, FollowUpAfterDays: intp(1), TimeZone: "Etc/GMT+5"},
			ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{1}, FollowUpAfterDays: intp(1), TimeZone: "Etc/GMT+5"}},
	}
	for _, tt := range ok {
		got, err := CheckReminderSettings(tt.in)
		if err != nil || !got.Equal(tt.want) {
			t.Errorf("%s: %+v, %v", tt.name, got, err)
		}
	}
	bad := []struct {
		name  string
		in    func(*ReminderSettings)
		field string
	}{
		{"four deadline days", func(s *ReminderSettings) { s.DeadlineDaysBefore = []int{4, 3, 2, 1} }, "/deadline_days_before"},
		{"31 days", func(s *ReminderSettings) { s.DeadlineDaysBefore = []int{31} }, "/deadline_days_before/0"},
		{"a negative day", func(s *ReminderSettings) { s.DeadlineDaysBefore = []int{1, -1} }, "/deadline_days_before/1"},
		{"a repeated day", func(s *ReminderSettings) { s.DeadlineDaysBefore = []int{1, 1} }, "/deadline_days_before/1"},
		{"follow-up after 0 days", func(s *ReminderSettings) { s.FollowUpAfterDays = intp(0) }, "/follow_up_after_days"},
		{"follow-up after 61 days", func(s *ReminderSettings) { s.FollowUpAfterDays = intp(61) }, "/follow_up_after_days"},
		{"no zone", func(s *ReminderSettings) { s.TimeZone = "" }, "/time_zone"},
		{"an unknown zone", func(s *ReminderSettings) { s.TimeZone = "Mars/Olympus_Mons" }, "/time_zone"},
		{"the server's zone", func(s *ReminderSettings) { s.TimeZone = "Local" }, "/time_zone"},
		{"a path", func(s *ReminderSettings) { s.TimeZone = "../../etc/passwd" }, "/time_zone"},
		{"spaces", func(s *ReminderSettings) { s.TimeZone = "Europe/Budapest " }, "/time_zone"},
	}
	for _, tt := range bad {
		in := DefaultReminderSettings()
		tt.in(&in)
		_, err := CheckReminderSettings(in)
		var problems Problems
		if !errors.As(err, &problems) || len(problems) != 1 || problems[0].Field != tt.field {
			t.Errorf("%s: %v, want a problem on %s", tt.name, err, tt.field)
		}
	}
}

func TestNotificationTypes(t *testing.T) {
	if (DueReminder{Kind: ReminderDeadline}).NotificationType() != NotificationDeadline ||
		(DueReminder{Kind: ReminderFollowUp}).NotificationType() != NotificationFollowUp {
		t.Error("kinds map to their notification types")
	}
}
