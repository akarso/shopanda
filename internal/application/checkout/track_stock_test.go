package checkout_test

import (
	"context"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// untrackedRules marks products whose stock is not tracked (PR-1982b).
type untrackedRules map[string]bool

func (u untrackedRules) BackorderPolicy(_ context.Context, productID string) (inventory.BackorderPolicy, error) {
	return inventory.BackorderPolicy{Untracked: u[productID]}, nil
}

func (u untrackedRules) BackorderPolicies(_ context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	out := make(map[string]inventory.BackorderPolicy, len(ids))
	for _, id := range ids {
		out[id] = inventory.BackorderPolicy{Untracked: u[id]}
	}
	return out, nil
}

type downRules struct{}

func (downRules) BackorderPolicy(context.Context, string) (inventory.BackorderPolicy, error) {
	return inventory.BackorderPolicy{}, errors.New("rules down")
}

func (downRules) BackorderPolicies(context.Context, []string) (map[string]inventory.BackorderPolicy, error) {
	return nil, errors.New("rules down")
}

func trackStockCatalog() (*mockProductRepo047, *mockVariantRepo037, reserveComponentRepo) {
	products := &mockProductRepo047{products: map[string]*catalog.Product{
		"tracked": {ID: "tracked", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"free":    {ID: "free", Type: catalog.TypeSimple, Status: catalog.StatusActive},
		"bundle":  {ID: "bundle", Type: catalog.TypeBundle, StockMode: catalog.StockModeDynamic, Status: catalog.StatusActive},
	}}
	variants := &mockVariantRepo037{variants: map[string]*catalog.Variant{
		"vt":       {ID: "vt", ProductID: "tracked", SKU: "SKU-T"},
		"vf":       {ID: "vf", ProductID: "free", SKU: "SKU-F"},
		"bundle-v": {ID: "bundle-v", ProductID: "bundle", SKU: "SKU-B"},
	}}
	components := reserveComponentRepo{rows: []catalog.BundleComponent{
		{BundleProductID: "bundle", ComponentProductID: "tracked", Quantity: 2, Required: true},
		{BundleProductID: "bundle", ComponentProductID: "free", Quantity: 3, Required: true},
	}}
	return products, variants, components
}

// PR-1982b: an untracked product is not reserved; a tracked one in the
// same cart still is, and so is a tracked bundle leaf next to an untracked one.
func TestReserveInventoryStep_UntrackedNotReserved(t *testing.T) {
	ctx := context.Background()
	products, variants, components := trackStockCatalog()

	repo := &mockReservationRepo{}
	step := checkout.NewReserveInventoryStep(repo, products, variants, components, checkout.WithBackorders(untrackedRules{"free": true}))
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems037(t, "cust-1", "vt", "vf", "bundle-v")
	if err := step.Execute(ctx, cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := map[string]int{}
	for _, r := range repo.reserved {
		got[r.VariantID] += r.Quantity
	}
	// vt: its own line (2) and the bundle leaf (2 * 2); vf: nothing.
	if len(got) != 1 || got["vt"] != 6 {
		t.Fatalf("reserved = %v, want only vt=6", got)
	}

	repo = &mockReservationRepo{}
	step = checkout.NewReserveInventoryStep(repo, products, variants, components, checkout.WithBackorders(untrackedRules{"free": true, "tracked": true}))
	cctx = checkout.NewContext("cart-2", "cust-1", "EUR")
	cctx.Cart = cartWithItems037(t, "cust-1", "vt", "bundle-v")
	if err := step.Execute(ctx, cctx); err != nil {
		t.Fatalf("Execute all untracked: %v", err)
	}
	if len(repo.reserved) != 0 {
		t.Fatalf("reserved = %+v, want none", repo.reserved)
	}

	for _, line := range []string{"vt", "bundle-v"} {
		repo = &mockReservationRepo{}
		step = checkout.NewReserveInventoryStep(repo, products, variants, components, checkout.WithBackorders(downRules{}))
		cctx = checkout.NewContext("cart-3", "cust-1", "EUR")
		cctx.Cart = cartWithItems037(t, "cust-1", line)
		if err := step.Execute(ctx, cctx); err == nil {
			t.Fatalf("%s: rules down: want error", line)
		}
		if len(repo.reserved) != 0 {
			t.Fatalf("%s: reserved = %+v after a rule failure", line, repo.reserved)
		}
	}
}

// PR-1982b: order lines of untracked products are not restockable and are
// not expected among the reservations.
func TestCreateOrderStep_UntrackedLines(t *testing.T) {
	ctx := context.Background()

	t.Run("kept simple line", func(t *testing.T) {
		products, variants, components, prices := explodeBundlePlus(t, explodeExtra{id: "vs", productID: "plain", name: "Plain", typ: catalog.TypeSimple})
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(untrackedRules{"plain": true})
		cctx := explodeCartContext(t, []explodeLine{{id: "vb", qty: 2, unit: 1000}, {id: "vs", qty: 1, unit: 250}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"va": 4})
		if err := step.Execute(ctx, cctx); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		byID := indexOrderItems(t, cctx.Order.Items())
		if byID["vs"].Restockable {
			t.Fatal("untracked line was restockable")
		}
		if !byID["va"].Restockable {
			t.Fatal("tracked leaf was not restockable")
		}
	})

	t.Run("tracked kept line is still expected", func(t *testing.T) {
		products, variants, components, prices := explodeBundlePlus(t, explodeExtra{id: "vs", productID: "plain", name: "Plain", typ: catalog.TypeSimple})
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(untrackedRules{})
		cctx := explodeCartContext(t, []explodeLine{{id: "vb", qty: 2, unit: 1000}, {id: "vs", qty: 1, unit: 250}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"va": 4})
		assertOrderLinesValidation(t, step.Execute(ctx, cctx), "do not match the quantities reserve held")
	})

	t.Run("exploded untracked leaf", func(t *testing.T) {
		products, variants, components, prices := explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(untrackedRules{"leaf-a": true})
		cctx := explodeCheckout(t, "vb", 2, 1000)
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{})
		if err := step.Execute(ctx, cctx); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		byID := indexOrderItems(t, cctx.Order.Items())
		if byID["va"].Restockable || byID["vb-leaf"].Restockable {
			t.Fatalf("items = %+v, want no restockable leaf", cctx.Order.Items())
		}
	})

	t.Run("non-exploded bundle with an untracked leaf", func(t *testing.T) {
		products, variants, components, prices := explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
		products.products["leaf-c"] = explodeProduct("leaf-c", catalog.TypeSimple, catalog.PricingModeFixed, catalog.StockModeFixed, false)
		products.products["bundle-2"] = explodeProduct("bundle-2", catalog.TypeBundle, catalog.PricingModeDynamic, catalog.StockModeDynamic, false)
		variants.variants["vc"] = explodeVariant(t, "vc", "leaf-c", "Leaf C")
		variants.variants["b2"] = explodeVariant(t, "b2", "bundle-2", "Bundle 2")
		components.rows = append(components.rows, mustComponent(t, "bundle-2", "leaf-c", 1))
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(untrackedRules{"leaf-c": true})
		cctx := explodeCartContext(t, []explodeLine{{id: "vb", qty: 2, unit: 1000}, {id: "b2", qty: 1, unit: 500}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"va": 4})
		if err := step.Execute(ctx, cctx); err != nil {
			t.Fatalf("Execute: %v", err)
		}
	})

	t.Run("rules down", func(t *testing.T) {
		products, variants, components, prices := explodeBundleCatalog(t, false, catalog.PricingModeFixed, catalog.StockModeFixed)
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(downRules{})
		if err := step.Execute(ctx, explodeCheckout(t, "vb", 1, 1000)); err == nil {
			t.Fatal("single line: want error")
		}
		products, variants, components, prices = explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
		step = checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).
			WithBackorders(downRules{})
		if err := step.Execute(ctx, explodeCheckout(t, "vb", 1, 1000)); err == nil {
			t.Fatal("exploded: want error")
		}
	})

	t.Run("nil step", func(t *testing.T) {
		var step *checkout.CreateOrderStep
		if step.WithBackorders(untrackedRules{}) != nil {
			t.Fatal("nil step: want nil")
		}
	})
}

// flakyRules fails BackorderPolicy after okSingle calls, and
// BackorderPolicies when failBatch is set.
type flakyRules struct {
	okSingle  int
	failBatch bool
	calls     int
}

func (f *flakyRules) BackorderPolicy(ctx context.Context, id string) (inventory.BackorderPolicy, error) {
	f.calls++
	if f.calls > f.okSingle {
		return inventory.BackorderPolicy{}, errors.New("rules down")
	}
	return untrackedRules{}.BackorderPolicy(ctx, id)
}

func (f *flakyRules) BackorderPolicies(ctx context.Context, ids []string) (map[string]inventory.BackorderPolicy, error) {
	if f.failBatch {
		return nil, errors.New("rules down")
	}
	return untrackedRules{}.BackorderPolicies(ctx, ids)
}

// The hold check of an itemised order reads the rule again; a failure
// there stops the order too.
func TestCreateOrderStep_UntrackedHoldCheckRuleFailure(t *testing.T) {
	ctx := context.Background()

	t.Run("kept line", func(t *testing.T) {
		products, variants, components, prices := explodeBundlePlus(t, explodeExtra{id: "vs", productID: "plain", name: "Plain", typ: catalog.TypeSimple})
		rules := &flakyRules{okSingle: 1}
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).WithBackorders(rules)
		cctx := explodeCartContext(t, []explodeLine{{id: "vb", qty: 2, unit: 1000}, {id: "vs", qty: 1, unit: 250}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"va": 4, "vs": 1})
		if err := step.Execute(ctx, cctx); err == nil {
			t.Fatal("want error from the hold check")
		}
		if rules.calls != 2 {
			t.Fatalf("rule reads = %d, want 2 (line, then hold check)", rules.calls)
		}
	})

	t.Run("kept dynamic bundle", func(t *testing.T) {
		products, variants, components, prices := explodeBundleCatalog(t, true, catalog.PricingModeDynamic, catalog.StockModeDynamic)
		components.rows = components.rows[1:] // the exploded bundle keeps only its virtual leaf
		products.products["leaf-c"] = explodeProduct("leaf-c", catalog.TypeSimple, catalog.PricingModeFixed, catalog.StockModeFixed, false)
		products.products["bundle-2"] = explodeProduct("bundle-2", catalog.TypeBundle, catalog.PricingModeDynamic, catalog.StockModeDynamic, false)
		variants.variants["vc"] = explodeVariant(t, "vc", "leaf-c", "Leaf C")
		variants.variants["b2"] = explodeVariant(t, "b2", "bundle-2", "Bundle 2")
		components.rows = append(components.rows, mustComponent(t, "bundle-2", "leaf-c", 1))
		cctx := explodeCartContext(t, []explodeLine{{id: "vb", qty: 1, unit: 400}, {id: "b2", qty: 1, unit: 500}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"vc": 1})
		ok := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).WithBackorders(&flakyRules{okSingle: 10})
		if err := ok.Execute(ctx, cctx); err != nil {
			t.Fatalf("control: %v", err)
		}
		cctx = explodeCartContext(t, []explodeLine{{id: "vb", qty: 1, unit: 400}, {id: "b2", qty: 1, unit: 500}})
		cctx.SetMeta("reserved", true)
		cctx.SetMeta(checkout.ReservedVariantQtyMeta, map[string]int{"vc": 1})
		step := checkout.NewCreateOrderStep(&mockOrderRepo{}, variants, nil, nil, products, components, prices).WithBackorders(&flakyRules{okSingle: 10, failBatch: true})
		if err := step.Execute(ctx, cctx); err == nil {
			t.Fatal("want error from the bundle hold check")
		}
	})
}
