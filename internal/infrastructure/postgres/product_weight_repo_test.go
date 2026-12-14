package postgres_test

import (
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-2115: weight missing = ships by weight, no product weight, and no
// variant, or some variant without its own weight.
func TestProductRepo_ListWeightMissing(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()
	grams := func(g int64) *int64 { return &g }
	create := func(name string, mutate func(*catalog.Product), variantWeights ...*int64) string {
		t.Helper()
		p := mustNewProduct(t, name, "wm-"+id.New())
		if mutate != nil {
			mutate(&p)
		}
		if err := products.Create(ctx, &p); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		for i, w := range variantWeights {
			v := mustNewVariant(t, p.ID, fmt.Sprintf("WM-%s-%d", p.ID[:8], i))
			v.WeightGrams = w
			if err := variants.Create(ctx, &v); err != nil {
				t.Fatalf("variant %s: %v", name, err)
			}
		}
		return p.ID
	}

	noVariants := create("no weight, no variants", nil)
	productWeight := create("product weight", func(p *catalog.Product) { p.WeightGrams = grams(500) }, nil)
	allVariants := create("every variant weighed", nil, grams(100), grams(200))
	oneVariant := create("one variant unweighed", nil, grams(100), nil)
	virtual := create("virtual", func(p *catalog.Product) { p.Type = catalog.TypeVirtual; p.HasWeight = false }, nil)
	weightOff := create("weight switched off", func(p *catalog.Product) { p.HasWeight = false }, nil)
	virtualFlagOn := create("virtual with flag on", func(p *catalog.Product) { p.Type = catalog.TypeVirtual; p.HasWeight = true }, nil)

	got := map[string]bool{}
	for offset := 0; ; offset += 100 {
		page, err := products.List(ctx, catalog.ListFilter{Offset: offset, Limit: 100, WeightMissing: true})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		for _, p := range page {
			got[p.ID] = true
		}
		if len(page) < 100 {
			break
		}
	}
	for name, tc := range map[string]struct {
		id   string
		want bool
	}{
		"no weight, no variants": {noVariants, true},
		"one variant unweighed":  {oneVariant, true},
		"product weight":         {productWeight, false},
		"every variant weighed":  {allVariants, false},
		"virtual":                {virtual, false},
		"weight switched off":    {weightOff, false},
		"virtual with flag on":   {virtualFlagOn, false},
	} {
		if got[tc.id] != tc.want {
			t.Errorf("%s: listed = %v, want %v", name, got[tc.id], tc.want)
		}
	}
}

// PR-1992: has_weight and weight in grams round-trip on product and variant.
func TestProductRepo_WeightRoundTrip(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()

	p := mustNewProduct(t, "Heavy", "heavy-weight")
	w := int64(1250)
	p.WeightGrams = &w
	if err := products.Create(ctx, &p); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := products.FindByID(ctx, p.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if !got.HasWeight || got.WeightGrams == nil || *got.WeightGrams != 1250 {
		t.Fatalf("product weight = %v/%v, want true/1250", got.HasWeight, got.WeightGrams)
	}
	got.HasWeight = false
	got.WeightGrams = nil
	if err := products.Update(ctx, got); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, _ = products.FindByID(ctx, p.ID)
	if got.HasWeight || got.WeightGrams != nil {
		t.Fatalf("after clear = %v/%v, want false/nil", got.HasWeight, got.WeightGrams)
	}

	v := mustNewVariant(t, p.ID, "HEAVY-1")
	vw := int64(40)
	v.WeightGrams = &vw
	if err := variants.Create(ctx, &v); err != nil {
		t.Fatalf("variant Create: %v", err)
	}
	gv, err := variants.FindByID(ctx, v.ID)
	if err != nil || gv == nil {
		t.Fatalf("variant FindByID: %v", err)
	}
	if gv.WeightGrams == nil || *gv.WeightGrams != 40 {
		t.Fatalf("variant weight = %v, want 40", gv.WeightGrams)
	}
	gv.WeightGrams = nil
	if err := variants.Update(ctx, gv); err != nil {
		t.Fatalf("variant Update: %v", err)
	}
	gv, _ = variants.FindByID(ctx, v.ID)
	if gv.WeightGrams != nil {
		t.Fatalf("variant weight after clear = %v, want nil", *gv.WeightGrams)
	}
}
