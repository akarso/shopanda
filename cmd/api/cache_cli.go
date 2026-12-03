package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	inredis "github.com/akarso/shopanda/internal/infrastructure/redis"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/db"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// newCacheAdminService opens a DB connection and the configured L2 cache.
// L1 stores are omitted: this CLI process does not hold the API's
// in-process catalog/nav caches.
func newCacheAdminService(cfg *config.Config, log logger.Logger) (svc *cacheApp.AdminService, conn *sql.DB, err error) {
	dsn := config.DatabaseDSN(cfg)
	conn, err = db.Open(dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("database: %w", err)
	}
	c, err := openConfiguredCache(cfg, log, conn)
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("cache: %w", err)
	}
	return cacheApp.NewAdminService(c, nil), conn, nil
}

// openConfiguredCache opens the storefront L2 cache. Postgres uses conn.
// Redis uses cache.redis.url or REDIS_URL and cache.redis.key_prefix, the
// same inputs as plugins/core/rediscache, without initializing other plugins.
// The caller owns conn and must not close it while the returned store is in use.
func openConfiguredCache(cfg *config.Config, log logger.Logger, conn *sql.DB) (cache.Cache, error) {
	if cfg == nil {
		return nil, fmt.Errorf("cache: nil config")
	}
	switch strings.TrimSpace(cfg.Cache.Driver) {
	case "", "postgres":
		return postgres.NewCacheStore(conn)
	case "redis":
		url := strings.TrimSpace(cfg.Cache.Redis.URL)
		if url == "" {
			url = strings.TrimSpace(os.Getenv("REDIS_URL"))
		}
		if url == "" {
			return nil, fmt.Errorf("redis cache: empty url (set cache.redis.url or REDIS_URL)")
		}
		return inredis.New(inredis.Config{
			URL:       url,
			KeyPrefix: cfg.Cache.Redis.KeyPrefix,
			Logger:    log,
		})
	default:
		return nil, fmt.Errorf("cache: unsupported driver %q", strings.TrimSpace(cfg.Cache.Driver))
	}
}

// closeConfiguredCache releases a store that owns its connection. Postgres
// shares conn and is left for the caller to close.
func closeConfiguredCache(c cache.Cache) {
	closer, ok := c.(interface{ Close() error })
	if !ok || closer == nil {
		return
	}
	_ = closer.Close()
}

// runCacheStats handles `app cache:stats [--json]`.
func runCacheStats(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	jsonOut := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		default:
			return fmt.Errorf("cache:stats: unknown argument %q (usage: cache:stats [--json])", arg)
		}
	}

	svc, conn, err := newCacheAdminService(cfg, log)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer func() { _ = svc.Close() }()

	snap, err := svc.Stats(context.Background())
	if err != nil {
		return fmt.Errorf("cache:stats: %w", err)
	}
	return formatCacheStats(w, snap, jsonOut)
}

func formatCacheStats(w io.Writer, snap cacheApp.Snapshot, jsonOut bool) error {
	if jsonOut {
		return writeJSON(w, snap)
	}
	ew := &errWriter{w: w}
	ew.printf("L2 backend:  %s\n", snap.L2.Backend)
	printL2Count := func(label string, n int64) {
		if snap.L2.Approximate {
			ew.printf("%s%d (approximate)\n", label, n)
			return
		}
		ew.printf("%s%d\n", label, n)
	}
	printL2Count("L2 keys:     ", snap.L2.Keys)
	if snap.L2.TagRows != nil {
		printL2Count("L2 tag rows: ", *snap.L2.TagRows)
	}
	if snap.L2.MemoryUsedBytes != nil {
		ew.printf("L2 memory:   %d bytes\n", *snap.L2.MemoryUsedBytes)
	}
	if len(snap.L1) == 0 {
		ew.printf("L1:          (none in this process — cache:stats is a standalone CLI; L1 lives in serve)\n")
	} else {
		for _, s := range snap.L1 {
			ew.printf("L1 %s: entries=%d hits=%d misses=%d\n", s.Name, s.Entries, s.Hits, s.Misses)
		}
	}
	return ew.err
}

const cacheClearUsage = "usage: cache:clear --prefix=<p> | --tag=<t> | --key=<k> | --all"

// runCacheClear handles `app cache:clear --prefix|--tag|--key|--all`.
func runCacheClear(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	req, err := parseCacheClearArgs(args)
	if err != nil {
		return err
	}

	svc, conn, err := newCacheAdminService(cfg, log)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer func() { _ = svc.Close() }()

	ctx := context.Background()
	result, clearErr := svc.Clear(ctx, req)
	details := map[string]interface{}{"mode": string(result.Mode)}
	if result.Target != "" {
		details["target"] = result.Target
	}
	if result.Deleted != nil {
		details["deleted"] = *result.Deleted
	}
	resourceID := result.Target
	if req.All {
		resourceID = "all"
	}
	auditCLIActionDetails(ctx, conn, log, adminApp.AuditCacheClear, "cache", resourceID, details, clearErr)
	if clearErr != nil {
		return fmt.Errorf("cache:clear: %w", clearErr)
	}
	return formatCacheClear(w, result)
}

func parseCacheClearArgs(args []string) (cacheApp.ClearRequest, error) {
	var req cacheApp.ClearRequest
	for _, arg := range args {
		switch {
		case arg == "--all":
			req.All = true
		case strings.HasPrefix(arg, "--prefix="):
			req.Prefix = strings.TrimPrefix(arg, "--prefix=")
		case strings.HasPrefix(arg, "--tag="):
			req.Tag = strings.TrimPrefix(arg, "--tag=")
		case strings.HasPrefix(arg, "--key="):
			req.Key = strings.TrimPrefix(arg, "--key=")
		default:
			return cacheApp.ClearRequest{}, fmt.Errorf("cache:clear: unknown argument %q (%s)", arg, cacheClearUsage)
		}
	}
	n := 0
	if req.All {
		n++
	}
	if strings.TrimSpace(req.Prefix) != "" {
		n++
	}
	if strings.TrimSpace(req.Tag) != "" {
		n++
	}
	if strings.TrimSpace(req.Key) != "" {
		n++
	}
	if n != 1 {
		return cacheApp.ClearRequest{}, fmt.Errorf("cache:clear: %s", cacheClearUsage)
	}
	return req, nil
}

func formatCacheClear(w io.Writer, result cacheApp.ClearResult) error {
	switch result.Mode {
	case cacheApp.ClearAll:
		n := int64(0)
		if result.Deleted != nil {
			n = *result.Deleted
		}
		return writeSuccessLinef(w, "Cleared all cache entries (%d deleted).\n", n)
	case cacheApp.ClearPrefix:
		return writeSuccessLinef(w, "Cleared cache prefix %s.\n", result.Target)
	case cacheApp.ClearTag:
		n := int64(0)
		if result.Deleted != nil {
			n = *result.Deleted
		}
		return writeSuccessLinef(w, "Cleared cache tag %s (%d deleted).\n", result.Target, n)
	case cacheApp.ClearKey:
		return writeSuccessLinef(w, "Cleared cache key %s.\n", result.Target)
	default:
		return writeSuccessLinef(w, "Cache clear completed.\n")
	}
}

const cachePurgeURLUsage = "usage: cache:purge-url <path>"

// runCachePurgeURL handles `app cache:purge-url <path>` (PR-1046).
func runCachePurgeURL(w io.Writer, cfg *config.Config, log logger.Logger, args []string) error {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("cache:purge-url: %s", cachePurgeURLUsage)
	}
	path := args[0]

	svc, conn, err := newCacheAdminService(cfg, log)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer func() { _ = svc.Close() }()

	ctx := context.Background()
	varies, err := loadCachePurgeStoreVaries(ctx, conn)
	if err != nil {
		return fmt.Errorf("cache:purge-url: %w", err)
	}
	result, purgeErr := svc.PurgeURL(ctx, path, varies)
	details := map[string]interface{}{
		"path":    result.Path,
		"deleted": result.Deleted,
		"keys":    len(result.Keys),
	}
	auditCLIActionDetails(ctx, conn, log, adminApp.AuditCachePurgeURL, "cache", result.Path, details, purgeErr)
	if purgeErr != nil {
		return fmt.Errorf("cache:purge-url: %w", purgeErr)
	}
	return writeSuccessLinef(w, "Purged %d FPC key(s) for %s.\n", result.Deleted, result.Path)
}

func loadCachePurgeStoreVaries(ctx context.Context, conn *sql.DB) ([]cacheApp.StoreVary, error) {
	repo, err := postgres.NewStoreRepo(conn)
	if err != nil {
		return nil, err
	}
	all, err := repo.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]cacheApp.StoreVary, 0, len(all))
	for _, st := range all {
		out = append(out, cacheApp.StoreVary{
			ID:       st.ID,
			Language: st.Language,
			Currency: st.Currency,
		})
	}
	return out, nil
}
