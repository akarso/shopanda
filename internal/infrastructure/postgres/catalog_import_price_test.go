package postgres_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	pricingapp "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1988: the catalog file's price is a decimal in the store's currency;
// a blank store means the default store.

const catalogPriceHeader = "category_name,category_slug,name,slug,sku,quantity,price,store"

func (f *catalogImportFixture) createStore(t *testing.T, code, currency string) *store.Store {
	t.Helper()
	repo, err := postgres.NewStoreRepo(f.db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	st, err := store.NewStore(id.New(), code+"-"+f.suffix, code, currency, "DE", "de", "")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := repo.Create(context.Background(), &st); err != nil {
		t.Fatalf("create store: %v", err)
	}
	return &st
}

// priceRows returns "store_id|currency|amount" for each price row of sku.
func (f *catalogImportFixture) priceRows(t *testing.T, sku string) []string {
	t.Helper()
	rows, err := f.db.Query(`SELECT pr.store_id, pr.currency, pr.amount FROM prices pr
		JOIN variants v ON v.id = pr.variant_id WHERE v.sku = $1 ORDER BY pr.store_id`,
		strings.ReplaceAll(sku, "{s}", f.suffix))
	if err != nil {
		t.Fatalf("query prices: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var storeID, cur string
		var amount int64
		if err := rows.Scan(&storeID, &cur, &amount); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, storeID+"|"+cur+"|"+strconv.FormatInt(amount, 10))
	}
	return out
}

func TestCatalogImport_PriceCommaDotAndBlankStore(t *testing.T) {
	f := newCatalogImportFixture(t)
	def := f.defaultStore
	res := f.run(t, f.csv(catalogPriceHeader,
		"Shirts,shirts-{s},Tee,tee-{s},DOT-{s},1,12.50,",
		`Shirts,shirts-{s},Tee,tee-{s},COMMA-{s},1,"12,50",`,
		"Shirts,shirts-{s},Tee,tee-{s},WHOLE-{s},1,7,",
	))
	if len(res.Errors) != 0 || res.PricesWritten != 3 {
		t.Fatalf("result = %+v", res)
	}
	want := def.ID + "|" + def.Currency + "|"
	for sku, amount := range map[string]string{"DOT-{s}": "1250", "COMMA-{s}": "1250", "WHOLE-{s}": "700"} {
		got := f.priceRows(t, sku)
		if len(got) != 1 || got[0] != want+amount {
			t.Errorf("%s prices = %v, want [%s%s] (default store id, no global row)", sku, got, want, amount)
		}
	}

	// The storefront of the default store reads the price.
	var vid string
	if err := f.db.QueryRow(`SELECT id FROM variants WHERE sku = $1`, "COMMA-"+f.suffix).Scan(&vid); err != nil {
		t.Fatalf("variant: %v", err)
	}
	prices, err := postgres.NewPriceRepo(f.db)
	if err != nil {
		t.Fatalf("NewPriceRepo: %v", err)
	}
	found, err := pricingapp.LookupComponentPrices(context.Background(), prices, []string{vid}, def.Currency, def.ID)
	if err != nil || found[vid] == nil || found[vid].Amount.Amount() != 1250 {
		t.Fatalf("storefront lookup = %v, %v; want 1250", found[vid], err)
	}

	// Re-run with a new price: the row is updated, not duplicated.
	res = f.run(t, f.csv(catalogPriceHeader, `Shirts,shirts-{s},Tee,tee-{s},COMMA-{s},1,"13,00",`))
	if len(res.Errors) != 0 {
		t.Fatalf("re-run errors = %v", res.Errors)
	}
	if got := f.priceRows(t, "COMMA-{s}"); len(got) != 1 || got[0] != want+"1300" {
		t.Errorf("COMMA prices after re-run = %v, want [%s1300]", got, want)
	}
}

func TestCatalogImport_PriceStoreAndSeparatorErrors(t *testing.T) {
	f := newCatalogImportFixture(t)
	jp := f.createStore(t, "jp", "JPY")
	pl := f.createStore(t, "pl", "PLN")
	res := f.run(t, f.csv(catalogPriceHeader,
		`Shirts,shirts-{s},A,a-{s},A-{s},1,"1 200,00",`,    // line 2: space
		`Shirts,shirts-{s},B,b-{s},B-{s},1,"1,200.00",`,    // line 3: two separators
		`Shirts,shirts-{s},C,c-{s},C-{s},1,"12,505",`,      // line 4: three decimals
		"Shirts,shirts-{s},D,d-{s},D-{s},1,12.50,nope-{s}", // line 5: unknown store
		`Shirts,shirts-{s},E,e-{s},E-{s},1,"12,50",jp-{s}`, // line 6: JPY has no decimals
		"Shirts,shirts-{s},F,f-{s},F-{s},1,1200,jp-{s}",    // line 7: ok, 1200 JPY
		`Shirts,shirts-{s},G,g-{s},G-{s},1,"49,99",pl-{s}`, // line 8: ok, 4999 PLN
	))
	want := []string{
		"line 2: invalid price",
		"line 3: invalid price",
		"line 4: invalid price",
		`line 5: unknown store "nope-`,
		"line 6: invalid price \"12,50\" for currency JPY",
	}
	if len(res.Errors) != len(want) {
		t.Fatalf("errors = %q, want %d", res.Errors, len(want))
	}
	for i, prefix := range want {
		if !strings.HasPrefix(res.Errors[i], prefix) {
			t.Errorf("error %d = %q, want prefix %q", i, res.Errors[i], prefix)
		}
	}
	if res.ProductsCreated != 2 || res.PricesWritten != 2 {
		t.Fatalf("result = %+v, want 2 products and 2 prices", res)
	}
	if got := f.priceRows(t, "F-{s}"); len(got) != 1 || got[0] != jp.ID+"|JPY|1200" {
		t.Errorf("F prices = %v, want JPY 1200 under the jp store", got)
	}
	if got := f.priceRows(t, "G-{s}"); len(got) != 1 || got[0] != pl.ID+"|PLN|4999" {
		t.Errorf("G prices = %v, want PLN 4999 under the pl store", got)
	}
	if got := f.count(t, `SELECT COUNT(*) FROM products WHERE slug IN ('a-{s}', 'b-{s}', 'c-{s}', 'd-{s}', 'e-{s}')`); got != 0 {
		t.Errorf("rows with a bad price created %d products", got)
	}
}
