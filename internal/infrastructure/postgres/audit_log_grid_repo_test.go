package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// PR-1918i: every filter, Hide views, every sort both ways with its
// tie-break, paging, the count, the facets and the admin names.
func TestAuditLogRepo_Grid(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if _, err := db.Exec("DELETE FROM admin_audit_log"); err != nil {
		t.Fatalf("clean: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM admin_audit_log") })
	repo, err := postgres.NewAuditLogRepo(db)
	if err != nil {
		t.Fatalf("NewAuditLogRepo: %v", err)
	}
	ctx := context.Background()
	tag := strings.ReplaceAll(id.New()[:8], "-", "")
	zoe, bob, blank := id.New(), id.New(), id.New()
	gone := "ffffffff-ffff-4fff-bfff-ffffffffffff" // an admin since deleted
	for _, c := range []struct{ id, email, first, last string }{
		{zoe, "zoe-" + tag + "@ex.test", "Zoe", "Adams"},
		{bob, "bob-" + tag + "@ex.test", "Bob", "Brown"},
		{blank, "blank-" + tag + "@ex.test", "", ""},
	} {
		if _, err := db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, $3, $4)`, c.id, c.email, c.first, c.last); err != nil {
			t.Fatalf("insert customer: %v", err)
		}
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM customers WHERE id IN ($1, $2, $3)`, zoe, bob, blank) })

	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	label := map[string]string{}
	add := func(n, adminID, action, resType, resID, result string) {
		t.Helper()
		rec := admin.AuditLogRecord{ID: id.New(), AdminID: adminID, Action: action, ResourceType: resType, ResourceID: resID,
			Result: result, CreatedAt: base.Add(time.Duration(len(label)+1) * time.Hour)}
		if result == "error" {
			rec.ErrorMessage = "boom " + n
		}
		if err := repo.Insert(ctx, rec); err != nil {
			t.Fatalf("insert %s: %v", n, err)
		}
		label[rec.ID] = n
	}
	add("1", zoe, "product.update", "product", "p1", "success")
	add("2", bob, "order.read", "order", "o1", "success")
	add("3", "system", "cache.clear", "cache", "", "error")
	add("4", zoe, "price.update", "price", "p1", "error")
	add("5", bob, "cache.stats", "", "", "success")
	add("6", gone, "product.list", "product", "", "success")

	list := func(f admin.AuditLogFilter) string {
		t.Helper()
		paged := f.Limit != 0
		if !paged {
			f.Limit = 50
		}
		rows, err := repo.List(ctx, f)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		var b strings.Builder
		for _, r := range rows {
			b.WriteString(label[r.ID])
		}
		n, err := repo.CountAuditLog(ctx, f)
		if err != nil || (!paged && n != len(rows)) {
			t.Fatalf("CountAuditLog(%+v) = %d, %v; rows %d", f, n, err, len(rows))
		}
		return b.String()
	}
	eq := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	type F = admin.AuditLogFilter
	eq("default newest first", list(F{}), "654321")
	eq("created asc", list(F{Sort: admin.AuditSortCreatedAt}), "123456")
	eq("created desc", list(F{Sort: admin.AuditSortCreatedAt, Desc: true}), "654321")
	eq("action asc", list(F{Sort: admin.AuditSortAction}), "352461")
	eq("action desc", list(F{Sort: admin.AuditSortAction, Desc: true}), "164253")
	eq("result asc, newest first within", list(F{Sort: admin.AuditSortResult}), "436521")
	eq("result desc", list(F{Sort: admin.AuditSortResult, Desc: true}), "652143")
	eq("admin asc: email, else the stored id", list(F{Sort: admin.AuditSortAdmin}), "526341")
	eq("admin desc", list(F{Sort: admin.AuditSortAdmin, Desc: true}), "413652")
	eq("admin sort with a filter", list(F{Sort: admin.AuditSortAdmin, Result: "error"}), "34")
	eq("paging", list(F{Offset: 1, Limit: 2}), "54")
	if n, err := repo.CountAuditLog(ctx, F{Offset: 1, Limit: 2}); err != nil || n != 6 {
		t.Fatalf("count ignores paging: %d %v", n, err)
	}

	eq("admin by email, case ignored", list(F{Admin: "ZOE-" + tag}), "41")
	eq("admin by name", list(F{Admin: "bob br"}), "52")
	eq("admin by stored id", list(F{Admin: "syst"}), "3")
	eq("admin by stored id, case ignored", list(F{Admin: "SYST"}), "3")
	eq("admin by a deleted admin's id", list(F{Admin: "ffffffff"}), "6")
	eq("admin % is literal", list(F{Admin: "%"}), "")
	eq("admin _ is literal", list(F{Admin: "zoe_"}), "")
	eq("result error", list(F{Result: "error"}), "43")
	eq("result success", list(F{Result: "success"}), "6521")
	eq("hide views", list(F{ExcludeReads: true}), "431")
	eq("hide views and success", list(F{ExcludeReads: true, Result: "success"}), "1")
	eq("action", list(F{Action: "cache.clear"}), "3")
	eq("resource type", list(F{ResourceType: "product"}), "61")
	eq("resource id", list(F{ResourceID: "p1"}), "41")
	from, to := base.Add(2*time.Hour), base.Add(4*time.Hour)
	eq("from and to, both inclusive", list(F{From: &from, To: &to}), "432")

	facets, err := repo.ListAuditFacets(ctx, 50)
	if err != nil {
		t.Fatalf("ListAuditFacets: %v", err)
	}
	eq("actions", strings.Join(facets.Actions, " "), "cache.clear cache.stats order.read price.update product.list product.update")
	eq("resource types, blank left out", strings.Join(facets.ResourceTypes, " "), "cache order price product")
	if facets, err = repo.ListAuditFacets(ctx, 2); err != nil || strings.Join(facets.Actions, " ") != "cache.clear cache.stats" || strings.Join(facets.ResourceTypes, " ") != "cache order" {
		t.Fatalf("facets limit: %+v %v", facets, err)
	}
	if facets, err = repo.ListAuditFacets(ctx, 0); err != nil || facets.Actions == nil || len(facets.Actions) != 0 || len(facets.ResourceTypes) != 0 {
		t.Fatalf("facets limit 0: %+v %v", facets, err)
	}

	names, err := repo.AdminNames(ctx, []string{zoe, bob, "system", gone, zoe, blank, "1,2"})
	if err != nil {
		t.Fatalf("AdminNames: %v", err)
	}
	if len(names) != 3 || names[zoe] != (admin.AdminName{Name: "Zoe Adams", Email: "zoe-" + tag + "@ex.test"}) ||
		names[bob].Name != "Bob Brown" || names[blank] != (admin.AdminName{Name: "", Email: "blank-" + tag + "@ex.test"}) {
		t.Fatalf("names = %+v", names)
	}
	if names, err = repo.AdminNames(ctx, []string{"system", "", "x"}); err != nil || len(names) != 0 || names == nil {
		t.Fatalf("no UUIDs: %+v %v", names, err)
	}

	// Ties, an upper-case email, and actions that only end in a view word.
	carl := id.New()
	if _, err := db.Exec(`INSERT INTO customers (id, email, first_name, last_name) VALUES ($1, $2, 'Carl', 'Cole')`, carl, "Carl-"+tag+"@ex.test"); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM customers WHERE id = $1`, carl) })
	add("7", carl, "wishlist.unlist", "", "", "success")
	add("8", bob, "product.listing_update", "", "", "success")
	add("9", "system", "cache.clear", "", "", "success")
	eq("only a view word after the last dot is a view", list(F{ExcludeReads: true}), "987431")
	eq("action ties newest first", list(F{Sort: admin.AuditSortAction, Action: "cache.clear"}), "93")
	eq("admin sort ignores case", list(F{Sort: admin.AuditSortAdmin, Admin: "ex.test"}), "852741")
	tie := base.Add(20 * time.Hour)
	ids := []string{id.New(), id.New()}
	for i, v := range ids {
		if err := repo.Insert(ctx, admin.AuditLogRecord{ID: v, AdminID: "tie", Action: "tie.update", Result: "success", CreatedAt: tie}); err != nil {
			t.Fatalf("insert tie: %v", err)
		}
		label[v] = string(rune('a' + i))
	}
	lo, hi := "a", "b"
	if ids[1] < ids[0] {
		lo, hi = "b", "a"
	}
	eq("time ties by id, ascending", list(F{Sort: admin.AuditSortCreatedAt, Admin: "tie"}), lo+hi)
	eq("time ties by id, descending", list(F{Sort: admin.AuditSortCreatedAt, Desc: true, Admin: "tie"}), hi+lo)
	eq("default ties by id descending", list(F{Admin: "tie"}), hi+lo)
}
