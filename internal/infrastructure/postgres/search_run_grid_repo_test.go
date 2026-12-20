package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	domainsearch "github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// PR-1918g2: every sort both ways with ties by id; the id, scope and
// status filters; the count.
func TestSearchIndexRunRepo_Grid(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	db.Exec("DELETE FROM search_index_runs")
	t.Cleanup(func() { db.Exec("DELETE FROM search_index_runs") })
	repo, err := postgres.NewSearchIndexRunRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	add := func(id, scope, status string, started time.Time, finished *time.Time) {
		t.Helper()
		mustExec(t, db, `INSERT INTO search_index_runs (id, scope, scope_params, status, total_count, processed_count, started_at, finished_at, last_error)
			VALUES ($1, $2, '{"ids":["p1"]}', $3, 5, 3, $4, $5, 'boom')`, id, scope, status, started, finished)
	}
	at := func(h int) *time.Time { v := base.Add(time.Duration(h) * time.Hour); return &v }
	// Started, finished and status in different orders; c and d tie on
	// status.
	a := "a0000000-0000-4000-8000-00000000000a"
	b := "b0000000-0000-4000-8000-00000000000b"
	c := "c0000000-0000-4000-8000-00000000000c"
	d := "d0000000-0000-4000-8000-00000000000d"
	add(a, "all", "processing", base.Add(3*time.Hour), nil)
	add(b, "products", "failed", base, at(4))
	add(c, "products", "completed", base.Add(time.Hour), at(6))
	add(d, "all", "completed", base.Add(2*time.Hour), at(5))

	list := func(f domainsearch.RunGridFilter) string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		rows, err := repo.ListRunGrid(ctx, f)
		if err != nil {
			t.Fatalf("ListRunGrid(%+v): %v", f, err)
		}
		n, err := repo.CountRunGrid(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if f.Offset == 0 && n != len(rows) {
			t.Fatalf("CountRunGrid(%+v) = %d, rows %d", f, n, len(rows))
		}
		out := ""
		for _, r := range rows {
			out += r.ID[:1]
		}
		return out
	}
	eq := func(label, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %s, want %s", label, got, want)
		}
	}
	eq("default: newest first", list(domainsearch.RunGridFilter{}), "adcb")
	eq("default ignores Desc", list(domainsearch.RunGridFilter{Desc: true}), "adcb")
	eq("started asc", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortStartedAt}), "bcda")
	eq("started desc", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortStartedAt, Desc: true}), "adcb")
	eq("finished asc: processing last", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortFinishedAt}), "bdca")
	eq("finished desc: processing first", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortFinishedAt, Desc: true}), "acdb")
	eq("status asc", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortStatus}), "cdba")
	eq("status desc", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortStatus, Desc: true}), "abdc")
	eq("page", list(domainsearch.RunGridFilter{Sort: domainsearch.RunSortStatus, Offset: 1, Limit: 2}), "db")
	if n, err := repo.CountRunGrid(ctx, domainsearch.RunGridFilter{Offset: 1, Limit: 2}); err != nil || n != 4 {
		t.Fatalf("count ignores paging: %d %v", n, err)
	}
	eq("scope", list(domainsearch.RunGridFilter{Scope: "products"}), "cb")
	eq("status", list(domainsearch.RunGridFilter{Status: domainsearch.RunStatusCompleted}), "dc")
	eq("scope and status", list(domainsearch.RunGridFilter{Scope: "all", Status: domainsearch.RunStatusCompleted}), "d")
	eq("part of the id", list(domainsearch.RunGridFilter{ID: "000000c"}), "c")
	eq("upper case", list(domainsearch.RunGridFilter{ID: "000000C"}), "c")
	eq("a shared part", list(domainsearch.RunGridFilter{ID: "-4000-"}), "adcb")
	eq("whole id", list(domainsearch.RunGridFilter{ID: d}), "d")
	eq("LIKE wildcards are literal", list(domainsearch.RunGridFilter{ID: "_"}), "")
	eq("id and scope", list(domainsearch.RunGridFilter{ID: d, Scope: "products"}), "")
	add("E0000000-0000-4000-8000-00000000000E", "all", "completed", base, at(1))
	eq("an id stored in upper case", list(domainsearch.RunGridFilter{ID: "00000e"}), "E")

	rows, err := repo.ListRunGrid(ctx, domainsearch.RunGridFilter{ID: b, Limit: 1})
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	got := rows[0]
	if got.Scope != "products" || got.Status != domainsearch.RunStatusFailed || got.TotalCount != 5 || got.ProcessedCount != 3 || got.LastError != "boom" ||
		!got.StartedAt.Equal(base) || !got.FinishedAt.Equal(*at(4)) || strings.Join([]string{got.ScopeParams["ids"].([]interface{})[0].(string)}, "") != "p1" {
		t.Fatalf("row = %+v", got)
	}
	for _, f := range []domainsearch.RunGridFilter{{Limit: 0}, {Limit: 201}, {Limit: 5, Offset: -1}} {
		if _, err := repo.ListRunGrid(ctx, f); err == nil {
			t.Errorf("%+v: want error", f)
		}
	}
	// PR-2152: admin grids page up to 200.
	if _, err := repo.ListRunGrid(ctx, domainsearch.RunGridFilter{Limit: 200}); err != nil {
		t.Errorf("limit 200: %v", err)
	}
	if _, err := repo.ListRunGrid(ctx, domainsearch.RunGridFilter{Limit: 100}); err != nil {
		t.Fatalf("limit 100: %v", err)
	}
}
