package locale_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/locale"
)

func TestFormatter_Weight(t *testing.T) {
	const nb = " "
	cases := []struct {
		tag, unit string
		grams     int64
		want      string
	}{
		// kg: up to 3 decimals, the locale's separators.
		{"en-US", "kg", 1250, "1.25" + nb + "kg"},
		{"pl-PL", "kg", 1250, "1,25" + nb + "kg"},
		{"de-DE", "kg", 1234500, "1.234,5" + nb + "kg"},
		{"en-US", "kg", 227, "0.227" + nb + "kg"},
		{"en-US", "kg", 2000, "2" + nb + "kg"},
		{"en-US", "kg", 0, "0" + nb + "kg"},
		{"", "", 1250, "1.25" + nb + "kg"}, // no unit = kg
		// lb (Q2): pounds with up to 2 decimals; whole ounces under 1 lb.
		{"en-US", "lb", 680, "1.5" + nb + "lb"},
		{"en-US", "lb", 454, "1" + nb + "lb"},
		{"en-US", "lb", 1000, "2.2" + nb + "lb"},
		{"en-US", "lb", 45359, "100" + nb + "lb"},
		{"en-US", "lb", 680389, "1,500" + nb + "lb"},
		{"de-DE", "lb", 680, "1,5" + nb + "lb"},
		{"en-US", "lb", 227, "8" + nb + "oz"},
		{"en-US", "lb", 453, "1" + nb + "lb"}, // 15.98 oz rounds to 16: shown as 1 lb
		{"en-US", "lb", 5, "1" + nb + "oz"},   // a positive weight never shows 0 oz
		{"en-US", "lb", 0, "0" + nb + "oz"},
	}
	for _, c := range cases {
		if got := locale.New(c.tag).WithWeightUnit(c.unit).Weight(c.grams); got != c.want {
			t.Errorf("%s %s %d g = %q, want %q", c.tag, c.unit, c.grams, got, c.want)
		}
	}
	s := locale.Settings{Format: "pl-PL", WeightUnit: locale.WeightLb}
	if got := locale.ForSettings(s).Weight(680); got != "1,5"+nb+"lb" {
		t.Errorf("ForSettings = %q, want 1,5 lb", got)
	}
}
