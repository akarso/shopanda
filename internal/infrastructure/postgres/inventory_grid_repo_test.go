package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

func setStockRow(t *testing.T, db *sql.DB, variantID string, quantity int) {
	t.Helper()
	mustExec(t, db, `INSERT INTO stock (variant_id, quantity, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (variant_id) DO UPDATE SET quantity = EXCLUDED.quantity`, variantID, quantity)
}

func holdUnits(t *testing.T, db *sql.DB, variantID string, quantity int) {
	t.Helper()
	mustExec(t, db, `INSERT INTO reservations (id, variant_id, quantity, status, expires_at) VALUES ($1, $2, $3, 'active', now() + interval '1 hour')`,
		id.New(), variantID, quantity)
}

func stockQuantity(t *testing.T, db *sql.DB, variantID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COALESCE((SELECT quantity FROM stock WHERE variant_id = $1), 0)`, variantID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// PR-1972c: filters, status, sort on every column and a count that agrees.
func TestStockRepo_InventoryGrid(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	// on hand / reserved / available:
	a := gridVariant(t, db, "Anchor "+tag, "IA-"+tag, "Red", catalog.TypeSimple, "") // 25 / 5 / 20 in stock
	b := gridVariant(t, db, "Buoy "+tag, "IB-"+tag, "Blue", catalog.TypeSimple, "")  // 3 / 0 / 3 low
	c := gridVariant(t, db, "Chain "+tag, "IC-"+tag, "", catalog.TypeSimple, "")     // 0 / 0 / 0 out (no stock row)
	d := gridVariant(t, db, "Deck "+tag, "ID-"+tag, "Green", catalog.TypeSimple, "") // -2 / 0 / -2 backorder
	e := gridVariant(t, db, "Atoll "+tag, "IE-"+tag, "Teal", catalog.TypeSimple, "") // 10 / 0 / 10 in stock (at the low threshold)
	setStockRow(t, db, a, 20)
	holdUnits(t, db, a, 5)
	setStockRow(t, db, e, 10)
	mustExec(t, db, `INSERT INTO reservations (id, variant_id, quantity, status, expires_at) VALUES ($1, $2, 4, 'released', now() + interval '1 hour')`, id.New(), e)
	setStockRow(t, db, b, 3)
	setStockRow(t, db, d, -2)

	list := func(f inventory.InventoryGridFilter) []string {
		t.Helper()
		f.LowThreshold = 10
		if f.Limit == 0 {
			f.Limit = 100
		}
		items, err := repo.ListInventoryGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListInventoryGrid(%+v): %v", f, err)
		}
		n, err := repo.CountInventoryGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(items) {
			t.Fatalf("Count(%+v) = %d, List = %d", f, n, len(items))
		}
		var ids []string
		for _, it := range items {
			ids = append(ids, it.VariantID)
		}
		return ids
	}
	eq := func(label string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	items, err := repo.ListInventoryGrid(ctx, inventory.InventoryGridFilter{SKU: "ia-" + tag, Limit: 10, LowThreshold: 10})
	if err != nil || len(items) != 1 {
		t.Fatalf("sku filter: %v %+v", err, items)
	}
	if it := items[0]; it.Quantity != 25 || it.Reserved != 5 || it.Available() != 20 || it.ProductName != "Anchor "+tag || it.VariantName != "Red" {
		t.Fatalf("row = %+v", it)
	}
	items, err = repo.ListInventoryGrid(ctx, inventory.InventoryGridFilter{SKU: "ie-" + tag, Limit: 10, LowThreshold: 10})
	if err != nil || len(items) != 1 || items[0].Quantity != 10 || items[0].Reserved != 0 {
		t.Fatalf("a released reservation holds nothing: %v %+v", err, items)
	}
	// a and e are both in stock: the status sort breaks the tie by variant
	// id, in the sort's direction.
	lo, hi := a, e
	if hi < lo {
		lo, hi = hi, lo
	}

	eq("by sku", list(inventory.InventoryGridFilter{SKU: tag}), a, b, c, d, e)
	eq("by sku desc", list(inventory.InventoryGridFilter{SKU: tag, Desc: true}), e, d, c, b, a)
	eq("by on hand", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortOnHand}), d, c, b, e, a)
	eq("by reserved desc", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortReserved, Desc: true})[:1], a)
	eq("by available", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortAvailable}), d, c, b, e, a)
	eq("by status", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortStatus}), d, c, b, lo, hi)
	eq("by status desc", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortStatus, Desc: true}), hi, lo, b, c, d)
	eq("by product desc", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortProduct, Desc: true}), d, c, b, e, a)
	eq("by product", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortProduct}), a, e, b, c, d)
	eq("by variant", list(inventory.InventoryGridFilter{SKU: tag, Sort: inventory.SortVariant}), c, b, d, a, e)
	eq("backorder", list(inventory.InventoryGridFilter{SKU: tag, Status: inventory.StockStatusBackorder}), d)
	eq("out", list(inventory.InventoryGridFilter{SKU: tag, Status: inventory.StockStatusOut}), c)
	eq("low", list(inventory.InventoryGridFilter{SKU: tag, Status: inventory.StockStatusLow}), b)
	eq("in stock", list(inventory.InventoryGridFilter{SKU: tag, Status: inventory.StockStatusInStock}), a, e)
	eq("product or variant name", list(inventory.InventoryGridFilter{Product: "green", SKU: tag}), d)
	eq("product name", list(inventory.InventoryGridFilter{Product: "buoy " + tag}), b)
	eq("search", list(inventory.InventoryGridFilter{Search: "chain " + tag}), c)
	eq("literal %", list(inventory.InventoryGridFilter{SKU: "%" + tag}))
	eq("page", list(inventory.InventoryGridFilter{SKU: tag, Offset: 1, Limit: 2}), b, c)
	if n, _ := repo.CountInventoryGrid(ctx, inventory.InventoryGridFilter{SKU: tag, Offset: 3, Limit: 1}); n != 5 {
		t.Fatalf("count ignores paging: %d", n)
	}
	if _, err := repo.ListInventoryGrid(ctx, inventory.InventoryGridFilter{Limit: inventory.MaxStockBatchRows + 1}); err == nil {
		t.Fatal("limit over the cap must be refused")
	}
}

// PR-1972c: all or nothing; a stale on hand is a conflict naming the
// current number; held units are subtracted as in the single adjust.
func TestInventoryBatchRepo_WriteStockBatch(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureVariantsTable(t, db)
	repo, err := postgres.NewInventoryBatchRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tag := id.New()[:8]
	a := gridVariant(t, db, "Stock A "+tag, "SA-"+tag, "", catalog.TypeSimple, "")
	b := gridVariant(t, db, "Stock B "+tag, "SB-"+tag, "", catalog.TypeSimple, "")
	p := mustNewProduct(t, "Stock D "+tag, "stock-d-"+tag)
	p.Type = catalog.TypeBundle
	p.StockMode = catalog.StockModeDynamic
	products, _ := postgres.NewProductRepo(db)
	if err := products.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM products WHERE id = $1", p.ID) })
	variants, _ := postgres.NewVariantRepo(db)
	dv := mustNewVariant(t, p.ID, "SD-"+tag)
	if err := variants.Create(ctx, &dv); err != nil {
		t.Fatal(err)
	}
	setStockRow(t, db, a, 10)
	holdUnits(t, db, a, 4) // a: on hand 14
	setStockRow(t, db, b, 7)

	var refused *inventory.StockBatchRefusedError
	missing := id.New()
	_, err = repo.WriteStockBatch(ctx, []inventory.StockBatchRow{
		{VariantID: a, OnHand: 30, ExpectedOnHand: 14},
		{VariantID: dv.ID, OnHand: 1, ExpectedOnHand: 0},
		{VariantID: missing, OnHand: 1, ExpectedOnHand: 0},
	})
	if !errors.As(err, &refused) || len(refused.Rows) != 2 || refused.Conflict() ||
		refused.Rows[0] != (inventory.StockBatchRowError{VariantID: dv.ID, Message: catalog.DynamicBundleStockRejectedMessage}) ||
		refused.Rows[1] != (inventory.StockBatchRowError{VariantID: missing, Message: "variant not found"}) {
		t.Fatalf("refusal = %v %+v", err, refused)
	}

	// b's page showed 9, but it is 7 now: conflict, and a is not written either.
	_, err = repo.WriteStockBatch(ctx, []inventory.StockBatchRow{
		{VariantID: a, OnHand: 30, ExpectedOnHand: 14},
		{VariantID: b, OnHand: 20, ExpectedOnHand: 9},
	})
	if !errors.As(err, &refused) || !refused.Conflict() || len(refused.Rows) != 1 || refused.Rows[0].VariantID != b ||
		refused.Rows[0].CurrentOnHand == nil || *refused.Rows[0].CurrentOnHand != 7 {
		t.Fatalf("conflict = %v %+v", err, refused)
	}
	if stockQuantity(t, db, a) != 10 || stockQuantity(t, db, b) != 7 {
		t.Fatalf("a refused batch must write nothing: a=%d b=%d", stockQuantity(t, db, a), stockQuantity(t, db, b))
	}

	written, err := repo.WriteStockBatch(ctx, []inventory.StockBatchRow{
		{VariantID: a, OnHand: 30, ExpectedOnHand: 14},
		{VariantID: b, OnHand: 0, ExpectedOnHand: 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 || written[0].Set.VariantID != a || written[0].SKU != "SA-"+tag || written[0].ProductID == "" ||
		written[0].Set.Held != 4 || written[0].Set.Before != 10 || written[0].Set.Quantity != 26 {
		t.Fatalf("written = %+v", written)
	}
	if stockQuantity(t, db, a) != 26 || stockQuantity(t, db, b) != 0 {
		t.Fatalf("after save: a=%d (want 30 on hand - 4 held = 26) b=%d", stockQuantity(t, db, a), stockQuantity(t, db, b))
	}
}
