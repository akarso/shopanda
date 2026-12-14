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
	}
	for _, c := range dropped {
		if columnExists(t, db, c.table, c.column) {
			t.Errorf("%s.%s still exists", c.table, c.column)
		}
	}
	if !columnExists(t, db, "variants", "weight_grams") {
		t.Error("variants.weight_grams missing")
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
