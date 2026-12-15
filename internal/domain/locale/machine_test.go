package locale_test

import (
	"math"
	"testing"

	"github.com/akarso/shopanda/internal/domain/locale"
)

// PR-2205: the machine form uses the currency's ISO decimals (JSON-LD, CSV,
// filter values), with a dot and no grouping.
func TestMajorUnits(t *testing.T) {
	cases := []struct {
		amount int64
		code   string
		want   string
	}{
		{123450, "EUR", "1234.50"},
		{5, "EUR", "0.05"},
		{-200, "EUR", "-2.00"},
		{1235, "JPY", "1235"},
		{1234, "KWD", "1.234"},
		{-5, "KWD", "-0.005"},
		{2829, "", "28.29"},
		{2829, "XXQ", "28.29"},
		{math.MinInt64, "JPY", "-9223372036854775808"},
	}
	for _, c := range cases {
		if got := locale.MajorUnits(c.amount, c.code); got != c.want {
			t.Errorf("MajorUnits(%d, %q) = %q, want %q", c.amount, c.code, got, c.want)
		}
	}
}
