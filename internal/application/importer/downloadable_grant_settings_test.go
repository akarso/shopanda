package importer_test

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

func init() {
	sql.Register("shopanda-grant-csv-tx", grantCSVTxDriver{})
}

type grantCSVTxDriver struct{}

func (grantCSVTxDriver) Open(string) (driver.Conn, error) { return grantCSVTxConn{}, nil }

type grantCSVTxConn struct{}

func (grantCSVTxConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (grantCSVTxConn) Close() error                        { return nil }
func (grantCSVTxConn) Begin() (driver.Tx, error)           { return grantCSVTx{}, nil }

type grantCSVTx struct{}

func (grantCSVTx) Commit() error {
	grantCSVTxMu.Lock()
	grantCSVTxCommits++
	grantCSVTxMu.Unlock()
	return nil
}
func (grantCSVTx) Rollback() error {
	grantCSVTxMu.Lock()
	grantCSVTxRollbacks++
	grantCSVTxMu.Unlock()
	return nil
}

var (
	grantCSVTxMu        sync.Mutex
	grantCSVTxCommits   int
	grantCSVTxRollbacks int
	grantCSVTxOnce      sync.Once
	grantCSVTxDB        *sql.DB
)

func grantCSVTxStarter(t *testing.T) *sql.DB {
	t.Helper()
	grantCSVTxOnce.Do(func() {
		db, err := sql.Open("shopanda-grant-csv-tx", "")
		if err != nil {
			panic(err)
		}
		grantCSVTxDB = db
	})
	grantCSVTxMu.Lock()
	grantCSVTxCommits = 0
	grantCSVTxRollbacks = 0
	grantCSVTxMu.Unlock()
	return grantCSVTxDB
}

func grantCSVTxCounts() (commits, rollbacks int) {
	grantCSVTxMu.Lock()
	defer grantCSVTxMu.Unlock()
	return grantCSVTxCommits, grantCSVTxRollbacks
}

type grantCSVProducts struct {
	catalog.ProductRepository
	items      []catalog.Product
	lockedType catalog.Type
}

func (r *grantCSVProducts) FindBySlug(ctx context.Context, slug string) (*catalog.Product, error) {
	for i := range r.items {
		if r.items[i].Slug != slug {
			continue
		}
		p := r.items[i]
		if p.Status != "" && p.Status != catalog.StatusActive && !catalog.IncludeNonActiveProducts(ctx) {
			return nil, nil
		}
		cp := p
		return &cp, nil
	}
	return nil, nil
}

func (r *grantCSVProducts) List(_ context.Context, filter catalog.ListFilter) ([]catalog.Product, error) {
	var matched []catalog.Product
	for _, p := range r.items {
		if filter.Type != "" && p.Type != filter.Type {
			continue
		}
		matched = append(matched, p)
	}
	if filter.Offset >= len(matched) {
		return nil, nil
	}
	end := len(matched)
	if filter.Limit > 0 && filter.Offset+filter.Limit < end {
		end = filter.Offset + filter.Limit
	}
	return matched[filter.Offset:end], nil
}

func (r *grantCSVProducts) WithTx(*sql.Tx) catalog.ProductRepository { return r }

func (r *grantCSVProducts) LockForUpdate(_ context.Context, id string) (catalog.Type, error) {
	for i := range r.items {
		if r.items[i].ID != id {
			continue
		}
		if r.lockedType != "" {
			return r.lockedType, nil
		}
		return r.items[i].Type, nil
	}
	return "", apperror.NotFound("product not found")
}

type memGrantSettings struct {
	rows      map[string]*download.GrantSettings
	upserts   int
	failAfter int
}

func newMemGrantSettings() *memGrantSettings {
	return &memGrantSettings{rows: map[string]*download.GrantSettings{}}
}

func (m *memGrantSettings) FindByProductID(_ context.Context, productID string) (*download.GrantSettings, error) {
	row := m.rows[productID]
	if row == nil {
		return nil, nil
	}
	cp := *row
	return &cp, nil
}

func (m *memGrantSettings) Upsert(_ context.Context, s *download.GrantSettings) error {
	if s == nil {
		return apperror.Validation("settings required")
	}
	if m.failAfter > 0 && m.upserts >= m.failAfter {
		return apperror.Validation("upsert failed")
	}
	m.upserts++
	cp := *s
	m.rows[s.ProductID] = &cp
	return nil
}

func (m *memGrantSettings) Remove(_ context.Context, productID string) error {
	if _, ok := m.rows[productID]; !ok {
		return apperror.NotFound("grant settings not found")
	}
	delete(m.rows, productID)
	return nil
}

func (m *memGrantSettings) ListDownloadable(context.Context) ([]download.GrantSettingsRow, error) {
	return nil, nil
}

func (m *memGrantSettings) WithTx(*sql.Tx) download.SettingsRepository { return m }

func importGrantCSV(t *testing.T, products *grantCSVProducts, settings *memGrantSettings, csvText string) *importer.GrantSettingsImportResult {
	t.Helper()
	result, err := importer.NewDownloadableGrantSettingsImporter(products, settings).
		WithTxStarter(grantCSVTxStarter(t)).
		Import(context.Background(), strings.NewReader(csvText))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return result
}

func TestGrantSettingsCSV_ImportAndRoundTrip(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
		{ID: "dl-2", Slug: "album", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
		{ID: "simple-1", Slug: "card", Type: catalog.TypeSimple, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	keep := 14
	settings.rows["dl-2"] = &download.GrantSettings{ProductID: "dl-2", ExpiryDays: &keep}

	result := importGrantCSV(t, products, settings, strings.Join([]string{
		"product_slug,expiry_days,download_limit",
		"ebook,30,3",
		"album,,",
		"missing,1,1",
		"card,5,5",
		"ebook,nope,1",
		"ebook,0,1",
		"ebook,4000,1",
	}, "\n"))
	if result.Added != 0 || result.Updated != 0 || result.Skipped != 5 || settings.upserts != 0 {
		t.Fatalf("counts added=%d updated=%d skipped=%d upserts=%d errors=%v", result.Added, result.Updated, result.Skipped, settings.upserts, result.Errors)
	}
	wantReasons := []string{
		`unknown product slug "missing"`,
		`product "card" is not downloadable`,
		"expiry_days must be an integer",
		"expiry_days must be at least 1",
		"expiry_days must not exceed 3650",
	}
	if len(result.Errors) != len(wantReasons) {
		t.Fatalf("errors=%v", result.Errors)
	}
	for i, reason := range wantReasons {
		if !strings.Contains(result.Errors[i], reason) {
			t.Fatalf("error %d = %q, want %q", i, result.Errors[i], reason)
		}
	}
	album, _ := settings.FindByProductID(context.Background(), "dl-2")
	if album == nil || album.ExpiryDays == nil || *album.ExpiryDays != 14 {
		t.Fatalf("failed import changed album = %#v", album)
	}
	if _, ok := settings.rows["dl-1"]; ok {
		t.Fatalf("failed import stored ebook")
	}
	commits, rollbacks := grantCSVTxCounts()
	if commits != 0 || rollbacks != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want no transaction for a file that fails before the lock", commits, rollbacks)
	}

	again := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,30,3\nalbum,,\n")
	if again.Added != 1 || again.Updated != 1 || again.Skipped != 0 {
		t.Fatalf("second counts added=%d updated=%d skipped=%d errors=%v", again.Added, again.Updated, again.Skipped, again.Errors)
	}
	commits, _ = grantCSVTxCounts()
	if commits != 1 {
		t.Fatalf("commits=%d, want 1", commits)
	}
	got, _ := settings.FindByProductID(context.Background(), "dl-1")
	if got == nil || got.ExpiryDays == nil || *got.ExpiryDays != 30 || got.DownloadLimit == nil || *got.DownloadLimit != 3 {
		t.Fatalf("ebook settings = %#v", got)
	}
	album, _ = settings.FindByProductID(context.Background(), "dl-2")
	if album == nil || album.ExpiryDays != nil || album.DownloadLimit != nil {
		t.Fatalf("both-empty album row = %#v", album)
	}

	var buf bytes.Buffer
	exported, err := exporter.NewDownloadableGrantSettingsExporter(settingsListFrom(settings, products)).Export(context.Background(), &buf)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if exported.Rows != 2 || !strings.Contains(buf.String(), "ebook,30,3") || !strings.Contains(buf.String(), "album,,") {
		t.Fatalf("export rows=%d body=%s", exported.Rows, buf.String())
	}
}

func TestGrantSettingsCSV_OmittedSlugStays(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
		{ID: "dl-keep", Slug: "keep", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	expiry, limit := 9, 4
	settings.rows["dl-keep"] = &download.GrantSettings{ProductID: "dl-keep", ExpiryDays: &expiry, DownloadLimit: &limit}
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,2,\n")
	if result.Added != 1 || result.Skipped != 0 {
		t.Fatalf("result=%#v", result)
	}
	kept, _ := settings.FindByProductID(context.Background(), "dl-keep")
	if kept == nil || kept.ExpiryDays == nil || *kept.ExpiryDays != 9 || kept.DownloadLimit == nil || *kept.DownloadLimit != 4 {
		t.Fatalf("omitted row = %#v", kept)
	}
	ebook, _ := settings.FindByProductID(context.Background(), "dl-1")
	if ebook == nil || ebook.ExpiryDays == nil || *ebook.ExpiryDays != 2 || ebook.DownloadLimit != nil {
		t.Fatalf("one-sided ebook = %#v", ebook)
	}
}

func TestGrantSettingsCSV_DuplicateSlugLastWriteWins(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,10,1\nebook,11,2\n")
	if result.Added != 1 || result.Updated != 1 || len(result.Applied) != 2 {
		t.Fatalf("result added=%d updated=%d applied=%d errors=%v", result.Added, result.Updated, len(result.Applied), result.Errors)
	}
	got, _ := settings.FindByProductID(context.Background(), "dl-1")
	if got == nil || got.ExpiryDays == nil || *got.ExpiryDays != 11 || got.DownloadLimit == nil || *got.DownloadLimit != 2 {
		t.Fatalf("duplicate slug stored %#v", got)
	}
}

func TestGrantSettingsCSV_DraftAndArchivedNeedOperatorScope(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "draft-1", Slug: "draft-book", Type: catalog.TypeDownloadable, Status: catalog.StatusDraft},
		{ID: "arch-1", Slug: "old-book", Type: catalog.TypeDownloadable, Status: catalog.StatusArchived},
	}}
	settings := newMemGrantSettings()
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\ndraft-book,1,\nold-book,,10000\n")
	if result.Added != 2 || result.Skipped != 0 {
		t.Fatalf("result added=%d skipped=%d errors=%v", result.Added, result.Skipped, result.Errors)
	}
	draft, _ := settings.FindByProductID(context.Background(), "draft-1")
	if draft == nil || draft.ExpiryDays == nil || *draft.ExpiryDays != 1 {
		t.Fatalf("draft = %#v", draft)
	}
	archived, _ := settings.FindByProductID(context.Background(), "arch-1")
	if archived == nil || archived.DownloadLimit == nil || *archived.DownloadLimit != 10000 || archived.ExpiryDays != nil {
		t.Fatalf("archived = %#v", archived)
	}
}

func TestGrantSettingsCSV_ExactCaps(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	ok := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,1,1\n")
	if ok.Added != 1 {
		t.Fatalf("min caps: %#v", ok)
	}
	ok = importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,3650,10000\n")
	if ok.Updated != 1 {
		t.Fatalf("max caps: %#v", ok)
	}
	before, _ := settings.FindByProductID(context.Background(), "dl-1")
	upsertsBefore := settings.upserts
	bad := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,3651,1\n")
	if bad.Skipped != 1 || bad.Updated != 0 || settings.upserts != upsertsBefore {
		t.Fatalf("over expiry skipped=%d updated=%d upserts=%d before=%d", bad.Skipped, bad.Updated, settings.upserts, upsertsBefore)
	}
	after, _ := settings.FindByProductID(context.Background(), "dl-1")
	if after.ExpiryDays == nil || *after.ExpiryDays != *before.ExpiryDays || after.DownloadLimit == nil || *after.DownloadLimit != *before.DownloadLimit {
		t.Fatalf("over-cap import changed %#v -> %#v", before, after)
	}
	bad = importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,1,10001\n")
	if bad.Skipped != 1 || !strings.Contains(bad.Errors[0], "10000") {
		t.Fatalf("over limit = %#v", bad)
	}
}

func TestGrantSettingsCSV_BothEmptyStillStoresRow(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,,\n")
	row, _ := settings.FindByProductID(context.Background(), "dl-1")
	if result.Added != 1 || result.Skipped != 0 || row == nil || row.ExpiryDays != nil || row.DownloadLimit != nil {
		t.Fatalf("result added=%d row=%#v", result.Added, row)
	}
}

func TestGrantSettingsCSV_LockedTypeRollsBackBeforeUpsert(t *testing.T) {
	products := &grantCSVProducts{
		items:      []catalog.Product{{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive}},
		lockedType: catalog.TypeSimple,
	}
	settings := newMemGrantSettings()
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,30,3\n")
	if result.Added != 0 || result.Skipped != 1 || len(result.Applied) != 0 || settings.upserts != 0 {
		t.Fatalf("result added=%d skipped=%d applied=%d upserts=%d errors=%v", result.Added, result.Skipped, len(result.Applied), settings.upserts, result.Errors)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "not downloadable") {
		t.Fatalf("errors=%v", result.Errors)
	}
	commits, rollbacks := grantCSVTxCounts()
	if commits != 0 || rollbacks == 0 {
		t.Fatalf("commits=%d rollbacks=%d", commits, rollbacks)
	}
}

// The in-memory settings map keeps the first upsert. Postgres undo is
// TestGrantSettingsImport_UpsertErrorRollsBackFirstRow.
func TestGrantSettingsCSV_UpsertErrorClearsApplied(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
		{ID: "dl-2", Slug: "album", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	settings := newMemGrantSettings()
	settings.failAfter = 1
	result := importGrantCSV(t, products, settings, "product_slug,expiry_days,download_limit\nebook,30,3\nalbum,4,4\n")
	if result == nil || len(result.Applied) != 0 || result.Added != 0 || result.Updated != 0 || result.Skipped != 1 {
		t.Fatalf("result=%#v", result)
	}
	commits, _ := grantCSVTxCounts()
	if commits != 0 {
		t.Fatalf("commits=%d, want rollback", commits)
	}
}

func TestGrantSettingsCSV_MissingColumn(t *testing.T) {
	products := &grantCSVProducts{items: []catalog.Product{
		{ID: "dl-1", Slug: "ebook", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
	}}
	_, err := importer.NewDownloadableGrantSettingsImporter(products, newMemGrantSettings()).
		WithTxStarter(grantCSVTxStarter(t)).
		Import(context.Background(), strings.NewReader("product_slug,expiry_days\nebook,30\n"))
	if err == nil || !strings.Contains(err.Error(), "download_limit") {
		t.Fatalf("err = %v", err)
	}
}

type settingsListAdapter struct {
	download.SettingsRepository
	rows []download.GrantSettingsRow
}

func (a settingsListAdapter) ListDownloadable(context.Context) ([]download.GrantSettingsRow, error) {
	return a.rows, nil
}

func settingsListFrom(settings *memGrantSettings, products *grantCSVProducts) settingsListAdapter {
	var rows []download.GrantSettingsRow
	for _, p := range products.items {
		row := settings.rows[p.ID]
		if row == nil || p.Type != catalog.TypeDownloadable {
			continue
		}
		rows = append(rows, download.GrantSettingsRow{
			ProductID: p.ID, Slug: p.Slug, ExpiryDays: row.ExpiryDays, DownloadLimit: row.DownloadLimit,
		})
	}
	return settingsListAdapter{rows: rows}
}
