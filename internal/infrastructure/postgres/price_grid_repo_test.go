package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// gridVariant creates a product of typ (and pricing mode) with one variant.
func gridVariant(t *testing.T, db *sql.DB, name, sku, variantName string, typ catalog.Type, mode catalog.PricingMode) string {
	t.Helper()
	ctx := context.Background()
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	p := mustNewProduct(t, name, "grid-"+id.New()[:8])
	p.Type = typ
	if mode != "" {
		p.PricingMode = mode
	}
	if err := products.Create(ctx, &p); err != nil {
		t.Fatalf("create product: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM products WHERE id = $1", p.ID) })
	v := mustNewVariant(t, p.ID, sku)
	v.Name = variantName
	if err := variants.Create(ctx, &v); err != nil {
		t.Fatalf("create variant: %v", err)
	}
	return v.ID
}

func historyCount(t *testing.T, db *sql.DB, variantID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM price_history WHERE variant_id = $1`, variantID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// PR-1972b: one query per page with the scope's price and the global
// fallback; Count agrees with the filter.
func TestPriceGridRepo_ListAndCount(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewPriceGridRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	store := "grid-store-" + tag
	a := gridVariant(t, db, "Mug "+tag, "GA-"+tag, "Red", catalog.TypeSimple, "")
	b := gridVariant(t, db, "Mug "+tag, "GB-"+tag, "Blue", catalog.TypeSimple, "")
	c := gridVariant(t, db, "Cup "+tag, "GC-"+tag, "", catalog.TypeSimple, "")
	insertRelabelPrice(t, db, a, "", "PLN", 1000)
	insertRelabelPrice(t, db, a, "", "EUR", 7)
	insertRelabelPrice(t, db, b, "", "PLN", 2000)
	insertRelabelPrice(t, db, b, store, "PLN", 2500)

	list := func(f pricing.PriceGridFilter) []pricing.PriceGridRow {
		t.Helper()
		f.Currency = "PLN"
		if f.Limit == 0 {
			f.Limit = 100
		}
		rows, err := repo.ListPriceGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		n, err := repo.CountPriceGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(rows))
		}
		return rows
	}
	amount := func(p *int64) int64 {
		if p == nil {
			return -1
		}
		return *p
	}

	rows := list(pricing.PriceGridFilter{StoreID: store, SKU: tag})
	if len(rows) != 3 || rows[0].VariantID != a || rows[1].VariantID != b || rows[2].VariantID != c {
		t.Fatalf("rows = %+v, want a, b, c by SKU", rows)
	}
	if amount(rows[0].Amount) != -1 || amount(rows[0].GlobalFallback) != 1000 {
		t.Fatalf("a in store: %+v, want unset with fallback 1000", rows[0])
	}
	if amount(rows[1].Amount) != 2500 || rows[1].GlobalFallback != nil {
		t.Fatalf("b in store: %+v, want own 2500 and no fallback", rows[1])
	}
	if rows[2].Amount != nil || rows[2].GlobalFallback != nil {
		t.Fatalf("c: %+v, want unset", rows[2])
	}
	if rows[0].ProductName != "Mug "+tag || rows[0].VariantName != "Red" || rows[0].SKU != "GA-"+tag {
		t.Fatalf("names = %+v", rows[0])
	}

	global := list(pricing.PriceGridFilter{SKU: tag})
	if amount(global[0].Amount) != 1000 || global[0].GlobalFallback != nil || amount(global[1].Amount) != 2000 {
		t.Fatalf("global scope = %+v", global)
	}
	if got := list(pricing.PriceGridFilter{SKU: "gb-" + tag}); len(got) != 1 || got[0].VariantID != b {
		t.Fatalf("sku filter = %+v", got)
	}
	if got := list(pricing.PriceGridFilter{Product: "blue", SKU: tag}); len(got) != 1 || got[0].VariantID != b {
		t.Fatalf("variant name filter = %+v", got)
	}
	if got := list(pricing.PriceGridFilter{Product: "cup " + tag}); len(got) != 1 || got[0].VariantID != c {
		t.Fatalf("product name filter = %+v", got)
	}
	if got := list(pricing.PriceGridFilter{SKU: "%" + tag}); len(got) != 0 {
		t.Fatalf("%% must be literal: %+v", got)
	}
	page := list(pricing.PriceGridFilter{SKU: tag, Offset: 1, Limit: 1})
	if len(page) != 1 || page[0].VariantID != b {
		t.Fatalf("page = %+v", page)
	}
	if n, _ := repo.CountPriceGrid(ctx, pricing.PriceGridFilter{Currency: "PLN", SKU: tag, Offset: 1, Limit: 1}); n != 3 {
		t.Fatalf("count ignores paging: %d", n)
	}
	if _, err := repo.ListPriceGrid(ctx, pricing.PriceGridFilter{Currency: "PLN", Limit: pricing.MaxPriceBatchRows + 1}); err == nil {
		t.Fatal("limit over the cap must be refused")
	}
}

// PR-1972b: the batch writes every row with a history snapshot, or nothing.
func TestPriceGridRepo_WritePriceBatchAllOrNothing(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewPriceGridRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	store := "grid-store-" + tag
	a := gridVariant(t, db, "Batch A "+tag, "BA-"+tag, "", catalog.TypeSimple, "")
	b := gridVariant(t, db, "Batch B "+tag, "BB-"+tag, "", catalog.TypeVirtual, "")
	grouped := gridVariant(t, db, "Batch G "+tag, "BG-"+tag, "", catalog.TypeGrouped, "")
	dynamic := gridVariant(t, db, "Batch D "+tag, "BD-"+tag, "", catalog.TypeBundle, catalog.PricingModeDynamic)
	insertRelabelPrice(t, db, a, store, "PLN", 100)
	missing := id.New()

	_, err = repo.WritePriceBatch(ctx, store, "PLN", []pricing.PriceBatchRow{
		{VariantID: a, Amount: 999},
		{VariantID: grouped, Amount: 1},
		{VariantID: missing, Amount: 1},
		{VariantID: dynamic, Amount: 1},
	})
	var refused *pricing.PriceBatchRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want PriceBatchRefusedError", err)
	}
	want := []pricing.PriceBatchRowError{
		{VariantID: grouped, Message: catalog.GroupedPriceRejectedMessage},
		{VariantID: missing, Message: "variant not found"},
		{VariantID: dynamic, Message: catalog.DynamicBundlePriceRejectedMessage},
	}
	if len(refused.Rows) != len(want) {
		t.Fatalf("refused = %+v", refused.Rows)
	}
	for i := range want {
		if refused.Rows[i] != want[i] {
			t.Fatalf("refused[%d] = %+v, want %+v", i, refused.Rows[i], want[i])
		}
	}
	if got := priceCurrencies(t, db, a, store)["PLN"]; got != 100 {
		t.Fatalf("a = %d after a refused batch, want 100 (nothing written)", got)
	}
	if historyCount(t, db, a) != 0 {
		t.Fatal("refused batch must not record history")
	}

	written, err := repo.WritePriceBatch(ctx, store, "PLN", []pricing.PriceBatchRow{{VariantID: a, Amount: 999}, {VariantID: b, Amount: 0}})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 || written[0].VariantID != a || written[0].Amount != 999 || written[0].ProductID == "" || written[0].PriceID == "" {
		t.Fatalf("written = %+v", written)
	}
	if got := priceCurrencies(t, db, a, store)["PLN"]; got != 999 {
		t.Fatalf("a = %d, want 999", got)
	}
	if got, ok := priceCurrencies(t, db, b, store)["PLN"]; !ok || got != 0 {
		t.Fatalf("b = %d (%v), want a real 0 row", got, ok)
	}
	if len(priceCurrencies(t, db, b, "")) != 0 {
		t.Fatal("a store batch must not write the global price")
	}
	if historyCount(t, db, a) != 1 || historyCount(t, db, b) != 1 {
		t.Fatal("each written row records one history snapshot")
	}
}
