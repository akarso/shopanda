package checkout_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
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
	"github.com/akarso/shopanda/internal/platform/logger"
)

type quoteSettingsRepo struct {
	method.Repository
	rows []method.Settings
}

func (r quoteSettingsRepo) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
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

func TestSelectShipping_DefaultSkipsFailedQuote(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	failing := &mockShippingProvider047{method: "locker", err: errors.New("quote unavailable")}
	if err := reg.Register(failing, method.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	a := app.NewAvailability(reg, nil, nil).WithLogger(logger.NewWithWriter(&logs, "warn"))
	ctx := context.Background()
	q := app.Query{Country: "PL", Currency: "PLN", StoreID: "pl"}
	req := shipping.QuoteRequest{CartID: "cart", Currency: "PLN", ItemCount: 1}
	option, rate, err := a.SelectShipping(ctx, q, "", req)
	if err != nil || option.Code != shipping.MethodFlatRate || rate.Cost.Amount() != 500 {
		t.Fatalf("default quote: %+v, %+v, %v", option, rate, err)
	}
	if output := logs.String(); !strings.Contains(output, "checkout_method.quote_failed") || !strings.Contains(output, "locker") || !strings.Contains(output, `"store_id":"pl"`) {
		t.Fatalf("missing quote warning: %s", output)
	}
	_, _, err = a.SelectShipping(ctx, q, "locker", req)
	if !app.IsShippingSelectionError(err) {
		t.Fatalf("expected selection error, got %v", err)
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation || len(appErr.Details) != 0 {
		t.Fatalf("expected public 422 without internal marker, got %+v", appErr)
	}
}

// Per-item flat rate multiplies by units (sum of quantities across lines), as checkout
// passes them, not by the number of lines.
func TestQuoteShipping_PerItemUsesTotalQuantity(t *testing.T) {
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	repo := quoteSettingsRepo{rows: []method.Settings{{Code: "flat_rate", StoreID: "pl", Fields: map[string]any{"amount": int64(100), "price_type": "per_item"}}}}
	step := checkout.NewQuoteShippingStep(app.NewAvailability(reg, repo, nil))
	cctx := checkout.NewContext("cart-test", "", "PLN")
	cctx.Cart = &cart.Cart{Items: []cart.Item{{VariantID: "a", Quantity: 2}, {VariantID: "b", Quantity: 3}}}
	cctx.Input = checkout.Input{Address: checkout.Address{Country: "PL"}}
	cctx.SetMeta(checkout.ShippingRequiredMetaKey, true)
	pctx, err := pricing.NewPricingContext("PLN")
	if err != nil {
		t.Fatal(err)
	}
	pctx.Subtotal = shared.MustNewMoney(10000, "PLN")
	cctx.SetMeta("pricing", &pctx)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	if err := step.Execute(ctx, cctx); err != nil {
		t.Fatal(err)
	}
	raw, _ := cctx.GetMeta(checkout.ShippingQuoteMetaKey)
	if got := raw.(*checkout.ShippingQuote).Amount.Amount(); got != 500 {
		t.Fatalf("amount = %d, want 5 units x 100", got)
	}
}
