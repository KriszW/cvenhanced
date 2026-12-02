package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	// The IANA time zone database inside the binary: "today" in the owner's zone must not depend
	// on the image having /usr/share/zoneinfo.
	_ "time/tzdata"

	"github.com/google/uuid"
)

// Reminder kinds: one per listing, kind and due day (the idempotency key).
const (
	ReminderDeadline = "deadline"
	ReminderFollowUp = "follow_up"
)

// Notification types of the reminders (stable codes; the web app writes the text).
const (
	NotificationDeadline = "jobs.reminder.deadline"
	NotificationFollowUp = "jobs.reminder.follow_up"
)

// NotificationTypes are the inbox notification types the jobs module produces.
var NotificationTypes = []string{NotificationDeadline, NotificationFollowUp}

// Limits of the reminder settings.
const (
	MaxDeadlineReminders = 3
	MaxDaysBefore        = 30
	MinFollowUpDays      = 1
	MaxFollowUpDays      = 60
	MaxTimeZone          = 64
	DefaultTimeZone      = "Europe/Budapest"
)

// ReminderSettings say when the owner's reminders come.
type ReminderSettings struct {
	Enabled bool
	// DeadlineDaysBefore are the days before a saved listing's deadline a reminder is due (0: the
	// day itself), largest first, unique.
	DeadlineDaysBefore []int
	// FollowUpAfterDays is when a follow-up is due after applying; nil: none.
	FollowUpAfterDays *int
	// TimeZone is the IANA zone in which "today" is counted.
	TimeZone string
}

// DefaultReminderSettings apply while the owner saved none: on, 3 and 1 days before a deadline
// and on the day, a follow-up 7 days after applying, Europe/Budapest.
func DefaultReminderSettings() ReminderSettings {
	followUp := 7
	return ReminderSettings{Enabled: true, DeadlineDaysBefore: []int{3, 1, 0}, FollowUpAfterDays: &followUp, TimeZone: DefaultTimeZone}
}

// Equal reports whether two settings say the same.
func (s ReminderSettings) Equal(o ReminderSettings) bool {
	sameFollowUp := (s.FollowUpAfterDays == nil) == (o.FollowUpAfterDays == nil) &&
		(s.FollowUpAfterDays == nil || *s.FollowUpAfterDays == *o.FollowUpAfterDays)
	return s.Enabled == o.Enabled && slices.Equal(s.DeadlineDaysBefore, o.DeadlineDaysBefore) && sameFollowUp && s.TimeZone == o.TimeZone
}

var timeZoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$`)

// ErrUnknownTimeZone is a time zone name the zone database does not have.
var ErrUnknownTimeZone = errors.New("is not a known IANA time zone")

// LoadTimeZone returns the zone of an IANA name; "Local" and names outside the database fail.
func LoadTimeZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > MaxTimeZone || !timeZoneName.MatchString(name) {
		return nil, ErrUnknownTimeZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrUnknownTimeZone
	}
	return loc, nil
}

// CheckReminderSettings validates settings and returns them normalised (deadline days largest
// first). The error is Problems, named by the API's field pointers.
func CheckReminderSettings(s ReminderSettings) (ReminderSettings, error) {
	c := &checker{}
	out := ReminderSettings{Enabled: s.Enabled, TimeZone: s.TimeZone, DeadlineDaysBefore: []int{}}
	if len(s.DeadlineDaysBefore) > MaxDeadlineReminders {
		c.fail("deadline_days_before", fmt.Sprintf("has more than %d values", MaxDeadlineReminders))
	}
	for i, d := range s.DeadlineDaysBefore {
		switch {
		case d < 0 || d > MaxDaysBefore:
			c.fail(fmt.Sprintf("deadline_days_before/%d", i), fmt.Sprintf("must be 0-%d", MaxDaysBefore))
		case slices.Contains(out.DeadlineDaysBefore, d):
			c.fail(fmt.Sprintf("deadline_days_before/%d", i), "is repeated")
		default:
			out.DeadlineDaysBefore = append(out.DeadlineDaysBefore, d)
		}
	}
	slices.SortFunc(out.DeadlineDaysBefore, func(a, b int) int { return b - a })
	if s.FollowUpAfterDays != nil {
		days := *s.FollowUpAfterDays
		if days < MinFollowUpDays || days > MaxFollowUpDays {
			c.fail("follow_up_after_days", fmt.Sprintf("must be %d-%d or null", MinFollowUpDays, MaxFollowUpDays))
		}
		out.FollowUpAfterDays = &days
	}
	if _, err := LoadTimeZone(s.TimeZone); err != nil {
		c.fail("time_zone", err.Error())
	}
	if len(c.problems) > 0 {
		return ReminderSettings{}, c.problems
	}
	return out, nil
}

// DateIn is the calendar date of t in loc, as midnight UTC (how the module keeps dates).
func DateIn(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AddDays moves a date (midnight UTC) by n calendar days.
func AddDays(date time.Time, n int) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d+n, 0, 0, 0, 0, time.UTC)
}

// DaysBetween is how many calendar days b is after a (both midnight UTC; negative when before).
func DaysBetween(a, b time.Time) int {
	return int(b.Sub(a).Hours()) / 24
}

// DueReminder is a reminder of one listing that is due now.
type DueReminder struct {
	Kind string
	// DueOn is the day the reminder is for (midnight UTC): with the listing and the kind, the key
	// that makes it come once.
	DueOn time.Time
	// Days: for a deadline, the days left (0 = today); for a follow-up, the days since applying.
	Days int
	// Deadline is the listing's deadline (deadline reminders).
	Deadline *time.Time
	// AppliedOn is the day the owner applied, in their zone (follow-up reminders).
	AppliedOn *time.Time
}

// NotificationType is the inbox notification type of the reminder.
func (r DueReminder) NotificationType() string {
	if r.Kind == ReminderFollowUp {
		return NotificationFollowUp
	}
	return NotificationDeadline
}

// DueReminders are the listing's reminders that are due at now in loc, under the settings:
//
//   - a deadline reminder while the listing is saved (not applied yet) and its deadline is today or
//     later: of the configured days before the deadline, the nearest one that has come (deadline
//     minus that many days is today or earlier). A reminder due on a day the service did not run,
//     or before the deadline was set, therefore comes at the next run, saying how many days are
//     really left; only the latest one comes, not every missed one.
//   - a follow-up while the listing is applied: due FollowUpAfterDays after the day of applying.
//
// Archived, withdrawn, rejected, interviewing and offer listings get none. Days are calendar days
// in loc, so a change to or from summer time never moves a reminder.
func DueReminders(l Listing, s ReminderSettings, loc *time.Location, now time.Time) []DueReminder {
	if !s.Enabled {
		return nil
	}
	today := DateIn(now, loc)
	var out []DueReminder
	switch {
	case l.Status == StatusSaved && l.Deadline != nil:
		deadline := DateIn(*l.Deadline, time.UTC)
		left := DaysBetween(today, deadline)
		if left < 0 {
			return nil
		}
		nearest := -1
		for _, before := range s.DeadlineDaysBefore {
			if before >= left && (nearest < 0 || before < nearest) {
				nearest = before
			}
		}
		if nearest < 0 {
			return nil
		}
		out = append(out, DueReminder{Kind: ReminderDeadline, DueOn: AddDays(deadline, -nearest), Days: left, Deadline: &deadline})
	case l.Status == StatusApplied && l.AppliedAt != nil && s.FollowUpAfterDays != nil:
		applied := DateIn(*l.AppliedAt, loc)
		due := AddDays(applied, *s.FollowUpAfterDays)
		if today.Before(due) {
			return nil
		}
		out = append(out, DueReminder{Kind: ReminderFollowUp, DueOn: due, Days: DaysBetween(applied, today), AppliedOn: &applied})
	}
	return out
}

// Reminder is a reminder that was created: one row per listing, kind and due day.
type Reminder struct {
	ID        uuid.UUID
	OwnerID   uuid.UUID
	ListingID uuid.UUID
	DueReminder
	// NotificationID is the inbox notification it created (Nil when the inbox had it already).
	NotificationID uuid.UUID
	CreatedAt      time.Time
}
