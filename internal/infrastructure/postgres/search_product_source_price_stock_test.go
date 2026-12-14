package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1955: index documents (Meilisearch driver) get price and in_stock from
// the same rules the Postgres driver uses at query time: default store
// currency and store price first, stock.quantity > 0 (holds already
// subtracted, D4), dynamic bundles from required components.
func TestSearchProductSource_FillsPriceAndInStock(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanup := func() {
		for _, stmt := range []string{
			"DELETE FROM reservations",
			"DELETE FROM stock",
			"DELETE FROM prices",
			"DELETE FROM product_categories",
			"DELETE FROM bundle_components",
			"DELETE FROM variants",
			"DELETE FROM products",
			"DELETE FROM stores",
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("cleanup failed for %q: %v", stmt, err)
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	ctx := context.Background()
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	variantRepo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	priceRepo, err := postgres.NewPriceRepo(db)
	if err != nil {
		t.Fatalf("NewPriceRepo: %v", err)
	}
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	reservationRepo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}
	storeRepo, err := postgres.NewStoreRepo(db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	componentRepo, err := postgres.NewBundleComponentRepo(db)
	if err != nil {
		t.Fatalf("NewBundleComponentRepo: %v", err)
	}

	def, err := store.NewDefaultStore(id.New(), "main", "Main", "PLN", "PL", "pl", "main.example.com")
	if err != nil {
		t.Fatalf("NewDefaultStore: %v", err)
	}
	if err := storeRepo.Create(ctx, &def); err != nil {
		t.Fatalf("Create store: %v", err)
	}

	newProduct := func(name string) catalog.Product {
		t.Helper()
		p := mustNewProduct(t, name, "pr1955-"+id.New()[:8])
		p.Status = catalog.StatusActive
		return p
	}
	createProduct := func(p *catalog.Product) catalog.Variant {
		t.Helper()
		if err := productRepo.Create(ctx, p); err != nil {
			t.Fatalf("Create product %s: %v", p.Name, err)
		}
		v := mustNewVariant(t, p.ID, "SKU-1955-"+id.New()[:8])
		if err := variantRepo.Create(ctx, &v); err != nil {
			t.Fatalf("Create variant %s: %v", p.Name, err)
		}
		return v
	}
	setPrice := func(variantID, storeID string, amount int64, currency string) {
		t.Helper()
		pr, err := pricing.NewPrice(id.New(), variantID, storeID, shared.MustNewMoney(amount, currency))
		if err != nil {
			t.Fatalf("NewPrice: %v", err)
		}
		if err := priceRepo.Upsert(ctx, &pr); err != nil {
			t.Fatalf("Upsert price: %v", err)
		}
	}
	setStock := func(variantID string, qty int) {
		t.Helper()
		e, err := inventory.NewStockEntry(variantID, qty)
		if err != nil {
			t.Fatalf("NewStockEntry: %v", err)
		}
		if err := stockRepo.SetStock(ctx, &e); err != nil {
			t.Fatalf("SetStock: %v", err)
		}
	}
	reserve := func(variantID string, qty int) {
		t.Helper()
		res, err := inventory.NewReservation(id.New(), variantID, qty, time.Now().UTC().Add(15*time.Minute))
		if err != nil {
			t.Fatalf("NewReservation: %v", err)
		}
		if err := reservationRepo.Reserve(ctx, &res); err != nil {
			t.Fatalf("Reserve: %v", err)
		}
	}

	// Simple product: other-currency price is skipped, default-store price
	// beats the global one, 2 sellable units after a hold of 3.
	simple := newProduct("Priced Simple")
	sv := createProduct(&simple)
	setPrice(sv.ID, "", 100, "EUR")
	setPrice(sv.ID, "", 1299, "PLN")
	setPrice(sv.ID, def.ID, 999, "PLN")
	setStock(sv.ID, 5)
	reserve(sv.ID, 3)

	// Global price only, no stock row.
	global := newProduct("Global Only")
	gv := createProduct(&global)
	setPrice(gv.ID, "", 450, "PLN")

	// Dynamic bundle: own stock 0, required component covers it.
	bundle := newProduct("Dynamic Kit")
	bundle.Type = catalog.TypeBundle
	bundle.StockMode = catalog.StockModeDynamic
	bv := createProduct(&bundle)
	setStock(bv.ID, 0)
	piece := newProduct("Kit Piece")
	pv := createProduct(&piece)
	setStock(pv.ID, 4)
	link, err := catalog.NewBundleComponent(bundle.ID, piece.ID, 2)
	if err != nil {
		t.Fatalf("NewBundleComponent: %v", err)
	}
	if err := componentRepo.Upsert(ctx, link); err != nil {
		t.Fatalf("Upsert component: %v", err)
	}

	source, err := postgres.NewSearchProductSource(db)
	if err != nil {
		t.Fatalf("NewSearchProductSource: %v", err)
	}
	listAll := func() map[string]search.Product {
		t.Helper()
		page, err := source.ListAll(ctx, 0, 100)
		if err != nil {
			t.Fatalf("ListAll: %v", err)
		}
		out := make(map[string]search.Product, len(page))
		for _, p := range page {
			out[p.ID] = p
		}
		return out
	}

	got := listAll()
	if p := got[simple.ID]; p.Price != 999 || !p.InStock {
		t.Errorf("simple: price=%d in_stock=%v, want 999 true (2 sellable after hold of 3)", p.Price, p.InStock)
	}
	if p := got[global.ID]; p.Price != 450 || p.InStock {
		t.Errorf("global: price=%d in_stock=%v, want 450 false", p.Price, p.InStock)
	}
	if p := got[bundle.ID]; !p.InStock {
		t.Errorf("dynamic bundle: in_stock=false, want true (component covers the kit)")
	}

	reserve(sv.ID, 2) // 2 → 0 sellable
	byIDs, err := source.ListByIDs(ctx, []string{simple.ID})
	if err != nil {
		t.Fatalf("ListByIDs: %v", err)
	}
	if len(byIDs) != 1 {
		t.Fatalf("ListByIDs len = %d, want 1", len(byIDs))
	}
	if byIDs[0].Price != 999 || byIDs[0].InStock {
		t.Errorf("ListByIDs simple: price=%d in_stock=%v, want 999 false", byIDs[0].Price, byIDs[0].InStock)
	}
}
