package returns_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1913b: a tax-inclusive order line refunds what the shopper paid for
// it, not the shelf price plus VAT again.
func TestRefundVAT_TaxIncludedLineRefundsPaidAmount(t *testing.T) {
	// 3 × 1000 shelf, discount 300 → 2700 paid; VAT inside 505; net 2195.
	item, err := order.NewItem("v1", "SKU-v1", "Item v1", 3, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	item.TaxIncluded = true
	if err := item.SetDiscount(shared.MustNewMoney(300, "EUR")); err != nil {
		t.Fatal(err)
	}
	if err := item.SetTax(shared.MustNewMoney(505, "EUR")); err != nil {
		t.Fatal(err)
	}
	ord, err := order.NewOrder("o1", "c1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := ord.SetTaxSnapshot("DE", shared.MustNewMoney(505, "EUR")); err != nil {
		t.Fatal(err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatal(err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatal(err)
	}
	svc, refunder := newVATService(t, &ord)

	ret := refundLines(t, svc, line("v1", 3))
	got := ret.Items()[0]
	if got.RefundAmount.Amount() != 2195 || got.RefundTax().Amount() != 505 {
		t.Fatalf("refund = %d + VAT %d, want 2195 + 505", got.RefundAmount.Amount(), got.RefundTax().Amount())
	}
	if len(refunder.amounts) != 1 || refunder.amounts[0] != 2700 {
		t.Fatalf("provider = %v, want [2700] (what was paid)", refunder.amounts)
	}
}
