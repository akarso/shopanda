package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

func setupConfigRepo(t *testing.T) *postgres.ConfigRepo {
	t.Helper()
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM config"); err != nil {
			t.Errorf("cleanup DELETE FROM config: %v", err)
		}
	})
	return postgres.NewConfigRepo(db)
}

func TestConfigRepo_SetAndGet(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, "tax.rate", 0.20); err != nil {
		t.Fatalf("Set: %v", err)
	}

	val, err := repo.Get(ctx, "tax.rate")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	// JSON numbers decode as float64.
	f, ok := val.(float64)
	if !ok {
		t.Fatalf("expected float64, got %T", val)
	}
	if f != 0.20 {
		t.Errorf("value = %v, want 0.2", f)
	}
}

func TestConfigRepo_GetMiss(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	val, err := repo.Get(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if val != nil {
		t.Errorf("expected nil, got %v", val)
	}
}

func TestConfigRepo_Upsert(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, "k1", "first"); err != nil {
		t.Fatalf("Set first: %v", err)
	}
	if err := repo.Set(ctx, "k1", "second"); err != nil {
		t.Fatalf("Set second: %v", err)
	}

	val, err := repo.Get(ctx, "k1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if val != "second" {
		t.Errorf("value = %v, want %q", val, "second")
	}
}

func TestConfigRepo_Delete(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, "k1", "value"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := repo.Delete(ctx, "k1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	val, err := repo.Get(ctx, "k1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if val != nil {
		t.Errorf("expected nil after delete, got %v", val)
	}
}

func TestConfigRepo_DeleteMissing(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Delete(ctx, "nope"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
}

func TestConfigRepo_All(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, "b.key", "bval"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := repo.Set(ctx, "a.key", "aval"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	entries, err := repo.All(ctx)
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	// Ordered by key.
	if entries[0].Key != "a.key" {
		t.Errorf("first key = %q, want %q", entries[0].Key, "a.key")
	}
	if entries[1].Key != "b.key" {
		t.Errorf("second key = %q, want %q", entries[1].Key, "b.key")
	}
}

func TestConfigRepo_AllEmpty(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	entries, err := repo.All(ctx)
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("entries = %d, want 0", len(entries))
	}
}

func TestConfigRepo_SetNilValue(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	if err := repo.Set(ctx, "k", nil); err == nil {
		t.Fatal("expected error for nil value")
	}
}

func TestConfigRepo_ComplexValue(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	complex := map[string]interface{}{
		"enabled": true,
		"rate":    9.99,
		"tags":    []interface{}{"a", "b"},
	}
	if err := repo.Set(ctx, "plugin.settings", complex); err != nil {
		t.Fatalf("Set: %v", err)
	}

	val, err := repo.Get(ctx, "plugin.settings")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	m, ok := val.(map[string]interface{})
	if !ok {
		t.Fatalf("expected map, got %T", val)
	}
	if m["enabled"] != true {
		t.Errorf("enabled = %v", m["enabled"])
	}
}

func TestConfigRepo_SetMany(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	err := repo.SetMany(ctx, map[string]interface{}{
		"mail.smtp.host": "smtp.example.com",
		"mail.smtp.port": 2525,
	})
	if err != nil {
		t.Fatalf("SetMany: %v", err)
	}

	host, err := repo.Get(ctx, "mail.smtp.host")
	if err != nil {
		t.Fatalf("Get host: %v", err)
	}
	if host != "smtp.example.com" {
		t.Fatalf("host = %v, want smtp.example.com", host)
	}
	port, err := repo.Get(ctx, "mail.smtp.port")
	if err != nil {
		t.Fatalf("Get port: %v", err)
	}
	if port != float64(2525) {
		t.Fatalf("port = %v, want 2525", port)
	}
}

func TestConfigRepo_SetMany_RollbackOnError(t *testing.T) {
	repo := setupConfigRepo(t)
	ctx := context.Background()

	err := repo.SetMany(ctx, map[string]interface{}{
		"a.key": "persist-me-not",
		"b.key": func() {},
	})
	if err == nil {
		t.Fatal("expected SetMany error")
	}

	val, getErr := repo.Get(ctx, "a.key")
	if getErr != nil {
		t.Fatalf("Get: %v", getErr)
	}
	if val != nil {
		t.Fatalf("value = %v, want nil after rollback", val)
	}
}

func TestMigration154_CopiesPromotionTimeZoneToLocale(t *testing.T) {
	repo := setupConfigRepo(t)
	db := testDB(t)
	ctx := context.Background()
	stmt, err := os.ReadFile("../../../migrations/154_copy_promotion_time_zone_to_locale.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	run := func() {
		t.Helper()
		if _, err := db.Exec(string(stmt)); err != nil {
			t.Fatalf("run migration: %v", err)
		}
	}
	get := func(key string) interface{} {
		t.Helper()
		v, err := repo.Get(ctx, key)
		if err != nil {
			t.Fatalf("Get %s: %v", key, err)
		}
		return v
	}

	// Nothing to copy.
	run()
	if v := get("locale.time_zone"); v != nil {
		t.Fatalf("locale.time_zone = %v, want unset", v)
	}

	if err := repo.Set(ctx, "marketing.promotions.time_zone", "America/New_York"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	run()
	if v := get("locale.time_zone"); v != "America/New_York" {
		t.Fatalf("locale.time_zone = %v, want America/New_York", v)
	}
	if v := get("marketing.promotions.time_zone"); v != "America/New_York" {
		t.Fatalf("old key = %v, want kept", v)
	}

	// A value already set under the new key wins; a re-run changes nothing.
	if err := repo.Set(ctx, "locale.time_zone", "Asia/Tokyo"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	run()
	if v := get("locale.time_zone"); v != "Asia/Tokyo" {
		t.Fatalf("locale.time_zone = %v, want Asia/Tokyo kept", v)
	}
}

// PR-1913g: migration 159 pins every existing store to "prices exclude
// tax", keeps a store's own value, and leaves stores created later unset
// (they read the default, on).
func TestMigration159_PinsExistingStoresTaxExclusive(t *testing.T) {
	repo := setupConfigRepo(t)
	db := testDB(t)
	ctx := context.Background()
	stmt, err := os.ReadFile("../../../migrations/159_pin_existing_stores_tax_exclusive.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	pinned, own, later := "tx-"+id.New()[:8], "tx-"+id.New()[:8], "tx-"+id.New()[:8]
	t.Cleanup(func() { db.Exec("DELETE FROM stores WHERE id IN ($1, $2, $3)", pinned, own, later) })
	for _, sid := range []string{pinned, own} {
		mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Tax test','PLN','PL')", sid)
	}
	if err := repo.Set(ctx, "store::"+own+"::tax.included", true); err != nil {
		t.Fatalf("Set: %v", err)
	}
	for i := 0; i < 2; i++ { // idempotent
		if _, err := db.Exec(string(stmt)); err != nil {
			t.Fatalf("run migration: %v", err)
		}
	}
	mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Tax test','PLN','PL')", later)

	for _, tc := range []struct {
		store string
		want  interface{}
	}{
		{pinned, false},
		{own, true},
		{later, nil},
	} {
		v, err := repo.Get(ctx, "store::"+tc.store+"::tax.included")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if v != tc.want {
			t.Fatalf("store %s tax.included = %v, want %v", tc.store, v, tc.want)
		}
	}
}
