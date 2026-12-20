package tax_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/tax"
)

func TestShelf(t *testing.T) {
	cases := []struct {
		name               string
		entered            int64
		rate               int
		included           bool
		gross, net, vatAmt int64
	}{
		{"gross entered", 12300, 2300, true, 12300, 10000, 2300},
		{"net entered", 10000, 2300, false, 12300, 10000, 2300},
		{"rounding gross", 999, 2300, true, 999, 812, 187},
		{"rounding net", 999, 2300, false, 1229, 999, 230},
		{"zero rate", 5000, 0, false, 5000, 5000, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tax.Shelf(shared.MustNewMoney(tc.entered, "PLN"), tc.rate, tc.included)
			if err != nil {
				t.Fatal(err)
			}
			if got.Gross.Amount() != tc.gross || got.Net.Amount() != tc.net || got.VAT.Amount() != tc.vatAmt {
				t.Fatalf("got %d / %d / %d, want %d / %d / %d", got.Gross.Amount(), got.Net.Amount(), got.VAT.Amount(), tc.gross, tc.net, tc.vatAmt)
			}
		})
	}
}

func TestDisplaySettingsFor(t *testing.T) {
	got, err := tax.DisplaySettingsFor(context.Background(), mapConfig{}, "s1")
	if err != nil || got != tax.DefaultDisplaySettings() || !got.TaxRate || got.NetPrice || got.TaxAmount {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	cfg := mapConfig{
		"tax.display_net_price":             true,
		"store::s1::tax.display_tax_rate":   false,
		"tax.display_tax_amount":            true,
		"store::s1::tax.display_tax_amount": false,
	}
	got, err = tax.DisplaySettingsFor(context.Background(), cfg, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.NetPrice || got.TaxAmount || got.TaxRate {
		t.Fatalf("store overrides = %+v", got)
	}
	if got, _ := tax.DisplaySettingsFor(context.Background(), nil, "s1"); got != tax.DefaultDisplaySettings() {
		t.Fatalf("nil cfg = %+v", got)
	}
	if _, err := tax.DisplaySettingsFor(context.Background(), failingConfig{}, "s1"); err == nil {
		t.Fatal("want read error")
	}
}

func TestIsShelfSettingKey(t *testing.T) {
	for _, key := range []string{"tax.included", "tax.default_class", "tax.display_net_price", "tax.display_tax_amount", "tax.display_tax_rate"} {
		if !tax.IsShelfSettingKey(key) {
			t.Errorf("%s: want a shelf setting", key)
		}
	}
	for _, key := range []string{"tax.display", "legal.omnibus_enabled", ""} {
		if tax.IsShelfSettingKey(key) {
			t.Errorf("%s: want not a shelf setting", key)
		}
	}
}
