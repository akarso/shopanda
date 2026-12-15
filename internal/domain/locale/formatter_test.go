package locale_test

import (
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/shared"
)

const nbsp = " "

func TestFormatter_Money(t *testing.T) {
	cases := []struct {
		tag    string
		amount int64
		code   string
		want   string
	}{
		{"pl-PL", 123450, "PLN", "1234,50" + nbsp + "zł"},
		{"pl-PL", 1234500, "PLN", "12" + nbsp + "345,00" + nbsp + "zł"},
		{"en-US", 123450, "USD", "$1,234.50"},
		{"de-DE", 123450, "EUR", "1.234,50" + nbsp + "€"},
		{"en-US", 1235, "JPY", "¥1,235"},
		{"en-US", 1234, "KWD", "KWD" + nbsp + "1.234"},
		{"en-US", -200, "USD", "-$2.00"},
		{"pl", 2829, "PLN", "28,29" + nbsp + "zł"},
		{"", 2829, "EUR", "€28.29"},
	}
	for _, c := range cases {
		got := locale.New(c.tag).Money(shared.MustNewMoney(c.amount, c.code))
		if got != c.want {
			t.Errorf("New(%q).Money(%d %s) = %q, want %q", c.tag, c.amount, c.code, got, c.want)
		}
	}
}

func TestFormatter_Money_UnknownCurrency(t *testing.T) {
	got := locale.New("en-US").Money(shared.MustNewMoney(-2829, "XXQ"))
	if want := "-28.29 XXQ"; got != want {
		t.Fatalf("Money = %q, want %q", got, want)
	}
}

func TestTag(t *testing.T) {
	cases := []struct{ language, country, want string }{
		{"en", "US", "en-US"},
		{"pl", "pl", "pl-PL"},
		{"pl-PL", "PL", "pl-PL"},
		{"de", "", "de"},
		{"de", "XX1", "de"},
		{"", "US", ""},
		{"not a language", "US", ""},
	}
	for _, c := range cases {
		if got := locale.Tag(c.language, c.country); got != c.want {
			t.Errorf("Tag(%q, %q) = %q, want %q", c.language, c.country, got, c.want)
		}
	}
}

func TestExponent(t *testing.T) {
	cases := map[string]int{"EUR": 2, "PLN": 2, "JPY": 0, "KWD": 3, "ABC": 2, "": 2}
	for code, want := range cases {
		if got := locale.Exponent(code); got != want {
			t.Errorf("Exponent(%q) = %d, want %d", code, got, want)
		}
	}
}

// PR-2203: dates use a per-locale pattern, in UTC until the store time zone
// arrives (PR-2211). Unknown locales keep ISO.
func TestFormatter_Date(t *testing.T) {
	// 23:30 on 15 Dec UTC; a +01:00 input is the same instant.
	at := time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	cases := []struct{ tag, want string }{
		{"en-US", "12/15/2026"},
		{"en-GB", "15/12/2026"},
		{"en-PL", "15/12/2026"},
		{"pl-PL", "15.12.2026"},
		{"pl", "15.12.2026"},
		{"de-AT", "15.12.2026"},
		{"en", "2026-12-15"},
		{"fr-FR", "2026-12-15"},
		{"", "2026-12-15"},
	}
	for _, c := range cases {
		if got := locale.New(c.tag).Date(at.In(time.FixedZone("x", -5*3600))); got != c.want {
			t.Errorf("New(%q).Date = %q, want %q", c.tag, got, c.want)
		}
	}
}

func TestFormatter_DateInTimeZone(t *testing.T) {
	// 23:30 UTC on 15 Dec is 00:30 on 16 Dec in Warsaw and 18:30 on 15 Dec
	// in New York.
	at := time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	warsaw, _ := time.LoadLocation("Europe/Warsaw")
	newYork, _ := time.LoadLocation("America/New_York")
	if got := locale.New("pl-PL").In(warsaw).Date(at); got != "16.12.2026" {
		t.Errorf("Warsaw = %q, want 16.12.2026", got)
	}
	if got := locale.New("en-US").In(newYork).Date(at); got != "12/15/2026" {
		t.Errorf("New York = %q, want 12/15/2026", got)
	}
	if got := locale.New("pl-PL").In(nil).Date(at); got != "15.12.2026" {
		t.Errorf("nil zone = %q, want UTC 15.12.2026", got)
	}
	f := locale.New("pl-PL")
	_ = f.In(warsaw)
	if got := f.Date(at); got != "15.12.2026" {
		t.Errorf("In changed the receiver: %q", got)
	}
	if got := locale.ForSettings(locale.Settings{Format: "pl-PL", TimeZone: warsaw}); got.Tag() != "pl-PL" || got.Date(at) != "16.12.2026" {
		t.Errorf("ForSettings = %q %q, want pl-PL 16.12.2026", got.Tag(), got.Date(at))
	}
}
