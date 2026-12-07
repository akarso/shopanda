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
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type quoteSettingsRepo struct {
	method.Repository
	rows []method.Settings
}

func (r quoteSettingsRepo) List(context.Context, method.Kind) ([]method.Settings, error) {
	return r.rows, nil
}

func quotePtr[T any](value T) *T { return &value }

func TestQuoteShipping_UsesAvailableOptionsAndDiscountedTotal(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	locker := &mockShippingProvider047{method: "inpost", rate: shipping.ShippingRate{Cost: shared.MustNewMoney(900, "PLN")}}
	if err := reg.Register(locker, method.Schema{DefaultEnabled: true, DefaultTitle: "Locker", DefaultSortOrder: 20}); err != nil {
		t.Fatal(err)
	}
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	for _, tc := range []struct {
		name, requested string
		flatEnabled     bool
		min             int64
		wantCode        shipping.ShippingMethod
		amount          int64
	}{
		{name: "disabled selected method rejected", requested: "flat_rate"},
		{name: "unselected chooses first by sort", flatEnabled: true, wantCode: "inpost", amount: 900},
		{name: "store amount is quoted", requested: "flat_rate", flatEnabled: true, min: 8000, wantCode: "flat_rate", amount: 1500},
		{name: "discounts can put order below minimum", requested: "flat_rate", flatEnabled: true, min: 8001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := quoteSettingsRepo{rows: []method.Settings{
				{Code: "flat_rate", StoreID: "pl", Enabled: quotePtr(tc.flatEnabled), Title: quotePtr("Kurier"), SortOrder: quotePtr(30), MinOrderTotal: quotePtr(tc.min), Fields: map[string]any{"amount": int64(1500)}},
				{Code: "inpost", SortOrder: quotePtr(5)},
			}}
			step := checkout.NewQuoteShippingStep(app.NewAvailability(reg, repo, nil))
			cctx := checkout.NewContext("cart-test", "", "PLN")
			cctx.Cart = &cart.Cart{}
			cctx.Input = checkout.Input{ShippingMethod: tc.requested, Address: checkout.Address{Country: "PL"}}
			cctx.SetMeta(checkout.ShippingRequiredMetaKey, true)
			pctx, err := pricing.NewPricingContext("PLN")
			if err != nil {
				t.Fatal(err)
			}
			pctx.Subtotal = shared.MustNewMoney(10000, "PLN")
			pctx.DiscountsTotal = shared.MustNewMoney(2000, "PLN")
			cctx.SetMeta("pricing", &pctx)
			err = step.Execute(ctx, cctx)
			raw, quoted := cctx.GetMeta(checkout.ShippingQuoteMetaKey)
			if tc.wantCode == "" {
				if !apperror.Is(err, apperror.CodeValidation) || quoted {
					t.Fatalf("disabled quote: %+v, %v", raw, err)
				}
				return
			}
			if err != nil || !quoted {
				t.Fatalf("quote=%+v, error=%v", raw, err)
			}
			quote := raw.(*checkout.ShippingQuote)
			if quote.Method != tc.wantCode || quote.Amount.Amount() != tc.amount || (tc.wantCode == "flat_rate" && quote.Rate.Label != "Kurier") {
				t.Fatalf("unexpected quote: %+v", quote)
			}
		})
	}
}
