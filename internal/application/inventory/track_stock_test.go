package inventory_test

import (
	"context"
	"errors"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// PR-1982b: the shop default tracks stock; "off" stops it, the product
// choice wins, and a change of tracking purges listings.
func TestStockRules_TrackStock(t *testing.T) {
	ctx := context.Background()
	cfg := memConfig{}
	settings := memStockSettings{}
	purges := 0
	rules := appinventory.NewStockRules(cfg, settings).WithAfterShopSave(func(context.Context) { purges++ })

	for raw, want := range map[interface{}]bool{nil: true, "": true, "on": true, " off ": false, "bogus": true} {
		cfg[appinventory.ConfigKeyTrackStock] = raw
		shop, err := rules.Shop(ctx)
		if err != nil || shop.TrackStock != want {
			t.Fatalf("stored %v: TrackStock = %v, %v; want %v", raw, shop.TrackStock, err, want)
		}
	}
	delete(cfg, appinventory.ConfigKeyTrackStock)
	if p, _ := rules.BackorderPolicy(ctx, "p1"); p.Untracked {
		t.Fatal("default: want tracked")
	}

	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{TrackStock: false}); err != nil {
		t.Fatal(err)
	}
	if cfg[appinventory.ConfigKeyTrackStock] != "off" {
		t.Fatalf("stored = %v, want off", cfg[appinventory.ConfigKeyTrackStock])
	}
	if p, _ := rules.BackorderPolicy(ctx, "p1"); !p.Untracked {
		t.Fatal("shop off: want untracked")
	}
	if err := rules.SaveShop(ctx, appinventory.ShopStockSettings{TrackStock: true}); err != nil {
		t.Fatal(err)
	}
	if cfg[appinventory.ConfigKeyTrackStock] != "on" {
		t.Fatalf("stored = %v, want on", cfg[appinventory.ConfigKeyTrackStock])
	}

	purges = 0
	if err := rules.SaveProduct(ctx, inventory.ProductStockSettings{ProductID: "p1", TrackStock: inventory.TrackStockOff}); err != nil {
		t.Fatal(err)
	}
	if purges != 1 {
		t.Fatalf("tracking change purges = %d, want 1", purges)
	}
	if err := rules.SaveProduct(ctx, inventory.ProductStockSettings{ProductID: "p1", TrackStock: inventory.TrackStockOff, Backorders: inventory.BackorderAllow}); err != nil {
		t.Fatal(err)
	}
	if purges != 1 {
		t.Fatalf("same tracking: purges = %d, want 1", purges)
	}
	settings["p2"] = inventory.ProductStockSettings{ProductID: "p2", TrackStock: inventory.TrackStockOn}
	cfg[appinventory.ConfigKeyTrackStock] = "off"
	got, err := rules.BackorderPolicies(ctx, []string{"p1", "p2", "p3"})
	if err != nil {
		t.Fatal(err)
	}
	if !got["p1"].Untracked || !got["p1"].Allowed || got["p2"].Untracked || !got["p3"].Untracked {
		t.Fatalf("policies = %+v", got)
	}
	if p, _ := rules.BackorderPolicy(ctx, "p2"); p.Untracked {
		t.Fatal("product on over shop off: want tracked")
	}
}

type errStock struct{ qtyStock }

func (errStock) GetStock(context.Context, string) (inventory.StockEntry, error) {
	return inventory.StockEntry{}, errors.New("stock must not be read")
}

func TestResolveAvailableQty_Untracked(t *testing.T) {
	src := appinventory.AvailableQtySources{
		Stock: errStock{},
		Variants: qtyVariants{variants: map[string]catalog.Variant{
			"v": {ID: "v", ProductID: "p"},
		}},
		Products: qtyProducts{products: map[string]*catalog.Product{
			"p": {ID: "p", Type: catalog.TypeVirtual, Status: catalog.StatusActive},
		}},
		Backorders: fixedBackorders{"p": {Untracked: true}},
	}
	ctx := context.Background()
	for _, variantID := range []string{"v", ""} {
		got, err := appinventory.ResolveAvailableQty(ctx, src, "p", variantID)
		if err != nil || got != inventory.UntrackedSellable {
			t.Fatalf("variant %q: available = %d, %v; want %d", variantID, got, err, inventory.UntrackedSellable)
		}
	}
	if err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 100000); err != nil {
		t.Fatalf("large line: %v", err)
	}
	src.Stock = qtyStock{qty: map[string]int{"v": 1}}
	src.Backorders = fixedBackorders{}
	if err := appinventory.RejectQtyAboveAvailable(ctx, src, "p", "v", 2); err == nil {
		t.Fatal("tracked: want only 1 available")
	}
}

func TestResolveAvailableQty_DynamicUntrackedLeaves(t *testing.T) {
	src := appinventory.AvailableQtySources{
		Stock: qtyStock{qty: map[string]int{"a-v": 7, "b-v": 0}},
		Variants: qtyVariants{variants: map[string]catalog.Variant{
			"bundle-v": {ID: "bundle-v", ProductID: "bundle"},
			"a-v":      {ID: "a-v", ProductID: "a"},
			"b-v":      {ID: "b-v", ProductID: "b"},
		}},
		Products: qtyProducts{products: map[string]*catalog.Product{
			"bundle": {ID: "bundle", Type: catalog.TypeBundle, StockMode: catalog.StockModeDynamic, Status: catalog.StatusActive},
			"a":      {ID: "a", Type: catalog.TypeSimple, Status: catalog.StatusActive},
			"b":      {ID: "b", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		}},
		Components: qtyComponents{rows: []catalog.BundleComponent{
			{BundleProductID: "bundle", ComponentProductID: "a", Quantity: 3, Required: true},
			{BundleProductID: "bundle", ComponentProductID: "b", Quantity: 1, Required: true},
		}},
	}
	ctx := context.Background()
	if got, err := appinventory.ResolveAvailableQty(ctx, src, "bundle", ""); err != nil || got != 0 {
		t.Fatalf("tracked b at 0: available = %d, %v; want 0", got, err)
	}
	src.Backorders = fixedBackorders{"b": {Untracked: true}}
	if got, err := appinventory.ResolveAvailableQty(ctx, src, "bundle", ""); err != nil || got != 2 {
		t.Fatalf("untracked b: available = %d, %v; want floor(7/3)=2", got, err)
	}
	src.Backorders = fixedBackorders{"a": {Untracked: true}, "b": {Untracked: true}}
	if got, err := appinventory.ResolveAvailableQty(ctx, src, "bundle", ""); err != nil || got != catalog.MaxDigitalBundleLineQty {
		t.Fatalf("all untracked: available = %d, %v; want %d", got, err, catalog.MaxDigitalBundleLineQty)
	}
	src.Backorders = failingBackorders{}
	if _, err := appinventory.ResolveAvailableQty(ctx, src, "bundle", ""); err == nil {
		t.Fatal("rule read failure: want error")
	}
}

type failingBackorders struct{}

func (failingBackorders) BackorderPolicy(context.Context, string) (inventory.BackorderPolicy, error) {
	return inventory.BackorderPolicy{}, errors.New("rules down")
}

func (failingBackorders) BackorderPolicies(context.Context, []string) (map[string]inventory.BackorderPolicy, error) {
	return nil, errors.New("rules down")
}

type countingBackorders struct {
	fixedBackorders
	asked [][]string
}

func (c *countingBackorders) BackorderPolicies(ctx context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	c.asked = append(c.asked, ids)
	return c.fixedBackorders.BackorderPolicies(ctx, ids)
}

func TestClassifyLeafAndLeafPolicies(t *testing.T) {
	policies := map[string]inventory.BackorderPolicy{"u": {Untracked: true}}
	cases := []struct {
		product *catalog.Product
		want    appinventory.LeafStock
	}{
		{&catalog.Product{ID: "s", Type: catalog.TypeSimple}, appinventory.LeafGated},
		{&catalog.Product{ID: "u", Type: catalog.TypeSimple}, appinventory.LeafNotGated},
		{&catalog.Product{ID: "u", Type: catalog.TypeVirtual}, appinventory.LeafNotGated},
		{&catalog.Product{ID: "d", Type: catalog.TypeDownloadable}, appinventory.LeafNotGated},
		{&catalog.Product{ID: "u", Type: catalog.TypeBundle}, appinventory.LeafInvalid},
		{nil, appinventory.LeafInvalid},
	}
	for _, c := range cases {
		if got := appinventory.ClassifyLeaf(c.product, policies); got != c.want {
			t.Errorf("ClassifyLeaf(%+v) = %v, want %v", c.product, got, c.want)
		}
	}

	ctx := context.Background()
	leaves := []catalogapp.RequiredLeaf{
		{Product: &catalog.Product{ID: "s", Type: catalog.TypeSimple}},
		{Product: &catalog.Product{ID: "v", Type: catalog.TypeVirtual}},
		{Product: nil},
		{Product: &catalog.Product{ID: "u", Type: catalog.TypeSimple}},
	}
	r := &countingBackorders{fixedBackorders: fixedBackorders{"u": {Untracked: true}}}
	got, err := appinventory.LeafPolicies(ctx, r, leaves)
	if err != nil || !got["u"].Untracked || len(r.asked) != 1 || len(r.asked[0]) != 2 || r.asked[0][0] != "s" || r.asked[0][1] != "u" {
		t.Fatalf("LeafPolicies = %+v, %v; asked %v", got, err, r.asked)
	}
	if got, err := appinventory.LeafPolicies(ctx, nil, leaves); err != nil || len(got) != 0 {
		t.Fatalf("nil reader = %v, %v", got, err)
	}
	r.asked = nil
	if got, err := appinventory.LeafPolicies(ctx, r, leaves[1:3]); err != nil || len(got) != 0 || len(r.asked) != 0 {
		t.Fatalf("no simple leaf = %v, %v, asked %v", got, err, r.asked)
	}
	if _, err := appinventory.LeafPolicies(ctx, failingBackorders{}, leaves); err == nil {
		t.Fatal("read failure: want error")
	}
}
