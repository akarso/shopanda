package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func eur(a int64) shared.Money { return shared.MustNewMoney(a, "EUR") }

// newShippingOrder: goods 2000 (2 × 1000), goods VAT 460 at 23%.
func newShippingOrder(t *testing.T) order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Item", 2, eur(1000))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("o1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	return o
}

func TestOrder_ShippingAt23PercentIsPayable(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", eur(460+115)); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if want := int64(2000 + 460 + 500 + 115); grand.Amount() != want || pay.Amount() != want {
		t.Fatalf("grand=%d payable=%d, want %d", grand.Amount(), pay.Amount(), want)
	}
}

func TestOrder_ZeroShippingAddsNothing(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetShipping(eur(0), eur(0)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if pay.Amount() != 2000 {
		t.Fatalf("payable = %d, want 2000", pay.Amount())
	}
}

func TestOrder_StoreCreditMayCoverShipping(t *testing.T) {
	o := newShippingOrder(t)
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", eur(575)); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := o.ApplyStoreCredit(eur(2501)); err == nil {
		t.Fatal("credit above goods + shipping must fail")
	}
	if err := o.ApplyStoreCredit(eur(2500)); err != nil {
		t.Fatalf("ApplyStoreCredit(goods + shipping): %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if pay.Amount() != 575 {
		t.Fatalf("payable = %d, want 575 (tax stays payable)", pay.Amount())
	}
}

func TestOrder_SetShippingValidates(t *testing.T) {
	o := newShippingOrder(t)
	cases := []struct {
		name        string
		amount, tax shared.Money
	}{
		{"currency", shared.MustNewMoney(500, "USD"), eur(0)},
		{"negative amount", eur(-1), eur(0)},
		{"negative tax", eur(500), eur(-1)},
		{"tax without amount", eur(0), eur(10)},
	}
	for _, tc := range cases {
		if err := o.SetShipping(tc.amount, tc.tax); err == nil {
			t.Errorf("%s: want error", tc.name)
		}
	}
}

func TestOrder_LiteralWithoutShippingStillTotals(t *testing.T) {
	o := order.Order{Currency: "EUR", TotalAmount: eur(1000), TaxAmount: eur(230), StoreCreditApplied: eur(0)}
	pay, err := o.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if pay.Amount() != 1230 {
		t.Fatalf("payable = %d, want 1230", pay.Amount())
	}
}
