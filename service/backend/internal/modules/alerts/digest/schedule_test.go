package digest_test

import (
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/digest"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestLatestIsTheLastScheduledTimeInTheZone(t *testing.T) {
	budapest, tokyo, ny := zone(t, "Europe/Budapest"), zone(t, "Asia/Tokyo"), zone(t, "America/New_York")
	for _, c := range []struct {
		name     string
		schedule digest.Schedule
		now      string
		at, day  string
	}{
		{"after today's time", digest.Schedule{8, 0, budapest}, "2026-11-29T10:00:00Z", "2026-11-29T07:00:00Z", "2026-11-29"},
		{"at the time exactly", digest.Schedule{8, 0, budapest}, "2026-11-29T07:00:00Z", "2026-11-29T07:00:00Z", "2026-11-29"},
		{"before today's time", digest.Schedule{8, 0, budapest}, "2026-11-29T06:59:59Z", "2026-11-28T07:00:00Z", "2026-11-28"},
		{"summer time", digest.Schedule{8, 0, budapest}, "2026-07-01T06:30:00Z", "2026-07-01T06:00:00Z", "2026-07-01"},
		// Already the next day in Tokyo.
		{"a zone ahead of UTC", digest.Schedule{7, 30, tokyo}, "2026-11-28T23:00:00Z", "2026-11-28T22:30:00Z", "2026-11-29"},
		// Still the previous day in New York.
		{"a zone behind UTC", digest.Schedule{22, 0, ny}, "2026-11-29T02:00:00Z", "2026-11-28T03:00:00Z", "2026-11-27"},
		{"midnight", digest.Schedule{0, 0, budapest}, "2026-11-28T23:30:00Z", "2026-11-28T23:00:00Z", "2026-11-29"},
	} {
		at, day := c.schedule.Latest(utc(c.now))
		if !at.Equal(utc(c.at)) || day != c.day {
			t.Errorf("%s: %s %s, want %s %s", c.name, at.Format(time.RFC3339), day, c.at, c.day)
		}
	}
}

// On the days the clocks change, 08:00 stays 08:00 local: the gap between two digests is 23 or 25
// hours. A time the spring change skips still has its digest that day, once; a time the autumn
// change repeats has one.
func TestDaylightSavingChangeDays(t *testing.T) {
	budapest := zone(t, "Europe/Budapest")
	eight := digest.Schedule{8, 0, budapest}

	// 2026-03-29: clocks go from 02:00 to 03:00 (CET to CEST).
	before, _ := eight.Latest(utc("2026-03-28T12:00:00Z"))
	after, day := eight.Latest(utc("2026-03-29T12:00:00Z"))
	if !after.Equal(utc("2026-03-29T06:00:00Z")) || day != "2026-03-29" || after.Sub(before) != 23*time.Hour {
		t.Errorf("spring: %s after %s (%s)", after, before, day)
	}
	// 2026-10-25: clocks go from 03:00 back to 02:00.
	before, _ = eight.Latest(utc("2026-10-24T12:00:00Z"))
	after, day = eight.Latest(utc("2026-10-25T12:00:00Z"))
	if !after.Equal(utc("2026-10-25T07:00:00Z")) || day != "2026-10-25" || after.Sub(before) != 25*time.Hour {
		t.Errorf("autumn: %s after %s (%s)", after, before, day)
	}

	// 02:30 does not exist on 2026-03-29: the digest of that day comes at 03:30, an hour later.
	gap := digest.Schedule{2, 30, budapest}
	days := map[string]int{}
	for at := utc("2026-03-28T20:00:00Z"); at.Before(utc("2026-03-30T06:00:00Z")); at = at.Add(time.Minute) {
		scheduled, day := gap.Latest(at)
		if scheduled.After(at) {
			t.Fatalf("%s: scheduled %s is in the future", at, scheduled)
		}
		days[day]++
	}
	if _, ok := days["2026-03-29"]; !ok {
		t.Errorf("no digest on the day 02:30 is skipped: %v", days)
	}
	if at, _ := gap.Latest(utc("2026-03-29T01:45:00Z")); !at.Equal(utc("2026-03-29T01:30:00Z")) {
		t.Errorf("the skipped 02:30 falls on %s, want 03:30 CEST", at)
	}

	// 02:30 happens twice on 2026-10-25: the scheduled time moves once that day.
	repeated := digest.Schedule{2, 30, budapest}
	seen := map[time.Time]bool{}
	for at := utc("2026-10-24T22:00:00Z"); at.Before(utc("2026-10-25T06:00:00Z")); at = at.Add(time.Minute) {
		if scheduled, day := repeated.Latest(at); day == "2026-10-25" {
			seen[scheduled] = true
		}
	}
	if len(seen) != 1 {
		t.Errorf("the repeated 02:30 is scheduled %d times: %v", len(seen), seen)
	}
}

func TestScheduleOfTheDeliverySetting(t *testing.T) {
	s, err := digest.ScheduleOf(filter.Delivery{Mode: filter.ModeDigest, DigestTime: "07:45", TimeZone: "Europe/Vienna"})
	if err != nil || s.Hour != 7 || s.Minute != 45 || s.Location.String() != "Europe/Vienna" {
		t.Errorf("%+v %v", s, err)
	}
	if _, err := digest.ScheduleOf(filter.Delivery{Mode: filter.ModeDigest, DigestTime: "7:45", TimeZone: "Europe/Vienna"}); err == nil {
		t.Error("a time without its leading zero was taken")
	}
}
