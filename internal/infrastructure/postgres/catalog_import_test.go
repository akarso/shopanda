package postgres_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1967: one file carries category, product, variant and stock; the
// import creates what is missing and links each product to its category.

type catalogImportFixture struct {
	db           *sql.DB
	suffix       string
	imp          *importer.CatalogImporter
	defaultStore *store.Store
}

func newCatalogImportFixture(t *testing.T) *catalogImportFixture {
	t.Helper()
	db := testDB(t)
	ensureProductsTable(t, db)
	suffix := id.New()[:8]
	t.Cleanup(func() {
		db.Exec("DELETE FROM stock")
		db.Exec("DELETE FROM prices")
		db.Exec("DELETE FROM price_history")
		db.Exec("DELETE FROM categories WHERE slug LIKE $1", "%-"+suffix)
		db.Exec("DELETE FROM stores WHERE code LIKE $1", "%-"+suffix)
	})
	categories, err := postgres.NewCategoryRepo(db)
	if err != nil {
		t.Fatalf("NewCategoryRepo: %v", err)
	}
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	stock, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	stores, err := postgres.NewStoreRepo(db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	prices, err := postgres.NewPriceRepo(db)
	if err != nil {
		t.Fatalf("NewPriceRepo: %v", err)
	}
	history, err := postgres.NewPriceHistoryRepo(db)
	if err != nil {
		t.Fatalf("NewPriceHistoryRepo: %v", err)
	}
	def, err := stores.FindDefault(context.Background())
	if err != nil {
		t.Fatalf("FindDefault: %v", err)
	}
	if def == nil {
		st, err := store.NewDefaultStore(id.New(), "main-"+suffix, "Main", "EUR", "DE", "de", "")
		if err != nil {
			t.Fatalf("NewDefaultStore: %v", err)
		}
		if err := stores.Create(context.Background(), &st); err != nil {
			t.Fatalf("create default store: %v", err)
		}
		def = &st
	}
	return &catalogImportFixture{
		db:     db,
		suffix: suffix,
		imp: importer.NewCatalogImporter(categories, products, variants, stock, products, db).
			WithPrices(stores, prices, history),
		defaultStore: def,
	}
}

// csv replaces {s} with the fixture suffix so slugs and SKUs are unique.
func (f *catalogImportFixture) csv(lines ...string) string {
	return strings.ReplaceAll(strings.Join(lines, "\n")+"\n", "{s}", f.suffix)
}

func (f *catalogImportFixture) run(t *testing.T, csv string) *importer.CatalogResult {
	t.Helper()
	res, err := f.imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return res
}

func (f *catalogImportFixture) count(t *testing.T, q string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(strings.ReplaceAll(q, "{s}", f.suffix)).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

func (f *catalogImportFixture) createCategory(t *testing.T, name, slug string) {
	t.Helper()
	repo, err := postgres.NewCategoryRepo(f.db)
	if err != nil {
		t.Fatalf("NewCategoryRepo: %v", err)
	}
	cat, err := catalog.NewCategory(id.New(), name, strings.ReplaceAll(slug, "{s}", f.suffix))
	if err != nil {
		t.Fatalf("NewCategory: %v", err)
	}
	if err := repo.Create(context.Background(), &cat); err != nil {
		t.Fatalf("create category: %v", err)
	}
}

const catalogHeader = "category_name,category_slug,name,slug,sku,description,type,status,variant_name,quantity,price"

func TestCatalogImport_CreatesLinksAndIsIdempotent(t *testing.T) {
	f := newCatalogImportFixture(t)
	f.createCategory(t, "Mugs (kept)", "mugs-{s}")
	file := f.csv(catalogHeader,
		"Shirts,shirts-{s},Tee,tee-{s},TEE-S-{s},Cotton tee,simple,active,Small,5,12.50",
		`Shirts,shirts-{s},Tee,tee-{s},TEE-L-{s},Cotton tee,simple,active,Large,7,"12,50"`,
		"Mugs,mugs-{s},Mug,mug-{s},MUG-{s},,,active,,3,8",
		"Shirts,shirts-{s},Polo,polo-{s},POLO-{s},,,,,0,",
	)

	res := f.run(t, file)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v", res.Errors)
	}
	if res.Rows != 4 || res.CategoriesCreated != 1 || res.ProductsCreated != 3 || res.VariantsCreated != 4 ||
		res.StockUpdated != 4 || res.CategoryLinks != 3 || res.Skipped != 0 {
		t.Fatalf("result = %+v", res)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM categories WHERE slug = 'mugs-{s}' AND name = 'Mugs (kept)'`); got != 1 {
		t.Errorf("existing category changed (count with old name = %d)", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM product_categories pc
		JOIN products p ON p.id = pc.product_id JOIN categories c ON c.id = pc.category_id
		WHERE (p.slug, c.slug) IN (('tee-{s}', 'shirts-{s}'), ('polo-{s}', 'shirts-{s}'), ('mug-{s}', 'mugs-{s}'))`); got != 3 {
		t.Errorf("product-category links = %d, want 3", got)
	}
	if got := f.count(t, `SELECT s.quantity FROM stock s JOIN variants v ON v.id = s.variant_id WHERE v.sku = 'TEE-L-{s}'`); got != 7 {
		t.Errorf("TEE-L stock = %d, want 7", got)
	}
	if res.PricesWritten != 3 {
		t.Errorf("prices written = %d, want 3 (POLO has no price)", res.PricesWritten)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM products WHERE slug = 'tee-{s}' AND status = 'active' AND description = 'Cotton tee'`); got != 1 {
		t.Errorf("tee product not created as active with description")
	}

	// Same file again, one quantity changed: nothing new, stock updated.
	res = f.run(t, strings.Replace(file, "Large,7,", "Large,9,", 1))
	if len(res.Errors) != 0 {
		t.Fatalf("re-run errors = %v", res.Errors)
	}
	if res.CategoriesCreated != 0 || res.ProductsCreated != 0 || res.VariantsCreated != 0 || res.StockUpdated != 4 || res.PricesWritten != 3 {
		t.Fatalf("re-run result = %+v", res)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM variants WHERE sku LIKE '%-{s}'`); got != 4 {
		t.Errorf("variants after re-run = %d, want 4", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM product_categories pc JOIN products p ON p.id = pc.product_id WHERE p.slug LIKE '%-{s}'`); got != 3 {
		t.Errorf("links after re-run = %d, want 3", got)
	}
	if got := f.count(t, `SELECT s.quantity FROM stock s JOIN variants v ON v.id = s.variant_id WHERE v.sku = 'TEE-L-{s}'`); got != 9 {
		t.Errorf("TEE-L stock after re-run = %d, want 9", got)
	}
}

func TestCatalogImport_RowErrorsNameFileLinesAndContinue(t *testing.T) {
	f := newCatalogImportFixture(t)
	f.run(t, f.csv(catalogHeader, "Shirts,shirts-{s},Tee,tee-{s},TEE-{s},,,,,1,"))

	res := f.run(t, f.csv(catalogHeader,
		"Shirts,shirts-{s},Cap,cap-{s},CAP-{s},,,,,2,",         // line 2: ok
		"Shirts,shirts-{s},Hat,hat-{s},HAT-1-{s},,,,,many,",    // line 3: bad quantity
		"Shirts,shirts-{s},Hat,hat-{s},HAT-2-{s},,,,,1,",       // line 4: sibling of 3
		",bags-{s},Bag,bag-{s},BAG-{s},,,,,1,",                 // line 5: new category without name
		"Shirts,shirts-{s},Other,other-{s},TEE-{s},,,,,1,",     // line 6: sku of another product
		"Shirts,shirts-{s},Sock,sock-{s},SOCK-{s},,wrong,,,1,", // line 7: bad type
	))
	want := []string{"line 3: invalid quantity", "line 4: skipped", "line 5: name and slug are required", "line 6: sku", "line 7: "}
	if len(res.Errors) != len(want) {
		t.Fatalf("errors = %q, want %d", res.Errors, len(want))
	}
	for i, prefix := range want {
		if !strings.HasPrefix(res.Errors[i], prefix) {
			t.Errorf("error %d = %q, want prefix %q", i, res.Errors[i], prefix)
		}
	}
	if res.Skipped != 5 || res.ProductsCreated != 1 || res.StockUpdated != 1 || res.CategoryLinks != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM products WHERE slug IN ('hat-{s}', 'bag-{s}', 'other-{s}', 'sock-{s}')`); got != 0 {
		t.Errorf("failed rows created %d products", got)
	}
}

func TestCatalogImport_RejectsUnknownColumn(t *testing.T) {
	f := newCatalogImportFixture(t)
	_, err := f.imp.Import(context.Background(), strings.NewReader(catalogHeader+",color\n"))
	if err == nil || !strings.Contains(err.Error(), `unknown column "color"`) {
		t.Fatalf("err = %v, want unknown column", err)
	}
}
