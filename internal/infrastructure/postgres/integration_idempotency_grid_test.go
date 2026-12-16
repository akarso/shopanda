package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	domainintegration "github.com/akarso/shopanda/internal/domain/integration"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// TestIntegrationIdempotencyRepo_Grid covers the key filter and the created
// sort of the admin list (PR-1918g3).
func TestIntegrationIdempotencyRepo_Grid(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if _, err := db.Exec("DELETE FROM integration_idempotency"); err != nil {
		t.Fatalf("clean: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM integration_idempotency") })
	repo, err := postgres.NewIntegrationIdempotencyRepo(db)
	if err != nil {
		t.Fatalf("NewIntegrationIdempotencyRepo: %v", err)
	}
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	add := func(plugin, key string, created time.Time, completed bool) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO integration_idempotency
			(plugin_slug, idempotency_key, method, path, request_hash, completed, created_at, expires_at)
			VALUES ($1, $2, 'POST', '/hook', $3, $4, $5, $6)`,
			plugin, key, strings.Repeat("a", 64), completed, created, created.Add(24*time.Hour)); err != nil {
			t.Fatalf("insert %s/%s: %v", plugin, key, err)
		}
	}
	// Created in the order B, A, C; a1 and a2 tie on created time, with
	// their plugins in the other order from their keys.
	add("erp", "Order-B", base, true)
	add("erp", "order-a1", base.Add(time.Hour), false)
	add("crm", "order-a2", base.Add(time.Hour), true)
	add("erp", "ship_100%", base.Add(2*time.Hour), true)

	list := func(f domainintegration.IdempotencyListFilter) string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 10
		}
		rows, err := repo.List(ctx, f)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		keys := make([]string, 0, len(rows))
		for _, r := range rows {
			keys = append(keys, r.PluginSlug+"/"+r.IdempotencyKey)
		}
		return strings.Join(keys, " ")
	}
	eq := func(label, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %q, want %q", label, got, want)
		}
	}
	eq("newest first, ties by plugin then key descending", list(domainintegration.IdempotencyListFilter{}),
		"erp/ship_100% erp/order-a1 crm/order-a2 erp/Order-B")
	eq("oldest first, ties ascending", list(domainintegration.IdempotencyListFilter{Ascending: true}),
		"erp/Order-B crm/order-a2 erp/order-a1 erp/ship_100%")
	eq("paging", list(domainintegration.IdempotencyListFilter{Offset: 1, Limit: 2}), "erp/order-a1 crm/order-a2")
	eq("key contains, case ignored", list(domainintegration.IdempotencyListFilter{Key: "ORDER-"}),
		"erp/order-a1 crm/order-a2 erp/Order-B")
	eq("key and plugin", list(domainintegration.IdempotencyListFilter{Key: "order", PluginSlug: "erp"}), "erp/order-a1 erp/Order-B")
	completed := true
	eq("key and completed", list(domainintegration.IdempotencyListFilter{Key: "order-a", Completed: &completed}), "crm/order-a2")
	eq("% is literal", list(domainintegration.IdempotencyListFilter{Key: "100%"}), "erp/ship_100%")
	eq("% alone matches only a %", list(domainintegration.IdempotencyListFilter{Key: "%"}), "erp/ship_100%")
	eq("_ is literal", list(domainintegration.IdempotencyListFilter{Key: "_"}), "erp/ship_100%")
	eq("\\ is literal", list(domainintegration.IdempotencyListFilter{Key: `\`}), "")
	eq("no match", list(domainintegration.IdempotencyListFilter{Key: "nope"}), "")
}
