package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// ensureVariantsTable applies all migrations and cleans up variant and product data after the test.
func ensureVariantsTable(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM variants")
		deleteAllProducts(t, db)
	})
}

func mustNewVariant(t *testing.T, productID, sku string) catalog.Variant {
	t.Helper()
	v, err := catalog.NewVariant(id.New(), productID, sku)
	if err != nil {
		t.Fatalf("NewVariant: %v", err)
	}
	return v
}

func createTestProduct(t *testing.T, db *sql.DB) catalog.Product {
	t.Helper()
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	p := mustNewProduct(t, "Test Product", "test-product-"+id.New()[:8])
	if err := repo.Create(context.Background(), &p); err != nil {
		t.Fatalf("create test product: %v", err)
	}
	return p
}

func TestVariantRepo_CreateAndFindByID(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	v := mustNewVariant(t, p.ID, "SKU-001")
	v.Name = "Size M"

	if err := repo.Create(ctx, &v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.ID != v.ID {
		t.Errorf("ID = %q, want %q", got.ID, v.ID)
	}
	if got.ProductID != p.ID {
		t.Errorf("ProductID = %q, want %q", got.ProductID, p.ID)
	}
	if got.SKU != "SKU-001" {
		t.Errorf("SKU = %q, want SKU-001", got.SKU)
	}
	if got.Name != "Size M" {
		t.Errorf("Name = %q, want 'Size M'", got.Name)
	}
}

func TestVariantRepo_FindByID_NotFound(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	got, err := repo.FindByID(ctx, id.New())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got != nil {
		t.Error("expected nil variant")
	}
}

func TestVariantRepo_FindBySKU(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	v := mustNewVariant(t, p.ID, "SKU-FIND")
	if err := repo.Create(ctx, &v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindBySKU(ctx, "SKU-FIND")
	if err != nil {
		t.Fatalf("FindBySKU: %v", err)
	}
	if got == nil {
		t.Fatal("FindBySKU returned nil")
	}
	if got.ID != v.ID {
		t.Errorf("ID = %q, want %q", got.ID, v.ID)
	}
}

func TestVariantRepo_FindBySKU_NotFound(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	got, err := repo.FindBySKU(ctx, "NO-SUCH-SKU")
	if err != nil {
		t.Fatalf("FindBySKU: %v", err)
	}
	if got != nil {
		t.Error("expected nil variant")
	}
}

func TestVariantRepo_ListByProductID(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	for i := 0; i < 3; i++ {
		v := mustNewVariant(t, p.ID, "LIST-SKU-"+id.New()[:8])
		if err := repo.Create(ctx, &v); err != nil {
			t.Fatalf("Create[%d]: %v", i, err)
		}
	}

	variants, err := repo.ListByProductID(ctx, p.ID, 0, 50)
	if err != nil {
		t.Fatalf("ListByProductID: %v", err)
	}
	if len(variants) != 3 {
		t.Errorf("len = %d, want 3", len(variants))
	}
	for _, v := range variants {
		if v.ProductID != p.ID {
			t.Errorf("ProductID = %q, want %q", v.ProductID, p.ID)
		}
	}
}

func TestVariantRepo_ListByProductID_Empty(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	variants, err := repo.ListByProductID(ctx, id.New(), 0, 50)
	if err != nil {
		t.Fatalf("ListByProductID: %v", err)
	}
	if variants != nil {
		t.Errorf("expected nil slice, got len %d", len(variants))
	}
}

func TestVariantRepo_Update(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	v := mustNewVariant(t, p.ID, "UPD-SKU")
	v.Name = "Original"
	if err := repo.Create(ctx, &v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	v.Name = "Updated"
	v.SKU = "UPD-SKU-NEW"
	if err := repo.Update(ctx, &v); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := repo.FindByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Name != "Updated" {
		t.Errorf("Name = %q, want Updated", got.Name)
	}
	if got.SKU != "UPD-SKU-NEW" {
		t.Errorf("SKU = %q, want UPD-SKU-NEW", got.SKU)
	}
	if got.UpdatedAt.Equal(v.CreatedAt) {
		t.Error("UpdatedAt should differ from CreatedAt after update")
	}
}

func TestVariantRepo_Update_NotFound(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	v := mustNewVariant(t, id.New(), "GHOST-SKU")
	err = repo.Update(ctx, &v)
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got %v", err)
	}
}

func TestVariantRepo_Create_DuplicateSKU(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	v1 := mustNewVariant(t, p.ID, "DUP-SKU")
	if err := repo.Create(ctx, &v1); err != nil {
		t.Fatalf("Create first: %v", err)
	}

	v2 := mustNewVariant(t, p.ID, "DUP-SKU")
	err = repo.Create(ctx, &v2)
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Errorf("expected conflict, got %v", err)
	}
}

func TestVariantRepo_Attributes(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	v := mustNewVariant(t, p.ID, "ATTR-SKU")
	v.Attributes = map[string]interface{}{
		"size":  "M",
		"color": "red",
	}
	if err := repo.Create(ctx, &v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Attributes["size"] != "M" {
		t.Errorf("attributes[size] = %v, want M", got.Attributes["size"])
	}
	if got.Attributes["color"] != "red" {
		t.Errorf("attributes[color] = %v, want red", got.Attributes["color"])
	}
}

func TestVariantRepo_ListByProductIDs(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p1 := createTestProduct(t, db)
	p2 := createTestProduct(t, db)
	v1 := mustNewVariant(t, p1.ID, "BATCH-A")
	v2 := mustNewVariant(t, p1.ID, "BATCH-B")
	v3 := mustNewVariant(t, p2.ID, "BATCH-C")
	for _, v := range []catalog.Variant{v1, v2, v3} {
		if err := repo.Create(ctx, &v); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	got, err := repo.ListByProductIDs(ctx, []string{p1.ID, p2.ID, id.New()}, 10)
	if err != nil {
		t.Fatalf("ListByProductIDs: %v", err)
	}
	if len(got[p1.ID]) != 2 {
		t.Fatalf("p1 variants = %d, want 2", len(got[p1.ID]))
	}
	if len(got[p2.ID]) != 1 {
		t.Fatalf("p2 variants = %d, want 1", len(got[p2.ID]))
	}
}

func TestVariantRepo_ListByProductIDs_RespectsLimitPerProduct(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	p := createTestProduct(t, db)
	for i := 0; i < 5; i++ {
		v := mustNewVariant(t, p.ID, fmt.Sprintf("LIMIT-SKU-%d", i))
		if err := repo.Create(ctx, &v); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	got, err := repo.ListByProductIDs(ctx, []string{p.ID}, 2)
	if err != nil {
		t.Fatalf("ListByProductIDs: %v", err)
	}
	if len(got[p.ID]) != 2 {
		t.Fatalf("variants = %d, want 2 (server-side limit)", len(got[p.ID]))
	}
}

// PR-1958: the list's SKU summary is one query: the first SKUs in variant
// order and the full count, per product; products without variants are absent.
func TestVariantRepo_ListSKUsByProductIDs(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	ctx := context.Background()

	many := createTestProduct(t, db)
	one := createTestProduct(t, db)
	none := createTestProduct(t, db)
	tag := id.New()[:8]
	var manySKUs []string
	for i := 0; i < 4; i++ {
		sku := fmt.Sprintf("SUM-%s-%d", tag, i)
		manySKUs = append(manySKUs, sku)
		v := mustNewVariant(t, many.ID, sku)
		if err := repo.Create(ctx, &v); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	v := mustNewVariant(t, one.ID, "SUM-"+tag+"-ONE")
	if err := repo.Create(ctx, &v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.ListSKUsByProductIDs(ctx, []string{many.ID, one.ID, none.ID}, 2)
	if err != nil {
		t.Fatalf("ListSKUsByProductIDs: %v", err)
	}
	if e := got[many.ID]; e.Count != 4 || len(e.SKUs) != 2 || e.SKUs[0] != manySKUs[0] || e.SKUs[1] != manySKUs[1] {
		t.Fatalf("many = %+v, want the first 2 of %v and count 4", e, manySKUs)
	}
	if e := got[one.ID]; e.Count != 1 || len(e.SKUs) != 1 || e.SKUs[0] != "SUM-"+tag+"-ONE" {
		t.Fatalf("one = %+v", e)
	}
	if _, ok := got[none.ID]; ok {
		t.Fatalf("product without variants must be absent: %+v", got[none.ID])
	}

	if got, err := repo.ListSKUsByProductIDs(ctx, nil, 5); err != nil || got != nil {
		t.Fatalf("empty ids = %v, %v; want nil, nil", got, err)
	}
	if _, err := repo.ListSKUsByProductIDs(ctx, []string{one.ID}, 0); err == nil {
		t.Fatal("limit 0 must be refused")
	}
}
