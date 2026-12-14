package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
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
			reg, err := resolveShippingRegistry(app, nil)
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
	if _, err := resolveShippingRegistry(app, nil); err == nil {
		t.Fatal("startup accepted no enabled shipping methods")
	}
	if err := app.RegisterPaymentMethod(manualpay.NewProvider(), checkoutmethod.Schema{}); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePaymentRegistry(app); err == nil {
		t.Fatal("startup accepted no enabled payment methods")
	}
}

type disabledStripeRefundTestProvider struct{ refunded bool }

func (*disabledStripeRefundTestProvider) Method() payment.PaymentMethod { return payment.MethodStripe }
func (*disabledStripeRefundTestProvider) Initiate(context.Context, *payment.Payment, map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}
func (p *disabledStripeRefundTestProvider) Refund(context.Context, string, int64, string, string) (payment.RefundResult, error) {
	p.refunded = true
	return payment.RefundResult{ProviderRef: "re_test"}, nil
}

type refundTestPaymentRepo struct {
	payment.PaymentRepository
	row *payment.Payment
}

func (r refundTestPaymentRepo) FindByOrderID(context.Context, string) (*payment.Payment, error) {
	return r.row, nil
}
func (r refundTestPaymentRepo) UpdateStatus(context.Context, *payment.Payment, time.Time) error {
	return nil
}

func TestDisabledStripeKeepsAdminRefundHandler(t *testing.T) {
	app := &plugin.App{}
	if err := app.RegisterPaymentMethod(manualpay.NewProvider(), manualpay.Schema()); err != nil {
		t.Fatal(err)
	}
	provider := &disabledStripeRefundTestProvider{}
	if err := app.RegisterPaymentMethod(provider, checkoutmethod.Schema{DefaultEnabled: false}); err != nil {
		t.Fatal(err)
	}
	registry, err := resolvePaymentRegistry(app)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Resolve("stripe"); err == nil {
		t.Fatal("disabled Stripe was offered to checkout")
	}
	selected, ok := registry.RefundCapability(payment.MethodStripe)
	if !ok || selected != provider {
		t.Fatal("returns cannot look up disabled Stripe")
	}
	py, err := payment.NewPayment("pay-test", "order-test", payment.MethodStripe, shared.MustNewMoney(500, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	if err := py.Complete("pi_test"); err != nil {
		t.Fatal(err)
	}
	handler := newProviderRefundHandler(refundTestPaymentRepo{row: &py}, registry, event.NewBus(logger.NewWithWriter(io.Discard, "error")))
	if handler == nil {
		t.Fatal("disabled Stripe refunder did not mount the refund handler")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/orders/order-test/refund", strings.NewReader(`{"amount":500}`))
	req.SetPathValue("orderId", "order-test")
	rec := httptest.NewRecorder()
	handler.Refund().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !provider.refunded || py.Status() != payment.StatusRefunded {
		t.Fatalf("disabled Stripe refund failed: %d %s", rec.Code, rec.Body.String())
	}
}

// Free shipping is a core method, registered but off by default; it never changes
// which method is the default.
func TestResolveShippingRegistry_RegistersFreeShippingDisabled(t *testing.T) {
	reg, err := resolveShippingRegistry(&plugin.App{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := reg.Schema(shipping.MethodFreeShipping)
	if !ok || schema.DefaultEnabled {
		t.Fatalf("free shipping schema = %+v, registered = %v", schema, ok)
	}
	if reg.DefaultMethod() != shipping.MethodFlatRate {
		t.Fatalf("default = %q", reg.DefaultMethod())
	}
	for _, p := range reg.EnabledProviders() {
		if p.Method() == shipping.MethodFreeShipping {
			t.Fatal("free shipping must not be enabled by default")
		}
	}
}

// stubZoneRepo satisfies shipping.ZoneRepository for registration; boot does not query it.
type stubZoneRepo struct{ shipping.ZoneRepository }

// Shipping by weight (PR-2011) is registered with the zone repository, off by
// default, and leaves flat rate as the default method.
func TestResolveShippingRegistry_RegistersWeightBasedDisabled(t *testing.T) {
	reg, err := resolveShippingRegistry(&plugin.App{}, stubZoneRepo{})
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := reg.Schema(shipping.MethodWeightBased)
	if !ok || schema.DefaultEnabled {
		t.Fatalf("weight-based schema = %+v, registered = %v", schema, ok)
	}
	if reg.DefaultMethod() != shipping.MethodFlatRate {
		t.Fatalf("default = %q", reg.DefaultMethod())
	}
}
