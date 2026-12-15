package locale_test

import (
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
)

func TestStartOfDay(t *testing.T) {
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	// 23:30 UTC on 15 Dec is already 16 Dec in Warsaw.
	at := time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	if got, want := locale.StartOfDay(at, warsaw), time.Date(2026, 12, 16, 0, 0, 0, 0, warsaw); !got.Equal(want) {
		t.Errorf("Warsaw = %v, want %v", got, want)
	}
	if got, want := locale.StartOfDay(at, nil), time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("nil = %v, want UTC %v", got, want)
	}
	// The day of the spring DST change in Warsaw has 23 hours.
	dst := time.Date(2026, 3, 29, 12, 0, 0, 0, warsaw)
	start := locale.StartOfDay(dst, warsaw)
	if got := locale.StartOfDay(start.AddDate(0, 0, 1), warsaw).Sub(start); got != 23*time.Hour {
		t.Errorf("DST day length = %v, want 23h", got)
	}
}

func TestStartOfQuarter(t *testing.T) {
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	// 23:30 UTC on 31 Mar is 1 Apr in Warsaw: the second quarter.
	at := time.Date(2026, 3, 31, 22, 30, 0, 0, time.UTC)
	if got, want := locale.StartOfQuarter(at, warsaw), time.Date(2026, 4, 1, 0, 0, 0, 0, warsaw); !got.Equal(want) {
		t.Errorf("Warsaw = %v, want %v", got, want)
	}
	if got, want := locale.StartOfQuarter(at, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("UTC = %v, want %v", got, want)
	}
}
