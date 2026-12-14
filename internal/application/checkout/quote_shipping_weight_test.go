package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
)

type weightCapturingProvider struct {
	req shipping.QuoteRequest
}

func (p *weightCapturingProvider) Method() shipping.ShippingMethod { return "by_weight" }

func (p *weightCapturingProvider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	p.req = req
	return shipping.ShippingRate{Cost: shared.MustNewMoney(500, "PLN")}, nil
}

// PR-1992: the shipping method gets the cart weight, and "unknown" when it
// cannot be trusted, instead of a silent zero.
func TestQuoteShipping_PassesCartWeight(t *testing.T) {
	for _, tc := range []struct {
		name      string
		meta      *catalog.CartWeight
		wantGrams int64
		wantKnown bool
	}{
		{name: "known", meta: &catalog.CartWeight{Grams: 2750}, wantGrams: 2750, wantKnown: true},
		{name: "unknown", meta: &catalog.CartWeight{Grams: 1000, Unknown: true}, wantGrams: 1000, wantKnown: false},
		{name: "not computed", meta: nil, wantGrams: 0, wantKnown: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &weightCapturingProvider{}
			reg := shipping.NewProviderRegistry()
			if err := reg.Register(provider, method.Schema{DefaultEnabled: true, DefaultTitle: "By weight"}); err != nil {
				t.Fatal(err)
			}
			ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
			step := checkout.NewQuoteShippingStep(app.NewAvailability(reg, quoteSettingsRepo{}, nil))
			cctx := checkout.NewContext("cart-w", "", "PLN")
			cctx.Cart = &cart.Cart{}
			cctx.Input = checkout.Input{Address: checkout.Address{Country: "PL"}}
			cctx.SetMeta(checkout.ShippingRequiredMetaKey, true)
			if tc.meta != nil {
				cctx.SetMeta(checkout.CartWeightMetaKey, *tc.meta)
			}
			pctx, err := pricing.NewPricingContext("PLN")
			if err != nil {
				t.Fatal(err)
			}
			pctx.Subtotal = shared.MustNewMoney(10000, "PLN")
			cctx.SetMeta("pricing", &pctx)
			if err := step.Execute(ctx, cctx); err != nil {
				t.Fatal(err)
			}
			if provider.req.WeightGrams != tc.wantGrams || provider.req.WeightKnown != tc.wantKnown {
				t.Fatalf("quote weight = %d/%v, want %d/%v", provider.req.WeightGrams, provider.req.WeightKnown, tc.wantGrams, tc.wantKnown)
			}
		})
	}
}

// ValidateCartStep stores the cart weight from the lines it loaded.
func TestValidateCartStep_StoresCartWeight(t *testing.T) {
	grams := int64(400)
	variants := variantMap("v1", "v2")
	override := int64(100)
	variants["v2"].WeightGrams = &override
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"prod-1": {ID: "prod-1", Name: "P", Slug: "p", Status: catalog.StatusActive, Type: catalog.TypeSimple, HasWeight: true, WeightGrams: &grams},
	}}
	step := newValidateCartStep(&mockVariantRepo{variants: variants}, products)
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v1", "v2")
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	raw, ok := cctx.GetMeta(checkout.CartWeightMetaKey)
	w, isWeight := raw.(catalog.CartWeight)
	if !ok || !isWeight || w.Unknown || w.Grams != 500 {
		t.Fatalf("cart weight = %#v, want 500 g known", raw)
	}
}
