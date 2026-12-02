package domain

import (
	"slices"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// Years of experience are computed from the CV's work dates, never guessed: every job counts
// from its start month to its end month (today's month for the current one), overlapping jobs
// count once, and the whole months are cut to whole years.

// monthIndex reads a CV date (YYYY-MM or YYYY-MM-DD) as a month count.
func monthIndex(date string) (int, bool) {
	if len(date) < len("2006-01") {
		return 0, false
	}
	t, err := time.Parse("2006-01", date[:7])
	if err != nil {
		return 0, false
	}
	return t.Year()*12 + int(t.Month()) - 1, true
}

// ExperienceMonths is how many months the work items cover, overlaps counted once; false when no
// item has a readable start.
func ExperienceMonths(work []cvdoc.WorkItem, today time.Time) (int, bool) {
	now := today.Year()*12 + int(today.Month()) - 1
	type span struct{ from, to int } // to is exclusive
	var spans []span
	for _, w := range work {
		from, ok := monthIndex(w.StartDate)
		if !ok {
			continue
		}
		to := now
		if w.EndDate != "" {
			if to, ok = monthIndex(w.EndDate); !ok {
				continue
			}
		}
		to = min(to, now)
		if to < from {
			continue
		}
		spans = append(spans, span{from, to + 1})
	}
	if len(spans) == 0 {
		return 0, false
	}
	slices.SortFunc(spans, func(a, b span) int { return a.from - b.from })
	total, cur := 0, spans[0]
	for _, s := range spans[1:] {
		if s.from <= cur.to {
			cur.to = max(cur.to, s.to)
			continue
		}
		total += cur.to - cur.from
		cur = s
	}
	total += cur.to - cur.from
	return total, true
}

// YearsOfExperience is ExperienceMonths in whole years.
func YearsOfExperience(work []cvdoc.WorkItem, today time.Time) (int, bool) {
	months, ok := ExperienceMonths(work, today)
	return months / 12, ok
}

// WorkByRecency orders work items newest first: current jobs (no end) first, then by end, then by
// start.
func WorkByRecency(work []cvdoc.WorkItem) []cvdoc.WorkItem {
	out := slices.Clone(work)
	slices.SortStableFunc(out, func(a, b cvdoc.WorkItem) int {
		if (a.EndDate == "") != (b.EndDate == "") {
			if a.EndDate == "" {
				return -1
			}
			return 1
		}
		if c := compareDates(b.EndDate, a.EndDate); c != 0 {
			return c
		}
		return compareDates(b.StartDate, a.StartDate)
	})
	return out
}

// EducationByRecency orders education newest first: by end, then by start; undated ones last.
func EducationByRecency(edu []cvdoc.EducationItem) []cvdoc.EducationItem {
	out := slices.Clone(edu)
	key := func(e cvdoc.EducationItem) string {
		if e.EndDate != "" {
			return e.EndDate
		}
		return e.StartDate
	}
	slices.SortStableFunc(out, func(a, b cvdoc.EducationItem) int { return compareDates(key(b), key(a)) })
	return out
}

// compareDates compares two CV dates by their month ("" is the oldest).
func compareDates(a, b string) int {
	ma, okA := monthIndex(a)
	mb, okB := monthIndex(b)
	switch {
	case !okA && !okB:
		return 0
	case !okA:
		return -1
	case !okB:
		return 1
	}
	return ma - mb
}
