package pluginsdk_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/pluginsdk"
	"github.com/akarso/shopanda/plugins/extref"
)

// The reference plugin's Init must put both methods into the core registries.
func TestExtref_InitRegistersMethods(t *testing.T) {
	app := &plugin.App{}
	p := extref.New()
	h := pluginsdk.AsHostFor(app, p.Name())
	if err := p.Init(h); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, ok := app.ShippingRegistry().Get(extref.ShippingMethodPickup); !ok {
		t.Fatal("example_pickup not registered")
	}
	s, ok := app.ShippingRegistry().Schema(extref.ShippingMethodPickup)
	if !ok || !s.DefaultEnabled || len(s.Fields) != 1 {
		t.Fatalf("schema = %+v", s)
	}
	if _, ok := app.PaymentRegistry().Get(extref.PaymentMethodCOD); !ok {
		t.Fatal("example_cod not registered")
	}
}
