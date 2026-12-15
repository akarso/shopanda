package locale

import "time"

// StartOfDay returns midnight of t's calendar day in loc (nil = UTC): the
// boundary of "today" in a store or shop time zone (PR-2212). It is not
// t.Truncate(24h), which is UTC midnight.
func StartOfDay(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// StartOfQuarter returns midnight of the first day of t's calendar quarter
// in loc (nil = UTC).
func StartOfQuarter(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	y, m, _ := t.In(loc).Date()
	first := time.Month((int(m)-1)/3*3 + 1)
	return time.Date(y, first, 1, 0, 0, 0, 0, loc)
}
