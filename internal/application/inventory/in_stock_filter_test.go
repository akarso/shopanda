package inventory_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	domainconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type failingConfig struct {
	memConfig
	key string
}

func (f failingConfig) Get(ctx context.Context, key string) (interface{}, error) {
	if key == f.key {
		return nil, errors.New("db down")
	}
	return f.memConfig.Get(ctx, key)
}

var _ domainconfig.Repository = failingConfig{}

// PR-1983c: the "In stock only" setting reads as show when missing, is
// stored on save, kept when empty, and an unknown mode is refused.
func TestStockRules_InStockFilter(t *testing.T) {
	ctx := context.Background()
	cfg := memConfig{}
	purges := 0
	rules := appinventory.NewStockRules(cfg, memStockSettings{}).WithAfterShopSave(func(context.Context) { purges++ })

	if m, err := rules.InStockFilter(ctx); err != nil || m != inventory.InStockFilterShow {
		t.Fatalf("default = %q, %v", m, err)
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{InStockFilter: "off"}); err == nil || purges != 0 {
		t.Fatalf("unknown mode: err %v, purges %d", err, purges)
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{InStockFilter: inventory.InStockFilterOn}); err != nil || purges != 1 {
		t.Fatalf("SaveShop: %v, purges %d", err, purges)
	}
	if cfg[inventory.ConfigKeyInStockFilter] != "on" {
		t.Fatalf("stored = %v", cfg[inventory.ConfigKeyInStockFilter])
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{Backorders: true}); err != nil {
		t.Fatal(err)
	}
	shop, err := rules.Shop(ctx)
	if err != nil || shop.InStockFilter != inventory.InStockFilterOn || !shop.Backorders {
		t.Fatalf("kept: %+v, %v", shop, err)
	}
	cfg[inventory.ConfigKeyInStockFilter] = " hide "
	if m, _ := rules.InStockFilter(ctx); m != inventory.InStockFilterHide {
		t.Fatalf("trimmed = %q", m)
	}

	broken := appinventory.NewStockRules(failingConfig{memConfig: memConfig{}, key: inventory.ConfigKeyInStockFilter}, memStockSettings{})
	if _, err := broken.InStockFilter(ctx); err == nil || !strings.Contains(err.Error(), "read inventory.in_stock_filter: db down") {
		t.Fatalf("read error = %v", err)
	}
	if _, err := broken.Shop(ctx); err == nil {
		t.Fatal("Shop: want the read error")
	}
}
