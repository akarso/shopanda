package stripe_test

import (
	"io"
	"testing"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
	cstripe "github.com/akarso/shopanda/plugins/core/stripe"
)

func testApp(cfg *config.Config) *plugin.App {
	log := logger.NewWithWriter(io.Discard, "error")
	return &plugin.App{
		Logger: log,
		Bus:    event.NewBus(log),
		Config: cfg,
	}
}

func TestPaymentPlugin_Name(t *testing.T) {
	if got := cstripe.NewPaymentPlugin().Name(); got != "core/stripe" {
		t.Fatalf("Name() = %q, want core/stripe", got)
	}
}

func TestPaymentPlugin_Init_DisabledWithoutKey(t *testing.T) {
	t.Setenv("SHOPANDA_PAYMENT_STRIPE_SECRET_KEY", "")
	cfg := &config.Config{
		Payment: config.PaymentConfig{
			Stripe: config.StripeConfig{Enabled: false},
		},
	}
	app := testApp(cfg)
	if err := cstripe.NewPaymentPlugin().Init(app); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	if app.PaymentRegistry() != nil && app.PaymentRegistry().Len() > 0 {
		t.Fatal("PaymentRegistry should not be set when Stripe is disabled")
	}
}

func TestPaymentPlugin_Init_EnabledWithoutKey(t *testing.T) {
	t.Setenv("SHOPANDA_PAYMENT_STRIPE_SECRET_KEY", "")

	cfg := &config.Config{
		Payment: config.PaymentConfig{
			Stripe: config.StripeConfig{Enabled: true},
		},
	}
	app := testApp(cfg)
	if err := cstripe.NewPaymentPlugin().Init(app); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	if app.PaymentRegistry() != nil && app.PaymentRegistry().Len() > 0 {
		t.Fatal("PaymentRegistry should not be set without secret key")
	}
}

func TestPaymentPlugin_Init_RegistersStripeProvider(t *testing.T) {
	t.Setenv("SHOPANDA_PAYMENT_STRIPE_SECRET_KEY", "sk_test_example")

	cfg := &config.Config{
		Payment: config.PaymentConfig{
			Stripe: config.StripeConfig{Enabled: true},
		},
	}
	app := testApp(cfg)
	if err := cstripe.NewPaymentPlugin().Init(app); err != nil {
		t.Fatalf("Init() error: %v", err)
	}

	reg := app.PaymentRegistry()
	if reg == nil || reg.Len() != 1 {
		t.Fatal("PaymentRegistry should contain stripe provider")
	}
	p, err := reg.Resolve(string(payment.MethodStripe))
	if err != nil {
		t.Fatalf("Resolve(stripe) error: %v", err)
	}
	if p.Method() != payment.MethodStripe {
		t.Fatalf("Method() = %q, want stripe", p.Method())
	}
}

func TestPaymentPlugin_Init_DisabledKeepsRefunder(t *testing.T) {
	t.Setenv("SHOPANDA_PAYMENT_STRIPE_SECRET_KEY", "sk_test_example")
	app := testApp(&config.Config{})
	if err := cstripe.NewPaymentPlugin().Init(app); err != nil {
		t.Fatal(err)
	}
	reg := app.PaymentRegistry()
	schema, ok := reg.Schema(payment.MethodStripe)
	if !ok || schema.DefaultEnabled {
		t.Fatalf("Stripe schema = %+v, %v", schema, ok)
	}
	if _, err := reg.Resolve("stripe"); err == nil || reg.DefaultMethod() != "" || len(reg.EnabledMethods()) != 0 {
		t.Fatalf("disabled Stripe was offered at checkout: %v", err)
	}
	if refunder, ok := reg.Refunder(payment.MethodStripe); !ok || refunder == nil {
		t.Fatal("disabled Stripe has no refunder")
	}
}
