package inventory_test

import (
	"context"
	"testing"

	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	domainconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type memConfig map[string]interface{}

func (m memConfig) Get(_ context.Context, key string) (interface{}, error) { return m[key], nil }
func (m memConfig) Set(_ context.Context, key string, v interface{}) error {
	m[key] = v
	return nil
}
func (m memConfig) SetMany(_ context.Context, e map[string]interface{}) error {
	for k, v := range e {
		m[k] = v
	}
	return nil
}
func (m memConfig) Delete(_ context.Context, key string) error {
	delete(m, key)
	return nil
}
func (memConfig) All(context.Context) ([]domainconfig.Entry, error) { return nil, nil }

type memStockSettings map[string]inventory.ProductStockSettings

func (m memStockSettings) GetProductStockSettings(_ context.Context, pid string) (inventory.ProductStockSettings, error) {
	s, ok := m[pid]
	if !ok {
		return inventory.ProductStockSettings{ProductID: pid}, nil
	}
	return s, nil
}
func (m memStockSettings) ListProductStockSettings(_ context.Context, ids []string) (map[string]inventory.ProductStockSettings, error) {
	out := map[string]inventory.ProductStockSettings{}
	for _, id := range ids {
		if s, ok := m[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}
func (m memStockSettings) SaveProductStockSettings(_ context.Context, s inventory.ProductStockSettings) error {
	m[s.ProductID] = s
	return nil
}

// PR-1983: shop zero stock display, product override, and the page purge
// when a product's display changes.
func TestStockRules_ZeroStockDisplay(t *testing.T) {
	ctx := context.Background()
	cfg := memConfig{}
	purges := 0
	rules := appinventory.NewStockRules(cfg, memStockSettings{}).WithAfterShopSave(func(context.Context) { purges++ })

	shop, err := rules.Shop(ctx)
	if err != nil || shop.ZeroStockDisplay != inventory.ZeroStockOutOfStock {
		t.Fatalf("default shop display = %q, %v; want out_of_stock", shop.ZeroStockDisplay, err)
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{ZeroStockDisplay: "bogus"}); err == nil {
		t.Fatal("unknown shop display: want error")
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{ZeroStockDisplay: inventory.ZeroStockHide}); err != nil {
		t.Fatalf("SaveShop: %v", err)
	}
	purges = 0
	if !rules.HidesAtZeroStock(ctx, "p1") {
		t.Fatal("shop hide: p1 should hide")
	}
	if err := rules.SaveProduct(ctx, inventory.ProductStockSettings{ProductID: "p1", ZeroStockDisplay: inventory.ZeroStockShowZero}); err != nil {
		t.Fatalf("SaveProduct: %v", err)
	}
	if purges != 1 {
		t.Fatalf("display change purges = %d, want 1", purges)
	}
	if err := rules.SaveProduct(ctx, inventory.ProductStockSettings{ProductID: "p1", ZeroStockDisplay: inventory.ZeroStockShowZero, Backorders: inventory.BackorderAllow}); err != nil {
		t.Fatalf("SaveProduct: %v", err)
	}
	if purges != 1 {
		t.Fatalf("same display: purges = %d, want 1", purges)
	}
	got, err := rules.ZeroStockDisplays(ctx, []string{"p1", "p2"})
	if err != nil {
		t.Fatal(err)
	}
	if got["p1"] != inventory.ZeroStockShowZero || got["p2"] != inventory.ZeroStockHide {
		t.Fatalf("displays = %v", got)
	}
	// Saving the shop without a display keeps the stored one.
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{Backorders: true}); err != nil {
		t.Fatal(err)
	}
	if shop, _ := rules.Shop(ctx); shop.ZeroStockDisplay != inventory.ZeroStockHide || !shop.Backorders {
		t.Fatalf("shop = %+v", shop)
	}
}

// PR-1984: the reminder is offered when the shop switch is on and the
// product did not turn it off; saving the shop keeps the switch.
func TestStockRules_BackInStockOffered(t *testing.T) {
	ctx := context.Background()
	settings := memStockSettings{}
	rules := appinventory.NewStockRules(memConfig{}, settings)
	if on, _ := rules.BackInStockOffered(ctx, "p1"); on {
		t.Fatal("default: want off")
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{BackInStock: true}); err != nil {
		t.Fatal(err)
	}
	if on, _ := rules.BackInStockOffered(ctx, "p1"); !on {
		t.Fatal("shop on: want offered")
	}
	settings["p1"] = inventory.ProductStockSettings{ProductID: "p1", BackInStock: inventory.BackInStockOff}
	if on, _ := rules.BackInStockOffered(ctx, "p1"); on {
		t.Fatal("product off: want not offered")
	}
	if shop, _ := rules.Shop(ctx); !shop.BackInStock {
		t.Fatal("Shop().BackInStock = false")
	}
}
