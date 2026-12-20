package redis_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	inredis "github.com/akarso/shopanda/internal/infrastructure/redis"
)

// PR-1906c2: key search under the store prefix, without the store's own
// index entries; the tag count.
func TestCacheStore_ListKeysAndCountTag(t *testing.T) {
	mr, store := setupRedisCache(t, "shop")
	ctx := context.Background()
	for _, k := range []string{"adm:b", "adm:a", "adm:B", "adm*x", "adm?y", "adm[z", "other:adm:"} {
		if err := store.Set(k, "v", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetWithTags(ctx, "adm:t", "v", time.Hour, "adm-tag"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWithTags(ctx, "x", "v", time.Hour, "adm-tag"); err != nil {
		t.Fatal(err)
	}
	mr.Set("adm:foreign", "not ours") // outside the store prefix
	mr.Set("shopadm:near", "v")       // the store prefix is "shop:"
	mr.Set("shop:__purge:p1", "x")    // a purge in flight

	list := func(prefix string, limit int) (string, bool) {
		t.Helper()
		keys, more, err := store.ListKeys(ctx, prefix, limit)
		if err != nil || keys == nil {
			t.Fatalf("ListKeys(%q): %v %v", prefix, keys, err)
		}
		return strings.Join(keys, ","), more
	}
	if got, more := list("adm:", 10); got != "adm:B,adm:a,adm:b,adm:t" || more {
		t.Fatalf("keys = %q %v", got, more)
	}
	if got, more := list("adm:", 2); got != "adm:B,adm:a" || !more {
		t.Fatalf("limit: %q %v", got, more)
	}
	if got, more := list("adm:", 4); got != "adm:B,adm:a,adm:b,adm:t" || more {
		t.Fatalf("exactly the limit, scan done: %q %v", got, more)
	}
	if got, _ := list("adm*", 10); got != "adm*x" {
		t.Fatalf("* is literal: %q", got)
	}
	if got, _ := list("adm?", 10); got != "adm?y" {
		t.Fatalf("? is literal: %q", got)
	}
	if got, _ := list("adm[", 10); got != "adm[z" {
		t.Fatalf("[ is literal: %q", got)
	}
	for _, p := range []string{"tag:", "__keytags:", "__purge:", "ta", "__"} {
		if got, _ := list(p, 10); got != "" {
			t.Fatalf("index entries are not listed (%q): %q", p, got)
		}
	}
	if got, more := list("", 100); got != "adm*x,adm:B,adm:a,adm:b,adm:t,adm?y,adm[z,other:adm:,x" || more {
		t.Fatalf("an empty prefix lists the store's own keys: %q %v", got, more)
	}
	if got, more := list("adm:", 0); got != "" || more {
		t.Fatalf("limit 0: %q %v", got, more)
	}

	n, approx, err := store.CountTag(ctx, " adm-tag ")
	if err != nil || n != 2 || !approx {
		t.Fatalf("CountTag = %d %v %v", n, approx, err)
	}
	mr.Del("shop:x") // expired or evicted: still a member
	if n, _, _ := store.CountTag(ctx, "adm-tag"); n != 2 {
		t.Fatalf("the set size counts gone members too: %d", n)
	}
	if n, approx, err := store.CountTag(ctx, " "); n != 0 || approx || err != nil {
		t.Fatalf("blank tag: %d %v %v", n, approx, err)
	}
	if n, _, err := store.CountTag(ctx, "missing"); n != 0 || err != nil {
		t.Fatalf("missing tag: %d %v", n, err)
	}

	bareMR, bare := setupRedisCache(t, "")
	bareMR.Set("adm:foreign", "v")
	bareMR.SAdd("tag:t", "adm:foreign")
	if _, _, err := bare.ListKeys(ctx, "", 10); err == nil {
		t.Fatal("an empty store prefix and an empty prefix must not scan everything")
	}
	if keys, _, err := bare.ListKeys(ctx, "adm:", 10); err != nil || len(keys) != 1 || keys[0] != "adm:foreign" {
		t.Fatalf("no store prefix: %v %v", keys, err)
	}
	mr.Close()
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, _, err := store.ListKeys(short, "adm:", 10); err == nil {
		t.Fatal("a scan error is returned")
	}
	if _, _, err := store.CountTag(short, "adm-tag"); err == nil {
		t.Fatal("a count error is returned")
	}
}

// Paging and the time limit need a real SCAN (miniredis answers in one
// page).
func TestCacheStore_ListKeysPagesAndTimeLimit_Redis(t *testing.T) {
	url := os.Getenv("SHOPANDA_TEST_REDIS_URL")
	if url == "" {
		t.Skip("SHOPANDA_TEST_REDIS_URL not set")
	}
	prefix := fmt.Sprintf("listkeys-%d", time.Now().UnixNano())
	store, err := inredis.New(inredis.Config{URL: url, KeyPrefix: prefix})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = store.FlushAll(ctx)
		_ = store.Close()
	})
	for i := 0; i < 3000; i++ {
		k := fmt.Sprintf("noise:%04d", i)
		if i%100 == 0 {
			k = fmt.Sprintf("want:%04d", i)
		}
		if err := store.Set(k, "v", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	keys, more, err := store.ListKeys(ctx, "want:", 50)
	if err != nil || len(keys) != 30 || more || keys[0] != "want:0000" || keys[29] != "want:2900" {
		t.Fatalf("every page is read: %d %v %v", len(keys), more, err)
	}
	keys, more, err = store.ListKeys(ctx, "want:", 30)
	if err != nil || len(keys) != 30 || more {
		t.Fatalf("exactly the limit: the scan goes on to look for one more: %d %v %v", len(keys), more, err)
	}
	keys, more, err = store.ListKeys(ctx, "want:", 10)
	if err != nil || len(keys) != 10 || !more {
		t.Fatalf("the limit stops the scan: %d %v %v", len(keys), more, err)
	}
	calls := 0
	base := time.Now()
	inredis.SetClock(store, func() time.Time {
		calls++
		if calls == 1 {
			return base
		}
		return base.Add(2 * time.Second)
	})
	keys, more, err = store.ListKeys(ctx, "want:", 50)
	if err != nil || !more || len(keys) >= 30 {
		t.Fatalf("the time limit stops the scan after a page: %d %v %v", len(keys), more, err)
	}
}
