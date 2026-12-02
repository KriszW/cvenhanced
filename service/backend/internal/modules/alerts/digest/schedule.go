package digest

import "time"

// Schedule is the digest's daily time in a time zone.
type Schedule struct {
	Hour, Minute int
	Location     *time.Location
}

// Latest is the most recent scheduled time at or before now, and its local day ("2006-01-02").
// A time a DST change skips that day (02:30 when clocks jump from 02:00 to 03:00) comes an hour
// later (03:30); a time the change repeats (02:30 when clocks fall back) counts once, on one of its two
// instants.
func (s Schedule) Latest(now time.Time) (time.Time, string) {
	y, m, d := now.In(s.Location).Date()
	for back := 0; ; back++ {
		at := time.Date(y, m, d-back, s.Hour, s.Minute, 0, 0, s.Location)
		if !at.After(now) {
			return at.UTC(), time.Date(y, m, d-back, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		}
	}
}
