package extapi_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/pkg/extapi"
)

func TestCalculateTax_RoundsHalfUp(t *testing.T) {
	tests := []struct {
		amount  int64
		mode    extapi.TaxMode
		wantTax int64
	}{
		{1999, extapi.TaxModeExclusive, 460},
		{3, extapi.TaxModeExclusive, 1},
		{1, extapi.TaxModeExclusive, 0},
		{1230, extapi.TaxModeInclusive, 230},
		{102, extapi.TaxModeInclusive, 19},
	}
	rate := extapi.TaxRate{Country: "PL", Class: "standard", Rate: 2300}
	for _, tc := range tests {
		got, err := extapi.CalculateTax(extapi.MustNewMoney(tc.amount, "EUR"), rate, tc.mode)
		if err != nil {
			t.Fatalf("%d %s: unexpected error: %v", tc.amount, tc.mode, err)
		}
		if got.Amount() != tc.wantTax {
			t.Fatalf("%d %s: tax = %d, want %d", tc.amount, tc.mode, got.Amount(), tc.wantTax)
		}
	}
}

func TestCalculateTax_MatchesCoreEngine(t *testing.T) {
	modes := []struct {
		ext  extapi.TaxMode
		core tax.TaxMode
	}{
		{extapi.TaxModeExclusive, tax.ModeExclusive},
		{extapi.TaxModeInclusive, tax.ModeInclusive},
	}
	for _, rate := range []int{0, 500, 700, 1900, 2100, 2300, 10000} {
		for amount := int64(-300); amount <= 3000; amount += 7 {
			for _, m := range modes {
				ext, err := extapi.CalculateTax(extapi.MustNewMoney(amount, "EUR"), extapi.TaxRate{Rate: rate}, m.ext)
				if err != nil {
					t.Fatalf("extapi %d at %d: %v", amount, rate, err)
				}
				core, err := tax.Calculate(shared.MustNewMoney(amount, "EUR"), tax.TaxRate{Rate: rate}, m.core)
				if err != nil {
					t.Fatalf("core %d at %d: %v", amount, rate, err)
				}
				if ext.Amount() != core.Amount() {
					t.Fatalf("%s %d at %d: extapi %d, core %d", m.ext, amount, rate, ext.Amount(), core.Amount())
				}
			}
		}
	}
}
