package tax_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/tax"
)

func TestPricesIncludeTax(t *testing.T) {
	cases := []struct {
		name  string
		cfg   tax.ConfigGetter
		store string
		want  bool
	}{
		{name: "nil config keeps exclusive", cfg: nil, store: "s1", want: false},
		{name: "nothing stored defaults on", cfg: mapConfig{}, store: "s1", want: true},
		{name: "store false wins", cfg: mapConfig{"store::s1::tax.included": false, "tax.included": true}, store: "s1", want: false},
		{name: "store true wins", cfg: mapConfig{"store::s1::tax.included": true, "tax.included": false}, store: "s1", want: true},
		{name: "shop-wide used without store value", cfg: mapConfig{"tax.included": false}, store: "s1", want: false},
		{name: "no store reads shop-wide", cfg: mapConfig{"store::s1::tax.included": false}, store: "", want: true},
		{name: "string false", cfg: mapConfig{"store::s1::tax.included": "false"}, store: "s1", want: false},
		{name: "unknown value falls through", cfg: mapConfig{"store::s1::tax.included": 7.0, "tax.included": false}, store: "s1", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tax.PricesIncludeTax(context.Background(), tc.cfg, tc.store)
			if err != nil {
				t.Fatalf("PricesIncludeTax: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPricesIncludeTax_ReadError(t *testing.T) {
	if _, err := tax.PricesIncludeTax(context.Background(), failingConfig{}, "s1"); err == nil {
		t.Fatal("want read error")
	}
}

func TestModeFor(t *testing.T) {
	if tax.ModeFor(true) != tax.ModeInclusive || tax.ModeFor(false) != tax.ModeExclusive {
		t.Fatal("ModeFor mapping wrong")
	}
}
