package checkout_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/tax"
)

// PR-1913b: with tax-inclusive pricing the order keeps the shelf prices,
// stores the VAT inside them, and charges what the shopper saw: no VAT on
// top. (The store setting that selects inclusive mode comes later; here the
// mode is set directly.)
func TestOrderTaxIncluded_ChargesShelfPrice(t *testing.T) {
	// v1: 2 × 1000 shelf, 10% cart discount → 1800 paid. VAT inside at 23%:
	// round(1800 × 2300 / 12300) = 337; net 1463. No shipping cost.
	env := newDiscountEnv(t, 0, cartDiscountStep{percent: 10}, "v1")
	env.cctx.SetMeta("tax_mode", string(tax.ModeInclusive))
	env.run(t)

	o := env.cctx.Order
	line := o.Items()[0]
	if !line.TaxIncluded {
		t.Fatal("line TaxIncluded = false, want true")
	}
	if line.UnitPrice.Amount() != 1000 || line.Discount().Amount() != 200 || line.Tax().Amount() != 337 {
		t.Fatalf("line = unit %d discount %d tax %d, want 1000 / 200 / 337",
			line.UnitPrice.Amount(), line.Discount().Amount(), line.Tax().Amount())
	}
	if o.TotalAmount.Amount() != 1463 {
		t.Fatalf("TotalAmount = %d, want 1463 net", o.TotalAmount.Amount())
	}
	if o.TaxAmount.Amount() != 337 {
		t.Fatalf("TaxAmount = %d, want 337", o.TaxAmount.Amount())
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatal(err)
	}
	if grand.Amount() != 1800 {
		t.Fatalf("GrandTotal = %d, want 1800 (shelf 2000 − 10%%)", grand.Amount())
	}
	if env.payments.created == nil || env.payments.created.Amount.Amount() != 1800 {
		t.Fatalf("payment = %+v, want 1800", env.payments.created)
	}
	saved := env.orders.saved.Items()[0]
	if !saved.TaxIncluded {
		t.Fatal("saved line must keep TaxIncluded")
	}
}
