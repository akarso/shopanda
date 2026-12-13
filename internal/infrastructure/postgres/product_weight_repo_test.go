package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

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
