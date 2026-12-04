package storefront_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1913: order JSON carries shipping, tax and the charged amount.
func TestToOrderResponse_ShippingTotals(t *testing.T) {
	item, err := order.NewItem("v1", "SKU-1", "Item", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("o1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(575, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := o.ApplyStoreCredit(shared.MustNewMoney(100, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}

	resp, err := storefront.ToOrderResponse(context.Background(), nil, &o)
	if err != nil {
		t.Fatalf("ToOrderResponse: %v", err)
	}
	raw, _ := json.Marshal(resp)
	var got map[string]interface{}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := map[string]float64{
		"total_amount":         2000,
		"shipping_amount":      500,
		"shipping_tax_amount":  115,
		"tax_amount":           575,
		"grand_total":          3075,
		"store_credit_applied": 100,
		"payable_amount":       2975,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (json %s)", k, got[k], v, raw)
		}
	}
}
