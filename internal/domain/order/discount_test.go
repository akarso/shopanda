package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1917 (D6): order lines store their discount; TotalAmount is the net
// goods total.

func discountedItem(t *testing.T, variantID string, qty int, unit, discount int64) order.Item {
	t.Helper()
	item, err := order.NewItem(variantID, "SKU-"+variantID, "Item "+variantID, qty, eur(unit))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(eur(discount)); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	return item
}

func TestOrder_LineDiscountsStoredAndSummed(t *testing.T) {
	a := discountedItem(t, "v1", 2, 1000, 200) // 2000 − 200
	b := discountedItem(t, "v2", 1, 500, 50)   // 500 − 50
	o, err := order.NewOrder("o1", "cust-1", "", "EUR", []order.Item{a, b})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if o.TotalAmount.Amount() != 2250 {
		t.Fatalf("TotalAmount = %d, want 2250 (net)", o.TotalAmount.Amount())
	}
	if o.DiscountAmount.Amount() != 250 {
		t.Fatalf("DiscountAmount = %d, want 250", o.DiscountAmount.Amount())
	}
	sub, err := o.Subtotal()
	if err != nil || sub.Amount() != 2500 {
		t.Fatalf("Subtotal = %d (%v), want 2500", sub.Amount(), err)
	}
	items := o.Items()
	if items[0].Discount().Amount() != 200 || items[1].Discount().Amount() != 50 {
		t.Fatalf("line discounts = %d/%d, want 200/50", items[0].Discount().Amount(), items[1].Discount().Amount())
	}
	net, err := items[0].LineTotal()
	if err != nil || net.Amount() != 1800 {
		t.Fatalf("line net = %d (%v), want 1800", net.Amount(), err)
	}
	gross, err := items[0].GrossTotal()
	if err != nil || gross.Amount() != 2000 {
		t.Fatalf("line gross = %d (%v), want 2000", gross.Amount(), err)
	}
}

func TestOrder_PayableUsesNet(t *testing.T) {
	// 10% cart discount on 2 × 1000: net 1800, VAT 23% on net = 414, shipping 500 + 115.
	o, err := order.NewOrder("o1", "cust-1", "", "EUR", []order.Item{discountedItem(t, "v1", 2, 1000, 200)})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetTaxSnapshot("DE", eur(414+115)); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	pay, err := o.PayableAmount()
	if err != nil || pay.Amount() != 1800+414+500+115 {
		t.Fatalf("payable = %d (%v), want 2829", pay.Amount(), err)
	}
}

func TestOrder_StoreCreditCapUsesNet(t *testing.T) {
	o, err := order.NewOrder("o1", "cust-1", "", "EUR", []order.Item{discountedItem(t, "v1", 2, 1000, 200)})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetShipping(eur(500), eur(115)); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	limit, err := o.StoreCreditLimit()
	if err != nil || limit.Amount() != 2300 {
		t.Fatalf("limit = %d (%v), want 2300 (net 1800 + shipping 500)", limit.Amount(), err)
	}
	if err := o.ApplyStoreCredit(eur(2301)); err == nil {
		t.Fatal("credit above net + shipping must be rejected")
	}
	if err := o.ApplyStoreCredit(eur(2300)); err != nil {
		t.Fatalf("ApplyStoreCredit(2300): %v", err)
	}
}

func TestItem_SetDiscountValidation(t *testing.T) {
	item, err := order.NewItem("v1", "SKU-1", "Item", 2, eur(1000))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if err := item.SetDiscount(eur(2001)); err == nil {
		t.Fatal("discount above the line total must fail")
	}
	if err := item.SetDiscount(eur(-1)); err == nil {
		t.Fatal("negative discount must fail")
	}
	if err := item.SetDiscount(shared.MustNewMoney(10, "USD")); err == nil {
		t.Fatal("discount in another currency must fail")
	}
	if err := item.SetDiscount(eur(2000)); err != nil {
		t.Fatalf("full discount: %v", err)
	}
	net, err := item.LineTotal()
	if err != nil || !net.IsZero() {
		t.Fatalf("net = %d (%v), want 0", net.Amount(), err)
	}
}

func TestItem_NoDiscountIsZero(t *testing.T) {
	item, err := order.NewItem("v1", "SKU-1", "Item", 3, eur(700))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if d := item.Discount(); !d.IsZero() || d.Currency() != "EUR" {
		t.Fatalf("Discount = %d %s, want 0 EUR", d.Amount(), d.Currency())
	}
	net, err := item.LineTotal()
	if err != nil || net.Amount() != 2100 {
		t.Fatalf("LineTotal = %d (%v), want 2100", net.Amount(), err)
	}
}

func TestOrder_SetItemsFromDBChecksDiscountHeader(t *testing.T) {
	item := discountedItem(t, "v1", 2, 1000, 200)
	o := order.Order{ID: "o1", Currency: "EUR", TotalAmount: eur(1800), DiscountAmount: eur(150)}
	if err := o.SetItemsFromDB([]order.Item{item}); err == nil {
		t.Fatal("discount header mismatch must fail")
	}
	o.DiscountAmount = eur(200)
	if err := o.SetItemsFromDB([]order.Item{item}); err != nil {
		t.Fatalf("SetItemsFromDB: %v", err)
	}
	// Gross total in the header (pre-PR-1917 meaning) no longer matches.
	o2 := order.Order{ID: "o2", Currency: "EUR", TotalAmount: eur(2000)}
	if err := o2.SetItemsFromDB([]order.Item{item}); err == nil {
		t.Fatal("gross header total must not match net lines")
	}
	// Header without a discount value takes the line sum.
	o3 := order.Order{ID: "o3", Currency: "EUR", TotalAmount: eur(1800)}
	if err := o3.SetItemsFromDB([]order.Item{item}); err != nil {
		t.Fatalf("SetItemsFromDB: %v", err)
	}
	if o3.DiscountAmount.Amount() != 200 {
		t.Fatalf("DiscountAmount = %d, want 200", o3.DiscountAmount.Amount())
	}
}
