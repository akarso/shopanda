package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

var _ catalog.ProductAttributeBatchWriter = (*postgres.ProductRepo)(nil)

func TestProductRepo_SetAttributes_MergesOnlyGivenKeys(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-a")
	a.Attributes = map[string]interface{}{"color": "red", "material": "wool"}
	b := mustNewProduct(t, "B", "batch-b")
	for _, p := range []*catalog.Product{&a, &b} {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	if err := repo.SetBatch(ctx, []string{a.ID, b.ID}, catalog.ProductBatchChange{Attributes: map[string]interface{}{"color": "blue", "size": "M"}}); err != nil {
		t.Fatalf("SetBatch: %v", err)
	}

	gotA, err := repo.FindByID(ctx, a.ID)
	if err != nil || gotA == nil {
		t.Fatalf("FindByID a: %v", err)
	}
	if gotA.Attributes["color"] != "blue" || gotA.Attributes["size"] != "M" || gotA.Attributes["material"] != "wool" {
		t.Errorf("a attributes = %v, want color=blue size=M material=wool", gotA.Attributes)
	}
	gotB, err := repo.FindByID(ctx, b.ID)
	if err != nil || gotB == nil {
		t.Fatalf("FindByID b: %v", err)
	}
	if gotB.Attributes["color"] != "blue" || gotB.Attributes["size"] != "M" || len(gotB.Attributes) != 2 {
		t.Errorf("b attributes = %v, want color=blue size=M", gotB.Attributes)
	}
	if !gotA.UpdatedAt.After(a.UpdatedAt) {
		t.Errorf("updated_at not bumped: before %v after %v", a.UpdatedAt, gotA.UpdatedAt)
	}
}

func TestProductRepo_SetAttributes_AllOrNothing(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-none-a")
	a.Attributes = map[string]interface{}{"color": "red"}
	if err := repo.Create(ctx, &a); err != nil {
		t.Fatalf("Create: %v", err)
	}

	err = repo.SetBatch(ctx, []string{a.ID, id.New()}, catalog.ProductBatchChange{Attributes: map[string]interface{}{"color": "blue"}})
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("SetBatch err = %v, want NotFound", err)
	}
	got, err := repo.FindByID(ctx, a.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Attributes["color"] != "red" {
		t.Errorf("color = %v, want red (nothing written)", got.Attributes["color"])
	}
}

// PR-1913j: the batch sets or clears the tax class and leaves attributes
// alone when it has none; without a class it leaves the class alone.
func TestProductRepo_SetBatch_TaxClass(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-tax-a")
	a.Attributes = map[string]interface{}{"color": "red"}
	a.TaxClass = "zero"
	b := mustNewProduct(t, "B", "batch-tax-b")
	for _, p := range []*catalog.Product{&a, &b} {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	reduced, empty := "reduced", ""
	if err := repo.SetBatch(ctx, []string{a.ID, b.ID}, catalog.ProductBatchChange{TaxClass: &reduced}); err != nil {
		t.Fatalf("SetBatch class: %v", err)
	}
	for _, pid := range []string{a.ID, b.ID} {
		got, err := repo.FindByID(ctx, pid)
		if err != nil || got == nil {
			t.Fatalf("FindByID: %v", err)
		}
		if got.TaxClass != "reduced" {
			t.Errorf("%s tax class = %q, want reduced", got.Slug, got.TaxClass)
		}
	}
	gotA, _ := repo.FindByID(ctx, a.ID)
	if gotA.Attributes["color"] != "red" {
		t.Errorf("attributes changed: %v", gotA.Attributes)
	}

	if err := repo.SetBatch(ctx, []string{a.ID}, catalog.ProductBatchChange{Attributes: map[string]interface{}{"color": "blue"}}); err != nil {
		t.Fatalf("SetBatch attributes: %v", err)
	}
	gotA, _ = repo.FindByID(ctx, a.ID)
	if gotA.TaxClass != "reduced" || gotA.Attributes["color"] != "blue" {
		t.Errorf("after attributes: class %q, attributes %v", gotA.TaxClass, gotA.Attributes)
	}

	if err := repo.SetBatch(ctx, []string{a.ID}, catalog.ProductBatchChange{TaxClass: &empty}); err != nil {
		t.Fatalf("SetBatch clear: %v", err)
	}
	var stored *string
	if err := db.QueryRowContext(ctx, `SELECT tax_class FROM products WHERE id = $1`, a.ID).Scan(&stored); err != nil {
		t.Fatalf("select: %v", err)
	}
	if stored != nil {
		t.Errorf("cleared tax_class = %q, want NULL", *stored)
	}
}

// PR-2157b: SetBatch sets the attribute group, clears it to NULL with "",
// and leaves it alone when the change does not name it.
func TestProductRepo_SetBatch_AttributeGroup(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-group-a")
	a.TaxClass = "zero"
	b := mustNewProduct(t, "B", "batch-group-b")
	b.AttributeGroup = "toys"
	c := mustNewProduct(t, "C", "batch-group-c")
	c.AttributeGroup = "toys"
	for _, p := range []*catalog.Product{&a, &b, &c} {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	apparel, empty := "apparel", ""
	if err := repo.SetBatch(ctx, []string{a.ID, b.ID}, catalog.ProductBatchChange{AttributeGroup: &apparel}); err != nil {
		t.Fatalf("SetBatch group: %v", err)
	}
	for _, pid := range []string{a.ID, b.ID} {
		got, err := repo.FindByID(ctx, pid)
		if err != nil || got == nil {
			t.Fatalf("FindByID: %v", err)
		}
		if got.AttributeGroup != "apparel" {
			t.Errorf("%s group = %q, want apparel", got.Slug, got.AttributeGroup)
		}
	}
	gotA, _ := repo.FindByID(ctx, a.ID)
	if gotA.TaxClass != "zero" {
		t.Errorf("tax class changed: %q", gotA.TaxClass)
	}
	gotC, _ := repo.FindByID(ctx, c.ID)
	if gotC.AttributeGroup != "toys" {
		t.Errorf("unselected product group = %q, want toys", gotC.AttributeGroup)
	}

	reduced := "reduced"
	if err := repo.SetBatch(ctx, []string{a.ID}, catalog.ProductBatchChange{TaxClass: &reduced}); err != nil {
		t.Fatalf("SetBatch class: %v", err)
	}
	gotA, _ = repo.FindByID(ctx, a.ID)
	if gotA.AttributeGroup != "apparel" || gotA.TaxClass != "reduced" {
		t.Errorf("after class: group %q, class %q", gotA.AttributeGroup, gotA.TaxClass)
	}

	if err := repo.SetBatch(ctx, []string{a.ID}, catalog.ProductBatchChange{AttributeGroup: &empty}); err != nil {
		t.Fatalf("SetBatch clear: %v", err)
	}
	var stored *string
	if err := db.QueryRowContext(ctx, `SELECT attribute_group FROM products WHERE id = $1`, a.ID).Scan(&stored); err != nil {
		t.Fatalf("select: %v", err)
	}
	if stored != nil {
		t.Errorf("cleared attribute_group = %q, want NULL", *stored)
	}
}
