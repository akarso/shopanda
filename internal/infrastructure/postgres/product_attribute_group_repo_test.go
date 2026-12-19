package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-2157: the product's attribute group round-trips; "" (none chosen) is
// stored as NULL.
func TestProductRepo_AttributeGroup(t *testing.T) {
	db := testDB(t)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()
	p := mustNewProduct(t, "Shirt", "ag-"+id.New())
	p.AttributeGroup = "apparel"
	if err := products.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	got, err := products.FindByID(ctx, p.ID)
	if err != nil || got == nil || got.AttributeGroup != "apparel" {
		t.Fatalf("after create: %+v, %v", got, err)
	}
	got.AttributeGroup = "electronics"
	if err := products.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	if again, err := products.FindByID(ctx, p.ID); err != nil || again.AttributeGroup != "electronics" {
		t.Fatalf("after update: %+v, %v", again, err)
	}
	got.AttributeGroup = ""
	if err := products.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	var stored *string
	if err := db.QueryRowContext(ctx, `SELECT attribute_group FROM products WHERE id = $1`, p.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Fatalf("no group stored as %q, want NULL", *stored)
	}
	if again, err := products.FindByID(ctx, p.ID); err != nil || again.AttributeGroup != "" {
		t.Fatalf("after clear: %+v, %v", again, err)
	}
	none := mustNewProduct(t, "Mug", "ag-"+id.New())
	if err := products.Create(ctx, &none); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT attribute_group FROM products WHERE id = $1`, none.ID).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("new product without a group: %v, %v", stored, err)
	}
}
