package postgres_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/seed"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// PR-1954: CSV import, the demo seed and the plugin catalog-seed port take a
// number of units not yet sold, like the admin and the stock sync (D4).
// CSV export writes stock plus held units so export → import round-trips.

func (f *heldStockFixture) exportStockCSV(t *testing.T) string {
	t.Helper()
	variants, err := postgres.NewVariantRepo(f.db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	var buf bytes.Buffer
	if _, err := exporter.NewStockExporter(f.stock, variants).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	return buf.String()
}

func (f *heldStockFixture) importStockCSV(t *testing.T, csv string) {
	t.Helper()
	variants, err := postgres.NewVariantRepo(f.db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	products, err := postgres.NewProductRepo(f.db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	res, err := importer.NewStockImporter(variants, f.stock).
		WithProducts(products).
		WithTxStarter(f.db).
		Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Updated != 1 || len(res.Errors) != 0 {
		t.Fatalf("Import result = %+v, want 1 updated", res)
	}
}

func (f *heldStockFixture) seedPort(t *testing.T) pluginsdk.CatalogSeedPort {
	t.Helper()
	products, err := postgres.NewProductRepo(f.db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	variants, err := postgres.NewVariantRepo(f.db)
	if err != nil {
		t.Fatalf("NewVariantRepo: %v", err)
	}
	prices, err := postgres.NewPriceRepo(f.db)
	if err != nil {
		t.Fatalf("NewPriceRepo: %v", err)
	}
	history, err := postgres.NewPriceHistoryRepo(f.db)
	if err != nil {
		t.Fatalf("NewPriceHistoryRepo: %v", err)
	}
	port, err := pluginsdk.NewCatalogSeedPort(products, variants, prices, history, f.stock, f.db)
	if err != nil {
		t.Fatalf("NewCatalogSeedPort: %v", err)
	}
	return port
}

func (f *heldStockFixture) releaseAndExpect(t *testing.T, resID string, want int) {
	t.Helper()
	if err := f.reservations.Release(context.Background(), resID); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if got := f.quantity(t); got != want {
		t.Errorf("after release quantity = %d, want %d", got, want)
	}
}

func TestStockCSV_ExportAddsHeldUnitsAndRoundTrips(t *testing.T) {
	f := newHeldStockFixture(t, 5)
	resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))

	out := f.exportStockCSV(t)
	if want := f.sku + ",5"; !strings.Contains(out, want) {
		t.Errorf("export = %q, want row %q", out, want)
	}

	f.importStockCSV(t, out)
	if got := f.quantity(t); got != 2 {
		t.Errorf("after import of export quantity = %d, want 2", got)
	}
	f.releaseAndExpect(t, resID, 5)
}

func TestStockCSV_ImportSubtractsHeldUnits(t *testing.T) {
	f := newHeldStockFixture(t, 5)
	resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))

	f.importStockCSV(t, "sku,quantity\n"+f.sku+",5\n")
	if got := f.quantity(t); got != 2 {
		t.Errorf("after import 5 quantity = %d, want 2", got)
	}
	f.releaseAndExpect(t, resID, 5)
}

func TestCatalogSeedPort_StockSubtractsHeldUnits(t *testing.T) {
	for _, path := range []string{"SetStock", "Import"} {
		t.Run(path, func(t *testing.T) {
			f := newHeldStockFixture(t, 5)
			resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))
			port := f.seedPort(t)
			ctx := context.Background()

			var err error
			if path == "SetStock" {
				err = port.SetStock(ctx, f.variantID, 5)
			} else {
				_, err = port.Import(ctx, pluginsdk.CatalogSeedBatch{
					Stock: []pluginsdk.CatalogStockSeed{{VariantID: f.variantID, Qty: 5}},
				})
			}
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if got := f.quantity(t); got != 2 {
				t.Errorf("after seed 5 quantity = %d, want 2", got)
			}
			f.releaseAndExpect(t, resID, 5)
		})
	}
}

func TestCatalogSeeder_StockSubtractsHeldUnits(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM reservations")
		db.Exec("DELETE FROM stock")
		db.Exec("DELETE FROM prices")
		db.Exec("DELETE FROM price_history")
		db.Exec("DELETE FROM categories WHERE slug IN ('electronics', 'clothing')")
	})
	ctx := context.Background()
	deps := seed.Deps{DB: db, Logger: logger.New("error")}
	seeder := &seed.CatalogSeeder{}
	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("first Seed: %v", err)
	}

	var vid string
	if err := db.QueryRow(`SELECT id FROM variants WHERE sku = 'TSHIRT-M'`).Scan(&vid); err != nil {
		t.Fatalf("find seeded variant: %v", err)
	}
	stockRepo, err := postgres.NewStockRepo(db)
	if err != nil {
		t.Fatalf("NewStockRepo: %v", err)
	}
	resRepo, err := postgres.NewReservationRepo(db)
	if err != nil {
		t.Fatalf("NewReservationRepo: %v", err)
	}
	f := &heldStockFixture{db: db, variantID: vid, sku: "TSHIRT-M", stock: stockRepo, reservations: resRepo}
	resID := f.reserve(t, 3, time.Now().Add(15*time.Minute))

	if err := seeder.Seed(ctx, deps); err != nil {
		t.Fatalf("second Seed: %v", err)
	}
	if got := f.quantity(t); got != 97 {
		t.Errorf("after re-seed 100 quantity = %d, want 97", got)
	}
	f.releaseAndExpect(t, resID, 100)
}
