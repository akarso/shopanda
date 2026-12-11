package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// F29 / PR-1951: a reservation already lowered stock.quantity (D4), so
// search must not subtract active reservations again.
func TestSearchEngine_Search_InStockDoesNotSubtractHoldsTwice(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		for _, stmt := range []string{
			"DELETE FROM reservations",
			"DELETE FROM stock",
			"DELETE FROM variants",
			"DELETE FROM products",
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("cleanup failed for %q: %v", stmt, err)
			}
		}
	})
	ctx := context.Background()
	engine, err := postgres.NewSearchEngine(db)
	if err != nil {
		t.Fatalf("NewSearchEngine: %v", err)
	}
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	variantRepo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	reservationRepo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}

	p := mustNewProduct(t, "Held Units Product", "held-units-"+id.New()[:8])
	p.Description = "held units coverage"
	p.Status = catalog.StatusActive
	if err := productRepo.Create(ctx, &p); err != nil {
		t.Fatalf("Create product: %v", err)
	}
	if err := productRepo.Update(ctx, &p); err != nil {
		t.Fatalf("Update product: %v", err)
	}
	v := mustNewVariant(t, p.ID, "SKU-HELD-"+id.New()[:8])
	if err := variantRepo.Create(ctx, &v); err != nil {
		t.Fatalf("Create variant: %v", err)
	}
	entry, err := inventory.NewStockEntry(v.ID, 5)
	if err != nil {
		t.Fatalf("NewStockEntry: %v", err)
	}
	if err := stockRepo.SetStock(ctx, &entry); err != nil {
		t.Fatalf("SetStock: %v", err)
	}

	reserve := func(qty int) {
		t.Helper()
		res, err := inventory.NewReservation(id.New(), v.ID, qty, time.Now().UTC().Add(15*time.Minute))
		if err != nil {
			t.Fatalf("NewReservation: %v", err)
		}
		if err := reservationRepo.Reserve(ctx, &res); err != nil {
			t.Fatalf("Reserve: %v", err)
		}
	}
	inStock := func() bool {
		t.Helper()
		out, err := engine.Search(ctx, search.SearchQuery{Text: "held units coverage"})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if len(out.Products) != 1 {
			t.Fatalf("len(Products) = %d, want 1", len(out.Products))
		}
		return out.Products[0].InStock
	}

	reserve(3) // quantity 5 → 2 sellable
	if !inStock() {
		t.Fatal("InStock = false with 2 sellable units (3 held), want true")
	}
	reserve(2) // quantity 2 → 0
	if inStock() {
		t.Fatal("InStock = true with 0 sellable units, want false")
	}
}
