package extapi_test

import (
	"testing"

	"github.com/akarso/shopanda/pkg/extapi"
)

func TestPricingLine_NetTotal(t *testing.T) {
	line := extapi.PricingLine{
		VariantID: "v1",
		Quantity:  1,
		Total:     mustMoney(t, 1000, "EUR"),
		Adjustments: []extapi.PricingAdjustment{
			{Type: extapi.AdjustmentDiscount, Code: "promo.cat", Amount: mustMoney(t, 200, "EUR")},
			{Type: extapi.AdjustmentTax, Code: "vat", Amount: mustMoney(t, 99, "EUR")},
		},
	}
	// Zero-value CartDiscount is treated as zero.
	if net, err := line.NetTotal(); err != nil || net.Amount() != 800 {
		t.Fatalf("NetTotal = %v, %v; want 800", net, err)
	}
	line.CartDiscount = mustMoney(t, 300, "EUR")
	if net, err := line.NetTotal(); err != nil || net.Amount() != 500 {
		t.Fatalf("NetTotal = %v, %v; want 500", net, err)
	}
	line.CartDiscount = mustMoney(t, 5000, "EUR")
	if net, err := line.NetTotal(); err != nil || net.Amount() != 0 || net.Currency() != "EUR" {
		t.Fatalf("NetTotal = %v, %v; want 0 EUR", net, err)
	}
}
