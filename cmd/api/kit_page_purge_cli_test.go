package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type kitPageFieldLogger struct {
	infos []kitPageLog
	warns []kitPageLog
}

type kitPageLog struct {
	event  string
	fields map[string]interface{}
}

func (l *kitPageFieldLogger) Info(event string, fields map[string]interface{}) {
	l.infos = append(l.infos, kitPageLog{event, fields})
}
func (l *kitPageFieldLogger) Warn(event string, fields map[string]interface{}) {
	l.warns = append(l.warns, kitPageLog{event, fields})
}
func (l *kitPageFieldLogger) Error(string, error, map[string]interface{}) {}

type kitPageFakeCache struct {
	tagErrs map[string]error
	tags    []string
	closed  bool
}

func (c *kitPageFakeCache) Get(string, any) (bool, error)                    { return false, nil }
func (c *kitPageFakeCache) Set(string, any, time.Duration) error             { return nil }
func (c *kitPageFakeCache) Incr(string, int64, time.Duration) (int64, error) { return 0, nil }
func (c *kitPageFakeCache) CompareAndSubtract(string, int64) (int64, error)  { return 0, nil }
func (c *kitPageFakeCache) Delete(string) error                              { return nil }
func (c *kitPageFakeCache) DeleteByPrefix(context.Context, string) error     { return nil }
func (c *kitPageFakeCache) DeleteByTag(_ context.Context, tag string) (int64, error) {
	c.tags = append(c.tags, tag)
	if err := c.tagErrs[tag]; err != nil {
		return 0, err
	}
	return 1, nil
}
func (c *kitPageFakeCache) SetWithTags(context.Context, string, any, time.Duration, ...string) error {
	return nil
}
func (c *kitPageFakeCache) FlushAll(context.Context) (int64, error) { return 0, nil }
func (c *kitPageFakeCache) Stats(context.Context) (cache.Stats, error) {
	return cache.Stats{}, nil
}
func (c *kitPageFakeCache) Close() error {
	c.closed = true
	return nil
}

func TestKitPagePurgeTimeout_ScalesAndCaps(t *testing.T) {
	if kitPagePurgeTimeout(0) != 10*time.Second {
		t.Fatalf("zero parents = %s", kitPagePurgeTimeout(0))
	}
	if kitPagePurgeTimeout(3) != 10*time.Second+300*time.Millisecond {
		t.Fatalf("three parents = %s", kitPagePurgeTimeout(3))
	}
	if kitPagePurgeTimeout(1_000_000) != 5*time.Minute {
		t.Fatalf("cap = %s", kitPagePurgeTimeout(1_000_000))
	}
}

func TestApplyKitPagePurge_CompletionFields(t *testing.T) {
	stubIOOpenDB(t)
	prev := openKitPageCache
	t.Cleanup(func() { openKitPageCache = prev })

	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(inPath, []byte("parent_slug,component_slug,quantity,required\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	origArgs := append([]string(nil), os.Args...)
	t.Cleanup(func() { os.Args = origArgs })
	os.Args = []string{"app", "import:bundle-components", inPath}

	cfg := &config.Config{}
	parents := []string{"kit-1"}

	t.Run("skipped", func(t *testing.T) {
		openKitPageCache = func(*config.Config, logger.Logger, *sql.DB) (cache.Cache, error) {
			return nil, errors.New("redis down")
		}
		log := &kitPageFieldLogger{}
		err := runIOCommand(cfg, log, bundleComponentIOOpts(inPath), func(ctx context.Context, conn *sql.DB, _ *os.File, _ ioRegs) (*ioOutcome, error) {
			outcome := &ioOutcome{Fields: map[string]interface{}{}}
			return outcome, fillKitPagePurge(ctx, log, cfg, conn, parents, outcome)
		})
		if err == nil || log.completeField("cache_status") != "skipped" || log.completeField("cache_purged") != 0 {
			t.Fatalf("err=%v complete=%v", err, log.infos)
		}
	})

	t.Run("purged", func(t *testing.T) {
		fake := &kitPageFakeCache{}
		openKitPageCache = func(*config.Config, logger.Logger, *sql.DB) (cache.Cache, error) {
			return fake, nil
		}
		log := &kitPageFieldLogger{}
		err := runIOCommand(cfg, log, bundleComponentIOOpts(inPath), func(ctx context.Context, conn *sql.DB, _ *os.File, _ ioRegs) (*ioOutcome, error) {
			outcome := &ioOutcome{Fields: map[string]interface{}{}}
			return outcome, fillKitPagePurge(ctx, log, cfg, conn, parents, outcome)
		})
		if err != nil {
			t.Fatal(err)
		}
		if log.completeField("cache_status") != "purged" || log.completeField("cache_purged") != 1 {
			t.Fatalf("complete=%v", log.infos)
		}
		if len(fake.tags) != 2 || fake.tags[0] != cacheApp.ProductTag("kit-1") || fake.tags[1] != cacheApp.ListingTag() {
			t.Fatalf("tags=%v", fake.tags)
		}
		if !fake.closed {
			t.Fatal("redis-style cache was not closed")
		}
	})

	t.Run("listing warning", func(t *testing.T) {
		fake := &kitPageFakeCache{tagErrs: map[string]error{cacheApp.ListingTag(): errors.New("listing down")}}
		openKitPageCache = func(*config.Config, logger.Logger, *sql.DB) (cache.Cache, error) {
			return fake, nil
		}
		log := &kitPageFieldLogger{}
		err := runIOCommand(cfg, log, bundleComponentIOOpts(inPath), func(ctx context.Context, conn *sql.DB, _ *os.File, _ ioRegs) (*ioOutcome, error) {
			outcome := &ioOutcome{Fields: map[string]interface{}{}}
			return outcome, fillKitPagePurge(ctx, log, cfg, conn, parents, outcome)
		})
		if err != nil {
			t.Fatal(err)
		}
		if log.completeField("cache_status") != "purged" {
			t.Fatalf("complete=%v", log.infos)
		}
		if len(log.warns) != 1 || log.warns[0].event != "import.bundle_components.cache_listing" {
			t.Fatalf("warns=%v", log.warns)
		}
		if fake.tags[0] != cacheApp.ProductTag("kit-1") {
			t.Fatalf("tags=%v", fake.tags)
		}
	})
}

func bundleComponentIOOpts(path string) ioCommandOpts {
	return ioCommandOpts{
		Kind:          ioImport,
		Path:          path,
		StartEvent:    "import.bundle_components.start",
		CompleteEvent: "import.bundle_components.complete",
		RowErrorEvent: "import.bundle_components.row_error",
	}
}

func (l *kitPageFieldLogger) completeField(key string) any {
	for _, info := range l.infos {
		if info.event == "import.bundle_components.complete" {
			return info.fields[key]
		}
	}
	return nil
}
