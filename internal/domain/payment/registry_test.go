package payment_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
)

type stubPayProvider struct {
	method payment.PaymentMethod
}

func (s *stubPayProvider) Method() payment.PaymentMethod { return s.method }

func (s *stubPayProvider) Initiate(_ context.Context, _ *payment.Payment, _ map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}

func TestProviderRegistry_RegisterAndResolve(t *testing.T) {
	reg := payment.NewProviderRegistry()
	manual := &stubPayProvider{method: payment.MethodManual}
	stripe := &stubPayProvider{method: payment.MethodStripe}

	if err := reg.Register(manual, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(stripe, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}

	if reg.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", reg.Len())
	}

	p, err := reg.Resolve("stripe")
	if err != nil {
		t.Fatalf("Resolve(stripe) error: %v", err)
	}
	if p.Method() != payment.MethodStripe {
		t.Fatalf("Method() = %q, want stripe", p.Method())
	}

	def, err := reg.Resolve("")
	if err != nil {
		t.Fatalf("Resolve('') error: %v", err)
	}
	if def.Method() != payment.MethodManual {
		t.Fatalf("default Method() = %q, want manual", def.Method())
	}
}

func TestProviderRegistry_RejectsDuplicateAndFrozenRegistration(t *testing.T) {
	reg := payment.NewProviderRegistry()
	schema := checkoutmethod.Schema{DefaultEnabled: true}
	provider := &stubPayProvider{method: payment.MethodManual}
	if err := reg.Register(provider, schema); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(provider, schema); err == nil {
		t.Fatal("duplicate registration succeeded")
	}
	reg.Freeze()
	if err := reg.Register(&stubPayProvider{method: payment.MethodStripe}, schema); err == nil {
		t.Fatal("late registration succeeded")
	}
}

func TestProviderRegistry_ResolveUnavailable(t *testing.T) {
	reg := payment.NewProviderRegistry()
	if err := reg.Register(&stubPayProvider{method: payment.MethodManual}, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := reg.Resolve("stripe"); err == nil {
		t.Fatal("Resolve(stripe) expected error")
	}
}

func TestProviderRegistry_RegistersPluginCode(t *testing.T) {
	registry := payment.NewProviderRegistry()
	provider := &stubPayProvider{method: "payu"}
	if err := registry.Register(provider, checkoutmethod.Schema{DefaultEnabled: true}); err != nil {
		t.Fatal(err)
	}
	got, err := registry.Resolve("payu")
	if err != nil || got != provider {
		t.Fatalf("Resolve(payu) = %v, %v", got, err)
	}
}
