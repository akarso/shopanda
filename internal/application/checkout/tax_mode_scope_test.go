package checkout_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/store"
)

// PR-1913g: checkout prices in the store's "Prices include tax" mode.
func TestService_StartCheckout_TaxModeFollowsPricesIncludeTax(t *testing.T) {
	cases := []struct {
		name string
		cfg  taxClassConfig
		want string
	}{
		{name: "nothing stored", cfg: taxClassConfig{}, want: "inclusive"},
		{name: "store pinned off", cfg: taxClassConfig{"store::store-1::tax.included": false}, want: "exclusive"},
		{name: "store on", cfg: taxClassConfig{"store::store-1::tax.included": true, "tax.included": false}, want: "inclusive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := activeCart(t, "cust-1")
			repo := &mockCartRepo{cart: c}
			mode := ""
			step := &mockStep{name: "probe", fn: func(cctx *checkout.Context) error {
				raw, _ := cctx.GetMeta("tax_mode")
				mode, _ = raw.(string)
				return nil
			}}
			wf := checkout.NewWorkflow([]checkout.Step{step}, testBus(t), testLogger())
			svc := checkout.NewService(repo, repo, wf, testLogger()).WithTaxConfig(tc.cfg)
			ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "PL"})
			if _, err := svc.StartCheckout(ctx, c.ID, "cust-1", validCheckoutInput()); err != nil {
				t.Fatalf("StartCheckout: %v", err)
			}
			if mode != tc.want {
				t.Fatalf("tax_mode = %q, want %q", mode, tc.want)
			}
		})
	}
}

func TestService_StartCheckout_NoTaxConfigStaysExclusive(t *testing.T) {
	c := activeCart(t, "cust-1")
	repo := &mockCartRepo{cart: c}
	mode := ""
	step := &mockStep{name: "probe", fn: func(cctx *checkout.Context) error {
		raw, _ := cctx.GetMeta("tax_mode")
		mode, _ = raw.(string)
		return nil
	}}
	wf := checkout.NewWorkflow([]checkout.Step{step}, testBus(t), testLogger())
	svc := checkout.NewService(repo, repo, wf, testLogger())
	if _, err := svc.StartCheckout(context.Background(), c.ID, "cust-1", validCheckoutInput()); err != nil {
		t.Fatalf("StartCheckout: %v", err)
	}
	if mode != "exclusive" {
		t.Fatalf("tax_mode = %q, want exclusive", mode)
	}
}
