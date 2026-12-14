package importer_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
)

// PR-1988: the catalog price is a decimal in the store currency.
func TestParseStorePrice(t *testing.T) {
	ok := []struct {
		in       string
		exponent int
		want     int64
	}{
		{"12.50", 2, 1250},
		{"12,50", 2, 1250},
		{"12,5", 2, 1250},
		{"12", 2, 1200},
		{"0", 2, 0},
		{"0,00", 2, 0},
		{"1200", 0, 1200},
		{"1,234", 3, 1234},
	}
	for _, tc := range ok {
		got, err := importer.ParseStorePrice(tc.in, tc.exponent)
		if err != nil || got != tc.want {
			t.Errorf("ParseStorePrice(%q, %d) = %d, %v; want %d", tc.in, tc.exponent, got, err, tc.want)
		}
	}
	bad := []struct {
		in       string
		exponent int
	}{
		{"1 200,00", 2},
		{"1,200.00", 2},
		{"1.200,00", 2},
		{"1.200.000", 2},
		{"12,505", 2},
		{"12,50", 0},
		{"12,", 2},
		{",50", 2},
		{"-1", 2},
		{"12€", 2},
		{"", 2},
		{"99999999999999999999", 2},
	}
	for _, tc := range bad {
		if got, err := importer.ParseStorePrice(tc.in, tc.exponent); err == nil {
			t.Errorf("ParseStorePrice(%q, %d) = %d, want error", tc.in, tc.exponent, got)
		}
	}
}

func TestCurrencyExponent(t *testing.T) {
	for code, want := range map[string]int{"EUR": 2, "PLN": 2, "JPY": 0, "KWD": 3, "ABC": 2} {
		if got := importer.CurrencyExponent(code); got != want {
			t.Errorf("CurrencyExponent(%q) = %d, want %d", code, got, want)
		}
	}
}
