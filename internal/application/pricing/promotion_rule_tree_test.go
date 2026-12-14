package pricing_test

import (
	"context"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"strings"
	"testing"

	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
)

func TestCartPromotionStep_RuleTreeSubtotal(t *testing.T) {
	cond := map[string]interface{}{
		"type": "combine", "aggregator": "all", "value": true,
		"conditions": []interface{}{
			map[string]interface{}{"type": "cart_subtotal", "operator": "gte", "value": 5000, "currency": "USD"},
		},
	}
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("pt1", "Tree 10%", true, false, cond,
			map[string]interface{}{"type": "percentage", "percentage": 10}),
	}}
	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 2, 3000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pctx.Adjustments) != 1 || pctx.Adjustments[0].Amount.Amount() != 600 {
		t.Fatalf("expected one 600 discount, got %+v", pctx.Adjustments)
	}
}

type stubAssignments struct{ byProduct map[string][]string }

func (stubAssignments) AssignCategory(context.Context, string, string) error { return nil }
func (stubAssignments) RemoveCategory(context.Context, string, string) error { return nil }
func (s stubAssignments) ListCategoryIDsByProduct(_ context.Context, productID string) ([]string, error) {
	return s.byProduct[productID], nil
}

type stubCategories struct{ all []catalog.Category }

func (stubCategories) FindByID(context.Context, string) (*catalog.Category, error)   { return nil, nil }
func (stubCategories) FindBySlug(context.Context, string) (*catalog.Category, error) { return nil, nil }
func (stubCategories) FindByParentID(context.Context, *string) ([]catalog.Category, error) {
	return nil, nil
}
func (s stubCategories) FindAll(context.Context) ([]catalog.Category, error) { return s.all, nil }
func (stubCategories) Create(context.Context, *catalog.Category) error       { return nil }
func (stubCategories) Update(context.Context, *catalog.Category) error       { return nil }
func (stubCategories) Delete(context.Context, string) error                  { return nil }

// testFacts: v1 = shoe (category "running" under "shoes", color red),
// v2 = hat (category "hats", color blue, variant overrides size).
func testFacts() *appPricing.CatalogFacts {
	shoes := "shoes"
	return appPricing.NewCatalogFacts(
		rollupVariants{variants: map[string]catalog.Variant{
			"v1": {ID: "v1", ProductID: "p1", SKU: "SHOE-1"},
			"v2": {ID: "v2", ProductID: "p2", SKU: "HAT-1", Attributes: map[string]interface{}{"size": "L"}},
		}},
		rollupProducts{products: map[string]*catalog.Product{
			"p1": {ID: "p1", Name: "Runner", Attributes: map[string]interface{}{"color": "red"}},
			"p2": {ID: "p2", Name: "Beanie", Attributes: map[string]interface{}{"color": "blue", "size": "M"}},
		}},
		stubAssignments{byProduct: map[string][]string{"p1": {"running"}, "p2": {"hats"}}},
		stubCategories{all: []catalog.Category{{ID: "shoes"}, {ID: "running", ParentID: &shoes}, {ID: "hats"}}},
	)
}

func tree(conds ...interface{}) map[string]interface{} {
	return map[string]interface{}{"type": "combine", "aggregator": "all", "value": true, "conditions": conds}
}

func leaf(typ, op string, value interface{}) map[string]interface{} {
	return map[string]interface{}{"type": typ, "operator": op, "value": value}
}

func TestCatalogPromotionStep_RuleTreeApplyTo(t *testing.T) {
	// 20% off shoes when the cart also holds a hat.
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makePromo("pt2", "Shoes with hat", true, false,
			tree(leaf("product_category", "in", []string{"hats"})),
			map[string]interface{}{"type": "percentage", "percentage": 20,
				"apply_to": tree(leaf("product_category", "in", []string{"shoes"}))}),
	}}
	step := appPricing.NewCatalogPromotionStep(promos, &stubCouponRepo{}, nil).WithCatalogFacts(testFacts().Load)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"), makeItem(t, "v2", 1, 2000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 1 || pctx.Items[0].Adjustments[0].Amount.Amount() != 2000 {
		t.Fatalf("shoe line: want one 2000 discount, got %+v", pctx.Items[0].Adjustments)
	}
	if len(pctx.Items[1].Adjustments) != 0 {
		t.Fatalf("hat line: want no discount, got %+v", pctx.Items[1].Adjustments)
	}

	// Without a hat the promotion does not apply.
	pctx = makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 0 {
		t.Fatalf("want no discount without hat, got %+v", pctx.Items[0].Adjustments)
	}
}

func TestCatalogPromotionStep_RuleTreeVariantAttributeOverridesProduct(t *testing.T) {
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makePromo("pt3", "Size L", true, false, tree(),
			map[string]interface{}{"type": "percentage", "percentage": 50,
				"apply_to": tree(map[string]interface{}{"type": "product_attribute", "key": "size", "operator": "eq", "value": "l"})}),
	}}
	step := appPricing.NewCatalogPromotionStep(promos, &stubCouponRepo{}, nil).WithCatalogFacts(testFacts().Load)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v2", 1, 2000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 1 || pctx.Items[0].Adjustments[0].Amount.Amount() != 1000 {
		t.Fatalf("want 1000 discount, got %+v", pctx.Items[0].Adjustments)
	}
}

func TestCartPromotionStep_RuleTreeApplyToBase(t *testing.T) {
	// 10% of the shoe lines' value when there are at least 2 items.
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("pt4", "Shoes 10%", true, false,
			tree(leaf("cart_quantity", "gte", 2)),
			map[string]interface{}{"type": "percentage", "percentage": 10,
				"apply_to": tree(leaf("product_sku", "eq", "shoe-1"))}),
	}}
	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil).WithCatalogFacts(testFacts().Load)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"), makeItem(t, "v2", 1, 2000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Adjustments) != 1 || pctx.Adjustments[0].Amount.Amount() != 1000 {
		t.Fatalf("want one 1000 discount, got %+v", pctx.Adjustments)
	}
}

func TestCartPromotionStep_RuleTreeWithoutFactsFails(t *testing.T) {
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("pt5", "SKU", true, false, tree(leaf("product_sku", "eq", "x")),
			map[string]interface{}{"type": "percentage", "percentage": 10}),
	}}
	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"))
	if err := step.Apply(context.Background(), pctx); err == nil || !strings.Contains(err.Error(), "product facts") {
		t.Fatalf("want product facts error, got %v", err)
	}
}

func TestCartPromotionStep_RuleTreeSignedInAndStore(t *testing.T) {
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("pt6", "Members", true, false,
			tree(leaf("customer_signed_in", "eq", true), leaf("store", "in", []string{"st-1"})),
			map[string]interface{}{"type": "fixed", "amount": 100, "currency": "USD"}),
	}}
	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"))
	pctx.Meta["store_id"] = "st-1"
	if err := step.Apply(context.Background(), pctx); err != nil || len(pctx.Adjustments) != 0 {
		t.Fatalf("guest: want no discount, got %+v (err %v)", pctx.Adjustments, err)
	}
	pctx.Meta["customer_id"] = "c-1"
	if err := step.Apply(context.Background(), pctx); err != nil || len(pctx.Adjustments) != 1 {
		t.Fatalf("member: want one discount, got %+v (err %v)", pctx.Adjustments, err)
	}
}

func TestCatalogPromotionStep_LegacyMinQuantityWithApplyTo(t *testing.T) {
	// A pre-tree condition stays a line filter and is combined with apply_to.
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makePromo("pt7", "Legacy", true, false,
			map[string]interface{}{"type": "min_quantity", "value": 2},
			map[string]interface{}{"type": "percentage", "percentage": 10,
				"apply_to": tree(leaf("product_sku", "in", []string{"HAT-1", "SHOE-1"}))}),
	}}
	step := appPricing.NewCatalogPromotionStep(promos, &stubCouponRepo{}, nil).WithCatalogFacts(testFacts().Load)
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 10000, "USD"), makeItem(t, "v2", 2, 1000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 0 || len(pctx.Items[1].Adjustments) != 1 {
		t.Fatalf("want only line 2 discounted, got %+v / %+v", pctx.Items[0].Adjustments, pctx.Items[1].Adjustments)
	}
}
