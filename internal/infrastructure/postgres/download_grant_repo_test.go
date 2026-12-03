package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	downloadapp "github.com/akarso/shopanda/internal/application/download"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	adminhttp "github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

func ensureDownloadGrantsTable(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM download_grants")
		mustExec(t, db, "DELETE FROM downloadable_grant_settings")
	})
}

func TestDownloadGrantRepo_Migration105Applied(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)

	var rel sql.NullString
	if err := db.QueryRow(`SELECT to_regclass($1)::text`, "public.download_grants").Scan(&rel); err != nil {
		t.Fatalf("to_regclass: %v", err)
	}
	if !rel.Valid || rel.String != "download_grants" {
		t.Fatalf("download_grants missing (migration 105 not applied): %v", rel)
	}
	if err := db.QueryRow(`SELECT to_regclass($1)::text`, "public.downloadable_grant_settings").Scan(&rel); err != nil {
		t.Fatalf("to_regclass settings: %v", err)
	}
	if !rel.Valid || rel.String != "downloadable_grant_settings" {
		t.Fatalf("downloadable_grant_settings missing: %v", rel)
	}
}

func TestDownloadGrantRepo_InsertFindUpdateCount(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := context.Background()
	asset, err := media.NewAsset(id.New(), "files/ebook.pdf", "ebook.pdf", "application/pdf", 1024)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := assetRepo.Save(ctx, &asset); err != nil {
		t.Fatalf("Save asset: %v", err)
	}

	orderItemID := download.OrderItemID(id.New(), "var-1")
	expires := time.Now().UTC().Add(48 * time.Hour)
	g, err := download.NewDownloadGrant(id.New(), orderItemID, "cust-1", asset.ID, expires, 3)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}
	if err := repo.Insert(ctx, g); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := repo.FindByID(ctx, g.ID)
	if err != nil || got == nil || got.AssetID != asset.ID || got.CustomerID != "cust-1" {
		t.Fatalf("FindByID = %+v %v", got, err)
	}
	byPair, err := repo.FindByOrderItemAndAsset(ctx, orderItemID, asset.ID)
	if err != nil || byPair == nil || byPair.ID != g.ID {
		t.Fatalf("FindByOrderItemAndAsset = %+v %v", byPair, err)
	}

	dup, err := download.NewDownloadGrant(id.New(), orderItemID, "cust-1", asset.ID, expires, 3)
	if err != nil {
		t.Fatalf("NewDownloadGrant dup: %v", err)
	}
	err = repo.Insert(ctx, dup)
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("duplicate insert = %v, want conflict", err)
	}

	if err := repo.UpdateCount(ctx, g.ID, 1, 0); err != nil {
		t.Fatalf("UpdateCount: %v", err)
	}
	if err := repo.UpdateCount(ctx, g.ID, 2, 0); !errors.Is(err, download.ErrCountConflict) {
		t.Fatalf("stale UpdateCount = %v", err)
	}

	got, _ = repo.FindByID(ctx, g.ID)
	got.DownloadCount = 1
	if err := got.Revoke(time.Now().UTC()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update revoke: %v", err)
	}

	list, err := repo.ListByCustomerID(ctx, "cust-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListByCustomerID = %d %v", len(list), err)
	}
	byItem, err := repo.ListByOrderItemID(ctx, orderItemID)
	if err != nil || len(byItem) != 1 {
		t.Fatalf("ListByOrderItemID = %d %v", len(byItem), err)
	}
}

func TestDownloadGrantRepo_WithTx_RollbackInvisible(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := context.Background()
	asset, err := media.NewAsset(id.New(), "files/tx.pdf", "tx.pdf", "application/pdf", 10)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := assetRepo.Save(ctx, &asset); err != nil {
		t.Fatalf("Save asset: %v", err)
	}
	g, err := download.NewDownloadGrant(id.New(), download.OrderItemID(id.New(), "v"), "c", asset.ID, time.Now().UTC().Add(time.Hour), 1)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := repo.WithTx(tx).Insert(ctx, g); err != nil {
		t.Fatalf("Insert in tx: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	got, err := repo.FindByID(ctx, g.ID)
	if err != nil || got != nil {
		t.Fatalf("rolled-back insert visible: %+v %v", got, err)
	}
}

func TestDownloadGrantRepo_InsertConflictDoesNotAbortTx(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := context.Background()
	asset, err := media.NewAsset(id.New(), "files/conflict.pdf", "conflict.pdf", "application/pdf", 10)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := assetRepo.Save(ctx, &asset); err != nil {
		t.Fatalf("Save asset: %v", err)
	}
	orderItemID := download.OrderItemID(id.New(), "var-conflict")
	expires := time.Now().UTC().Add(time.Hour)
	first, err := download.NewDownloadGrant(id.New(), orderItemID, "c", asset.ID, expires, 1)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}
	if err := repo.Insert(ctx, first); err != nil {
		t.Fatalf("first Insert: %v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer tx.Rollback()
	txRepo := repo.WithTx(tx)
	dup, err := download.NewDownloadGrant(id.New(), orderItemID, "c", asset.ID, expires, 1)
	if err != nil {
		t.Fatalf("NewDownloadGrant dup: %v", err)
	}
	err = txRepo.Insert(ctx, dup)
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("dup Insert = %v, want conflict", err)
	}
	// TX must remain usable after conflict (ON CONFLICT DO NOTHING).
	got, err := txRepo.FindByOrderItemAndAsset(ctx, orderItemID, asset.ID)
	if err != nil || got == nil || got.ID != first.ID {
		t.Fatalf("reload after conflict = %+v %v", got, err)
	}
}

func TestDownloadGrantRepo_UpdateCountRejectsExpired_DeleteExpiredOrRevoked(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := context.Background()
	asset, err := media.NewAsset(id.New(), "files/purge.pdf", "purge.pdf", "application/pdf", 10)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := assetRepo.Save(ctx, &asset); err != nil {
		t.Fatalf("Save asset: %v", err)
	}
	g, err := download.NewDownloadGrant(id.New(), download.OrderItemID(id.New(), "v"), "c", asset.ID, time.Now().UTC().Add(time.Hour), 3)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}
	if err := repo.Insert(ctx, g); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := repo.UpdateCount(ctx, g.ID, 1, 0); err != nil {
		t.Fatalf("UpdateCount live: %v", err)
	}
	got, _ := repo.FindByID(ctx, g.ID)
	if err := got.Revoke(time.Now().UTC()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update revoke: %v", err)
	}
	if err := repo.UpdateCount(ctx, g.ID, 2, 1); !errors.Is(err, download.ErrCountConflict) {
		t.Fatalf("UpdateCount after revoke = %v, want ErrCountConflict", err)
	}
	n, err := repo.CountByAssetID(ctx, asset.ID)
	if err != nil || n != 0 {
		t.Fatalf("live count = %d %v, want 0", n, err)
	}
	deleted, err := repo.DeleteExpiredOrRevokedByAssetID(ctx, asset.ID)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteExpiredOrRevoked = %d %v, want 1", deleted, err)
	}
	got, err = repo.FindByID(ctx, g.ID)
	if err != nil || got != nil {
		t.Fatalf("grant should be purged: %+v %v", got, err)
	}
}

func TestDownloadGrantRepo_ClaimDownload(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := context.Background()
	asset, err := media.NewAsset(id.New(), "private/downloads/claim/ebook.pdf", "ebook.pdf", "application/pdf", 1024)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := assetRepo.Save(ctx, &asset); err != nil {
		t.Fatalf("Save asset: %v", err)
	}

	expires := time.Now().UTC().Add(48 * time.Hour)
	g, err := download.NewDownloadGrant(id.New(), download.OrderItemID(id.New(), "var-1"), "owner-1", asset.ID, expires, 3)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}
	if err := repo.Insert(ctx, g); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	claimed, err := repo.ClaimDownload(ctx, g.ID, "owner-1")
	if err != nil {
		t.Fatalf("ClaimDownload owner: %v", err)
	}
	if claimed == nil || claimed.DownloadCount != 1 {
		t.Fatalf("claimed = %+v, want count 1", claimed)
	}

	_, err = repo.ClaimDownload(ctx, g.ID, "other-customer")
	if !errors.Is(err, download.ErrCountConflict) {
		t.Fatalf("wrong customer = %v, want ErrCountConflict", err)
	}
	got, _ := repo.FindByID(ctx, g.ID)
	if got == nil || got.DownloadCount != 1 {
		t.Fatalf("count after wrong customer = %+v", got)
	}

	// Exhaust remaining slots then claim must conflict.
	if _, err := repo.ClaimDownload(ctx, g.ID, "owner-1"); err != nil {
		t.Fatalf("claim 2: %v", err)
	}
	if _, err := repo.ClaimDownload(ctx, g.ID, "owner-1"); err != nil {
		t.Fatalf("claim 3: %v", err)
	}
	_, err = repo.ClaimDownload(ctx, g.ID, "owner-1")
	if !errors.Is(err, download.ErrCountConflict) {
		t.Fatalf("exhausted = %v, want ErrCountConflict", err)
	}

	// Expired grant: insert fresh with past expiry.
	expired, err := download.NewDownloadGrant(id.New(), download.OrderItemID(id.New(), "var-2"), "owner-1", asset.ID, time.Now().UTC().Add(-time.Minute), 5)
	if err != nil {
		t.Fatalf("NewDownloadGrant expired: %v", err)
	}
	if err := repo.Insert(ctx, expired); err != nil {
		t.Fatalf("Insert expired: %v", err)
	}
	_, err = repo.ClaimDownload(ctx, expired.ID, "owner-1")
	if !errors.Is(err, download.ErrCountConflict) {
		t.Fatalf("expired claim = %v, want ErrCountConflict", err)
	}

	// Concurrent claims stop at download_limit.
	limit := 5
	conc, err := download.NewDownloadGrant(id.New(), download.OrderItemID(id.New(), "var-3"), "owner-1", asset.ID, expires, limit)
	if err != nil {
		t.Fatalf("NewDownloadGrant concurrent: %v", err)
	}
	if err := repo.Insert(ctx, conc); err != nil {
		t.Fatalf("Insert concurrent: %v", err)
	}
	var (
		wg      sync.WaitGroup
		okCount atomic.Int64
	)
	workers := 20
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if _, err := repo.ClaimDownload(ctx, conc.ID, "owner-1"); err == nil {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := okCount.Load(); got != int64(limit) {
		t.Fatalf("concurrent successes = %d, want %d", got, limit)
	}
	final, err := repo.FindByID(ctx, conc.ID)
	if err != nil || final == nil || final.DownloadCount != limit {
		t.Fatalf("final count = %+v %v, want %d", final, err, limit)
	}
}

func TestDownloadableGrantSettingsRepo_UpsertFindRemove(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)

	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	ctx := context.Background()
	p := mustNewProduct(t, "DL Settings", "dl-settings")
	p.Type = catalog.TypeDownloadable
	if err := productRepo.Create(ctx, &p); err != nil {
		t.Fatalf("Create product: %v", err)
	}

	days := 14
	limit := 7
	s := &download.GrantSettings{ProductID: p.ID, ExpiryDays: &days, DownloadLimit: &limit}
	if err := settingsRepo.Upsert(ctx, s); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	got, err := settingsRepo.FindByProductID(ctx, p.ID)
	if err != nil || got == nil || got.ExpiryDays == nil || *got.ExpiryDays != 14 || got.DownloadLimit == nil || *got.DownloadLimit != 7 {
		t.Fatalf("Find = %+v %v", got, err)
	}
	if err := settingsRepo.Remove(ctx, p.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	got, err = settingsRepo.FindByProductID(ctx, p.ID)
	if err != nil || got != nil {
		t.Fatalf("after remove = %+v %v", got, err)
	}
}

func TestDownloadableGrantSettingsRepo_ListDownloadable(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	active := mustNewProduct(t, "Active Book", "grant-list-active")
	active.Type = catalog.TypeDownloadable
	active.Status = catalog.StatusActive
	draft := mustNewProduct(t, "Draft Book", "grant-list-draft")
	draft.Type = catalog.TypeDownloadable
	plain := mustNewProduct(t, "Card", "grant-list-card")
	plain.Type = catalog.TypeSimple
	plain.Status = catalog.StatusActive
	none := mustNewProduct(t, "Bare Book", "grant-list-bare")
	none.Type = catalog.TypeDownloadable
	none.Status = catalog.StatusActive
	for _, p := range []*catalog.Product{&active, &draft, &plain, &none} {
		if err := productRepo.Create(ctx, p); err != nil {
			t.Fatalf("Create %s: %v", p.Slug, err)
		}
	}
	days := 3
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: active.ID, ExpiryDays: &days}); err != nil {
		t.Fatalf("Upsert active: %v", err)
	}
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: draft.ID, DownloadLimit: &days}); err != nil {
		t.Fatalf("Upsert draft: %v", err)
	}
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: plain.ID, ExpiryDays: &days}); err != nil {
		t.Fatalf("Upsert simple: %v", err)
	}
	public, err := settingsRepo.ListDownloadable(context.Background())
	if err != nil {
		t.Fatalf("public list: %v", err)
	}
	if len(public) != 1 || public[0].Slug != "grant-list-active" || public[0].ExpiryDays == nil || *public[0].ExpiryDays != 3 {
		t.Fatalf("public = %#v", public)
	}
	all, err := settingsRepo.ListDownloadable(ctx)
	if err != nil {
		t.Fatalf("operator list: %v", err)
	}
	got := map[string]download.GrantSettingsRow{}
	for _, row := range all {
		got[row.Slug] = row
	}
	if _, ok := got["grant-list-bare"]; ok {
		t.Fatalf("product with no settings row was exported: %#v", got)
	}
	if _, ok := got["grant-list-card"]; ok {
		t.Fatalf("non-downloadable settings row was exported: %#v", got)
	}
	if _, ok := got["grant-list-active"]; !ok {
		t.Fatalf("active downloadable missing: %#v", got)
	}
	if _, ok := got["grant-list-draft"]; !ok {
		t.Fatalf("draft downloadable missing: %#v", got)
	}
}

func TestGrantSettingsImport_TypeChangeWhileLockedRollsBack(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	p := mustNewProduct(t, "Race Book", "grant-lock-race")
	p.Type = catalog.TypeDownloadable
	p.Status = catalog.StatusActive
	if err := productRepo.Create(ctx, &p); err != nil {
		t.Fatalf("Create: %v", err)
	}

	hold, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = hold.Rollback() })
	var typ string
	if err := hold.QueryRow(`SELECT type FROM products WHERE id = $1 FOR UPDATE`, p.ID).Scan(&typ); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := hold.Exec(`UPDATE products SET type = 'simple' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("update type: %v", err)
	}

	done := make(chan struct{})
	var result *importer.GrantSettingsImportResult
	var importErr error
	go func() {
		defer close(done)
		result, importErr = importer.NewDownloadableGrantSettingsImporter(productRepo, settingsRepo).
			WithTxStarter(db).
			Import(context.Background(), strings.NewReader("product_slug,expiry_days,download_limit\ngrant-lock-race,30,3\n"))
	}()
	waitForLock(t, db)
	if err := hold.Commit(); err != nil {
		t.Fatalf("commit type change: %v", err)
	}
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("import did not finish after the type change committed")
	}
	if importErr != nil {
		t.Fatalf("import: %v", importErr)
	}
	if result == nil || result.Added != 0 || result.Updated != 0 || len(result.Applied) != 0 || result.Skipped == 0 {
		t.Fatalf("result = %#v", result)
	}
	got, err := settingsRepo.FindByProductID(ctx, p.ID)
	if err != nil {
		t.Fatalf("find settings: %v", err)
	}
	if got != nil {
		t.Fatalf("settings row survived the rolled-back import: %#v", got)
	}
}

func TestGrantSettingsImport_UpsertErrorRollsBackFirstRow(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	first := mustNewProduct(t, "First Book", "grant-upsert-first")
	first.Type = catalog.TypeDownloadable
	first.Status = catalog.StatusActive
	second := mustNewProduct(t, "Second Book", "grant-upsert-second")
	second.Type = catalog.TypeDownloadable
	second.Status = catalog.StatusActive
	if err := productRepo.Create(ctx, &first); err != nil {
		t.Fatalf("Create first: %v", err)
	}
	if err := productRepo.Create(ctx, &second); err != nil {
		t.Fatalf("Create second: %v", err)
	}
	calls := 0
	wrapped := &failSecondGrantSettings{inner: settingsRepo, calls: &calls, failAt: 2}
	result, err := importer.NewDownloadableGrantSettingsImporter(productRepo, wrapped).
		WithTxStarter(db).
		Import(context.Background(), strings.NewReader("product_slug,expiry_days,download_limit\ngrant-upsert-first,30,3\ngrant-upsert-second,4,4\n"))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if result == nil || len(result.Applied) != 0 || result.Added != 0 || result.Updated != 0 || result.Skipped != 1 {
		t.Fatalf("result = %#v", result)
	}
	for _, id := range []string{first.ID, second.ID} {
		got, err := settingsRepo.FindByProductID(ctx, id)
		if err != nil {
			t.Fatalf("find %s: %v", id, err)
		}
		if got != nil {
			t.Fatalf("row %s survived the rolled-back upsert: %#v", id, got)
		}
	}
}

func TestUpsertSettings_TypeChangeWhileLockedDoesNotInsert(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	grantRepo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	p := mustNewProduct(t, "Put Race", "grant-put-lock")
	p.Type = catalog.TypeDownloadable
	p.Status = catalog.StatusActive
	if err := productRepo.Create(ctx, &p); err != nil {
		t.Fatalf("Create: %v", err)
	}
	hold, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = hold.Rollback() })
	var typ string
	if err := hold.QueryRow(`SELECT type FROM products WHERE id = $1 FOR UPDATE`, p.ID).Scan(&typ); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := hold.Exec(`UPDATE products SET type = 'simple' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("update type: %v", err)
	}
	svc := downloadapp.NewService(grantRepo, nil).
		WithSettings(settingsRepo).
		WithSettingsProduct(productRepo).
		WithTxStarter(db)
	days := 14
	done := make(chan error, 1)
	go func() {
		done <- svc.UpsertSettings(context.Background(), &download.GrantSettings{ProductID: p.ID, ExpiryDays: &days})
	}()
	waitForLock(t, db)
	if err := hold.Commit(); err != nil {
		t.Fatalf("commit type change: %v", err)
	}
	select {
	case err := <-done:
		if err == nil || !apperror.Is(err, apperror.CodeValidation) {
			t.Fatalf("upsert = %v, want validation", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("upsert did not finish after the type change committed")
	}
	got, err := settingsRepo.FindByProductID(ctx, p.ID)
	if err != nil {
		t.Fatalf("find settings: %v", err)
	}
	if got != nil {
		t.Fatalf("settings row landed on the simple product: %#v", got)
	}
}

func TestMigration123_DeletesNonDownloadableGrantSettings(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	simple := mustNewProduct(t, "Simple Card", "grant-mig-simple")
	dl := mustNewProduct(t, "Download Card", "grant-mig-dl")
	dl.Type = catalog.TypeDownloadable
	if err := productRepo.Create(ctx, &simple); err != nil {
		t.Fatalf("Create simple: %v", err)
	}
	if err := productRepo.Create(ctx, &dl); err != nil {
		t.Fatalf("Create downloadable: %v", err)
	}
	days := 7
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: simple.ID, ExpiryDays: &days}); err != nil {
		t.Fatalf("Upsert simple: %v", err)
	}
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: dl.ID, ExpiryDays: &days}); err != nil {
		t.Fatalf("Upsert downloadable: %v", err)
	}
	stmt, err := os.ReadFile("../../../migrations/123_delete_nondownloadable_grant_settings.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := db.Exec(string(stmt)); err != nil {
		t.Fatalf("run migration: %v", err)
	}
	gone, err := settingsRepo.FindByProductID(ctx, simple.ID)
	if err != nil {
		t.Fatalf("find simple: %v", err)
	}
	if gone != nil {
		t.Fatalf("simple override remained: %#v", gone)
	}
	kept, err := settingsRepo.FindByProductID(ctx, dl.ID)
	if err != nil {
		t.Fatalf("find downloadable: %v", err)
	}
	if kept == nil || kept.ExpiryDays == nil || *kept.ExpiryDays != 7 {
		t.Fatalf("downloadable override = %#v", kept)
	}
}

type failSecondGrantSettings struct {
	inner  download.SettingsRepository
	calls  *int
	failAt int
}

func (f *failSecondGrantSettings) FindByProductID(ctx context.Context, productID string) (*download.GrantSettings, error) {
	return f.inner.FindByProductID(ctx, productID)
}

func (f *failSecondGrantSettings) Upsert(ctx context.Context, row *download.GrantSettings) error {
	*f.calls++
	if *f.calls >= f.failAt {
		return errors.New("forced upsert failure")
	}
	return f.inner.Upsert(ctx, row)
}

func (f *failSecondGrantSettings) Remove(ctx context.Context, productID string) error {
	return f.inner.Remove(ctx, productID)
}

func (f *failSecondGrantSettings) ListDownloadable(ctx context.Context) ([]download.GrantSettingsRow, error) {
	return f.inner.ListDownloadable(ctx)
}

func (f *failSecondGrantSettings) WithTx(tx *sql.Tx) download.SettingsRepository {
	binder := f.inner.(interface {
		WithTx(tx *sql.Tx) download.SettingsRepository
	})
	return &failSecondGrantSettings{inner: binder.WithTx(tx), calls: f.calls, failAt: f.failAt}
}

func TestProductUpdate_EnterDownloadableDropsOrphanGrantSettings(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ensureDownloadGrantsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	settingsRepo, err := postgres.NewDownloadableGrantSettingsRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableGrantSettingsRepo: %v", err)
	}
	bundleRepo, err := postgres.NewBundleComponentRepo(db)
	if err != nil {
		t.Fatalf("NewBundleComponentRepo: %v", err)
	}
	groupedRepo, err := postgres.NewGroupedMemberRepo(db)
	if err != nil {
		t.Fatalf("NewGroupedMemberRepo: %v", err)
	}
	fileRepo, err := postgres.NewDownloadableFileRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadableFileRepo: %v", err)
	}
	ctx := catalog.WithOperatorProductReadScope(context.Background())
	p := mustNewProduct(t, "Orphan Card", "grant-orphan-card")
	p.Status = catalog.StatusDraft
	if err := productRepo.Create(ctx, &p); err != nil {
		t.Fatalf("Create: %v", err)
	}
	days := 9
	if err := settingsRepo.Upsert(ctx, &download.GrantSettings{ProductID: p.ID, ExpiryDays: &days}); err != nil {
		t.Fatalf("Upsert orphan: %v", err)
	}
	h := adminhttp.NewProductAdminHandler(productRepo, event.NewBus(logger.New("error"))).
		WithBundleComponents(bundleRepo).
		WithGroupedMembers(groupedRepo).
		WithDownloadableFiles(fileRepo).
		WithGrantSettings(settingsRepo).
		WithConfigurableOptions(mustConfigurableOptionRepo(t, db)).
		WithConfigurableVariantBindings(mustConfigurableVariantBindingRepo(t, db)).
		WithTxStarter(db)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/"+p.ID, strings.NewReader(`{"type":"downloadable"}`))
	req.SetPathValue("id", p.ID)
	req = req.WithContext(catalog.WithOperatorProductReadScope(req.Context()))
	rec := httptest.NewRecorder()
	h.Update().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	got, err := settingsRepo.FindByProductID(ctx, p.ID)
	if err != nil {
		t.Fatalf("find settings: %v", err)
	}
	if got != nil {
		t.Fatalf("orphan override became active: %#v", got)
	}
	stored, err := productRepo.FindByID(ctx, p.ID)
	if err != nil || stored == nil || stored.Type != catalog.TypeDownloadable {
		t.Fatalf("product = %#v err=%v", stored, err)
	}
}

func waitForLock(t *testing.T, db *sql.DB) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var n int
		err := db.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND wait_event_type = 'Lock'`).Scan(&n)
		if err != nil {
			t.Fatalf("pg_stat_activity: %v", err)
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("import did not wait on the product row lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func mustSaveAsset(t *testing.T, ctx context.Context, repo *postgres.AssetRepo, name string) *media.Asset {
	t.Helper()
	a, err := media.NewAsset(id.New(), "files/"+name, name, "application/pdf", 10)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	if err := repo.Save(ctx, &a); err != nil {
		t.Fatalf("Save asset: %v", err)
	}
	return &a
}

func mustInsertGrant(t *testing.T, ctx context.Context, repo *postgres.DownloadGrantRepo, orderItemID, customerID, assetID string, expires time.Time) *download.DownloadGrant {
	t.Helper()
	g, err := download.NewDownloadGrant(id.New(), orderItemID, customerID, assetID, expires, 3)
	if err != nil {
		t.Fatalf("NewDownloadGrant: %v", err)
	}
	if err := repo.Insert(ctx, g); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	return g
}

func TestDownloadGrantRepo_RetargetAsset_SimpleLive(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "retarget-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "retarget-new.pdf")
	orderItemID := download.OrderItemID(id.New(), "var-simple")
	g := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1", moved)
	}
	if len(revoked) != 0 {
		t.Fatalf("revoked = %+v, want none", revoked)
	}
	got, err := repo.FindByID(ctx, g.ID)
	if err != nil || got == nil || got.AssetID != newA.ID {
		t.Fatalf("after retarget = %+v %v", got, err)
	}
	if !got.ExpiresAt.After(time.Now().UTC()) {
		t.Fatal("live grant must stay live")
	}
}

func TestDownloadGrantRepo_RetargetAsset_BundleParentUnit(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "bundle-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "bundle-new.pdf")
	// Issuer writes leaf grants under parent bundle order_item_id
	// (orderID/bundleVariantID) — no leaf product join.
	orderItemID := download.OrderItemID(id.New(), "bundle-variant")
	g := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1", moved)
	}
	if len(revoked) != 0 {
		t.Fatalf("revoked = %+v", revoked)
	}
	got, err := repo.FindByID(ctx, g.ID)
	if err != nil || got == nil || got.AssetID != newA.ID {
		t.Fatalf("bundle-parent grant = %+v %v", got, err)
	}
}

func TestDownloadGrantRepo_RetargetAsset_LiveConflictRevokesOld(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "live-conflict-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "live-conflict-new.pdf")
	orderItemID := download.OrderItemID(id.New(), "var-live-conflict")
	oldG := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))
	newG := mustInsertGrant(t, ctx, repo, orderItemID, "cust", newA.ID, time.Now().UTC().Add(2*time.Hour))

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 0 {
		t.Fatalf("moved = %d, want 0 (live conflict)", moved)
	}
	if len(revoked) != 1 || revoked[0].ID != oldG.ID {
		t.Fatalf("revoked = %+v, want old grant", revoked)
	}
	gotOld, err := repo.FindByID(ctx, oldG.ID)
	if err != nil || gotOld == nil || gotOld.ExpiresAt.After(time.Now().UTC()) {
		t.Fatalf("old must be revoked: %+v %v", gotOld, err)
	}
	if gotOld.AssetID != oldA.ID {
		t.Fatalf("revoked old keeps old asset_id, got %s", gotOld.AssetID)
	}
	gotNew, err := repo.FindByID(ctx, newG.ID)
	if err != nil || gotNew == nil || gotNew.AssetID != newA.ID || !gotNew.ExpiresAt.After(time.Now().UTC()) {
		t.Fatalf("live new must remain: %+v %v", gotNew, err)
	}
}

func TestDownloadGrantRepo_RetargetAsset_ExpiredNewDoesNotKillLiveOld(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "expired-new-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "expired-new-new.pdf")
	orderItemID := download.OrderItemID(id.New(), "var-expired-new")
	liveOld := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))
	expiredNew := mustInsertGrant(t, ctx, repo, orderItemID, "cust", newA.ID, time.Now().UTC().Add(time.Hour))
	expiredNew.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	if err := repo.Update(ctx, expiredNew); err != nil {
		t.Fatalf("expire new: %v", err)
	}

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1", moved)
	}
	if len(revoked) != 0 {
		t.Fatalf("revoked = %+v, want none (expired new cleared)", revoked)
	}
	got, err := repo.FindByID(ctx, liveOld.ID)
	if err != nil || got == nil {
		t.Fatalf("live old missing: %v", err)
	}
	if got.AssetID != newA.ID {
		t.Fatalf("AssetID = %s, want new", got.AssetID)
	}
	if !got.ExpiresAt.After(time.Now().UTC()) {
		t.Fatal("live old must not be killed")
	}
	gone, err := repo.FindByID(ctx, expiredNew.ID)
	if err != nil || gone != nil {
		t.Fatalf("expired new should be deleted: %+v %v", gone, err)
	}
}

func TestDownloadGrantRepo_RetargetAsset_ExpiredOldUpdatedForReissue(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "expired-old-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "expired-old-new.pdf")
	orderItemID := download.OrderItemID(id.New(), "var-expired-old")
	expiredOld := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))
	expiredOld.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	if err := repo.Update(ctx, expiredOld); err != nil {
		t.Fatalf("expire old: %v", err)
	}

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 1 {
		t.Fatalf("moved = %d, want 1 (expired kept when UNIQUE free)", moved)
	}
	if len(revoked) != 0 {
		t.Fatalf("revoked = %+v", revoked)
	}
	got, err := repo.FindByID(ctx, expiredOld.ID)
	if err != nil || got == nil || got.AssetID != newA.ID {
		t.Fatalf("expired old asset_id = %+v %v, want new", got, err)
	}
}

func TestDownloadGrantRepo_RetargetAsset_ExpiredOldDeletedWhenLiveNewBlocks(t *testing.T) {
	db := testDB(t)
	ensureDownloadGrantsTable(t, db)
	ensureProductsTable(t, db)
	ctx := context.Background()
	assetRepo, err := postgres.NewAssetRepo(db)
	if err != nil {
		t.Fatalf("NewAssetRepo: %v", err)
	}
	repo, err := postgres.NewDownloadGrantRepo(db)
	if err != nil {
		t.Fatalf("NewDownloadGrantRepo: %v", err)
	}
	oldA := mustSaveAsset(t, ctx, assetRepo, "expired-old-live-new-old.pdf")
	newA := mustSaveAsset(t, ctx, assetRepo, "expired-old-live-new-new.pdf")
	orderItemID := download.OrderItemID(id.New(), "var-expired-old-live-new")
	expiredOld := mustInsertGrant(t, ctx, repo, orderItemID, "cust", oldA.ID, time.Now().UTC().Add(time.Hour))
	expiredOld.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	if err := repo.Update(ctx, expiredOld); err != nil {
		t.Fatalf("expire old: %v", err)
	}
	liveNew := mustInsertGrant(t, ctx, repo, orderItemID, "cust", newA.ID, time.Now().UTC().Add(2*time.Hour))

	moved, revoked, err := repo.RetargetAsset(ctx, oldA.ID, newA.ID)
	if err != nil {
		t.Fatalf("RetargetAsset: %v", err)
	}
	if moved != 0 {
		t.Fatalf("moved = %d, want 0 (UNIQUE blocked)", moved)
	}
	if len(revoked) != 0 {
		t.Fatalf("revoked = %+v, want none (expired old deleted, not revoked; live new untouched)", revoked)
	}
	gone, err := repo.FindByID(ctx, expiredOld.ID)
	if err != nil || gone != nil {
		t.Fatalf("expired old must be deleted (grant id vanishes): %+v %v", gone, err)
	}
	gotNew, err := repo.FindByID(ctx, liveNew.ID)
	if err != nil || gotNew == nil || gotNew.AssetID != newA.ID || !gotNew.ExpiresAt.After(time.Now().UTC()) {
		t.Fatalf("live new must remain untouched: %+v %v", gotNew, err)
	}
}
