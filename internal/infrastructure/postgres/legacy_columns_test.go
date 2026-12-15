package postgres_test

import (
	"database/sql"
	"testing"
)

// Columns kept for rolling deploys and dropped once the code that stopped
// reading them was promoted (Phase 21 Track F).
func TestMigrations_DropLegacyColumns(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	dropped := []struct{ table, column string }{
		{"variants", "weight"}, // PR-2145: weight_grams since PR-1992
		// PR-2146: free shipping is its own method (PR-2010); tiers are in grams (PR-2011).
		{"shipping_zones", "free_shipping_threshold"},
		{"shipping_zones", "free_shipping_currency"},
		{"shipping_rate_tiers", "min_weight"},
		{"shipping_rate_tiers", "max_weight"},
	}
	for _, c := range dropped {
		if columnExists(t, db, c.table, c.column) {
			t.Errorf("%s.%s still exists", c.table, c.column)
		}
	}
	kept := []struct{ table, column string }{
		{"variants", "weight_grams"},
		{"shipping_rate_tiers", "min_grams"},
		{"shipping_rate_tiers", "max_grams"},
	}
	for _, c := range kept {
		if !columnExists(t, db, c.table, c.column) {
			t.Errorf("%s.%s missing", c.table, c.column)
		}
	}
}

func columnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	var n int
	err := db.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column).Scan(&n)
	if err != nil {
		t.Fatalf("information_schema: %v", err)
	}
	return n > 0
}
