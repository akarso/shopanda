package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func summaryOrder(t *testing.T, included bool, vat, ship, shipVAT int64) order.Order {
	t.Helper()
	item, err := order.NewItem("v-1", "SKU-1", "Book", 2, shared.MustNewMoney(6150, "PLN"))
	if err != nil {
		t.Fatal(err)
	}
	item.TaxIncluded = included
	if err := item.SetDiscount(shared.MustNewMoney(1230, "PLN")); err != nil {
		t.Fatal(err)
	}
	if err := item.SetTax(shared.MustNewMoney(vat, "PLN")); err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("o-1", "c-1", "a@example.com", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.SetShipping(shared.MustNewMoney(ship, "PLN"), shared.MustNewMoney(shipVAT, "PLN")); err != nil {
		t.Fatal(err)
	}
	if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(vat+shipVAT, "PLN")); err != nil {
		t.Fatal(err)
	}
	return o
}

// PR-1913g: a tax-inclusive order shows the shelf amounts with VAT inside.
func TestDisplaySummary_TaxIncludedShowsShelfAmounts(t *testing.T) {
	// 2 × 61.50 shelf, 12.30 off → 110.70 (VAT 20.70 inside); shipping
	// 12.30 shown (10.00 + 2.30). Total 123.00.
	o := summaryOrder(t, true, 2070, 1000, 230)
	s, err := o.DisplaySummary()
	if err != nil {
		t.Fatal(err)
	}
	if !s.TaxIncluded || s.Subtotal.Amount() != 12300 || s.Discount.Amount() != 1230 ||
		s.Shipping.Amount() != 1230 || s.Tax.Amount() != 2300 || s.Total.Amount() != 12300 {
		t.Fatalf("summary = %+v", s)
	}
	line, err := o.Items()[0].DisplayLineTotal()
	if err != nil || line.Amount() != 11070 {
		t.Fatalf("line = %v, %v; want 11070", line, err)
	}
}

func TestDisplaySummary_ExclusiveUnchanged(t *testing.T) {
	o := summaryOrder(t, false, 2546, 1000, 230)
	s, err := o.DisplaySummary()
	if err != nil {
		t.Fatal(err)
	}
	subtotal, _ := o.Subtotal()
	grand, _ := o.GrandTotal()
	if s.TaxIncluded || !s.Subtotal.Equal(subtotal) || s.Shipping.Amount() != 1000 || !s.Total.Equal(grand) {
		t.Fatalf("summary = %+v", s)
	}
	line, _ := o.Items()[0].DisplayLineTotal()
	if line.Amount() != 11070 {
		t.Fatalf("line = %d, want net 11070", line.Amount())
	}
}

func TestDisplaySummary_CartLevelVATFallsBackToNetRows(t *testing.T) {
	// Lines carry 2070, but the order tax has 100 more (a cart-level tax).
	o := summaryOrder(t, true, 2070, 0, 0)
	if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(2170, "PLN")); err != nil {
		t.Fatal(err)
	}
	s, err := o.DisplaySummary()
	if err != nil {
		t.Fatal(err)
	}
	if s.TaxIncluded {
		t.Fatal("want net rows when the shelf rows do not add up")
	}
	sum := s.Subtotal.Amount() - s.Discount.Amount() + s.Shipping.Amount() + s.Fees.Amount() + s.Tax.Amount()
	if sum != s.Total.Amount() {
		t.Fatalf("rows %d != total %d", sum, s.Total.Amount())
	}
}
