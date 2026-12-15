package exporter

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
)

// Report date range errors. Callers word them for their surface (admin
// query, CLI flags).
var (
	ErrReportDatesIncomplete = errors.New("from and to are required unless both are omitted (defaults to current calendar quarter)")
	ErrReportDatesReversed   = errors.New("to must be on or after from")
)

// ReportDates is a report range as calendar days (YYYY-MM-DD), both
// inclusive, or neither (the current quarter so far). The days become
// instants only in a time zone, with Range (PR-2212).
type ReportDates struct {
	from, to civilDate
	set      bool
}

type civilDate struct {
	y int
	m time.Month
	d int
}

// ParseReportDates parses the from and to days of a report.
func ParseReportDates(fromRaw, toRaw string) (ReportDates, error) {
	from, fromOK, err := parseCivilDate(fromRaw)
	if err != nil {
		return ReportDates{}, err
	}
	to, toOK, err := parseCivilDate(toRaw)
	if err != nil {
		return ReportDates{}, err
	}
	if !fromOK && !toOK {
		return ReportDates{}, nil
	}
	if fromOK != toOK {
		return ReportDates{}, ErrReportDatesIncomplete
	}
	if to.in(time.UTC).Before(from.in(time.UTC)) {
		return ReportDates{}, ErrReportDatesReversed
	}
	return ReportDates{from: from, to: to, set: true}, nil
}

// Range returns the instants of the range in loc (nil = UTC): from midnight
// of the first day up to midnight after the last day (exclusive). With no
// days set it is the quarter of now, up to the end of today.
func (d ReportDates) Range(now time.Time, loc *time.Location) (from, toExclusive time.Time) {
	if loc == nil {
		loc = time.UTC
	}
	if !d.set {
		return locale.StartOfQuarter(now, loc), locale.StartOfDay(now, loc).AddDate(0, 0, 1)
	}
	return d.from.in(loc), d.to.in(loc).AddDate(0, 0, 1)
}

func parseCivilDate(raw string) (civilDate, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return civilDate{}, false, nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return civilDate{}, false, fmt.Errorf("invalid date %q: use YYYY-MM-DD", raw)
	}
	y, m, d := t.Date()
	return civilDate{y, m, d}, true, nil
}

func (c civilDate) in(loc *time.Location) time.Time {
	return time.Date(c.y, c.m, c.d, 0, 0, 0, 0, loc)
}
