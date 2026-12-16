package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1913e: the product's own tax class round-trips; "" is stored as NULL
// (shop default); the column refuses an unknown class.
func TestProductRepo_TaxClass(t *testing.T) {
	db := testDB(t)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()
	p := mustNewProduct(t, "Book", "tc-"+id.New())
	p.TaxClass = "reduced"
	if err := products.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	got, err := products.FindByID(ctx, p.ID)
	if err != nil || got == nil || got.TaxClass != "reduced" {
		t.Fatalf("after create: %+v, %v", got, err)
	}
	got.TaxClass = ""
	if err := products.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	var stored *string
	if err := db.QueryRowContext(ctx, `SELECT tax_class FROM products WHERE id = $1`, p.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Fatalf("cleared class stored as %q, want NULL", *stored)
	}
	again, err := products.FindByID(ctx, p.ID)
	if err != nil || again.TaxClass != "" {
		t.Fatalf("after clear: %+v, %v", again, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE products SET tax_class = 'luxury' WHERE id = $1`, p.ID); err == nil {
		t.Fatal("column must refuse an unknown class")
	}
}
