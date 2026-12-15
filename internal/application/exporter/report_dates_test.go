package exporter_test

import (
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/exporter"
)

func TestReportDates_RangeInTimeZone(t *testing.T) {
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	d, err := exporter.ParseReportDates("2026-01-01", "2026-03-31")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	from, to := d.Range(time.Now(), warsaw)
	// Midnight in Warsaw is 23:00 UTC the day before (CET); 31 Mar is CEST.
	if want := time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC); !from.Equal(want) {
		t.Errorf("from = %v, want %v", from.UTC(), want)
	}
	if want := time.Date(2026, 3, 31, 22, 0, 0, 0, time.UTC); !to.Equal(want) {
		t.Errorf("to = %v, want %v (exclusive, 1 Apr 00:00 Warsaw)", to.UTC(), want)
	}
	from, to = d.Range(time.Now(), nil)
	if !from.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || !to.Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("UTC range = %v – %v", from, to)
	}
}

func TestReportDates_DefaultQuarterInTimeZone(t *testing.T) {
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	d, err := exporter.ParseReportDates("", "")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// 22:30 UTC on 31 Mar is 1 Apr in Warsaw: the second quarter so far.
	now := time.Date(2026, 3, 31, 22, 30, 0, 0, time.UTC)
	from, to := d.Range(now, warsaw)
	if want := time.Date(2026, 4, 1, 0, 0, 0, 0, warsaw); !from.Equal(want) {
		t.Errorf("from = %v, want %v", from, want)
	}
	if want := time.Date(2026, 4, 2, 0, 0, 0, 0, warsaw); !to.Equal(want) {
		t.Errorf("to = %v, want %v (end of today)", to, want)
	}
}

func TestParseReportDates_Errors(t *testing.T) {
	if _, err := exporter.ParseReportDates("2026-01-01", ""); !errors.Is(err, exporter.ErrReportDatesIncomplete) {
		t.Errorf("one date: err = %v", err)
	}
	if _, err := exporter.ParseReportDates("2026-02-01", "2026-01-31"); !errors.Is(err, exporter.ErrReportDatesReversed) {
		t.Errorf("reversed: err = %v", err)
	}
	if _, err := exporter.ParseReportDates("2026-01-01", "31.01.2026"); err == nil {
		t.Error("bad date: want error")
	}
	if _, err := exporter.ParseReportDates("2026-01-31", "2026-01-31"); err != nil {
		t.Errorf("one day: %v", err)
	}
}
