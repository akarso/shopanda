package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// PR-1913f: in a tax-inclusive store the shipping cost contains its VAT, and
// method limits compare the goods as the shopper sees them (with VAT).

func TestShippingTaxMode_InclusiveCostContainsVAT(t *testing.T) {
	// Goods 2 × 1000 shelf, VAT inside 374; shipping 1230 shown → net 1000
	// + VAT 230. Charged: 2000 + 1230.
	env := newDiscountEnv(t, 1230, cartDiscountStep{}, "v1")
	env.cctx.SetMeta("tax_mode", string(tax.ModeInclusive))
	env.run(t)

	o := env.cctx.Order
	if o.ShippingAmount.Amount() != 1000 || o.ShippingTaxAmount.Amount() != 230 {
		t.Fatalf("shipping = %d + VAT %d, want 1000 + 230", o.ShippingAmount.Amount(), o.ShippingTaxAmount.Amount())
	}
	if o.TaxAmount.Amount() != 374+230 {
		t.Fatalf("TaxAmount = %d, want 604", o.TaxAmount.Amount())
	}
	grand, err := o.GrandTotal()
	if err != nil {
		t.Fatal(err)
	}
	if grand.Amount() != 3230 {
		t.Fatalf("GrandTotal = %d, want 3230 (goods 2000 + shipping 1230)", grand.Amount())
	}
	if env.payments.created == nil || env.payments.created.Amount.Amount() != 3230 {
		t.Fatalf("payment = %+v, want 3230", env.payments.created)
	}
}

func TestShippingTaxMode_ExclusiveAddsVATOnTop(t *testing.T) {
	env := newDiscountEnv(t, 1000, cartDiscountStep{}, "v1")
	env.run(t)
	o := env.cctx.Order
	if o.ShippingAmount.Amount() != 1000 || o.ShippingTaxAmount.Amount() != 230 {
		t.Fatalf("shipping = %d + VAT %d, want 1000 + 230", o.ShippingAmount.Amount(), o.ShippingTaxAmount.Amount())
	}
}

func TestShippingTaxMode_MinimumComparesShownGoods(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	for _, tc := range []struct {
		name      string
		included  bool
		qualifies bool
	}{
		// Net 10000 either way; inclusive shows 12300.
		{name: "inclusive 123.00 reaches 120.00", included: true, qualifies: true},
		{name: "exclusive net 100.00 does not", included: false, qualifies: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := quoteSettingsRepo{rows: []method.Settings{
				{Code: "flat_rate", StoreID: "pl", Enabled: quotePtr(true), MinOrderTotal: quotePtr(int64(12000)), Fields: map[string]any{"amount": int64(1500)}},
			}}
			step := checkout.NewQuoteShippingStep(app.NewAvailability(reg, repo, nil))
			cctx := checkout.NewContext("cart-test", "", "PLN")
			cctx.Cart = &cart.Cart{}
			cctx.Input = checkout.Input{ShippingMethod: "flat_rate", Address: checkout.Address{Country: "PL"}}
			cctx.SetMeta(checkout.ShippingRequiredMetaKey, true)
			pctx, err := pricing.NewPricingContext("PLN")
			if err != nil {
				t.Fatal(err)
			}
			item, err := pricing.NewPricingItem("v1", 1, shared.MustNewMoney(10000, "PLN"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.included {
				adj, err := pricing.NewAdjustment(pricing.AdjustmentTax, "tax.PL.standard", shared.MustNewMoney(2300, "PLN"))
				if err != nil {
					t.Fatal(err)
				}
				adj.Included = true
				item.Adjustments = append(item.Adjustments, adj)
				pctx.Meta["tax_mode"] = string(tax.ModeInclusive)
			}
			pctx.Items = []pricing.PricingItem{item}
			pctx.Subtotal = shared.MustNewMoney(10000, "PLN")
			cctx.SetMeta("pricing", &pctx)
			err = step.Execute(ctx, cctx)
			if tc.qualifies && err != nil {
				t.Fatalf("Execute: %v, want flat_rate available", err)
			}
			if !tc.qualifies && !apperror.Is(err, apperror.CodeValidation) {
				t.Fatalf("Execute: %v, want validation (below minimum)", err)
			}
		})
	}
}
