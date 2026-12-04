package storefront_test

import (
	"encoding/json"
	"testing"

	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1926: the return JSON shows the VAT and shipping parts of the refund.
func TestReturnResponse_ShowsVATAndShipping(t *testing.T) {
	item, err := domainReturns.NewItem("v1", "SKU-1", "Widget", 1, shared.MustNewMoney(400, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetRefundAmount(shared.MustNewMoney(333, "EUR")); err != nil {
		t.Fatalf("SetRefundAmount: %v", err)
	}
	if err := item.SetRefundTax(shared.MustNewMoney(77, "EUR")); err != nil {
		t.Fatalf("SetRefundTax: %v", err)
	}
	ret, err := domainReturns.NewReturn("r1", "o1", "c1", "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	if err := ret.SetShippingRefund(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShippingRefund: %v", err)
	}
	raw, err := json.Marshal(storefront.ToReturnResponse(&ret))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got struct {
		Items []struct {
			RefundAmount    int64 `json:"refund_amount"`
			RefundTaxAmount int64 `json:"refund_tax_amount"`
		} `json:"items"`
		GoodsAmount       int64 `json:"goods_amount"`
		GoodsTaxAmount    int64 `json:"goods_tax_amount"`
		ShippingAmount    int64 `json:"shipping_amount"`
		ShippingTaxAmount int64 `json:"shipping_tax_amount"`
		TotalAmount       int64 `json:"total_amount"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].RefundAmount != 333 || got.Items[0].RefundTaxAmount != 77 {
		t.Fatalf("items = %+v, want refund 333 + VAT 77", got.Items)
	}
	if got.GoodsAmount != 333 || got.GoodsTaxAmount != 77 || got.ShippingAmount != 500 || got.ShippingTaxAmount != 115 {
		t.Fatalf("parts = %+v", got)
	}
	if got.TotalAmount != 333+77+500+115 {
		t.Fatalf("total_amount = %d, want 1025", got.TotalAmount)
	}
}
