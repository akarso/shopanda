package flatrate_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
)

func TestFlatRate_Quote(t *testing.T) {
	provider := flatrate.NewProvider()
	for _, tc := range []struct {
		name, currency string
		fields         map[string]any
		amount         int64
		wantError      bool
	}{
		{name: "amount from fields", currency: "PLN", fields: map[string]any{"amount": int64(700)}, amount: 700},
		{name: "JSON amount", currency: "PLN", fields: map[string]any{"amount": json.Number("700.0")}, amount: 700},
		{name: "default amount", currency: "EUR", amount: 500},
		{name: "zero amount", currency: "JPY", fields: map[string]any{"amount": int64(0)}},
		{name: "negative", currency: "PLN", fields: map[string]any{"amount": int64(-1)}, wantError: true},
		{name: "fractional", currency: "PLN", fields: map[string]any{"amount": 12.5}, wantError: true},
		{name: "invalid currency", currency: "pln", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rate, err := provider.CalculateRate(context.Background(), shipping.QuoteRequest{CartID: "cart-1", Currency: tc.currency, Fields: tc.fields})
			if tc.wantError {
				if err == nil {
					t.Fatal("expected invalid quote")
				}
				return
			}
			if err != nil || provider.Method() != shipping.MethodFlatRate || rate.Cost.Amount() != tc.amount || rate.Cost.Currency() != tc.currency || rate.ProviderRef != "flat_rate:cart-1" || rate.Label != "Flat Rate Shipping" {
				t.Fatalf("unexpected quote: %+v, %v", rate, err)
			}
		})
	}
}
