package shipping_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shipping"
)

type lockerProvider struct{}

func (*lockerProvider) Method() shipping.ShippingMethod { return "inpost_locker" }

func (*lockerProvider) CalculateRate(context.Context, string, string, int) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{}, nil
}

func TestProviderRegistry_RegistersPluginCode(t *testing.T) {
	registry := shipping.NewProviderRegistry()
	provider := &lockerProvider{}
	registry.Register(provider)
	got, err := registry.Resolve("inpost_locker")
	if err != nil || got != provider {
		t.Fatalf("Resolve(inpost_locker) = %v, %v", got, err)
	}
}
