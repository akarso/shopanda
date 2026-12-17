package inventory_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

func TestInStockFilterMode(t *testing.T) {
	for stored, want := range map[string]inventory.InStockFilterMode{
		"": inventory.InStockFilterShow, "show": inventory.InStockFilterShow, "bogus": inventory.InStockFilterShow,
		"hide": inventory.InStockFilterHide, "on": inventory.InStockFilterOn,
	} {
		if got := inventory.ResolveInStockFilter(stored); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", stored, got, want)
		}
	}
	for _, m := range []inventory.InStockFilterMode{inventory.InStockFilterShow, inventory.InStockFilterHide, inventory.InStockFilterOn} {
		if err := inventory.ValidateInStockFilter(m); err != nil {
			t.Errorf("Validate(%q): %v", m, err)
		}
	}
	for _, m := range []inventory.InStockFilterMode{"", "Hide", "off"} {
		if err := inventory.ValidateInStockFilter(m); err == nil {
			t.Errorf("Validate(%q): want error", m)
		}
	}
}
