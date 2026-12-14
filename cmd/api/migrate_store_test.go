package main

import (
	"context"
	"io"
	"testing"

	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/pluginsdk/harness"
)

type storeRow struct {
	code, name, currency, country, language string
	isDefault                               bool
}

func listStores(t *testing.T, iso *harness.Isolated) []storeRow {
	t.Helper()
	rows, err := iso.DB.Query(`SELECT code, name, currency, country, language, is_default FROM stores ORDER BY code`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []storeRow
	for rows.Next() {
		var r storeRow
		if err := rows.Scan(&r.code, &r.name, &r.currency, &r.country, &r.language, &r.isDefault); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrateDatabase_EmptyDBCreatesOneDefaultStore(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{CoreMigrationsDir: "-"})
	log := logger.NewWithWriter(io.Discard, "error")
	ctx := context.Background()

	if err := migrateDatabase(ctx, &config.Config{}, log, iso.DB, "../../migrations"); err != nil {
		t.Fatalf("migrateDatabase: %v", err)
	}
	got := listStores(t, iso)
	want := storeRow{code: "default", name: "Sklep Domyslny", currency: "PLN", country: "PL", language: "pl", isDefault: true}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("stores after migrate = %+v, want [%+v]", got, want)
	}

	// A second run must not add another store.
	if err := migrateDatabase(ctx, &config.Config{}, log, iso.DB, "../../migrations"); err != nil {
		t.Fatalf("migrateDatabase (rerun): %v", err)
	}
	if got := listStores(t, iso); len(got) != 1 {
		t.Fatalf("stores after rerun = %+v, want 1", got)
	}
}

func TestMigrateDatabase_ExistingStoreLeftAlone(t *testing.T) {
	iso := harness.OpenIsolated(t, harness.IsolatedOptions{CoreMigrationsDir: "../../migrations"})
	log := logger.NewWithWriter(io.Discard, "error")

	if _, err := iso.DB.Exec(`INSERT INTO stores (id, code, name, currency, country, language, domain, is_default, created_at, updated_at)
		VALUES (gen_random_uuid(), 'main', 'Main', 'EUR', 'DE', 'de', '', FALSE, NOW(), NOW())`); err != nil {
		t.Fatal(err)
	}
	if err := migrateDatabase(context.Background(), &config.Config{}, log, iso.DB, "../../migrations"); err != nil {
		t.Fatalf("migrateDatabase: %v", err)
	}
	got := listStores(t, iso)
	want := storeRow{code: "main", name: "Main", currency: "EUR", country: "DE", language: "de", isDefault: false}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("stores after migrate = %+v, want [%+v]", got, want)
	}
}
