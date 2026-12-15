package postgres_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

func cleanStoreCopyTables(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, "DELETE FROM config WHERE key LIKE 'store::%'")
	mustExec(t, db, "DELETE FROM tax_rates WHERE store_id <> ''")
	mustExec(t, db, "DELETE FROM checkout_method_settings")
	mustExec(t, db, "DELETE FROM email_templates")
	mustExec(t, db, "DELETE FROM store_site_identities")
	mustExec(t, db, "DELETE FROM store_tax_identifiers")
	mustExec(t, db, "DELETE FROM store_addresses")
	mustExec(t, db, "DELETE FROM store_identities")
	mustExec(t, db, "DELETE FROM stores")
}

func countRows(t *testing.T, db *sql.DB, q string, args ...interface{}) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

// seedCopySource stores a source store with one row in every per-store
// settings table, plus rows that must not be copied.
func seedCopySource(t *testing.T, db *sql.DB, repo *postgres.StoreRepo) (src, other store.Store) {
	t.Helper()
	ctx := context.Background()
	src = mustNewStore(t, "copy-src", "Copy Source")
	src.IsDefault = true
	if err := repo.Create(ctx, &src); err != nil {
		t.Fatalf("create source: %v", err)
	}
	other = mustNewStore(t, "copy-other", "Other")
	if err := repo.Create(ctx, &other); err != nil {
		t.Fatalf("create other: %v", err)
	}
	mustExec(t, db, `INSERT INTO store_identities (store_id, legal_name, phone, email_general) VALUES ($1, 'Acme Sp. z o.o.', '+48 1', 'info@acme.test')`, src.ID)
	mustExec(t, db, `INSERT INTO store_addresses (store_id, role, line1, city, postcode, country) VALUES ($1, 'general', 'Main 1', 'Kraków', '30-001', 'PL'), ($1, 'returns', 'Back 2', 'Kraków', '30-002', 'PL')`, src.ID)
	mustExec(t, db, `INSERT INTO store_tax_identifiers (store_id, type, value) VALUES ($1, 'vat_eu', 'PL1234567890')`, src.ID)
	mustExec(t, db, `INSERT INTO store_site_identities (store_id, title, tagline) VALUES ($1, 'Acme', 'Best')`, src.ID)
	mustExec(t, db, `INSERT INTO email_templates (id, store_id, name, locale, subject, body) VALUES ($1, $2, 'order_confirmation', 'pl', 'Dziękujemy', '<p>Hi</p>')`, id.New(), src.ID)
	mustExec(t, db, `INSERT INTO checkout_method_settings (kind, code, store_id, enabled, title, min_order_total) VALUES ('payment', 'bank_transfer', $1, true, 'Przelew', 1000)`, src.ID)
	mustExec(t, db, `INSERT INTO config (key, value) VALUES ('store::' || $1 || '::email.from', '"shop@acme.test"'), ('store::' || $2 || '::email.from', '"other@acme.test"')`, src.ID, other.ID)
	mustExec(t, db, `INSERT INTO tax_rates (id, country, class, store_id, rate) VALUES ($1, 'PL', 'reduced', $2, 800)`, id.New(), src.ID)
	return src, other
}

func TestStoreRepo_CopySettings(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanStoreCopyTables(t, db)
	t.Cleanup(func() { cleanStoreCopyTables(t, db) })

	repo, err := postgres.NewStoreRepo(db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	ctx := context.Background()
	src, _ := seedCopySource(t, db, repo)

	target, err := store.NewStore(id.New(), "copy-new", "Copy New", src.Currency, src.Country, src.Language, "")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := target.SetExtraLanguages([]string{"de"}); err != nil { // PR-2230
		t.Fatal(err)
	}
	if err := repo.CopySettings(ctx, src.ID, &target); err != nil {
		t.Fatalf("CopySettings: %v", err)
	}

	got, err := repo.FindByID(ctx, target.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v %v", got, err)
	}
	if got.Code != "copy-new" || got.IsDefault || got.Domain != "" || len(got.ExtraLanguages) != 1 || got.ExtraLanguages[0] != "de" {
		t.Fatalf("copied store = %+v", got)
	}

	for _, tc := range []struct {
		name string
		q    string
		want int
	}{
		{"identity", `SELECT count(*) FROM store_identities WHERE store_id = $1 AND legal_name = 'Acme Sp. z o.o.' AND email_general = 'info@acme.test'`, 1},
		{"addresses", `SELECT count(*) FROM store_addresses WHERE store_id = $1 AND city = 'Kraków'`, 2},
		{"tax identifiers", `SELECT count(*) FROM store_tax_identifiers WHERE store_id = $1 AND value = 'PL1234567890'`, 1},
		{"site identity", `SELECT count(*) FROM store_site_identities WHERE store_id = $1 AND title = 'Acme'`, 1},
		{"email templates", `SELECT count(*) FROM email_templates WHERE store_id = $1 AND name = 'order_confirmation' AND locale = 'pl'`, 1},
		{"checkout methods", `SELECT count(*) FROM checkout_method_settings WHERE store_id = $1 AND code = 'bank_transfer' AND min_order_total = 1000`, 1},
		{"store config", `SELECT count(*) FROM config WHERE key = 'store::' || $1 || '::email.from' AND value = '"shop@acme.test"'`, 1},
		{"tax rates not copied", `SELECT count(*) FROM tax_rates WHERE store_id = $1`, 0},
	} {
		if n := countRows(t, db, tc.q, target.ID); n != tc.want {
			t.Errorf("%s: %d rows, want %d", tc.name, n, tc.want)
		}
	}
	if n := countRows(t, db, `SELECT count(*) FROM config WHERE key LIKE 'store::%'`); n != 3 {
		t.Errorf("store config rows = %d, want 3 (other store's row not copied)", n)
	}
	// The source keeps its rows.
	if n := countRows(t, db, `SELECT count(*) FROM store_addresses WHERE store_id = $1`, src.ID); n != 2 {
		t.Errorf("source addresses = %d, want 2", n)
	}
}

func TestStoreRepo_CopySettings_ConflictLeavesNothing(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanStoreCopyTables(t, db)
	t.Cleanup(func() { cleanStoreCopyTables(t, db) })

	repo, err := postgres.NewStoreRepo(db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	ctx := context.Background()
	src, _ := seedCopySource(t, db, repo)

	dup, err := store.NewStore(id.New(), src.Code, "Dup", src.Currency, src.Country, src.Language, "")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	err = repo.CopySettings(ctx, src.ID, &dup)
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	if n := countRows(t, db, `SELECT count(*) FROM store_addresses WHERE store_id = $1`, dup.ID); n != 0 {
		t.Fatalf("addresses for failed copy = %d, want 0", n)
	}
	if n := countRows(t, db, `SELECT count(*) FROM stores`); n != 2 {
		t.Fatalf("stores = %d, want 2", n)
	}
}

func TestStoreRepo_CopySettings_UnknownSource(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	cleanStoreCopyTables(t, db)
	t.Cleanup(func() { cleanStoreCopyTables(t, db) })

	repo, err := postgres.NewStoreRepo(db)
	if err != nil {
		t.Fatalf("NewStoreRepo: %v", err)
	}
	target, err := store.NewStore(id.New(), "copy-x", "X", "EUR", "DE", "de", "")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	err = repo.CopySettings(context.Background(), id.New(), &target)
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
	if n := countRows(t, db, `SELECT count(*) FROM stores WHERE id = $1`, target.ID); n != 0 {
		t.Fatalf("store row for failed copy exists")
	}
}
