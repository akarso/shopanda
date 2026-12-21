package postgres_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/infrastructure/postgres"
)

// PR-1906c2: key search, tag and prefix counts, and the pattern index.
func TestCacheStoreDB_AdminPorts(t *testing.T) {
	db, store := setupCacheStore(t)
	ctx := context.Background()
	if _, err := db.Exec("DELETE FROM cache_tags"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM cache"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"adm:b", "adm:a", "adm:B", "adm:a\x1fx", "adm%x", "adm_y", `adm\z`, "other:adm:"} {
		if err := store.Set(k, "v", time.Hour); err != nil {
			t.Fatalf("Set %q: %v", k, err)
		}
	}
	if err := store.Set("adm:forever", "v", 0); err != nil {
		t.Fatal(err)
	}
	stale, _ := json.Marshal("stale")
	if _, err := db.Exec(`INSERT INTO cache (key, value, expires_at) VALUES ('adm:old', $1, now() - interval '1 hour')`, stale); err != nil {
		t.Fatal(err)
	}

	list := func(prefix string, limit int) (string, bool) {
		t.Helper()
		keys, more, err := store.ListKeys(ctx, prefix, limit)
		if err != nil || keys == nil {
			t.Fatalf("ListKeys(%q): %v %v", prefix, keys, err)
		}
		return strings.Join(keys, ","), more
	}
	if got, more := list("adm:", 10); got != "adm:B,adm:a,adm:a\x1fx,adm:b,adm:forever" || more {
		t.Fatalf("byte order, expired left out: %q %v", got, more)
	}
	if got, more := list("adm:", 2); got != "adm:B,adm:a" || !more {
		t.Fatalf("limit: %q %v", got, more)
	}
	if got, more := list("adm:", 5); got != "adm:B,adm:a,adm:a\x1fx,adm:b,adm:forever" || more {
		t.Fatalf("exactly the limit: %q %v", got, more)
	}
	if got, _ := list("adm%", 10); got != "adm%x" {
		t.Fatalf("%% is literal: %q", got)
	}
	if got, _ := list("adm_", 10); got != "adm_y" {
		t.Fatalf("_ is literal: %q", got)
	}
	if got, _ := list(`adm\`, 10); got != `adm\z` {
		t.Fatalf("backslash is literal: %q", got)
	}
	if got, _ := list("ADM:", 10); got != "" {
		t.Fatalf("case counts: %q", got)
	}
	if got, more := list("adm:", 0); got != "" || more {
		t.Fatalf("limit 0: %q %v", got, more)
	}

	if err := store.SetWithTags(ctx, "adm:t1", "v", time.Hour, "adm-tag"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWithTags(ctx, "adm:t2", "v", time.Hour, "adm-tag", "other-tag"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cache_tags (tag, key) VALUES ('adm-tag', 'adm:gone'), ('adm-tag', 'adm:old')`); err != nil {
		t.Fatal(err)
	}
	n, approx, err := store.CountTag(ctx, "  adm-tag ")
	if err != nil || n != 3 || approx {
		t.Fatalf("CountTag = %d %v %v; want the rows that exist, expired included", n, approx, err)
	}
	if n, _, err := store.CountTag(ctx, " "); err != nil || n != 0 {
		t.Fatalf("blank tag: %d %v", n, err)
	}
	if n, _, err := store.CountTag(ctx, "missing"); err != nil || n != 0 {
		t.Fatalf("missing tag: %d %v", n, err)
	}
	deleted, err := store.DeleteByTag(ctx, "adm-tag")
	if err != nil || deleted != 3 {
		t.Fatalf("DeleteByTag = %d %v; the count said 3", deleted, err)
	}

	count := func(prefix string, limit int64) int64 {
		t.Helper()
		n, err := store.CountPrefix(ctx, prefix, limit)
		if err != nil {
			t.Fatalf("CountPrefix(%q): %v", prefix, err)
		}
		return n
	}
	if got := count("adm:", 100); got != 5 {
		t.Fatalf("prefix count = %d", got)
	}
	if got := count("adm:", 3); got != 3 {
		t.Fatalf("capped count = %d", got)
	}
	if got := count("adm%", 100) + count("adm_", 100); got != 2 {
		t.Fatalf("literal prefix counts = %d", got)
	}
	if _, err := db.Exec(`INSERT INTO cache (key, value, expires_at) VALUES ('adm:old', $1, now() - interval '1 hour')`, stale); err != nil {
		t.Fatal(err)
	}
	before := count("adm:", 100)
	if err := store.DeleteByPrefix(ctx, "adm:"); err != nil {
		t.Fatal(err)
	}
	if before != 6 || count("adm:", 100) != 0 {
		t.Fatalf("the prefix count (%d) is what DeleteByPrefix removes, expired rows included", before)
	}

	// The index serves the prefix search and its order.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off"); err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	// The store's own query: the planner treats the column's collation as
	// non-C even where libc sorts like C (Alpine), so ORDER BY key alone
	// would add a Sort here.
	rows, err := tx.Query("EXPLAIN "+postgres.ListKeysSQL, "adm:%", 51)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var line string
		_ = rows.Scan(&line)
		plan.WriteString(line + "\n")
	}
	rows.Close()
	if !strings.Contains(plan.String(), "idx_cache_key_pattern") || strings.Contains(plan.String(), "Sort") {
		t.Fatalf("plan:\n%s", plan.String())
	}
}
