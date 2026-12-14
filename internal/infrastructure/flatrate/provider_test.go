package flatrate_test

import (
	"context"
	"encoding/json"
	"math"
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

func TestFlatRate_PricePerItem(t *testing.T) {
	provider := flatrate.NewProvider()
	for _, tc := range []struct {
		name      string
		fields    map[string]any
		items     int
		amount    int64
		wantError bool
	}{
		{name: "per item multiplies by quantity", fields: map[string]any{"amount": int64(300), "price_type": "per_item"}, items: 4, amount: 1200},
		{name: "per order ignores quantity", fields: map[string]any{"amount": int64(300), "price_type": "per_order"}, items: 4, amount: 300},
		{name: "default is per order (unchanged behaviour)", fields: map[string]any{"amount": int64(300)}, items: 4, amount: 300},
		{name: "per item without a count is refused, not guessed", fields: map[string]any{"amount": int64(300), "price_type": "per_item"}, items: 0, wantError: true},
		{name: "per order does not need a count", fields: map[string]any{"amount": int64(300), "price_type": "per_order"}, items: 0, amount: 300},
		{name: "per item with the default amount", fields: map[string]any{"price_type": "per_item"}, items: 3, amount: 1500},
		{name: "unknown price type", fields: map[string]any{"amount": int64(300), "price_type": "per_kg"}, items: 1, wantError: true},
		{name: "wrong type", fields: map[string]any{"price_type": 1}, items: 1, wantError: true},
		{name: "largest product that still fits", fields: map[string]any{"amount": int64(math.MaxInt64 / 2), "price_type": "per_item"}, items: 2, amount: math.MaxInt64 / 2 * 2},
		{name: "overflow", fields: map[string]any{"amount": int64(math.MaxInt64/2 + 1), "price_type": "per_item"}, items: 2, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rate, err := provider.CalculateRate(context.Background(), shipping.QuoteRequest{CartID: "c", Currency: "PLN", ItemCount: tc.items, Fields: tc.fields})
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected an error, got %+v", rate)
				}
				return
			}
			if err != nil || rate.Cost.Amount() != tc.amount {
				t.Fatalf("rate = %+v, err = %v, want %d", rate, err, tc.amount)
			}
		})
	}
}

func TestFlatRate_SchemaHasPriceTypeDefaultingToPerOrder(t *testing.T) {
	field, ok := flatrate.Schema(true).Field("price_type")
	if !ok || field.Type != "select" || field.Default != flatrate.PricePerOrder || len(field.Options) != 2 {
		t.Fatalf("price_type field = %+v, %v", field, ok)
	}
}
