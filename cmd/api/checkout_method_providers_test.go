package main

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type testLockerProvider struct{}

func (testLockerProvider) Method() shipping.ShippingMethod { return "inpost_locker" }
func (testLockerProvider) CalculateRate(context.Context, shipping.QuoteRequest) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{}, nil
}

func TestResolveShippingRegistry_FlatRateDefault(t *testing.T) {
	for _, withPlugin := range []bool{false, true} {
		name, wantDefault := "core only", shipping.MethodFlatRate
		if withPlugin {
			name, wantDefault = "with plugin", "inpost_locker"
		}
		t.Run(name, func(t *testing.T) {
			app := &plugin.App{}
			if withPlugin {
				if err := app.RegisterShippingMethod(testLockerProvider{}, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
					t.Fatal(err)
				}
			}
			reg, err := resolveShippingRegistry(app)
			if err != nil {
				t.Fatal(err)
			}
			schema, ok := reg.Schema(shipping.MethodFlatRate)
			if !ok || schema.DefaultEnabled == withPlugin || reg.DefaultMethod() != wantDefault {
				t.Fatalf("unexpected defaults: schema=%+v, default=%q", schema, reg.DefaultMethod())
			}
			providers := reg.EnabledProviders()
			if len(providers) != 1 || providers[0].Method() != wantDefault {
				t.Fatalf("unexpected enabled providers: %v", providers)
			}
			if _, err := reg.Resolve("flat_rate"); (err != nil) != withPlugin {
				t.Fatalf("unexpected explicit flat rate resolution: %v", err)
			}
			if err := app.RegisterShippingMethod(testLockerProvider{}, checkoutmethod.Schema{}); err == nil {
				t.Fatal("registration succeeded after freeze")
			}
		})
	}
}

func TestResolveCheckoutRegistries_RequireEnabledMethods(t *testing.T) {
	app := &plugin.App{}
	if err := app.RegisterShippingMethod(testLockerProvider{}, checkoutmethod.Schema{}); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveShippingRegistry(app); err == nil {
		t.Fatal("startup accepted no enabled shipping methods")
	}
	if err := app.RegisterPaymentMethod(manualpay.NewProvider(), checkoutmethod.Schema{}); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePaymentRegistry(app); err == nil {
		t.Fatal("startup accepted no enabled payment methods")
	}
}
