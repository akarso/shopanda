package plugin_test

import (
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/platform/plugin"
)

func TestApp_PluginPaymentMethods(t *testing.T) {
	app := &plugin.App{}
	if got := app.PluginPaymentMethods(); len(got) != 0 {
		t.Fatalf("no plugins: %v", got)
	}
	app.SetPaymentMethodOwner("payu", "acme.payu")
	app.SetPaymentMethodOwner("blik", "acme.payu")
	app.SetPaymentMethodOwner("orphan", "")
	if got := fmt.Sprint(app.PluginPaymentMethods()); got != "[blik payu]" {
		t.Fatalf("methods = %s, want [blik payu]", got)
	}
}
