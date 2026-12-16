package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PR-1913b: a tax-inclusive line keeps the shelf price and takes its VAT out
// of LineTotal, so the order adds the VAT back exactly once.
func inclusiveLine(t *testing.T, unit int64, qty int, discount, vat int64) order.Item {
	t.Helper()
	item, err := order.NewItem("v-1", "SKU-1", "Book", qty, shared.MustNewMoney(unit, "PLN"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	item.TaxIncluded = true
	if err := item.SetDiscount(shared.MustNewMoney(discount, "PLN")); err != nil {
		t.Fatalf("SetDiscount: %v", err)
	}
	if err := item.SetTax(shared.MustNewMoney(vat, "PLN")); err != nil {
		t.Fatalf("SetTax: %v", err)
	}
	return item
}

func TestItem_TaxIncluded_LineTotalIsNet(t *testing.T) {
	cases := []struct {
		name                         string
		unit                         int64
		qty                          int
		discount, vat, net, paidLine int64
	}{
		{"no discount", 12300, 1, 0, 2300, 10000, 12300},
		{"coupon", 12300, 1, 1230, 2070, 9000, 11070},
		{"rounding", 999, 3, 0, 560, 2437, 2997},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := inclusiveLine(t, tc.unit, tc.qty, tc.discount, tc.vat)
			net, err := item.LineTotal()
			if err != nil {
				t.Fatalf("LineTotal: %v", err)
			}
			if net.Amount() != tc.net {
				t.Errorf("LineTotal = %d, want %d", net.Amount(), tc.net)
			}
			paid, err := item.PaidTotal()
			if err != nil {
				t.Fatalf("PaidTotal: %v", err)
			}
			if paid.Amount() != tc.paidLine {
				t.Errorf("PaidTotal = %d, want %d", paid.Amount(), tc.paidLine)
			}
		})
	}
}

func TestItem_Exclusive_PaidTotalAddsTax(t *testing.T) {
	item, err := order.NewItem("v-1", "SKU-1", "Book", 1, shared.MustNewMoney(10000, "PLN"))
	if err != nil {
		t.Fatal(err)
	}
	if err := item.SetTax(shared.MustNewMoney(2300, "PLN")); err != nil {
		t.Fatal(err)
	}
	net, _ := item.LineTotal()
	paid, _ := item.PaidTotal()
	if net.Amount() != 10000 || paid.Amount() != 12300 {
		t.Errorf("net=%d paid=%d, want 10000 / 12300", net.Amount(), paid.Amount())
	}
}

func TestItem_TaxIncluded_TaxAboveLineFails(t *testing.T) {
	item := inclusiveLine(t, 1000, 1, 900, 200)
	if _, err := item.LineTotal(); err == nil {
		t.Fatal("LineTotal: want error when included VAT exceeds the discounted line")
	}
}

func TestOrder_TaxIncluded_GrandTotalIsShelfPrice(t *testing.T) {
	item := inclusiveLine(t, 12300, 1, 1230, 2070)
	o, err := order.NewOrder("o-1", "c-1", "a@example.com", "PLN", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(2070, "PLN")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if o.TotalAmount.Amount() != 9000 {
		t.Errorf("TotalAmount = %d, want 9000 net", o.TotalAmount.Amount())
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatal(err)
	}
	if grand.Amount() != 11070 {
		t.Errorf("GrandTotal = %d, want 11070 (shelf 12300 − coupon 1230)", grand.Amount())
	}
	limit, _ := o.StoreCreditLimit()
	if limit.Amount() != 9000 {
		t.Errorf("StoreCreditLimit = %d, want 9000 (credit does not pay VAT)", limit.Amount())
	}
}
