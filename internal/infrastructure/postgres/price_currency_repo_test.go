package postgres_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// newRelabelVariant creates a product with one variant and returns the variant id.
func newRelabelVariant(t *testing.T, db *sql.DB, sku string) (variantID, productID string) {
	t.Helper()
	ctx := context.Background()
	prodRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	prod := mustNewProduct(t, "Relabel "+sku, "relabel-"+id.New()[:8])
	if err := prodRepo.Create(ctx, &prod); err != nil {
		t.Fatalf("create product: %v", err)
	}
	variantRepo, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	v := mustNewVariant(t, prod.ID, sku)
	if err := variantRepo.Create(ctx, &v); err != nil {
		t.Fatalf("create variant: %v", err)
	}
	return v.ID, prod.ID
}

func insertRelabelPrice(t *testing.T, db *sql.DB, variantID, storeID, currency string, amount int64) {
	t.Helper()
	p := mustNewPriceWithStore(t, variantID, storeID, amount, currency)
	repo, err := postgres.NewPriceRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Upsert(context.Background(), &p); err != nil {
		t.Fatalf("upsert price: %v", err)
	}
}

func priceCurrencies(t *testing.T, db *sql.DB, variantID, storeID string) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`SELECT currency, amount FROM prices WHERE variant_id = $1 AND store_id = $2`, variantID, storeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var cur string
		var amount int64
		if err := rows.Scan(&cur, &amount); err != nil {
			t.Fatal(err)
		}
		out[cur] = amount
	}
	return out
}

func TestPriceCurrencyRepo_RelabelMovesStoreAndGlobalRows(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM prices"); db.Exec("DELETE FROM price_history") })
	ctx := context.Background()

	storeID := "store-" + id.New()[:8]
	otherStore := "other-" + id.New()[:8]
	v1, p1 := newRelabelVariant(t, db, "RL-A-"+id.New()[:6])
	v2, _ := newRelabelVariant(t, db, "RL-B-"+id.New()[:6])
	insertRelabelPrice(t, db, v1, storeID, "EUR", 1299)
	insertRelabelPrice(t, db, v1, "", "EUR", 1500)
	insertRelabelPrice(t, db, v2, storeID, "USD", 0)
	insertRelabelPrice(t, db, v2, otherStore, "EUR", 999) // another store: untouched

	repo, err := postgres.NewPriceCurrencyRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	scope := pricing.CurrencyRelabelScope{StoreID: storeID, Currency: "PLN", IncludeGlobal: true}

	mix, err := repo.CurrencyMix(ctx, scope)
	if err != nil {
		t.Fatalf("CurrencyMix: %v", err)
	}
	want := []pricing.CurrencyMix{
		{Currency: "EUR", StoreRows: 1, GlobalRows: 1, Movable: 2},
		{Currency: "USD", StoreRows: 1, GlobalRows: 0, Movable: 1},
	}
	if len(mix) != len(want) || mix[0] != want[0] || mix[1] != want[1] {
		t.Fatalf("CurrencyMix = %+v, want %+v", mix, want)
	}

	res, err := repo.RelabelCurrency(ctx, scope)
	if err != nil {
		t.Fatalf("RelabelCurrency: %v", err)
	}
	if len(res.Moved) != 3 || res.Skipped != 0 {
		t.Fatalf("result = %+v, want 3 moved, 0 skipped", res)
	}
	for _, m := range res.Moved {
		if m.VariantID == v1 && m.ProductID != p1 {
			t.Fatalf("moved %+v: product id = %q, want %q", m, m.ProductID, p1)
		}
	}
	if got := priceCurrencies(t, db, v1, storeID); len(got) != 1 || got["PLN"] != 1299 {
		t.Fatalf("v1 store prices = %v, want PLN 1299", got)
	}
	if got := priceCurrencies(t, db, v1, ""); len(got) != 1 || got["PLN"] != 1500 {
		t.Fatalf("v1 global prices = %v, want PLN 1500", got)
	}
	if got := priceCurrencies(t, db, v2, storeID); len(got) != 1 || got["PLN"] != 0 {
		t.Fatalf("v2 store prices = %v, want PLN 0", got)
	}
	if got := priceCurrencies(t, db, v2, otherStore); len(got) != 1 || got["EUR"] != 999 {
		t.Fatalf("other store prices = %v, want EUR 999 untouched", got)
	}
	var hist int
	if err := db.QueryRow(`SELECT COUNT(*) FROM price_history WHERE variant_id IN ($1, $2) AND currency = 'PLN'`, v1, v2).Scan(&hist); err != nil {
		t.Fatal(err)
	}
	if hist != 3 {
		t.Fatalf("PLN history rows = %d, want 3", hist)
	}

	// Store-only scope (not the default store) leaves global rows alone.
	insertRelabelPrice(t, db, v2, "", "EUR", 700)
	res, err = repo.RelabelCurrency(ctx, pricing.CurrencyRelabelScope{StoreID: storeID, Currency: "PLN"})
	if err != nil {
		t.Fatalf("RelabelCurrency (store only): %v", err)
	}
	if len(res.Moved) != 0 {
		t.Fatalf("store-only rerun moved %+v, want none", res.Moved)
	}
	if got := priceCurrencies(t, db, v2, ""); got["EUR"] != 700 {
		t.Fatalf("global v2 = %v, want EUR 700 untouched", got)
	}
}

func TestPriceCurrencyRepo_RelabelSkipsConflicts(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM prices"); db.Exec("DELETE FROM price_history") })
	ctx := context.Background()

	storeID := "store-" + id.New()[:8]
	skuTaken := "RL-TAKEN-" + id.New()[:6]
	skuTwo := "RL-TWO-" + id.New()[:6]
	vTaken, _ := newRelabelVariant(t, db, skuTaken)
	vTwo, _ := newRelabelVariant(t, db, skuTwo)
	vFree, _ := newRelabelVariant(t, db, "RL-FREE-"+id.New()[:6])
	insertRelabelPrice(t, db, vTaken, storeID, "PLN", 4999) // already in target
	insertRelabelPrice(t, db, vTaken, storeID, "EUR", 1199)
	insertRelabelPrice(t, db, vTwo, storeID, "EUR", 100) // two wrong currencies
	insertRelabelPrice(t, db, vTwo, storeID, "USD", 110)
	insertRelabelPrice(t, db, vFree, storeID, "EUR", 300)

	repo, err := postgres.NewPriceCurrencyRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	scope := pricing.CurrencyRelabelScope{StoreID: storeID, Currency: "PLN"}
	mix, err := repo.CurrencyMix(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(mix) != 2 || mix[0].Currency != "EUR" || mix[0].StoreRows != 3 || mix[0].Movable != 1 || mix[1].Movable != 0 {
		t.Fatalf("CurrencyMix = %+v, want EUR 3 rows / 1 movable, USD 0 movable", mix)
	}

	res, err := repo.RelabelCurrency(ctx, scope)
	if err != nil {
		t.Fatalf("RelabelCurrency: %v", err)
	}
	if len(res.Moved) != 1 || res.Moved[0].VariantID != vFree || res.Moved[0].FromCurrency != "EUR" {
		t.Fatalf("moved = %+v, want only the free variant", res.Moved)
	}
	if res.Skipped != 3 {
		t.Fatalf("skipped = %d, want 3", res.Skipped)
	}
	if len(res.SkippedSKUs) != 2 || res.SkippedSKUs[0] != skuTaken || res.SkippedSKUs[1] != skuTwo {
		t.Fatalf("skipped skus = %v, want [%s %s]", res.SkippedSKUs, skuTaken, skuTwo)
	}
	if got := priceCurrencies(t, db, vTaken, storeID); got["PLN"] != 4999 || got["EUR"] != 1199 {
		t.Fatalf("taken variant = %v, want PLN 4999 kept and EUR 1199 left", got)
	}
	if got := priceCurrencies(t, db, vTwo, storeID); len(got) != 2 {
		t.Fatalf("two-currency variant = %v, want both rows left", got)
	}
}
