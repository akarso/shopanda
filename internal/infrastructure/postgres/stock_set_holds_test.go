package postgres_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	inventoryapp "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/extapi"
)

// PR-1950 (F22, D4): a number set by an admin or a stock sync means units
// not yet sold; the store subtracts the units held at that moment.

type heldStockFixture struct {
	db           *sql.DB
	variantID    string
	sku          string
	stock        *postgres.StockRepo
	reservations *postgres.ReservationRepo
	logs         *bytes.Buffer
}

func newHeldStockFixture(t *testing.T, initial int) *heldStockFixture {
	t.Helper()
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM reservations")
		db.Exec("DELETE FROM stock")
	})
	vid := seedVariant(t, db)
	var sku string
	if err := db.QueryRow(`SELECT sku FROM variants WHERE id = $1`, vid).Scan(&sku); err != nil {
		t.Fatalf("read sku: %v", err)
	}
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	resRepo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}
	seedStock(t, stockRepo, vid, initial)
	return &heldStockFixture{db: db, variantID: vid, sku: sku, stock: stockRepo, reservations: resRepo, logs: &bytes.Buffer{}}
}

func (f *heldStockFixture) reserve(t *testing.T, qty int, expiresAt time.Time) string {
	t.Helper()
	res, err := inventory.NewReservation(id.New(), f.variantID, qty, expiresAt)
	if err != nil {
		t.Fatalf("NewReservation: %v", err)
	}
	if err := f.reservations.Reserve(context.Background(), &res); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	return res.ID
}

func (f *heldStockFixture) quantity(t *testing.T) int {
	t.Helper()
	s, err := f.stock.GetStock(context.Background(), f.variantID)
	if err != nil {
		t.Fatalf("GetStock: %v", err)
	}
	return s.Quantity
}

func (f *heldStockFixture) adminSet(t *testing.T, qty int) adminInventoryItemJSON {
	t.Helper()
	variants, err := postgres.NewVariantRepo(f.db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	products, err := postgres.NewProductRepo(f.db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	h := admin.NewInventoryAdminHandlerWithAuditor(f.stock, variants, adminapp.NewAuditor(logger.New("error"))).
		WithProducts(products).
		WithTxStarter(f.db).
		WithLogger(logger.NewWithWriter(f.logs, "info"))
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/inventory/{variantId}", h.Adjust())
	body, _ := json.Marshal(map[string]int{"quantity": qty})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/inventory/"+f.variantID, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Adjust status = %d; body: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Item adminInventoryItemJSON `json:"item"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp.Data.Item
}

func (f *heldStockFixture) syncSet(t *testing.T, qty int) {
	t.Helper()
	variants, err := postgres.NewVariantRepo(f.db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	products, err := postgres.NewProductRepo(f.db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	svc := inventoryapp.NewStockSyncService(variants, f.stock).
		WithProducts(products).
		WithTxStarter(f.db).
		WithLogger(logger.NewWithWriter(f.logs, "info"))
	res, err := svc.UpsertBySKU(context.Background(), []extapi.StockLevelUpdate{{SKU: f.sku, Quantity: qty}})
	if err != nil {
		t.Fatalf("UpsertBySKU: %v", err)
	}
	if res.Updated != 1 {
		t.Fatalf("UpsertBySKU result = %+v, want 1 updated", res)
	}
}

type adminInventoryItemJSON struct {
	Quantity  int `json:"quantity"`
	Reserved  int `json:"reserved"`
	Available int `json:"available"`
}

func TestStockSetHolds_AdminSetSubtractsHeld(t *testing.T) {
	f := newHeldStockFixture(t, 10)
	resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))
	if got := f.quantity(t); got != 7 {
		t.Fatalf("after reserve quantity = %d, want 7", got)
	}

	item := f.adminSet(t, 10)
	if got := f.quantity(t); got != 7 {
		t.Fatalf("after admin set 10 quantity = %d, want 7", got)
	}
	if item.Quantity != 10 || item.Reserved != 3 || item.Available != 7 {
		t.Fatalf("admin item = %+v, want quantity 10 reserved 3 available 7", item)
	}

	if err := f.reservations.Release(context.Background(), resID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if got := f.quantity(t); got != 10 {
		t.Fatalf("after release quantity = %d, want 10", got)
	}
}

func TestStockSetHolds_SyncSetSubtractsHeld(t *testing.T) {
	f := newHeldStockFixture(t, 10)
	resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))

	f.syncSet(t, 10)
	if got := f.quantity(t); got != 7 {
		t.Fatalf("after sync set 10 quantity = %d, want 7", got)
	}
	if err := f.reservations.Release(context.Background(), resID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if got := f.quantity(t); got != 10 {
		t.Fatalf("after release quantity = %d, want 10", got)
	}
}

func TestStockSetHolds_BelowHeldStoresZeroAndWarns(t *testing.T) {
	for _, path := range []string{"admin", "sync"} {
		t.Run(path, func(t *testing.T) {
			f := newHeldStockFixture(t, 10)
			resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))

			if path == "admin" {
				f.adminSet(t, 2)
			} else {
				f.syncSet(t, 2)
			}
			if got := f.quantity(t); got != 0 {
				t.Fatalf("after set 2 with 3 held quantity = %d, want 0", got)
			}
			logs := f.logs.String()
			if !strings.Contains(logs, "inventory.set_below_held") ||
				!strings.Contains(logs, `"entered":2`) || !strings.Contains(logs, `"held":3`) {
				t.Fatalf("logs = %s, want inventory.set_below_held with entered 2 held 3", logs)
			}
			if err := f.reservations.Release(context.Background(), resID); err != nil {
				t.Fatalf("Release: %v", err)
			}
			if got := f.quantity(t); got != 3 {
				t.Fatalf("after release quantity = %d, want 3", got)
			}
		})
	}
}

func TestStockSetHolds_ExpiredActiveHoldCounts(t *testing.T) {
	f := newHeldStockFixture(t, 10)
	f.reserve(t, 3, time.Now().Add(-time.Minute))

	item := f.adminSet(t, 10)
	if got := f.quantity(t); got != 7 {
		t.Fatalf("after admin set 10 quantity = %d, want 7", got)
	}
	if item.Quantity != 10 || item.Reserved != 3 || item.Available != 7 {
		t.Fatalf("admin item = %+v, want quantity 10 reserved 3 available 7", item)
	}

	released, err := f.reservations.ReleaseExpiredBefore(context.Background(), time.Now())
	if err != nil {
		t.Fatalf("ReleaseExpiredBefore: %v", err)
	}
	if len(released) != 1 {
		t.Fatalf("released = %+v, want 1", released)
	}
	if got := f.quantity(t); got != 10 {
		t.Fatalf("after expiry release quantity = %d, want 10", got)
	}
}

func TestStockSetHolds_AdminListShowsHeld(t *testing.T) {
	f := newHeldStockFixture(t, 10)
	f.reserve(t, 3, time.Now().Add(15*time.Minute))

	item, err := f.stock.GetInventoryItem(context.Background(), f.variantID)
	if err != nil {
		t.Fatalf("GetInventoryItem: %v", err)
	}
	if item.Quantity != 10 || item.Reserved != 3 || item.Available() != 7 {
		t.Fatalf("item = quantity %d reserved %d available %d, want 10 3 7", item.Quantity, item.Reserved, item.Available())
	}
	items, err := f.stock.ListInventory(context.Background(), 0, 10, f.sku)
	if err != nil {
		t.Fatalf("ListInventory: %v", err)
	}
	if len(items) != 1 || items[0].Quantity != 10 || items[0].Reserved != 3 || items[0].Available() != 7 {
		t.Fatalf("list = %+v, want one row quantity 10 reserved 3 available 7", items)
	}
}

func TestStockRepo_SetStocksNetOfHolds_RequiresTransaction(t *testing.T) {
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	_, err = repo.SetStocksNetOfHolds(context.Background(), []inventory.StockEntry{{VariantID: "v1", Quantity: 1}})
	if err == nil || !strings.Contains(err.Error(), "transaction required") {
		t.Fatalf("err = %v, want transaction required", err)
	}
}

func TestStockRepo_SetStocksNetOfHolds_CreatesMissingRow(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM stock") })
	vid := seedVariant(t, db)
	repo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()
	sets, err := repo.WithTx(tx).(inventory.HeldStockWriter).SetStocksNetOfHolds(context.Background(),
		[]inventory.StockEntry{{VariantID: vid, Quantity: 4}})
	if err != nil {
		t.Fatalf("SetStocksNetOfHolds: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if len(sets) != 1 || sets[0].Before != 0 || sets[0].Held != 0 || sets[0].Quantity != 4 {
		t.Fatalf("sets = %+v, want one set 0 -> 4", sets)
	}
	got, err := repo.GetStock(context.Background(), vid)
	if err != nil || got.Quantity != 4 {
		t.Fatalf("GetStock = %+v, %v, want 4", got, err)
	}
}
